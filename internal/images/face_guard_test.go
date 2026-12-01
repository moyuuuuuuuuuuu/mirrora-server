package images

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFaceGuardContractAndFailure(t *testing.T) {
	var output bytes.Buffer
	png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	source, result := []byte("original"), []byte("generated")
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.Header().Set("X-Face-Error", "face_pose_changed")
			w.WriteHeader(422)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/face/validate" {
			if !bytes.Equal(body, source) {
				t.Error("wrong original")
			}
			w.WriteHeader(204)
			return
		}
		n := int(binary.BigEndian.Uint32(body[:4]))
		if !bytes.Equal(body[4:4+n], source) || !bytes.Equal(body[4+n:], result) {
			t.Error("swapped image roles")
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(output.Bytes())
	}))
	defer server.Close()
	guard := FaceGuard{Endpoint: server.URL}
	if err := guard.Validate(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	got, err := guard.Protect(t.Context(), source, result)
	if err != nil || !bytes.Equal(got, output.Bytes()) {
		t.Fatal("protected output missing", err)
	}
	fail = true
	if got, err := guard.Protect(t.Context(), source, result); err == nil || err.Error() != "face_pose_changed" || got != nil {
		t.Fatal("unsafe fallback", err)
	}
}

func TestGarmentGuardKeepsOriginalBaseSeparateFromPreviousResult(t *testing.T) {
	var output bytes.Buffer
	png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	previous, base, result := []byte("previous-styling"), []byte("immutable-body"), []byte("new-fabric")
	called := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/face/garment-upper-base" || len(body) < 8 {
			t.Error("wrong garment protocol")
			w.WriteHeader(400)
			return
		}
		a, b := int(binary.BigEndian.Uint32(body[:4])), int(binary.BigEndian.Uint32(body[4:8]))
		if !bytes.Equal(body[8:8+a], previous) || !bytes.Equal(body[8+a:8+a+b], base) || !bytes.Equal(body[8+a+b:], result) {
			t.Error("original body replaced by generated parent")
		}
		w.Write(output.Bytes())
	}))
	defer server.Close()
	g := FaceGuard{Endpoint: server.URL}
	got, err := g.GarmentUpperFromBase(t.Context(), previous, base, result)
	if err != nil || !bytes.Equal(got, output.Bytes()) || called != 1 {
		t.Fatal("missing garment output", err)
	}
	if _, err = g.GarmentUpperFromBase(t.Context(), previous, nil, result); err == nil || called != 1 {
		t.Fatal("missing immutable base reached processor")
	}
}

func TestGarmentUnderlayerProtocolKeepsFourImageRoles(t *testing.T) {
	var output bytes.Buffer
	png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	images := [][]byte{[]byte("previous"), []byte("body-base"), []byte("trouser-plate"), []byte("new-result")}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/face/garment-upper-plate" || len(data) < 12 {
			t.Error("wrong four-image route")
			w.WriteHeader(400)
			return
		}
		offset := 12
		for i, image := range images {
			n := len(image)
			if i < 3 && int(binary.BigEndian.Uint32(data[i*4:i*4+4])) != n {
				t.Error("wrong image size")
			}
			if len(data) < offset+n || !bytes.Equal(data[offset:offset+n], image) {
				t.Error("swapped image roles")
				return
			}
			offset += n
		}
		w.Write(output.Bytes())
	}))
	defer server.Close()
	g := FaceGuard{Endpoint: server.URL}
	if _, err := g.GarmentUpperWithUnderlayer(t.Context(), images[0], images[1], images[2], images[3]); err != nil {
		t.Fatal(err)
	}
	if _, err := g.GarmentUpperWithUnderlayer(t.Context(), images[0], images[1], nil, images[3]); err == nil || calls != 1 {
		t.Fatal("missing plate submitted")
	}
}

func TestFullGarmentProtocolKeepsStylingAndImmutableReferenceSeparate(t *testing.T) {
	var output bytes.Buffer
	png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	roles := [][]byte{[]byte("successful-parent"), []byte("confirmed-base"), []byte("new-generation")}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/face/garment-full-base" || len(data) < 8 {
			t.Error("wrong full garment route")
			w.WriteHeader(400)
			return
		}
		offset := 8
		for i, role := range roles {
			if i < 2 && int(binary.BigEndian.Uint32(data[i*4:i*4+4])) != len(role) {
				t.Error("wrong role length")
			}
			if len(data) < offset+len(role) || !bytes.Equal(data[offset:offset+len(role)], role) {
				t.Error("swapped source, anatomy or generation")
				return
			}
			offset += len(role)
		}
		w.Write(output.Bytes())
	}))
	defer server.Close()
	g := FaceGuard{Endpoint: server.URL}
	if _, err := g.GarmentFullFromBase(t.Context(), roles[0], roles[1], roles[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := g.GarmentFullFromBase(t.Context(), roles[0], nil, roles[2]); err == nil || calls != 1 {
		t.Fatal("missing immutable reference accepted")
	}
}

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

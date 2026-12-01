package images

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFixedGuideUsesSeparateImageContractWithoutFallback(t *testing.T) {
	var pngBody bytes.Buffer
	png.Encode(&pngBody, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	for _, status := range []int{200, 204, 404} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			data, _ := io.ReadAll(r.Body)
			if r.URL.Path != "/body/fixed-guide" || string(data) != "immutable-original" {
				t.Error("changed guide source or route")
			}
			w.WriteHeader(status)
			if status == 200 {
				w.Write(pngBody.Bytes())
			}
		}))
		g := BodyGuard{Endpoint: server.URL}
		out, err := g.FixedGuide(t.Context(), []byte("immutable-original"))
		server.Close()
		if calls != 1 {
			t.Fatal("guide retried or fell back")
		}
		if status == 200 {
			if err != nil || !bytes.Equal(out, pngBody.Bytes()) {
				t.Fatal("guide changed", err)
			}
		} else if err == nil {
			t.Fatal("missing guide accepted")
		}
	}
}

func TestUpperBodyCheckUsesDedicatedRouteAndRetainsReport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/body/upper-check" {
			t.Errorf("wrong check route: %s", r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		if len(data) < 4 || binary.BigEndian.Uint32(data[:4]) != 8 || string(data[4:]) != "originalresult" {
			t.Error("source and result framing changed")
		}
		w.Header().Set("X-Body-Error", "body_pose_changed")
		w.WriteHeader(422)
		w.Write([]byte(`{"version":1,"visible_geometry":{"same_canvas":true}}`))
	}))
	defer server.Close()
	g := BodyGuard{Endpoint: server.URL}
	err := g.CheckUpper(t.Context(), []byte("original"), []byte("result"))
	var detail *BodyCheckError
	if !errors.As(err, &detail) || detail.Code != "body_pose_changed" {
		t.Fatalf("upper check did not preserve failure evidence: %v", err)
	}
}

func TestBodyFailureKeepsCodeAndPrivateReport(t *testing.T) {
	report := `{"version":1,"joints":[{"index":26,"source_patch_exact":true}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Body-Error", "body_proportions_changed")
		w.WriteHeader(422)
		w.Write([]byte(report))
	}))
	defer server.Close()
	g := BodyGuard{Endpoint: server.URL}
	for _, payload := range []string{report, `not json`, strings.Repeat("x", (64<<10)+1)} {
		report = payload
		err := g.Check(t.Context(), []byte("original"), []byte("result"), false)
		if err == nil || err.Error() != "body_proportions_changed" {
			t.Fatal("failure changed", err)
		}
		var detail *BodyCheckError
		valid := strings.HasPrefix(payload, `{"version"`)
		if errors.As(err, &detail) != valid {
			t.Fatal("invalid report handling")
		}
	}
}

func TestUpperBaseCheckSeparatesImmutableBaseAndPreviousLook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/body/upper-base-check" || len(data) < 8 || binary.BigEndian.Uint32(data[:4]) != 4 || binary.BigEndian.Uint32(data[4:8]) != 8 || string(data[8:]) != "basepreviousresult" {
			t.Errorf("bad fixed-base payload: path=%s length=%d", r.URL.Path, len(data))
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	g := BodyGuard{Endpoint: server.URL}
	if err := g.CheckUpperFromBase(t.Context(), []byte("base"), []byte("previous"), []byte("result")); err != nil {
		t.Fatal(err)
	}
}

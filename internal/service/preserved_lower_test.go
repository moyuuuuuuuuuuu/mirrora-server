package service

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"mirror/server/internal/images"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreservedLowerMaterialUsesOnlyProvidedClothingAndStopsOnFailure(t *testing.T) {
	for _, failure := range []string{"", "extract", "upload"} {
		t.Run(failure, func(t *testing.T) {
			s, item, _ := preflightFixture(t, "outfit", 1, 1)
			item.ID = "0123456789abcdef01234567"
			s.DiagnosticDir = t.TempDir()
			s.DiagnosticUserID = item.UserID
			var material bytes.Buffer
			png.Encode(&material, image.NewNRGBA(image.Rect(0, 0, 9, 19)))
			source := []byte("successful-full-outfit-not-person-base")
			calls, uploads := 0, 0
			guard := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				data, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/face/garment-lower-plate" || !bytes.Equal(data, source) {
					t.Error("wrong material source")
				}
				if failure == "extract" {
					w.Header().Set("X-Face-Error", "garment_region_not_clear")
					w.WriteHeader(422)
					return
				}
				w.Write(material.Bytes())
			}))
			defer guard.Close()
			s.FaceGuard = &images.FaceGuard{Endpoint: guard.URL}
			s.coze.HTTP = &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
				uploads++
				if r.URL.Path != "/v1/files/upload" {
					t.Fatal("unexpected generation or fallback")
				}
				r.ParseMultipartForm(6 << 20)
				file, _, err := r.FormFile("file")
				if err != nil {
					t.Fatal(err)
				}
				data, _ := io.ReadAll(file)
				file.Close()
				if !bytes.Equal(data, material.Bytes()) {
					t.Fatal("material bytes changed")
				}
				body := fmt.Sprintf(`{"code":0,"data":{"id":"732","bytes":%d}}`, len(data))
				if failure == "upload" {
					body = `{"code":4000,"msg":"lower-upload-failed"}`
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			got, err := s.uploadPreservedLowerReference(t.Context(), item, source)
			if calls != 1 {
				t.Fatal("extract retried")
			}
			if failure == "extract" {
				if err == nil || uploads != 0 {
					t.Fatal("extraction failure did not stop", err)
				}
				return
			}
			if uploads != 1 {
				t.Fatal("upload retried")
			}
			if failure == "upload" {
				if err == nil || err.Error() != "coze_file_upload_failed" {
					t.Fatal(err)
				}
				return
			}
			if err != nil || got != `{"file_id":"732"}` {
				t.Fatal(got, err)
			}
			data, e := os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "input-lower-plate.png"))
			if e != nil || !bytes.Equal(data, material.Bytes()) {
				t.Fatal("material evidence lost", e)
			}
			data, e = os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "upload-lower-plate.txt"))
			if e != nil || !bytes.Contains(data, []byte(`"id":"732"`)) {
				t.Fatal("receipt lost", e)
			}
		})
	}
}

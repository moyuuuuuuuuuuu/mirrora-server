package service

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

func TestFixedPoseUploadUsesExactProvidedOriginalAndRetainsEvidence(t *testing.T) {
	for _, failure := range []string{"", "guide", "upload"} {
		t.Run(failure, func(t *testing.T) {
			s, item, _ := preflightFixture(t, "outfit", 1, 1)
			item.ID = "0123456789abcdef01234567"
			item.ParentConsultationID = "never-read-generated-parent"
			item.Studio = &domain.StudioContext{BaseID: "confirmed"}
			s.DiagnosticDir = t.TempDir()
			s.DiagnosticUserID = item.UserID
			var guide bytes.Buffer
			im := image.NewNRGBA(image.Rect(0, 0, 7, 11))
			im.Set(3, 4, color.NRGBA{B: 230, A: 255})
			png.Encode(&guide, im)
			store := s.store.(storage.Local)
			key, _ := store.Key(item.PhotoURL)
			original := []byte("immutable-base-not-a-generated-parent")
			if err := os.WriteFile(filepath.Join(store.Dir, filepath.FromSlash(key)), original, 0600); err != nil {
				t.Fatal(err)
			}
			calls, uploads := 0, 0
			guard := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				data, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/body/fixed-guide" || !bytes.Equal(data, original) {
					t.Error("wrong guide or anatomy source")
				}
				if failure == "guide" {
					w.Header().Set("X-Body-Error", "body_not_clear")
					w.WriteHeader(422)
					return
				}
				w.Write(guide.Bytes())
			}))
			defer guard.Close()
			s.BodyGuard = &images.BodyGuard{Endpoint: guard.URL}
			s.coze.HTTP = &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
				uploads++
				if r.URL.Path != "/v1/files/upload" {
					t.Fatal("unexpected workflow or URL fallback")
				}
				r.ParseMultipartForm(6 << 20)
				f, _, err := r.FormFile("file")
				if err != nil {
					t.Fatal(err)
				}
				data, _ := io.ReadAll(f)
				f.Close()
				if !bytes.Equal(data, guide.Bytes()) {
					t.Fatal("pose bytes changed before upload")
				}
				response := fmt.Sprintf(`{"code":0,"data":{"id":"731","bytes":%d}}`, len(data))
				if failure == "upload" {
					response = `{"code":4000,"msg":"pose-upload-failed"}`
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
			})}
			got, err := s.uploadFixedPoseReference(t.Context(), item, original)
			if calls != 1 {
				t.Fatal("guide retried")
			}
			if failure == "guide" {
				if err == nil || uploads != 0 {
					t.Fatal("guide failure did not stop upload", err)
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
			if err != nil || got != `{"file_id":"731"}` {
				t.Fatal(got, err)
			}
			dir := filepath.Join(s.DiagnosticDir, item.ID)
			data, e := os.ReadFile(filepath.Join(dir, "input-pose.png"))
			if e != nil || !bytes.Equal(data, guide.Bytes()) {
				t.Fatal("reference evidence lost", e)
			}
			data, e = os.ReadFile(filepath.Join(dir, "upload-pose.txt"))
			if e != nil || !bytes.Contains(data, []byte(`"id":"731"`)) {
				t.Fatal("upload receipt lost", e)
			}
		})
	}
}

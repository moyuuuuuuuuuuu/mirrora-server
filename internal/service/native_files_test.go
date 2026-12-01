package service

import (
	"bytes"
	"encoding/json"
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

func TestNativeFixedFilesDeduplicateBaseAndStopOnUploadFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			s, item, _ := preflightFixture(t, "tryon", 1, 1)
			item.ID = "0123456789abcdef01234567"
			s.FixedWorkflow = "native-fixed"
			s.NativeFixedFiles = true
			s.DiagnosticDir = t.TempDir()
			s.DiagnosticUserID = item.UserID
			item.Studio = &domain.StudioContext{BaseID: "fixture", Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{"tryon": {Items: []domain.LookItem{{AssetURL: item.GarmentURL}}}}}}
			store := s.store.(storage.Local)
			var inputs [][]byte
			for i, url := range []string{item.PhotoURL, item.GarmentURL} {
				im := image.NewNRGBA(image.Rect(0, 0, 2, 2))
				im.Set(0, 0, color.NRGBA{R: uint8(50 + i), A: 255})
				var b bytes.Buffer
				png.Encode(&b, im)
				inputs = append(inputs, b.Bytes())
				key, _ := store.Key(url)
				if err := os.WriteFile(filepath.Join(store.Dir, filepath.FromSlash(key)), b.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
			}
			guards := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/face/validate" && r.URL.Path != "/body/validate" {
					t.Fatal("unexpected guard route")
				}
				w.WriteHeader(204)
			}))
			defer guards.Close()
			s.FaceGuard = &images.FaceGuard{Endpoint: guards.URL}
			s.BodyGuard = &images.BodyGuard{Endpoint: guards.URL}
			uploads, runs := 0, 0
			s.coze.HTTP = &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
				response := `{"code":0,"data":{"analysis":"ok","image":"https://images.test/result.png"}}`
				if r.URL.Path == "/v1/files/upload" {
					if err := r.ParseMultipartForm(6 << 20); err != nil {
						t.Fatal(err)
					}
					f, _, err := r.FormFile("file")
					if err != nil {
						t.Fatal(err)
					}
					data, _ := io.ReadAll(f)
					f.Close()
					if !bytes.Equal(data, inputs[uploads]) {
						t.Fatal("wrong native reference role")
					}
					uploads++
					response = fmt.Sprintf(`{"code":0,"data":{"id":"%d","bytes":%d}}`, uploads, len(data))
					if fail {
						response = `{"code":4000,"msg":"fixture-upload-failure"}`
					}
				} else if r.URL.Path == "/v1/workflow/run" {
					runs++
					var p struct {
						Workflow   string         `json:"workflow_id"`
						Parameters map[string]any `json:"parameters"`
					}
					json.NewDecoder(r.Body).Decode(&p)
					if p.Workflow != "native-fixed" || p.Parameters["photo_url"] != `{"file_id":"1"}` || p.Parameters["identity_url"] != p.Parameters["photo_url"] || p.Parameters["garment_url"] != `{"file_id":"2"}` {
						t.Fatal("native contract mismatch")
					}
				} else {
					t.Fatal("unexpected destination")
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
			})}
			_, err := s.executeWorkflow(t.Context(), item)
			if fail {
				if err == nil || err.Error() != "coze_file_upload_failed" || uploads != 1 || runs != 0 {
					t.Fatal("failure retried or fell back", err)
				}
				raw, e := os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "coze-response.txt"))
				if e != nil || !bytes.Contains(raw, []byte("fixture-upload-failure")) {
					t.Fatal("raw failure lost", e)
				}
			} else if err != nil || uploads != 2 || runs != 1 {
				t.Fatal("base duplicated or wrong execution count", err, uploads, runs)
			} else {
				response, e := os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "coze-response.json"))
				if e != nil || !bytes.Contains(response, []byte(`"image":"https://images.test/result.png"`)) {
					t.Fatal("successful provider response lost", e)
				}
				raw, e := os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "workflow-input.json"))
				var record struct {
					Workflow   string         `json:"workflow_id"`
					Parameters map[string]any `json:"parameters"`
					Base       string         `json:"base_id"`
				}
				if e != nil || json.Unmarshal(raw, &record) != nil || record.Workflow != "native-fixed" || record.Base != "fixture" || record.Parameters["photo_url"] != `{"file_id":"1"}` || record.Parameters["garment_url"] != `{"file_id":"2"}` {
					t.Fatal("actual workflow input evidence lost", e)
				}
			}
		})
	}
}

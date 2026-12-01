package coze

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

func uploadPNG() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	return b.Bytes()
}

func TestUploadImageValidatesMultipartAndProviderReceipt(t *testing.T) {
	data := uploadPNG()
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"valid", 200, fmt.Sprintf(`{"code":0,"data":{"id":"123456","bytes":%d}}`, len(data)), true},
		{"permission", 403, `{"code":4101,"msg":"upload permission denied","trace":"fixture-trace"}`, false},
		{"business error", 200, `{"code":4000,"msg":"failure","trace":"fixture-trace"}`, false},
		{"invalid response", 200, `not-json`, false},
		{"missing receipt", 200, `{"code":0,"data":{"id":"123456"}}`, false},
		{"invalid ID", 200, fmt.Sprintf(`{"code":0,"data":{"id":"https://wrong.test","bytes":%d}}`, len(data)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := Client{Token: "fixture", HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://api.coze.cn/v1/files/upload" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatal("wrong destination")
				}
				if err := r.ParseMultipartForm(6 << 20); err != nil {
					t.Fatal(err)
				}
				f, h, err := r.FormFile("file")
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				got, _ := io.ReadAll(f)
				if h.Filename != "reference.png" || !bytes.Equal(got, data) {
					t.Fatal("upload content changed")
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}}
			file, err := c.UploadImage(t.Context(), data)
			if calls != 1 {
				t.Fatal("retried upload")
			}
			if tc.want {
				if err != nil || file.ID != "123456" || !strings.Contains(file.Diagnostic, tc.body) {
					t.Fatal("lost receipt", err)
				}
				return
			}
			e, ok := err.(*RunError)
			if !ok || e.Code != "coze_file_upload_failed" || !strings.Contains(e.Detail, tc.body) {
				t.Fatal("lost provider failure", err)
			}
		})
	}
}

func TestUploadImageRejectsInvalidInputsBeforeHTTP(t *testing.T) {
	c := Client{Token: "fixture", HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("invalid input uploaded"); return nil, nil })}}
	for _, data := range [][]byte{nil, bytes.Repeat([]byte{1}, int(MaxResourceBytes)+1), []byte("not an image"), uploadPNG()[:20]} {
		if _, err := c.UploadImage(t.Context(), data); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}

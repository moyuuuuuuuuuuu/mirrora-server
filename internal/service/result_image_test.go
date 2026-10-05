package service

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type testStore struct {
	calls int
	fail  bool
}

func (s *testStore) Put(_ context.Context, key string, r io.Reader, size int64, ct, cache string) (string, error) {
	s.calls++
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != size || ct != "image/png" || !strings.HasSuffix(key, "result.png") || cache != "private, max-age=0" {
		return "", fmt.Errorf("wrong storage metadata")
	}
	if s.fail {
		return "", fmt.Errorf("storage unavailable")
	}
	return "https://bos.test/" + key, nil
}
func TestPersistResultImage(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	png := encoded.Bytes()
	for _, tc := range []struct {
		name      string
		status    int
		data      []byte
		length    int64
		storeFail bool
		wantError string
	}{
		{"image", 200, png, int64(len(png)), false, ""},
		{"chunked image", 200, png, -1, false, ""},
		{"HTML masquerading as image", 200, []byte("<!DOCTYPE html><html>login</html>"), 30, false, "result_image_invalid"},
		{"signature without decodable image", 200, []byte("\x89PNG\r\n\x1a\nimage-data"), 18, false, "result_image_invalid"},
		{"empty", 200, nil, 0, false, "result_image_unavailable"},
		{"expired", 403, png, int64(len(png)), false, "result_image_unavailable"},
		{"too large", 200, png, 21 << 20, false, "result_image_unavailable"},
		{"save failed", 200, png, int64(len(png)), true, "result_image_storage_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{fail: tc.storeFail}
			client := &http.Client{Transport: imageTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, ContentLength: tc.length, Body: io.NopCloser(bytes.NewReader(tc.data))}, nil
			})}
			url, err := persistResultImage(context.Background(), client, store, "result", "record-test", "https://s.coze.cn/t/image/")
			if tc.wantError != "" {
				if err == nil || err.Error() != tc.wantError || url != "" {
					t.Fatalf("want %s, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil || !strings.HasPrefix(url, "https://bos.test/result/") || store.calls != 1 {
				t.Fatalf("image not saved: %v", err)
			}
		})
	}
}

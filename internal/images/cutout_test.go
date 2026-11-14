package images

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCutoutRejectsOpaqueEmptyAndMalformedResponses(t *testing.T) {
	for _, kind := range []string{"valid", "opaque", "empty", "malformed", "busy"} {
		t.Run(kind, func(t *testing.T) {
			img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
			if kind == "opaque" {
				for y := 0; y < 4; y++ {
					for x := 0; x < 4; x++ {
						img.Set(x, y, color.NRGBA{A: 255})
					}
				}
			}
			if kind == "valid" {
				img.Set(2, 2, color.NRGBA{R: 100, A: 255})
			}
			var body bytes.Buffer
			png.Encode(&body, img)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if kind == "busy" {
					w.WriteHeader(503)
					return
				}
				if kind == "malformed" {
					w.Write([]byte("not an image"))
					return
				}
				w.Write(body.Bytes())
			}))
			defer server.Close()
			output, err := Cutout(server.URL)(context.Background(), []byte("input"))
			if kind == "valid" {
				if err != nil || !bytes.Equal(output, body.Bytes()) {
					t.Fatal("valid transparent PNG rejected", err)
				}
			} else if err == nil {
				t.Fatal("invalid cutout accepted")
			}
		})
	}
	if _, err := Cutout("")(context.Background(), nil); err == nil {
		t.Fatal("missing service accepted")
	}
}

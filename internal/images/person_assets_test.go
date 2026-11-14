package images

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestPersonAssetsPreserveAlphaAndOpaquePixels(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	src.SetNRGBA(1, 0, color.NRGBA{R: 160, G: 70, B: 30, A: 128})
	src.SetNRGBA(2, 0, color.NRGBA{R: 90, G: 110, B: 130, A: 255})
	var raw bytes.Buffer
	png.Encode(&raw, src)
	base, mask, err := PersonAssets(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := png.Decode(bytes.NewReader(base))
	m, _ := png.Decode(bytes.NewReader(mask))
	for x, want := range []uint32{0, 128 * 257, 65535} {
		r, _, _, _ := m.At(x, 0).RGBA()
		if r != want {
			t.Fatalf("alpha %d: %d", x, r)
		}
		_, _, _, a := b.At(x, 0).RGBA()
		if a != 65535 {
			t.Fatal("model base must be opaque")
		}
	}
	if color.NRGBAModel.Convert(b.At(2, 0)) != src.NRGBAAt(2, 0) {
		t.Fatal("opaque subject pixels changed")
	}
	if color.NRGBAModel.Convert(b.At(0, 0)) != (color.NRGBA{238, 235, 229, 255}) {
		t.Fatal("unexpected background")
	}
}

package images

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestRegionCopiesProtectedPixelsExactly(t *testing.T) {
	a := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	b := image.NewNRGBA(a.Bounds())
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			a.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 100, 255})
			b.SetNRGBA(x, y, color.NRGBA{200, 0, 0, 255})
		}
	}
	encode := func(im image.Image) []byte { var v bytes.Buffer; png.Encode(&v, im); return v.Bytes() }
	out, err := RegionComposite(encode(a), encode(b), [][2]float64{{.2, .2}, {.8, .2}, {.8, .7}, {.2, .7}})
	if err != nil {
		t.Fatal(err)
	}
	im, _, _ := image.Decode(bytes.NewReader(out))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			if x < 20 || x >= 80 || y < 20 || y >= 70 {
				if color.NRGBAModel.Convert(im.At(x, y)) != a.At(x, y) {
					t.Fatalf("protected pixel changed %d %d", x, y)
				}
			}
		}
	}
	if color.NRGBAModel.Convert(im.At(50, 50)) != b.At(50, 50) {
		t.Fatal("garment not applied")
	}
	if _, err = RegionComposite(encode(a), encode(image.NewNRGBA(image.Rect(0, 0, 80, 100))), [][2]float64{{.2, .2}, {.8, .2}, {.8, .7}}); err == nil {
		t.Fatal("mismatched canvas accepted")
	}
}
func TestInvalidRegionRejected(t *testing.T) {
	for _, p := range [][][2]float64{nil, {{0, 0}, {1, 0}, {1, 1}, {0, 1}}, {{-.1, .1}, {.5, .1}, {.5, .7}}, {{.1, .1}, {.11, .1}, {.11, .11}}} {
		if ValidateRegion(p) == nil {
			t.Fatal("invalid region accepted", p)
		}
	}
}

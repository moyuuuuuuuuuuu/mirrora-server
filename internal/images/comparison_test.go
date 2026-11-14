package images

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestComparisonUsesCommonCoverageWithoutStretching(t *testing.T) {
	a, b := image.NewNRGBA(image.Rect(0, 0, 80, 160)), image.NewNRGBA(image.Rect(0, 0, 80, 160))
	for y := 20; y < 150; y++ {
		for x := 30; x < 50; x++ {
			a.SetNRGBA(x, y, color.NRGBA{R: 200, A: 255})
			if y < 100 {
				b.SetNRGBA(x, y, color.NRGBA{G: 180, A: 255})
			}
		}
	}
	encode := func(im image.Image) []byte { var buf bytes.Buffer; png.Encode(&buf, im); return buf.Bytes() }
	left, right, err := SharedComparisonFrame(encode(a), encode(b))
	if err != nil {
		t.Fatal(err)
	}
	l, _, _ := image.Decode(bytes.NewReader(left))
	r, _, _ := image.Decode(bytes.NewReader(right))
	if l.Bounds() != r.Bounds() || l.Bounds().Dy() != 96 {
		t.Fatal(l.Bounds(), r.Bounds())
	}
	_, _, _, alpha := r.At(30, 8).RGBA()
	if alpha != 65535 {
		t.Fatal("registration moved")
	}
	_, _, _, alpha = r.At(29, 8).RGBA()
	if alpha != 0 {
		t.Fatal("body stretched")
	}
}

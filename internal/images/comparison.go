package images

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// SharedComparisonFrame trims both previews to their common vertical coverage.
// It does not stretch a half-body result to match a longer original photograph.
func SharedComparisonFrame(source, result []byte) ([]byte, []byte, error) {
	a, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return nil, nil, err
	}
	b, _, err := image.Decode(bytes.NewReader(result))
	if err != nil {
		return nil, nil, err
	}
	if a.Bounds() != b.Bounds() {
		return nil, nil, fmt.Errorf("comparison_canvas_mismatch")
	}
	extent := func(im image.Image) (int, int) {
		top, bottom := im.Bounds().Max.Y, im.Bounds().Min.Y
		for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
			for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
				_, _, _, alpha := im.At(x, y).RGBA()
				if alpha > 32*257 {
					top = min(top, y)
					bottom = max(bottom, y+1)
					break
				}
			}
		}
		return top, bottom
	}
	at, ab := extent(a)
	bt, bb := extent(b)
	top, bottom := max(at, bt), min(ab, bb)
	if bottom <= top {
		return nil, nil, fmt.Errorf("comparison_empty")
	}
	// Equal padding and canvas for both layers, including the same crop.
	bounds := image.Rect(a.Bounds().Min.X, max(a.Bounds().Min.Y, top-8), a.Bounds().Max.X, min(a.Bounds().Max.Y, bottom+8))
	encode := func(im image.Image) ([]byte, error) {
		out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(out, out.Bounds(), im, bounds.Min, draw.Src)
		var buf bytes.Buffer
		err := png.Encode(&buf, out)
		return buf.Bytes(), err
	}
	left, err := encode(a)
	if err != nil {
		return nil, nil, err
	}
	right, err := encode(b)
	return left, right, err
}

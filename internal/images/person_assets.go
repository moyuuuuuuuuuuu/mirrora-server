package images

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// Keep a neutral model-input image and the exact display alpha as separate
// assets. This is deterministic preparation, not AI pose normalization.
func PersonAssets(display []byte) (base, mask []byte, err error) {
	source, err := png.Decode(bytes.NewReader(display))
	if err != nil {
		return nil, nil, err
	}
	canvas := image.NewNRGBA(source.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{238, 235, 229, 255}), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), source, source.Bounds().Min, draw.Over)
	alpha := image.NewGray(source.Bounds())
	for y := source.Bounds().Min.Y; y < source.Bounds().Max.Y; y++ {
		for x := source.Bounds().Min.X; x < source.Bounds().Max.X; x++ {
			_, _, _, a := source.At(x, y).RGBA()
			alpha.SetGray(x, y, color.Gray{uint8(a >> 8)})
		}
	}
	var b, m bytes.Buffer
	if err = png.Encode(&b, canvas); err != nil {
		return
	}
	if err = png.Encode(&m, alpha); err != nil {
		return
	}
	if b.Len() > 5<<20 || m.Len() > 5<<20 {
		return nil, nil, fmt.Errorf("person_cutout_failed")
	}
	return b.Bytes(), m.Bytes(), nil
}

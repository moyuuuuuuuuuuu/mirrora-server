package images

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Explicit polygon in confirmed-base canvas coordinates. No anatomical warp.
// An upper edit without a polygon uses the semantic garment boundary. A
// supplied polygon remains an additional hard limit, never silently ignored.
func ValidateEditScope(scope string, polygon [][2]float64) error {
	if scope == "" && len(polygon) == 0 {
		return nil
	}
	if scope != "upper" {
		return fmt.Errorf("invalid_edit_region")
	}
	if len(polygon) > 0 {
		return ValidateRegion(polygon)
	}
	return nil
}

func ValidateRegion(p [][2]float64) error {
	if len(p) < 3 || len(p) > 32 {
		return fmt.Errorf("invalid_edit_region")
	}
	area := 0.0
	for i, a := range p {
		if math.IsNaN(a[0]) || math.IsNaN(a[1]) || math.IsInf(a[0], 0) || math.IsInf(a[1], 0) || a[0] < 0 || a[0] > 1 || a[1] < 0 || a[1] > 1 {
			return fmt.Errorf("invalid_edit_region")
		}
		b := p[(i+1)%len(p)]
		area += a[0]*b[1] - b[0]*a[1]
	}
	if math.Abs(area)/2 < .02 || math.Abs(area)/2 > .70 {
		return fmt.Errorf("invalid_edit_region")
	}
	return nil
}

// RegionComposite copies the source exactly outside the requested edit region.
// Feathering is inside only, so no generated pixels leak into protected areas.
func RegionComposite(source, generated []byte, polygon [][2]float64) ([]byte, error) {
	if err := ValidateRegion(polygon); err != nil {
		return nil, err
	}
	a, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return nil, err
	}
	b, _, err := image.Decode(bytes.NewReader(generated))
	if err != nil {
		return nil, err
	}
	if a.Bounds() != b.Bounds() {
		return nil, fmt.Errorf("edit_region_canvas_mismatch")
	}
	bounds := a.Bounds()
	out := image.NewNRGBA(bounds)
	p := make([][2]float64, len(polygon))
	for i, v := range polygon {
		p[i] = [2]float64{v[0] * float64(bounds.Dx()), v[1] * float64(bounds.Dy())}
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			inside := false
			dist := math.Inf(1)
			px, py := float64(x)+.5, float64(y)+.5
			for i, u := range p {
				v := p[(i+1)%len(p)]
				if (u[1] > py) != (v[1] > py) && px < (v[0]-u[0])*(py-u[1])/(v[1]-u[1])+u[0] {
					inside = !inside
				}
				dx, dy := v[0]-u[0], v[1]-u[1]
				den := dx*dx + dy*dy
				t := 0.0
				if den > 0 {
					t = math.Max(0, math.Min(1, ((px-u[0])*dx+(py-u[1])*dy)/den))
				}
				dist = math.Min(dist, math.Hypot(px-u[0]-t*dx, py-u[1]-t*dy))
			}
			old := color.NRGBAModel.Convert(a.At(x, y)).(color.NRGBA)
			if !inside {
				out.SetNRGBA(x, y, old)
				continue
			}
			next := color.NRGBAModel.Convert(b.At(x, y)).(color.NRGBA)
			weight := math.Min(1, dist/3)
			alpha := float64(old.A)*(1-weight) + float64(next.A)*weight
			mix := func(a, b uint8) uint8 {
				if alpha == 0 {
					return 0
				}
				return uint8(math.Round((float64(a)*float64(old.A)*(1-weight) + float64(b)*float64(next.A)*weight) / alpha))
			}
			out.SetNRGBA(x, y, color.NRGBA{mix(old.R, next.R), mix(old.G, next.G), mix(old.B, next.B), uint8(math.Round(alpha))})
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, out)
	return buf.Bytes(), err
}

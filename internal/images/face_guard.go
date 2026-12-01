package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// FaceGuard talks only to the private, operator-configured image service.
// No photo URLs or provider credentials are sent to that service.
type FaceGuard struct{ Endpoint string }

func (g *FaceGuard) request(ctx context.Context, path string, data []byte) ([]byte, error) {
	if g.Endpoint == "" {
		return nil, fmt.Errorf("face_protection_unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(g.Endpoint, "/")+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("face_protection_unavailable")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("face_protection_unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("face_protection_unavailable")
	}
	if path == "/face/validate" && resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		code := resp.Header.Get("X-Face-Error")
		if code != "face_not_clear" && code != "face_pose_changed" && code != "garment_region_not_clear" && code != "edit_region_canvas_mismatch" {
			code = "face_protection_failed"
		}
		return nil, fmt.Errorf("%s", code)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, (5<<20)+1))
	if err != nil || len(data) > 5<<20 {
		return nil, fmt.Errorf("face_protection_failed")
	}
	if _, ext, err := Validate(data); err != nil || ext != "png" {
		return nil, fmt.Errorf("face_protection_failed")
	}
	return data, nil
}

func (g *FaceGuard) Validate(ctx context.Context, source []byte) error {
	_, err := g.request(ctx, "/face/validate", source)
	return err
}

func (g *FaceGuard) Protect(ctx context.Context, source, result []byte) ([]byte, error) {
	return g.pair(ctx, "/face/protect", source, result)
}
func (g *FaceGuard) GarmentUpper(ctx context.Context, source, result []byte) ([]byte, error) {
	return g.pair(ctx, "/face/garment-upper", source, result)
}

func (g *FaceGuard) LowerGarmentMaterial(ctx context.Context, source []byte) ([]byte, error) {
	return g.request(ctx, "/face/garment-lower-material", source)
}

func (g *FaceGuard) LowerGarmentPlate(ctx context.Context, source []byte) ([]byte, error) {
	return g.request(ctx, "/face/garment-lower-plate", source)
}

// The previous result supplies protected styling; the immutable base supplies
// the body boundary. Never infer anatomy from a previous generated sleeve.
func (g *FaceGuard) GarmentUpperFromBase(ctx context.Context, source, base, result []byte) ([]byte, error) {
	return g.garmentFromBase(ctx, "/face/garment-upper-base", source, base, result)
}

func (g *FaceGuard) GarmentFullFromBase(ctx context.Context, source, base, result []byte) ([]byte, error) {
	return g.garmentFromBase(ctx, "/face/garment-full-base", source, base, result)
}

func (g *FaceGuard) garmentFromBase(ctx context.Context, path string, source, base, result []byte) ([]byte, error) {
	for _, data := range [][]byte{source, base, result} {
		if len(data) == 0 || len(data) > 5<<20 {
			return nil, fmt.Errorf("face_protection_failed")
		}
	}
	data := make([]byte, 8, 8+len(source)+len(base)+len(result))
	binary.BigEndian.PutUint32(data[:4], uint32(len(source)))
	binary.BigEndian.PutUint32(data[4:8], uint32(len(base)))
	data = append(data, source...)
	data = append(data, base...)
	data = append(data, result...)
	return g.request(ctx, path, data)
}
func (g *FaceGuard) Compare(ctx context.Context, source, result []byte) ([]byte, error) {
	return g.pair(ctx, "/face/compare", source, result)
}

func (g *FaceGuard) GarmentUpperWithUnderlayer(ctx context.Context, source, base, plate, result []byte) ([]byte, error) {
	for _, image := range [][]byte{source, base, plate, result} {
		if len(image) == 0 || len(image) > 5<<20 {
			return nil, fmt.Errorf("face_protection_failed")
		}
	}
	data := make([]byte, 12, 12+len(source)+len(base)+len(plate)+len(result))
	for i, image := range [][]byte{source, base, plate} {
		binary.BigEndian.PutUint32(data[i*4:i*4+4], uint32(len(image)))
	}
	for _, image := range [][]byte{source, base, plate, result} {
		data = append(data, image...)
	}
	return g.request(ctx, "/face/garment-upper-plate", data)
}
func (g *FaceGuard) pair(ctx context.Context, path string, source, result []byte) ([]byte, error) {
	if len(source) == 0 || len(source) > 5<<20 || len(result) == 0 || len(result) > 5<<20 {
		return nil, fmt.Errorf("face_protection_failed")
	}
	data := make([]byte, 4+len(source)+len(result))
	binary.BigEndian.PutUint32(data, uint32(len(source)))
	copy(data[4:], source)
	copy(data[4+len(source):], result)
	return g.request(ctx, path, data)
}

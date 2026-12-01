package images

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"time"
)

type Processor func(context.Context, []byte) ([]byte, error)

type correctionKey struct{}
type Correction struct {
	Rotation, Perspective float64
	Auto                  bool
}

func WithCorrection(ctx context.Context, c Correction) context.Context {
	return context.WithValue(ctx, correctionKey{}, c)
}

// Endpoint is operator configuration, never a URL supplied by the browser.
func Cutout(endpoint string) Processor {
	return func(ctx context.Context, input []byte) ([]byte, error) {
		if endpoint == "" {
			return nil, fmt.Errorf("person_cutout_unavailable")
		}
		ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(input))
		if err != nil {
			return nil, fmt.Errorf("person_cutout_unavailable")
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		if c, ok := ctx.Value(correctionKey{}).(Correction); ok {
			req.Header.Set("X-Cutout-Auto", strconv.FormatBool(c.Auto))
			req.Header.Set("X-Cutout-Rotation", strconv.FormatFloat(c.Rotation, 'f', 2, 64))
			req.Header.Set("X-Cutout-Perspective", strconv.FormatFloat(c.Perspective, 'f', 3, 64))
		}
		client := &http.Client{Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("person_cutout_unavailable")
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusServiceUnavailable {
			return nil, fmt.Errorf("person_cutout_unavailable")
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("person_cutout_failed")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, (5<<20)+1))
		if err != nil || len(data) > 5<<20 {
			return nil, fmt.Errorf("person_cutout_failed")
		}
		_, ext, err := Validate(data)
		if err != nil || ext != "png" {
			return nil, fmt.Errorf("person_cutout_failed")
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("person_cutout_failed")
		}
		transparent, visible := false, false
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				_, _, _, a := img.At(x, y).RGBA()
				transparent = transparent || a == 0
				visible = visible || a > 32767
			}
		}
		if !transparent || !visible {
			return nil, fmt.Errorf("person_cutout_failed")
		}
		return data, nil
	}
}

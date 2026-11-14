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

type BodyGuard struct{ Endpoint string }

func (g *BodyGuard) request(ctx context.Context, path string, data []byte) ([]byte, error) {
	if g.Endpoint == "" {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(g.Endpoint, "/")+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 204 && path != "/body/guide" {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		code := resp.Header.Get("X-Body-Error")
		if code != "body_not_clear" && code != "body_frame_incomplete" && code != "body_limbs_occluded" && code != "body_proportions_changed" && code != "body_pose_changed" {
			code = "body_protection_failed"
		}
		return nil, fmt.Errorf("%s", code)
	}
	if path != "/body/guide" {
		return nil, fmt.Errorf("body_protection_failed")
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, (5<<20)+1))
	if err != nil || len(out) > 5<<20 {
		return nil, fmt.Errorf("body_protection_failed")
	}
	if _, ext, err := Validate(out); err != nil || ext != "png" {
		return nil, fmt.Errorf("body_protection_failed")
	}
	return out, nil
}
func (g *BodyGuard) Validate(ctx context.Context, source []byte) error {
	_, err := g.request(ctx, "/body/validate", source)
	return err
}
func (g *BodyGuard) Guide(ctx context.Context, source []byte) ([]byte, error) {
	return g.request(ctx, "/body/guide", source)
}
func (g *BodyGuard) Check(ctx context.Context, source, result []byte, pose bool) error {
	if len(source) == 0 || len(source) > 5<<20 || len(result) == 0 || len(result) > 5<<20 {
		return fmt.Errorf("body_protection_failed")
	}
	data := make([]byte, 4+len(source)+len(result))
	binary.BigEndian.PutUint32(data, uint32(len(source)))
	copy(data[4:], source)
	copy(data[4+len(source):], result)
	path := "/body/check"
	if pose {
		path = "/body/pose-check"
	}
	_, err := g.request(ctx, path, data)
	return err
}

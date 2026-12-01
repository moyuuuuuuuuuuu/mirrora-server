package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type BodyGuard struct{ Endpoint string }

// BodyCheckError retains measurements privately, while Error stays a safe code.
type BodyCheckError struct {
	Code   string
	Report json.RawMessage
}

func (e *BodyCheckError) Error() string { return e.Code }

func (g *BodyGuard) request(ctx context.Context, path string, data []byte) ([]byte, error) {
	if g.Endpoint == "" {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(g.Endpoint, "/")+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: 150 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("body_protection_unavailable")
	}
	if resp.StatusCode == 204 && path != "/body/guide" && path != "/body/fixed-guide" {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		code := resp.Header.Get("X-Body-Error")
		if code != "body_not_clear" && code != "body_frame_incomplete" && code != "body_limbs_occluded" && code != "body_proportions_changed" && code != "body_pose_changed" {
			code = "body_protection_failed"
		}
		if resp.StatusCode == 422 && (path == "/body/check" || path == "/body/pose-check" || path == "/body/upper-check" || path == "/body/upper-base-check") {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
			var report struct {
				Version int `json:"version"`
			}
			if readErr == nil && len(body) <= 64<<10 && json.Unmarshal(body, &report) == nil && report.Version == 1 {
				return nil, &BodyCheckError{Code: code, Report: body}
			}
		}
		return nil, fmt.Errorf("%s", code)
	}
	if path != "/body/guide" && path != "/body/fixed-guide" {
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

// FixedGuide preserves source dimensions and joint coordinates for generation
// conditioning. Guide remains the separate, intentional pose-correction path.
func (g *BodyGuard) FixedGuide(ctx context.Context, source []byte) ([]byte, error) {
	return g.request(ctx, "/body/fixed-guide", source)
}
func (g *BodyGuard) Check(ctx context.Context, source, result []byte, pose bool) error {
	path := "/body/check"
	if pose {
		path = "/body/pose-check"
	}
	return g.checkPath(ctx, source, result, path)
}

func (g *BodyGuard) CheckUpper(ctx context.Context, source, result []byte) error {
	return g.checkPath(ctx, source, result, "/body/upper-check")
}

// The base remains the anatomy reference; preserved is only the previous look.
func (g *BodyGuard) CheckUpperFromBase(ctx context.Context, base, preserved, result []byte) error {
	for _, image := range [][]byte{base, preserved, result} {
		if len(image) == 0 || len(image) > 5<<20 {
			return fmt.Errorf("body_protection_failed")
		}
	}
	data := make([]byte, 8+len(base)+len(preserved)+len(result))
	binary.BigEndian.PutUint32(data[:4], uint32(len(base)))
	binary.BigEndian.PutUint32(data[4:8], uint32(len(preserved)))
	copy(data[8:], base)
	copy(data[8+len(base):], preserved)
	copy(data[8+len(base)+len(preserved):], result)
	_, err := g.request(ctx, "/body/upper-base-check", data)
	return err
}

func (g *BodyGuard) checkPath(ctx context.Context, source, result []byte, path string) error {
	if len(source) == 0 || len(source) > 5<<20 || len(result) == 0 || len(result) > 5<<20 {
		return fmt.Errorf("body_protection_failed")
	}
	data := make([]byte, 4+len(source)+len(result))
	binary.BigEndian.PutUint32(data, uint32(len(source)))
	copy(data[4:], source)
	copy(data[4+len(source):], result)
	_, err := g.request(ctx, path, data)
	return err
}

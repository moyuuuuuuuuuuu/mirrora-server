package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mirror/server/internal/images"
	"mirror/server/internal/safehttp"
	"mirror/server/internal/storage"
)

func persistResultImage(ctx context.Context, client *http.Client, store storage.Store, prefix, id, image string, processors ...images.Processor) (string, error) {
	u, err := url.Parse(image)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || safehttp.Validate(u) != nil {
		return "", fmt.Errorf("coze_image_invalid")
	}
	client = safehttp.Client(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, image, nil)
	if err != nil {
		return "", fmt.Errorf("result_image_unavailable")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("result_image_unavailable")
	}
	defer resp.Body.Close()
	const maxBytes = 20 << 20
	if resp.StatusCode/100 != 2 || resp.ContentLength > maxBytes {
		return "", fmt.Errorf("result_image_unavailable")
	}
	// Coze short URLs redirect; streamed responses may have no Content-Length.
	// Verify the actual bytes instead of trusting an extension or MIME header.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return "", fmt.Errorf("result_image_unavailable")
	}
	ct, ext, err := images.Validate(data)
	if err != nil {
		return "", fmt.Errorf("result_image_invalid")
	}
	for _, process := range processors {
		if process == nil {
			continue
		}
		data, err = process(ctx, data)
		if err != nil {
			return "", err
		}
		ct, ext, err = images.Validate(data)
		if err != nil {
			return "", fmt.Errorf("result_image_invalid")
		}
	}
	key := fmt.Sprintf("%s/%s/%s/result.%s", strings.Trim(prefix, "/"), time.Now().UTC().Format("2006/01"), id, ext)
	saved, err := store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), ct, "private, max-age=0")
	if err != nil || saved == "" {
		return "", fmt.Errorf("result_image_storage_failed")
	}
	return saved, nil
}

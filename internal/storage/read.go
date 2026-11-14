package storage

import (
	"context"
	"fmt"
	"io"
	"mirror/server/internal/safehttp"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// ReadPrivate reads an already authorized canonical asset with a strict limit.
func ReadPrivate(ctx context.Context, store Store, raw string) ([]byte, error) {
	private, ok := store.(PrivateStore)
	if !ok {
		return nil, fmt.Errorf("asset_unavailable")
	}
	key, err := private.Key(raw)
	if err != nil {
		return nil, fmt.Errorf("asset_unavailable")
	}
	var body io.ReadCloser
	if local, ok := store.(Local); ok {
		body, err = os.Open(filepath.Join(local.Dir, filepath.FromSlash(key)))
	} else {
		var signed string
		signed, err = private.Sign(ctx, private.Canonical(key), time.Minute)
		if err == nil {
			var req *http.Request
			req, err = http.NewRequestWithContext(ctx, http.MethodGet, signed, nil)
			if err == nil {
				var resp *http.Response
				resp, err = safehttp.Client(nil).Do(req)
				if err == nil {
					if resp.StatusCode != 200 {
						resp.Body.Close()
						return nil, fmt.Errorf("asset_unavailable")
					}
					body = resp.Body
				}
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("asset_unavailable")
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, (5<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 5<<20 {
		return nil, fmt.Errorf("asset_unavailable")
	}
	return data, nil
}

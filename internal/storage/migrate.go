package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/baidubce/bce-sdk-go/services/bos/api"
	"mirror/server/internal/safehttp"
)

// Covers orphaned uploads as well as objects referenced by the SQL database.
// Existing files remain in place; only the three user roots receive private ACLs.
func (s *BOS) MigratePrivate(ctx context.Context, check bool, progress func(int)) (int, error) {
	count := 0
	for _, prefix := range []string{"avatar/", "uploads/", "result/"} {
		marker := ""
		for {
			result, err := s.Client.ListObjectsWithContext(ctx, s.Bucket, &api.ListObjectsArgs{Prefix: prefix, Marker: marker, MaxKeys: 1000})
			if err != nil {
				return count, err
			}
			for _, object := range result.Contents {
				if !strings.HasPrefix(object.Key, prefix) {
					return count, fmt.Errorf("unexpected migration object")
				}
				if check {
					err = s.CheckPrivate(ctx, object.Key)
				} else {
					err = s.Protect(ctx, object.Key)
				}
				if err != nil {
					return count, err
				}
				count++
				if progress != nil && count%100 == 0 {
					progress(count)
				}
			}
			if !result.IsTruncated {
				break
			}
			if result.NextMarker == "" || result.NextMarker == marker {
				return count, fmt.Errorf("invalid object pagination")
			}
			marker = result.NextMarker
		}
	}
	return count, nil
}

// A harmless probe prevents startup against a bucket that overrides object
// privacy, before any newly uploaded user photo is accepted.
func (s *BOS) VerifyPrivacy(ctx context.Context) error {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	key := "uploads/0/.privacy-check-" + hex.EncodeToString(b)
	defer s.Client.DeleteObject(s.Bucket, key)
	_, err := s.Put(ctx, key, strings.NewReader("privacy-check"), 13, "text/plain", "private, no-store")
	if err != nil {
		return err
	}
	signed, err := s.Sign(ctx, s.Canonical(key), time.Minute)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signed, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", "bytes=0-0")
	client := safehttp.Client(nil)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot verify signed private asset access")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("signed private asset is not readable")
	}
	return nil
}

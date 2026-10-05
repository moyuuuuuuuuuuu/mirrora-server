package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/baidubce/bce-sdk-go/services/bos/api"
	"mirror/server/internal/safehttp"
)

type PrivateStore interface {
	Store
	Key(string) (string, error)
	Canonical(string) string
	Sign(context.Context, string, time.Duration) (string, error)
	Size(context.Context, string) (int64, error)
}

func (s *BOS) Size(ctx context.Context, raw string) (int64, error) {
	key, err := s.Key(raw)
	if err != nil {
		return 0, err
	}
	// Use a request-local context: SDK WithContext methods mutate shared state.
	bosContext := *s.Client.BosContext
	bosContext.Ctx = ctx
	meta, err := api.GetObjectMeta(s.Client, s.Bucket, key, &bosContext)
	if err != nil {
		return 0, fmt.Errorf("asset_unavailable")
	}
	return meta.ContentLength, nil
}

func (s Local) Size(ctx context.Context, raw string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	key, err := s.Key(raw)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(filepath.Join(s.Dir, filepath.FromSlash(key)))
	if err != nil || !info.Mode().IsRegular() {
		return 0, fmt.Errorf("asset_unavailable")
	}
	return info.Size(), nil
}

func objectKey(raw string, bases ...string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("invalid_asset_url")
	}
	for _, base := range bases {
		b, err := url.Parse(strings.TrimRight(base, "/") + "/")
		if err != nil {
			continue
		}
		if u.Scheme != b.Scheme || !strings.EqualFold(u.Host, b.Host) || !strings.HasPrefix(u.Path, b.Path) {
			continue
		}
		key := strings.TrimPrefix(u.Path, b.Path)
		if key == "" || path.Clean(key) != key || strings.ContainsAny(key, "\\\x00") || !privateKey(key) {
			return "", fmt.Errorf("invalid_asset_key")
		}
		return key, nil
	}
	return "", fmt.Errorf("untrusted_asset_origin")
}
func publicKey(key string) bool {
	if strings.HasPrefix(key, "static/") || strings.HasPrefix(key, "assets/") {
		return true
	}
	parts := strings.SplitN(key, "/", 4)
	return len(parts) == 4 && parts[0] == "releases" && parts[1] != "" && (parts[2] == "static" || parts[2] == "assets")
}
func privateKey(key string) bool {
	return strings.HasPrefix(key, "avatar/") || strings.HasPrefix(key, "uploads/") || strings.HasPrefix(key, "result/")
}
func (s *BOS) Canonical(key string) string {
	return s.PublicBase + "/" + strings.ReplaceAll(url.PathEscape(key), "%2F", "/")
}
func (s *BOS) Key(raw string) (string, error) {
	sample, _ := url.Parse(s.Client.BasicGeneratePresignedUrl(s.Bucket, "uploads/sample", 1200))
	signedBase := sample.Scheme + "://" + sample.Host
	// SDK endpoints may use virtual-host or path-style bucket URLs.
	if strings.HasPrefix(sample.Path, "/"+s.Bucket+"/") {
		signedBase += "/" + s.Bucket
	}
	return objectKey(raw, s.PublicBase, signedBase)
}
func (s *BOS) Sign(_ context.Context, raw string, ttl time.Duration) (string, error) {
	key, err := s.Key(raw)
	if err != nil {
		return "", err
	}
	signed := s.Client.BasicGeneratePresignedUrl(s.Bucket, key, int(ttl.Seconds()))
	u, err := url.Parse(signed)
	if err != nil || u.Scheme != "https" {
		return "", fmt.Errorf("invalid_signed_asset_url")
	}
	return signed, nil
}

// Protect is used during the explicit legacy-asset deployment migration.
func (s *BOS) Protect(ctx context.Context, key string) error {
	if !privateKey(key) {
		return fmt.Errorf("not_a_private_asset")
	}
	if err := s.Client.PutObjectAclFromCanned(s.Bucket, key, "private"); err != nil {
		return fmt.Errorf("set private asset ACL: %w", err)
	}
	return s.CheckPrivate(ctx, key)
}
func (s *BOS) CheckPrivate(ctx context.Context, key string) error {
	// Check the native BOS endpoint as well as the configured public domain.
	signed, err := s.Sign(ctx, s.Canonical(key), time.Minute)
	if err != nil {
		return err
	}
	native, _ := url.Parse(signed)
	native.RawQuery = ""
	for _, raw := range []string{s.Canonical(key), native.String()} {
		u, err := url.Parse(raw)
		if err != nil || safehttp.Validate(u) != nil {
			return fmt.Errorf("invalid_storage_origin")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Range", "bytes=0-0")
		client := safehttp.Client(nil)
		resp, err := client.Do(req)
		if err != nil {
			client.CloseIdleConnections()
			return fmt.Errorf("cannot verify private asset access")
		}
		resp.Body.Close()
		client.CloseIdleConnections()
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnauthorized {
			return fmt.Errorf("asset is not confirmed private (HTTP %d); restrict bucket policies and purge public caches", resp.StatusCode)
		}
	}
	return nil
}
func (s Local) Canonical(key string) string {
	return strings.TrimRight(s.PublicBase, "/") + "/assets/" + strings.ReplaceAll(url.PathEscape(key), "%2F", "/")
}
func (s Local) Key(raw string) (string, error) {
	return objectKey(raw, strings.TrimRight(s.PublicBase, "/")+"/assets")
}
func (s Local) signature(key, expires string) string {
	h := hmac.New(sha256.New, s.SigningKey)
	h.Write([]byte(key + "\n" + expires))
	return hex.EncodeToString(h.Sum(nil))
}
func (s Local) Sign(_ context.Context, raw string, ttl time.Duration) (string, error) {
	key, err := s.Key(raw)
	if err != nil || len(s.SigningKey) < 32 {
		return "", fmt.Errorf("invalid_local_asset")
	}
	expires := strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	return s.Canonical(key) + "?expires=" + expires + "&signature=" + s.signature(key, expires), nil
}
func (s Local) Verify(key string, q url.Values) bool {
	expires, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	if err != nil || expires <= time.Now().Unix() || len(s.SigningKey) < 32 || !privateKey(key) || path.Clean(key) != key {
		return false
	}
	signature, err := hex.DecodeString(q.Get("signature"))
	if err != nil {
		return false
	}
	want, _ := hex.DecodeString(s.signature(key, q.Get("expires")))
	return hmac.Equal(signature, want)
}

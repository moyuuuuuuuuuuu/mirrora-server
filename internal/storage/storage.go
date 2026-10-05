package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/baidubce/bce-sdk-go/bce"
	"github.com/baidubce/bce-sdk-go/services/bos"
	"github.com/baidubce/bce-sdk-go/services/bos/api"
)

type Store interface {
	Put(context.Context, string, io.Reader, int64, string, string) (string, error)
}

type Local struct {
	Dir, PublicBase string
	SigningKey      []byte
}

func (s Local) Put(_ context.Context, key string, r io.Reader, _ int64, _ string, _ string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(key))
	if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("invalid storage key")
	}
	p := filepath.Join(s.Dir, clean)
	if err := os.MkdirAll(filepath.Dir(p), 0750); err != nil {
		return "", err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0640)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(f, r); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	return strings.TrimRight(s.PublicBase, "/") + "/assets/" + strings.ReplaceAll(key, " ", "%20"), nil
}

type BOS struct {
	Client             *bos.Client
	Bucket, PublicBase string
}

func NewBOS(ak, sk, endpoint, bucket, publicBase string) (*BOS, error) {
	c, err := bos.NewClient(ak, sk, endpoint)
	if err != nil {
		return nil, err
	}
	c.Config.ConnectionTimeoutInMillis = 20000
	c.Config.RedirectDisabled = true
	return &BOS{Client: c, Bucket: bucket, PublicBase: strings.TrimRight(publicBase, "/")}, nil
}
func (s *BOS) Put(ctx context.Context, key string, r io.Reader, size int64, contentType, cacheControl string) (string, error) {
	body, err := bce.NewBodyFromSizedReader(r, size)
	if err != nil {
		return "", err
	}
	args := &api.PutObjectArgs{ContentType: contentType, CacheControl: cacheControl}
	if privateKey(key) {
		args.CannedAcl = "private"
	} else if publicKey(key) {
		args.CannedAcl = "public-read"
	} else {
		return "", fmt.Errorf("invalid storage root")
	}
	if _, err = s.Client.PutObjectWithContext(ctx, s.Bucket, key, body, args); err != nil {
		return "", err
	}
	if privateKey(key) {
		if err := s.CheckPrivate(ctx, key); err != nil {
			return "", err
		}
	}
	return s.Canonical(key), nil
}

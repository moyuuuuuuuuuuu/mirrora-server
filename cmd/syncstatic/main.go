package main

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mirror/server/internal/config"
	"mirror/server/internal/storage"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: syncstatic <dist-directory>")
		os.Exit(2)
	}
	c, err := config.Load()
	if err != nil {
		panic(err)
	}
	if c.StorageDriver != "bos" {
		panic("syncstatic requires STORAGE_DRIVER=bos")
	}
	s, err := storage.NewBOS(c.BOSAccessKey, c.BOSSecretKey, c.BOSEndpoint, c.BOSBucket, c.BOSPublicBaseURL)
	if err != nil {
		panic(err)
	}
	prefix := strings.Trim(os.Getenv("BOS_STATIC_PREFIX"), "/")
	if prefix != "" && !regexp.MustCompile(`^releases/[a-zA-Z0-9_-]+$`).MatchString(prefix) {
		panic("BOS_STATIC_PREFIX must be releases/<release-id>")
	}
	root, err := filepath.Abs(os.Args[1])
	if err != nil {
		panic(err)
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		if d.IsDir() {
			if rel != "." && rel != "assets" && rel != "static" && filepath.Dir(rel) == "." {
				return filepath.SkipDir
			}
			return nil
		}
		top := rel
		if i := len(rel); i > 0 {
			for j, r := range rel {
				if r == filepath.Separator {
					top = rel[:j]
					break
				}
			}
		}
		if top != "assets" && top != "static" {
			return nil
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil {
			return e
		}
		ct := mime.TypeByExtension(filepath.Ext(path))
		if ct == "" {
			ct = "application/octet-stream"
		}
		key := filepath.ToSlash(rel)
		cache := "public, max-age=300, must-revalidate"
		if prefix != "" {
			key = prefix + "/" + key
			cache = "public, max-age=31536000, immutable"
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, e = s.Put(ctx, key, f, info.Size(), ct, cache)
		if e == nil {
			fmt.Println(key)
		}
		return e
	})
	if err != nil {
		panic(err)
	}
}

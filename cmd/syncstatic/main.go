package main

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"mirror/server/internal/config"
	"mirror/server/internal/storage"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: syncstatic <dist-directory> <release>")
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
	root, err := filepath.Abs(os.Args[1])
	if err != nil {
		panic(err)
	}
	release := strings.Trim(os.Args[2], "/\\")
	if release == "" || strings.Contains(release, "..") {
		panic("invalid release")
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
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
		key := strings.Trim(c.BOSStaticPrefix, "/") + "/" + release + "/" + filepath.ToSlash(rel)
		_, e = s.Put(context.Background(), key, f, info.Size(), ct, "public, max-age=31536000, immutable")
		if e == nil {
			fmt.Println(key)
		}
		return e
	})
	if err != nil {
		panic(err)
	}
}

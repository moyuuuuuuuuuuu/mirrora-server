package main

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"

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

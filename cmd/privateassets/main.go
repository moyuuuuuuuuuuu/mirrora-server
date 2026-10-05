package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"mirror/server/internal/config"
	"mirror/server/internal/storage"
)

func main() {
	check := flag.Bool("check", false, "check private access without changing ACLs")
	flag.Parse()
	c, err := config.Load()
	if err != nil || c.StorageDriver != "bos" {
		fmt.Fprintln(os.Stderr, "valid BOS configuration is required")
		os.Exit(1)
	}
	store, err := storage.NewBOS(c.BOSAccessKey, c.BOSSecretKey, c.BOSEndpoint, c.BOSBucket, c.BOSPublicBaseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot initialize BOS")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	count, err := store.MigratePrivate(ctx, *check, func(count int) { fmt.Printf("Verified %d private user assets\n", count) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "Private asset verification failed. Restrict anonymous bucket policies and purge public caches before deploying; no asset URL is printed.")
		os.Exit(1)
	}
	if !*check {
		if err = store.VerifyPrivacy(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "New private asset verification failed")
			os.Exit(1)
		}
	}
	fmt.Printf("Verified all %d user assets; public static resources were not modified\n", count)
}

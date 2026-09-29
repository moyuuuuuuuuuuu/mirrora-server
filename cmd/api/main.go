package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/joho/godotenv"

	"mirror/server/internal/config"
	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/httpapi"
	"mirror/server/internal/service"
	"mirror/server/internal/storage"
)

func main() {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Printf("environment file not loaded: %v", err)
	}
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	repo, err := database.Open(c.DatabaseDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()
	var store storage.Store
	localDir := ""
	if c.StorageDriver == "bos" {
		store, err = storage.NewBOS(c.BOSAccessKey, c.BOSSecretKey, c.BOSEndpoint, c.BOSBucket, c.BOSPublicBaseURL)
	} else {
		localDir = c.LocalStorageDir
		store = storage.Local{Dir: c.LocalStorageDir, PublicBase: c.PublicBaseURL}
	}
	if err != nil {
		log.Fatal(err)
	}
	origins := map[string]bool{}
	for _, o := range c.AllowedOrigins {
		origins[o] = true
	}
	svc := service.New(repo, c.WorkflowIDs, coze.Client{Token: c.CozeToken}, store, c.BOSResultPrefix)
	if err = svc.ResumePending(context.Background()); err != nil {
		log.Fatal(err)
	}
	api := &httpapi.API{Service: svc, Store: store, AvatarPrefix: c.BOSAvatarPrefix, UploadPrefix: c.BOSUploadPrefix, MaxUpload: c.MaxUploadBytes, LocalDir: localDir, Origins: origins, EmailAuth: httpapi.NewEmailAuth(repo, c.SMTPHost, c.SMTPPort, c.SMTPUsername, c.SMTPPassword, c.SMTPFrom)}
	srv := &http.Server{Addr: c.Addr, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 10 * time.Minute, IdleTimeout: 60 * time.Second}
	log.Printf("mirror api listening on %s", c.Addr)
	log.Fatal(srv.ListenAndServe())
}

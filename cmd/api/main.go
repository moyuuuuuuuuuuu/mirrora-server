package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"mirror/server/internal/config"
	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/httpapi"
	"mirror/server/internal/images"
	"mirror/server/internal/mailgateway"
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
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			log.Fatal(err)
		}
		store = storage.Local{Dir: c.LocalStorageDir, PublicBase: c.PublicBaseURL, SigningKey: key}
	}
	if err != nil {
		log.Fatal(err)
	}
	if bos, ok := store.(*storage.BOS); ok {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err = bos.VerifyPrivacy(ctx)
		cancel()
		if err != nil {
			log.Fatal("BOS privacy check failed; restrict anonymous user-asset access before starting")
		}
	}
	origins := map[string]bool{}
	for _, o := range c.AllowedOrigins {
		origins[o] = true
	}
	svc := service.New(repo, c.WorkflowIDs, coze.Client{Token: c.CozeToken}, store, c.BOSResultPrefix)
	svc.Limits = c.ConsultationLimits
	svc.IdentityModules = c.IdentityModules
	svc.FixedWorkflow = strings.TrimSpace(os.Getenv("COZE_FIXED_BASE_WORKFLOW_ID"))
	svc.NativeFixedFiles = c.CozeFixedBaseNativeFiles
	svc.FixedBodyWorkflow = c.CozeFixedBodyWorkflow
	svc.DiagnosticDir = strings.TrimSpace(os.Getenv("GENERATION_DIAGNOSTIC_DIR"))
	fmt.Sscan(os.Getenv("GENERATION_DIAGNOSTIC_USER_ID"), &svc.DiagnosticUserID)
	personCutout := images.Cutout(os.Getenv("CUTOUT_URL"))
	svc.FaceGuard = &images.FaceGuard{Endpoint: strings.TrimSuffix(strings.TrimRight(os.Getenv("CUTOUT_URL"), "/"), "/remove")}
	svc.BodyGuard = &images.BodyGuard{Endpoint: strings.TrimSuffix(strings.TrimRight(os.Getenv("CUTOUT_URL"), "/"), "/remove")}
	if os.Getenv("CUTOUT_URL") != "" {
		svc.PersonCutout = personCutout
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	svc.Start(ctx)
	emailAuth := httpapi.NewEmailAuth(repo, c.SMTPHost, c.SMTPPort, c.SMTPUsername, c.SMTPPassword, c.SMTPFrom)
	if c.MailGatewayURL != "" {
		emailAuth.Gateway = &mailgateway.Client{Endpoint: c.MailGatewayURL, Token: c.MailProjectToken}
	}
	api := &httpapi.API{PersonCutout: personCutout, Service: svc, Store: store, AvatarPrefix: c.BOSAvatarPrefix, UploadPrefix: c.BOSUploadPrefix, MaxUpload: c.MaxUploadBytes, TrustedProxies: c.TrustedProxies, LocalDir: localDir, Origins: origins, EmailAuth: emailAuth}
	srv := &http.Server{Addr: c.Addr, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 10 * time.Minute, IdleTimeout: 60 * time.Second}
	log.Printf("mirror api listening on %s", c.Addr)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err = srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		stop()
	}
	stop()
	svc.Wait()
}

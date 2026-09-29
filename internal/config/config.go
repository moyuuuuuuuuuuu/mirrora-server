package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr, PublicBaseURL, StorageDriver, LocalStorageDir string
	DatabaseDSN                                         string
	BOSAccessKey, BOSSecretKey, BOSEndpoint, BOSBucket  string
	BOSPublicBaseURL                                    string
	BOSAvatarPrefix, BOSUploadPrefix, BOSResultPrefix   string
	CozeToken                                           string
	SMTPHost, SMTPPort, SMTPUsername, SMTPPassword      string
	SMTPFrom                                            string
	WorkflowIDs                                         map[string]string
	AllowedOrigins                                      []string
	MaxUploadBytes                                      int64
}

func Load() (Config, error) {
	maxMB := int64(10)
	if raw := os.Getenv("MAX_UPLOAD_MB"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 1 || v > 30 {
			return Config{}, fmt.Errorf("MAX_UPLOAD_MB must be 1..30")
		}
		maxMB = v
	}
	c := Config{
		Addr: env("HTTP_ADDR", ":8080"), PublicBaseURL: env("PUBLIC_BASE_URL", "http://127.0.0.1:8080"),
		StorageDriver: env("STORAGE_DRIVER", "local"), LocalStorageDir: env("LOCAL_STORAGE_DIR", "./data/storage"),
		DatabaseDSN:  os.Getenv("DATABASE_DSN"),
		BOSAccessKey: os.Getenv("BOS_ACCESS_KEY"), BOSSecretKey: os.Getenv("BOS_SECRET_KEY"), BOSEndpoint: os.Getenv("BOS_ENDPOINT"), BOSBucket: os.Getenv("BOS_BUCKET"), BOSPublicBaseURL: strings.TrimRight(os.Getenv("BOS_PUBLIC_BASE_URL"), "/"),
		BOSAvatarPrefix: env("BOS_AVATAR_PREFIX", "avatar"), BOSUploadPrefix: env("BOS_UPLOAD_PREFIX", "uploads"), BOSResultPrefix: env("BOS_RESULT_PREFIX", "result"),
		CozeToken: os.Getenv("COZE_API_TOKEN"), AllowedOrigins: split(env("ALLOWED_ORIGINS", "http://127.0.0.1:5173,http://localhost:5173")), MaxUploadBytes: maxMB << 20,
		SMTPHost: os.Getenv("SMTP_HOST"), SMTPPort: env("SMTP_PORT", "587"), SMTPUsername: os.Getenv("SMTP_USERNAME"), SMTPPassword: os.Getenv("SMTP_PASSWORD"), SMTPFrom: os.Getenv("SMTP_FROM"),
		WorkflowIDs: map[string]string{"hair": os.Getenv("COZE_HAIRSTYLE_WORKFLOW_ID"), "skin": os.Getenv("COZE_SKIN_WORKFLOW_ID"), "outfit": os.Getenv("COZE_OUTFIT_WORKFLOW_ID"), "makeup": os.Getenv("COZE_MAKEUP_WORKFLOW_ID"), "tryon": os.Getenv("COZE_TRYON_WORKFLOW_ID")},
	}
	if c.StorageDriver != "local" && c.StorageDriver != "bos" {
		return Config{}, fmt.Errorf("STORAGE_DRIVER must be local or bos")
	}
	if c.StorageDriver == "bos" && (c.BOSAccessKey == "" || c.BOSSecretKey == "" || c.BOSEndpoint == "" || c.BOSBucket == "" || c.BOSPublicBaseURL == "") {
		return Config{}, fmt.Errorf("BOS configuration is incomplete")
	}
	if c.BOSAvatarPrefix != "avatar" || c.BOSUploadPrefix != "uploads" || c.BOSResultPrefix != "result" {
		return Config{}, fmt.Errorf("BOS upload roots must be avatar, uploads, and result")
	}
	if c.DatabaseDSN == "" {
		return Config{}, fmt.Errorf("DATABASE_DSN is required")
	}
	return c, nil
}

func env(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
func split(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

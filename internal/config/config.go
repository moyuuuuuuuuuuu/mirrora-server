package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"mirror/server/internal/database"
	"mirror/server/internal/mailgateway"
)

type Config struct {
	Addr, PublicBaseURL, StorageDriver, LocalStorageDir string
	DatabaseDSN                                         string
	BOSAccessKey, BOSSecretKey, BOSEndpoint, BOSBucket  string
	BOSPublicBaseURL                                    string
	BOSAvatarPrefix, BOSUploadPrefix, BOSResultPrefix   string
	CozeToken                                           string
	CozeFixedBaseNativeFiles                            bool
	CozeFixedBodyWorkflow                               string
	SMTPHost, SMTPPort, SMTPUsername, SMTPPassword      string
	SMTPFrom                                            string
	MailGatewayURL, MailProjectToken                    string
	WorkflowIDs                                         map[string]string
	IdentityModules                                     map[string]bool
	AllowedOrigins                                      []string
	MaxUploadBytes                                      int64
	ConsultationLimits                                  database.ConsultationLimits
	TrustedProxies                                      []netip.Prefix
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
		MailGatewayURL: strings.TrimSpace(os.Getenv("MAIL_GATEWAY_URL")), MailProjectToken: os.Getenv("MAIL_PROJECT_TOKEN"),
		WorkflowIDs: map[string]string{"hair": os.Getenv("COZE_HAIRSTYLE_WORKFLOW_ID"), "skin": os.Getenv("COZE_SKIN_WORKFLOW_ID"), "outfit": os.Getenv("COZE_OUTFIT_WORKFLOW_ID"), "makeup": os.Getenv("COZE_MAKEUP_WORKFLOW_ID"), "tryon": os.Getenv("COZE_TRYON_WORKFLOW_ID"), "accessories": os.Getenv("COZE_ACCESSORIES_WORKFLOW_ID")},
	}
	// The studio editor is opt-in; legacy advisor deployments keep their IDs.
	if editor := strings.TrimSpace(os.Getenv("COZE_STUDIO_EDITOR_WORKFLOW_ID")); editor != "" {
		for _, module := range []string{"hair", "makeup", "outfit", "accessories"} {
			c.WorkflowIDs[module] = editor
		}
	}
	c.IdentityModules = map[string]bool{}
	if raw := os.Getenv("COZE_FIXED_BASE_NATIVE_FILES"); raw != "" {
		var err error
		c.CozeFixedBaseNativeFiles, err = strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("COZE_FIXED_BASE_NATIVE_FILES must be a boolean")
		}
	}
	if c.CozeFixedBaseNativeFiles && (strings.TrimSpace(os.Getenv("COZE_FIXED_BASE_WORKFLOW_ID")) == "" || c.CozeToken == "") {
		return Config{}, fmt.Errorf("native Coze files require COZE_FIXED_BASE_WORKFLOW_ID and COZE_API_TOKEN")
	}
	c.CozeFixedBodyWorkflow = strings.TrimSpace(os.Getenv("COZE_FIXED_BODY_WORKFLOW_ID"))
	if c.CozeFixedBodyWorkflow != "" && !c.CozeFixedBaseNativeFiles {
		return Config{}, fmt.Errorf("COZE_FIXED_BODY_WORKFLOW_ID requires native fixed-base files")
	}
	c.WorkflowIDs["pose"] = strings.TrimSpace(os.Getenv("COZE_POSE_WORKFLOW_ID"))
	if editor := strings.TrimSpace(os.Getenv("COZE_IDENTITY_EDITOR_WORKFLOW_ID")); editor != "" {
		for _, module := range []string{"hair", "makeup", "outfit", "accessories"} {
			c.WorkflowIDs[module] = editor
			c.IdentityModules[module] = true
		}
	}
	if tryon := strings.TrimSpace(os.Getenv("COZE_IDENTITY_TRYON_WORKFLOW_ID")); tryon != "" {
		c.WorkflowIDs["tryon"] = tryon
		c.IdentityModules["tryon"] = true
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
	if c.MailGatewayURL != "" || c.MailProjectToken != "" {
		if err := (mailgateway.Client{Endpoint: c.MailGatewayURL, Token: c.MailProjectToken}).Validate(); err != nil {
			return Config{}, err
		}
	}
	c.ConsultationLimits = database.ConsultationLimits{PerUserDaily: 10, GlobalDaily: 100, PerUserActive: 1, QueueSize: 50, Concurrency: 2}
	for _, entry := range []struct {
		name  string
		value *int
		max   int
	}{
		{"CONSULTATION_USER_DAILY_LIMIT", &c.ConsultationLimits.PerUserDaily, 1000},
		{"CONSULTATION_GLOBAL_DAILY_LIMIT", &c.ConsultationLimits.GlobalDaily, 100000},
		{"CONSULTATION_USER_ACTIVE_LIMIT", &c.ConsultationLimits.PerUserActive, 10},
		{"CONSULTATION_QUEUE_LIMIT", &c.ConsultationLimits.QueueSize, 1000},
		{"CONSULTATION_CONCURRENCY", &c.ConsultationLimits.Concurrency, 20},
	} {
		if raw := os.Getenv(entry.name); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > entry.max {
				return Config{}, fmt.Errorf("%s must be 1..%d", entry.name, entry.max)
			}
			*entry.value = v
		}
	}
	for _, raw := range split(os.Getenv("TRUSTED_PROXY_CIDRS")) {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS")
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	if c.StorageDriver == "bos" {
		for _, raw := range []string{c.BOSEndpoint, c.BOSPublicBaseURL} {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
				return Config{}, fmt.Errorf("BOS endpoints must be HTTPS origins")
			}
		}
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

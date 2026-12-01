package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/service"
	"mirror/server/internal/storage"
)

type API struct {
	PersonCutout   images.Processor
	Service        *service.Service
	Store          storage.Store
	AvatarPrefix   string
	UploadPrefix   string
	MaxUpload      int64
	LocalDir       string
	Origins        map[string]bool
	EmailAuth      *EmailAuth
	TrustedProxies []netip.Prefix
}

func (a *API) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", a.health)
	m.HandleFunc("POST /v1/assets", a.upload)
	m.HandleFunc("GET /v1/person-bases/{id}", a.personBase)
	m.HandleFunc("POST /v1/person-bases/{id}/confirm", a.personBase)
	m.HandleFunc("POST /v1/person-bases/{id}/prepare", a.preparePersonBase)
	m.HandleFunc("POST /v1/consultations", a.create)
	m.HandleFunc("POST /v1/auth/email/code", a.sendEmailCode)
	m.HandleFunc("POST /v1/auth/email/login", a.emailLogin)
	m.HandleFunc("POST /v1/auth/password/login", a.passwordLogin)
	m.HandleFunc("GET /v1/profile", a.getProfile)
	m.HandleFunc("PUT /v1/profile", a.updateProfile)
	m.HandleFunc("PUT /v1/profile/password", a.updatePassword)
	m.HandleFunc("GET /v1/consultations", a.list)
	m.HandleFunc("GET /v1/consultations/{id}", a.get)
	m.HandleFunc("GET /v1/consultations/{id}/comparison", a.comparison)
	if a.LocalDir != "" {
		m.HandleFunc("GET /assets/{key...}", a.localAsset)
	}
	return a.cors(m)
}
func (a *API) getProfile(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	user, err := a.EmailAuth.Repo.GetUser(r.Context(), userID)
	if err != nil {
		problem(w, 500, "storage_error")
		return
	}
	if err = a.signProfile(r.Context(), user); err != nil {
		problem(w, 500, "storage_error")
		return
	}
	write(w, 200, user)
}
func (a *API) updateProfile(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	var x struct {
		Nickname string `json:"nickname"`
		Avatar   string `json:"avatar"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	x.Nickname = strings.TrimSpace(x.Nickname)
	if len([]rune(x.Nickname)) < 1 || len([]rune(x.Nickname)) > 30 || len(x.Avatar) > 2048 {
		problem(w, 422, "invalid_profile")
		return
	}
	if x.Avatar != "" {
		signer, ok := a.Store.(storage.PrivateStore)
		if !ok {
			problem(w, 500, "storage_error")
			return
		}
		key, err := signer.Key(x.Avatar)
		if err != nil || !strings.HasPrefix(key, fmt.Sprintf("avatar/%d/", userID)) {
			problem(w, 422, "invalid_avatar")
			return
		}
		x.Avatar = signer.Canonical(key)
	}
	user, err := a.EmailAuth.Repo.UpdateUser(r.Context(), userID, x.Nickname, x.Avatar)
	if err != nil {
		problem(w, 500, "storage_error")
		return
	}
	if err = a.signProfile(r.Context(), user); err != nil {
		problem(w, 500, "storage_error")
		return
	}
	write(w, 200, user)
}
func (a *API) sendEmailCode(w http.ResponseWriter, r *http.Request) {
	var x struct {
		Email string `json:"email"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	if a.EmailAuth == nil {
		problem(w, 503, "email_auth_not_configured")
		return
	}
	if err := a.EmailAuth.Send(r.Context(), x.Email, a.clientIP(r)); err != nil {
		authProblem(w, err)
		return
	}
	write(w, 202, map[string]bool{"sent": true})
}
func (a *API) emailLogin(w http.ResponseWriter, r *http.Request) {
	var x struct{ Email, Code string }
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	if a.EmailAuth == nil {
		problem(w, 503, "email_auth_not_configured")
		return
	}
	if !a.limitLogin(w, r, x.Email) {
		return
	}
	result, err := a.EmailAuth.Verify(r.Context(), x.Email, x.Code)
	if err != nil {
		authProblem(w, err)
		return
	}
	if result["avatar"] != "" {
		id, ok := a.EmailAuth.Repo.Authenticate(r.Context(), result["token"])
		if !ok {
			problem(w, 500, "storage_error")
			return
		}
		profile := &database.User{ID: id, AvatarURL: result["avatar"]}
		if err := a.signProfile(r.Context(), profile); err != nil {
			problem(w, 500, "storage_error")
			return
		}
		result["avatar"] = profile.AvatarURL
	}

	write(w, 200, result)
}
func (a *API) passwordLogin(w http.ResponseWriter, r *http.Request) {
	var x struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	if a.EmailAuth == nil {
		problem(w, 503, "email_auth_not_configured")
		return
	}
	if !a.limitLogin(w, r, x.Email) {
		return
	}
	result, err := a.EmailAuth.PasswordLogin(r.Context(), x.Email, x.Password)
	if err != nil {
		authProblem(w, err)
		return
	}
	if result["avatar"] != "" {
		id, ok := a.EmailAuth.Repo.Authenticate(r.Context(), result["token"])
		if !ok {
			problem(w, 500, "storage_error")
			return
		}
		profile := &database.User{ID: id, AvatarURL: result["avatar"]}
		if err := a.signProfile(r.Context(), profile); err != nil {
			problem(w, 500, "storage_error")
			return
		}
		result["avatar"] = profile.AvatarURL
	}

	write(w, 200, result)
}
func (a *API) updatePassword(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	var x struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	if err := a.EmailAuth.Repo.TakeLimits(r.Context(), database.Limit{Key: fmt.Sprintf("password-change:%d", userID), Max: 10, Window: 15 * time.Minute}); err != nil {
		authProblem(w, err)
		return
	}
	if err := a.EmailAuth.SetPassword(r.Context(), userID, x.CurrentPassword, x.NewPassword); err != nil {
		authProblem(w, err)
		return
	}
	write(w, 200, map[string]bool{"updated": true})
}
func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	if err := a.EmailAuth.Repo.TakeLimits(r.Context(), database.Limit{Key: fmt.Sprintf("upload:%d", userID), Max: 30, Window: time.Hour}, database.Limit{Key: "upload:global", Max: 300, Window: time.Hour}); err != nil {
		authProblem(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, a.MaxUpload+(1<<20))
	if err := r.ParseMultipartForm(a.MaxUpload); err != nil {
		problem(w, 400, "invalid_upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, h, err := r.FormFile("file")
	if err != nil {
		problem(w, 400, "photo_required")
		return
	}
	defer f.Close()
	kind := strings.TrimSpace(r.FormValue("kind"))
	if kind != "" && kind != "upload" && kind != "avatar" && kind != "person" {
		problem(w, 422, "invalid_asset_kind")
		return
	}
	if kind != "avatar" && h.Size > coze.MaxResourceBytes {
		problem(w, 413, "coze_resource_too_large")
		return
	}
	if h.Size > a.MaxUpload {
		problem(w, 413, "photo_too_large")
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, a.MaxUpload+1))
	if err != nil || int64(len(data)) > a.MaxUpload {
		problem(w, 413, "photo_too_large")
		return
	}
	ct, ext, err := images.Validate(data)
	if err != nil {
		problem(w, 415, err.Error())
		return
	}
	if kind == "person" {
		raw, rawType, rawExt := data, ct, ext
		correction := images.Correction{Auto: r.FormValue("auto_correct") != "false"}
		for name, target := range map[string]*float64{"rotation": &correction.Rotation, "perspective": &correction.Perspective} {
			if raw := r.FormValue(name); raw != "" {
				value, parseErr := strconv.ParseFloat(raw, 64)
				if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) {
					problem(w, 422, "invalid_photo_correction")
					return
				}
				*target = value
			}
		}
		if math.Abs(correction.Rotation) > 12 || math.Abs(correction.Perspective) > 0.2 {
			problem(w, 422, "invalid_photo_correction")
			return
		}
		if a.PersonCutout == nil {
			problem(w, 503, "person_cutout_unavailable")
			return
		}
		data, err = a.PersonCutout(images.WithCorrection(r.Context(), correction), data)
		if err != nil {
			problem(w, 503, err.Error())
			return
		}
		a.savePersonBase(w, r, userID, raw, data, rawType, rawExt, correction)
		return
	}
	prefix := strings.Trim(a.UploadPrefix, "/")
	if kind == "avatar" {
		prefix = strings.Trim(a.AvatarPrefix, "/")
	}
	reader := bytes.NewReader(data)
	key := fmt.Sprintf("%s/%d/%s/%d-%s.%s", prefix, userID, time.Now().Format("2006/01"), time.Now().UnixNano(), safe(h.Filename), ext)
	u, err := a.Store.Put(r.Context(), key, reader, int64(len(data)), ct, "private, max-age=0")
	if err != nil {
		problem(w, 500, "storage_error")
		return
	}
	signer, ok := a.Store.(storage.PrivateStore)
	if !ok {
		problem(w, 500, "storage_error")
		return
	}
	u, err = signer.Sign(r.Context(), u, 20*time.Minute)
	if err != nil {
		problem(w, 500, "storage_error")
		return
	}
	write(w, 201, map[string]string{"url": u, "key": key})
}
func safe(v string) string {
	v = strings.TrimSuffix(filepath.Base(v), filepath.Ext(v))
	v = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, v)
	if len(v) > 40 {
		v = v[:40]
	}
	if v == "" {
		return "portrait"
	}
	return v
}
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	var x struct {
		Studio               *domain.StudioContext `json:"studio"`
		ParentConsultationID string                `json:"parent_consultation_id"`
		Module               string                `json:"module"`
		PhotoURL             string                `json:"photo_url"`
		GarmentURL           string                `json:"garment_url"`
		Presentation         string                `json:"presentation"`
		Preferences          string                `json:"preferences"`
		IncludeBeauty        bool                  `json:"include_beauty"`
		AdultConfirmed       bool                  `json:"adult_confirmed"`
		RequestID            string                `json:"request_id"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	v, err := a.Service.Create(service.WithStudio(r.Context(), x.Studio), userID, x.Module, x.PhotoURL, x.GarmentURL, x.Presentation, x.Preferences, x.IncludeBeauty, x.AdultConfirmed, x.RequestID, x.ParentConsultationID)
	if err != nil {
		authProblem(w, err)
		return
	}
	write(w, 202, v)
}
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	page, err := positiveIntQuery(r, "page", 1)
	if err != nil {
		problem(w, 400, "invalid_page")
		return
	}
	pageSize, err := positiveIntQuery(r, "page_size", 10)
	if err != nil || pageSize > 50 {
		problem(w, 400, "invalid_page_size")
		return
	}
	module := strings.TrimSpace(r.URL.Query().Get("module"))
	if module != "" && !map[string]bool{"pose": true, "hair": true, "skin": true, "outfit": true, "makeup": true, "tryon": true, "accessories": true}[module] {
		problem(w, 400, "invalid_module")
		return
	}
	items, total, completedModules, err := a.Service.List(r.Context(), userID, page, pageSize, module)
	if err != nil {
		problem(w, 500, "storage_error")
		return
	}
	write(w, 200, map[string]any{"items": items, "page": page, "page_size": pageSize, "total": total, "completed_modules": completedModules})
}

func positiveIntQuery(r *http.Request, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return value, nil
}
func (a *API) get(w http.ResponseWriter, r *http.Request) {
	userID, authenticated := a.userID(r)
	if !authenticated {
		problem(w, 401, "login_required")
		return
	}
	v, ok := a.Service.Get(r.Context(), userID, r.PathValue("id"))
	if !ok {
		problem(w, 404, "not_found")
		return
	}
	write(w, 200, v)
}
func (a *API) userID(r *http.Request) (int64, bool) {
	if a.EmailAuth == nil {
		return 0, false
	}
	return a.EmailAuth.Authenticate(r.Context(), r.Header.Get("Authorization"))
}
func (a *API) clientIP(r *http.Request) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	ip := peer.Addr().Unmap()
	for _, p := range a.TrustedProxies {
		if p.Contains(ip) {
			forwarded, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP")))
			if err == nil {
				return forwarded.Unmap().String()
			}
			break
		}
	}
	return ip.String()
}
func (a *API) limitLogin(w http.ResponseWriter, r *http.Request, email string) bool {
	err := a.EmailAuth.Repo.TakeLimits(r.Context(), database.Limit{Key: "login:ip:" + a.clientIP(r), Max: 30, Window: time.Minute}, database.Limit{Key: "login:email:" + strings.ToLower(strings.TrimSpace(email)), Max: 10, Window: 15 * time.Minute}, database.Limit{Key: "login:global", Max: 200, Window: time.Minute})
	if err != nil {
		authProblem(w, err)
		return false
	}
	return true
}
func authProblem(w http.ResponseWriter, err error) {
	code := err.Error()
	switch code {
	case "coze_photo_too_large", "coze_garment_too_large":
		problem(w, 413, code)
	case "asset_unavailable", "face_protection_unavailable", "body_protection_unavailable", "body_protection_failed":
		problem(w, 503, code)
	case "face_not_clear", "face_pose_changed", "face_protection_failed":
		problem(w, 422, code)
	case "body_frame_incomplete", "body_limbs_occluded", "body_not_clear", "body_proportions_changed", "body_pose_changed", "person_base_unconfirmed", "person_base_required", "invalid_studio_state", "invalid_edit_region":
		problem(w, 422, code)
	case "rate_limited", "code_too_frequent", "consultation_quota_exceeded", "consultation_in_progress", "consultation_queue_full":
		w.Header().Set("Retry-After", "60")
		problem(w, 429, code)
	case "invalid_email", "invalid_credentials", "invalid_or_expired_code", "invalid_password", "invalid_current_password", "consent_required", "workflow_not_configured", "invalid_parent_consultation", "invalid_photo", "invalid_garment", "invalid_presentation", "invalid_request_id", "invalid_preferences", "idempotency_conflict":
		problem(w, 422, code)
	case "email_send_failed", "email_auth_not_configured":
		problem(w, 503, code)
	default:
		problem(w, 500, "storage_error")
	}
}
func (a *API) signProfile(ctx context.Context, user *database.User) error {
	if user.AvatarURL == "" {
		return nil
	}
	signer, ok := a.Store.(storage.PrivateStore)
	if !ok {
		return fmt.Errorf("private_storage_required")
	}
	key, err := signer.Key(user.AvatarURL)
	if err != nil || !strings.HasPrefix(key, fmt.Sprintf("avatar/%d/", user.ID)) {
		user.AvatarURL = ""
		return nil
	}
	signed, err := signer.Sign(ctx, user.AvatarURL, 20*time.Minute)
	if err != nil {
		return err
	}
	user.AvatarURL = signed
	return nil
}
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if a.EmailAuth == nil || a.EmailAuth.Repo == nil {
		problem(w, 503, "not_ready")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.EmailAuth.Repo.DB.PingContext(ctx); err != nil {
		problem(w, 503, "not_ready")
		return
	}
	write(w, 200, map[string]bool{"ok": true})
}
func (a *API) localAsset(w http.ResponseWriter, r *http.Request) {
	store, ok := a.Store.(storage.Local)
	key := r.PathValue("key")
	if !ok || !store.Verify(key, r.URL.Query()) {
		problem(w, 403, "asset_forbidden")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	file := filepath.Join(store.Dir, filepath.FromSlash(path.Clean(key)))
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		problem(w, 404, "asset_not_found")
		return
	}
	http.ServeFile(w, r, file)
}
func (a *API) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if a.Origins[o] {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code string) {
	write(w, status, map[string]string{"error": code})
}

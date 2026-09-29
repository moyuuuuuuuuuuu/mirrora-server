package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mirror/server/internal/service"
	"mirror/server/internal/storage"
)

type API struct {
	Service      *service.Service
	Store        storage.Store
	AvatarPrefix string
	UploadPrefix string
	MaxUpload    int64
	LocalDir     string
	Origins      map[string]bool
	EmailAuth    *EmailAuth
}

func (a *API) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { write(w, 200, map[string]any{"ok": true}) })
	m.HandleFunc("POST /v1/assets", a.upload)
	m.HandleFunc("POST /v1/consultations", a.create)
	m.HandleFunc("POST /v1/auth/email/code", a.sendEmailCode)
	m.HandleFunc("POST /v1/auth/email/login", a.emailLogin)
	m.HandleFunc("POST /v1/auth/password/login", a.passwordLogin)
	m.HandleFunc("GET /v1/profile", a.getProfile)
	m.HandleFunc("PUT /v1/profile", a.updateProfile)
	m.HandleFunc("PUT /v1/profile/password", a.updatePassword)
	m.HandleFunc("GET /v1/consultations", a.list)
	m.HandleFunc("GET /v1/consultations/{id}", a.get)
	if a.LocalDir != "" {
		m.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir(a.LocalDir))))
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
	user, err := a.EmailAuth.Repo.UpdateUser(r.Context(), userID, x.Nickname, x.Avatar)
	if err != nil {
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
	if err := a.EmailAuth.Send(r.Context(), x.Email, clientIP(r)); err != nil {
		problem(w, 422, err.Error())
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
	result, err := a.EmailAuth.Verify(r.Context(), x.Email, x.Code)
	if err != nil {
		problem(w, 422, err.Error())
		return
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
	result, err := a.EmailAuth.PasswordLogin(r.Context(), x.Email, x.Password)
	if err != nil {
		problem(w, 422, err.Error())
		return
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
	if err := a.EmailAuth.SetPassword(r.Context(), userID, x.CurrentPassword, x.NewPassword); err != nil {
		problem(w, 422, err.Error())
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
	r.Body = http.MaxBytesReader(w, r.Body, a.MaxUpload+1<<20)
	if err := r.ParseMultipartForm(a.MaxUpload); err != nil {
		problem(w, 400, "invalid_upload")
		return
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		problem(w, 400, "photo_required")
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF {
		problem(w, 400, "invalid_photo")
		return
	}
	ct := http.DetectContentType(head[:n])
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}[ct]
	if ext == "" {
		problem(w, 415, "unsupported_photo_type")
		return
	}
	kind := strings.TrimSpace(r.FormValue("kind"))
	prefix := strings.Trim(a.UploadPrefix, "/")
	if kind == "avatar" {
		prefix = strings.Trim(a.AvatarPrefix, "/")
	} else if kind != "" && kind != "upload" {
		problem(w, 422, "invalid_asset_kind")
		return
	}
	reader := io.MultiReader(strings.NewReader(string(head[:n])), f)
	key := fmt.Sprintf("%s/%d/%s/%d-%s.%s", prefix, userID, time.Now().Format("2006/01"), time.Now().UnixNano(), safe(h.Filename), ext)
	u, err := a.Store.Put(r.Context(), key, reader, h.Size, ct, "private, max-age=0")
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
		Module         string `json:"module"`
		PhotoURL       string `json:"photo_url"`
		GarmentURL     string `json:"garment_url"`
		Presentation   string `json:"presentation"`
		Preferences    string `json:"preferences"`
		IncludeBeauty  bool   `json:"include_beauty"`
		AdultConfirmed bool   `json:"adult_confirmed"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&x) != nil {
		problem(w, 400, "invalid_json")
		return
	}
	v, err := a.Service.Create(r.Context(), userID, x.Module, x.PhotoURL, x.GarmentURL, x.Presentation, x.Preferences, x.IncludeBeauty, x.AdultConfirmed)
	if err != nil {
		problem(w, 422, err.Error())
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
	if module != "" && !map[string]bool{"hair": true, "skin": true, "outfit": true, "makeup": true, "tryon": true}[module] {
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
func clientIP(r *http.Request) string {
	host, err := netip.ParseAddrPort(r.RemoteAddr)
	if err == nil {
		return host.Addr().String()
	}
	return "unknown"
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
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code string) {
	write(w, status, map[string]string{"error": code})
}

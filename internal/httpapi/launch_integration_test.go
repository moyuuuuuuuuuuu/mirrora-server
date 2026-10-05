package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/service"
	"mirror/server/internal/storage"
)

func apiFixture(t *testing.T) (*API, *database.Store, *database.User) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "mirrora_fix_test" {
		t.Fatal("isolated mirrora_fix_test required")
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("mirrora_test_http_%x", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	cfg.DBName = name
	repo, err := database.Open(cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close(); admin.Exec("DROP DATABASE " + name); admin.Close() })
	u, err := repo.CreateSession(t.Context(), "fixture@example.test", "fixture", "fixture-token", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	local := storage.Local{Dir: t.TempDir(), PublicBase: "http://example.test", SigningKey: bytes.Repeat([]byte{1}, 32)}
	svc := service.New(repo, map[string]string{"hair": "fixture-workflow"}, coze.Client{}, local, "result")
	a := &API{Service: svc, Store: local, LocalDir: local.Dir, AvatarPrefix: "avatar", UploadPrefix: "uploads", MaxUpload: 1 << 20, EmailAuth: NewEmailAuth(repo, "", "", "", "", "")}
	return a, repo, u
}
func perform(a *API, method, url, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.RemoteAddr = "198.51.100.9:1234"
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}
func TestPrivateUploadOwnershipAndAdmissionHTTP(t *testing.T) {
	a, repo, u := apiFixture(t)
	var data bytes.Buffer
	png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	upload := func(content []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		f, _ := m.CreateFormFile("file", "photo.png")
		f.Write(content)
		m.Close()
		r := httptest.NewRequest("POST", "/v1/assets", &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Authorization", "Bearer fixture-token")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	if w := upload(data.Bytes()[:16]); w.Code != 415 {
		t.Fatalf("truncated image accepted: %d %s", w.Code, w.Body)
	}
	previousLimit := a.MaxUpload
	a.MaxUpload = 10 << 20
	if w := upload(make([]byte, coze.MaxResourceBytes+1)); w.Code != 413 || !strings.Contains(w.Body.String(), "coze_resource_too_large") {
		t.Fatalf("oversized Coze input accepted: %d %s", w.Code, w.Body)
	}
	a.MaxUpload = previousLimit
	w := upload(data.Bytes())
	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var asset map[string]string
	json.Unmarshal(w.Body.Bytes(), &asset)
	if !strings.Contains(asset["url"], "signature=") {
		t.Fatal("unsigned upload response")
	}
	if w := perform(a, "GET", a.Store.(storage.Local).Canonical(asset["key"]), "", ""); w.Code != 403 {
		t.Fatal("anonymous unsigned image readable")
	}
	if w := perform(a, "GET", asset["url"], "", ""); w.Code != 200 {
		t.Fatalf("signed image: %d", w.Code)
	}
	if w := perform(a, "PUT", "/v1/profile", `{"nickname":"fixture","avatar":""}`, "fixture-token"); w.Code != 200 {
		t.Fatal("no-op profile failed")
	}
	body := fmt.Sprintf(`{"module":"hair","photo_url":%q,"presentation":"不限定","adult_confirmed":true,"request_id":"stable"}`, asset["url"])
	first := perform(a, "POST", "/v1/consultations", body, "fixture-token")
	retry := perform(a, "POST", "/v1/consultations", body, "fixture-token")
	if first.Code != 202 || retry.Code != 202 {
		t.Fatalf("admission %d/%d: %s", first.Code, retry.Code, first.Body)
	}
	var x, y map[string]any
	json.Unmarshal(first.Body.Bytes(), &x)
	json.Unmarshal(retry.Body.Bytes(), &y)
	if x["id"] != y["id"] {
		t.Fatal("retry created duplicate paid task")
	}
	w = perform(a, "POST", "/v1/consultations", strings.Replace(body, "stable", "different", 1), "fixture-token")
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("active cap not enforced")
	}
	other, err := repo.CreateSession(t.Context(), "other@example.test", "other", "other-token", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if other.ID == u.ID {
		t.Fatal("fixture users identical")
	}
	if w := perform(a, "POST", "/v1/consultations", body, "other-token"); w.Code != 422 {
		t.Fatal("foreign photo accepted")
	}
	if w := perform(a, "GET", "/v1/consultations/"+x["id"].(string), "", "other-token"); w.Code != 404 {
		t.Fatal("foreign consultation exposed")
	}
	// A signed directory must still never produce a directory listing.
	directoryURL, _ := a.Store.(storage.Local).Sign(context.Background(), a.Store.(storage.Local).Canonical(path.Dir(asset["key"])), time.Minute)
	if w := perform(a, "GET", directoryURL, "", ""); w.Code == 200 {
		t.Fatal("directory listing exposed")
	}
}
func TestPasswordRevokesSessionsAndHealthReflectsDatabase(t *testing.T) {
	a, repo, _ := apiFixture(t)
	if w := perform(a, "GET", "/healthz", "", ""); w.Code != 200 {
		t.Fatal("fixture not healthy")
	}
	if w := perform(a, "PUT", "/v1/profile/password", `{"new_password":"new-fixture-password"}`, "fixture-token"); w.Code != 200 {
		t.Fatalf("password update %d %s", w.Code, w.Body)
	}
	if w := perform(a, "GET", "/v1/profile", "", "fixture-token"); w.Code != 401 {
		t.Fatal("revoked token accepted")
	}
	if w := perform(a, "POST", "/v1/auth/password/login", `{"email":"fixture@example.test","password":"new-fixture-password"}`, ""); w.Code != 200 {
		t.Fatalf("new login %d %s", w.Code, w.Body)
	}
	for i := 0; i < 9; i++ {
		perform(a, "POST", "/v1/auth/password/login", `{"email":"fixture@example.test","password":"wrong-password"}`, "")
	}
	if w := perform(a, "POST", "/v1/auth/password/login", `{"email":"fixture@example.test","password":"wrong-password"}`, ""); w.Code != 429 {
		t.Fatal("password brute force not limited")
	}
	repo.Close()
	if w := perform(a, "GET", "/healthz", "", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatal("closed DB reported healthy")
	}
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWorkerPoolExecutesBoundedJobsAndStops(t *testing.T) {
	a, repo, _ := apiFixture(t)
	var encoded bytes.Buffer
	png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	started := make(chan struct{}, 10)
	release := make(chan struct{})
	transport := fixtureTransport(func(r *http.Request) (*http.Response, error) {
		payload := encoded.String()
		if r.Method == http.MethodPost {
			started <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			payload = `{"code":0,"data":{"analysis":"fixture advice","image":"https://images.example.test/result.png"}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})
	svc := service.New(repo, map[string]string{"hair": "fixture-workflow"}, coze.Client{Token: "fixture-only", HTTP: &http.Client{Transport: transport}}, a.Store, "result")
	var ids []string
	for i := 0; i < 4; i++ {
		user, err := repo.CreateSession(t.Context(), fmt.Sprintf("worker%d@example.test", i), "worker", fmt.Sprintf("worker-token-%d", i), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		photo := a.Store.(storage.Local).Canonical(fmt.Sprintf("uploads/%d/photo.png", user.ID))
		if _, err := a.Store.Put(t.Context(), fmt.Sprintf("uploads/%d/photo.png", user.ID), bytes.NewReader(encoded.Bytes()), int64(encoded.Len()), "image/png", "private, no-store"); err != nil {
			t.Fatal(err)
		}
		item, err := svc.Create(t.Context(), user.ID, "hair", photo, "", "不限定", "", false, true, fmt.Sprintf("worker-request-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc.Start(ctx)
	t.Cleanup(func() { cancel(); svc.Wait() })
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("workers did not start")
		}
	}
	select {
	case <-started:
		t.Fatal("more than two provider calls executed concurrently")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	deadline := time.Now().Add(8 * time.Second)
	for {
		complete := true
		for _, id := range ids {
			item, err := repo.GetByID(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if item.Status == "failed" {
				t.Fatalf("worker failed: %s", item.ErrorCode)
			}
			if item.Status != "succeeded" {
				complete = false
			}
		}
		if complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker jobs never completed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(started) != 2 {
		t.Fatalf("provider was replayed or skipped: remaining calls %d", len(started))
	}
	cancel()
	stopped := make(chan struct{})
	go func() { svc.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("worker shutdown hung")
	}
}

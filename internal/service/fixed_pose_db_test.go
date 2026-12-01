package service

import (
	"bytes"
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

func TestFixedPoseLoadsOwnedConfirmedDisplayNotOpaqueBaseOrParent(t *testing.T) {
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
	name := fmt.Sprintf("mirrora_test_fixed_pose_%x", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg.DBName = name
	repo, err := database.Open(cfg.FormatDSN())
	if err != nil {
		admin.Exec("DROP DATABASE " + name)
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close(); admin.Exec("DROP DATABASE " + name); admin.Close() })
	u, err := repo.CreateSession(t.Context(), "pose-reference@example.test", "fixture", "pose-token", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	store := storage.Local{Dir: t.TempDir(), PublicBase: "https://images.test", SigningKey: bytes.Repeat([]byte{1}, 32)}
	key := fmt.Sprintf("uploads/%d/person/confirmed/display.png", u.ID)
	file := filepath.Join(store.Dir, filepath.FromSlash(key))
	os.MkdirAll(filepath.Dir(file), 0700)
	original := []byte("immutable-transparent-outline")
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	base := &domain.PersonBase{ID: "confirmed", BaseURL: store.Canonical(fmt.Sprintf("uploads/%d/person/confirmed/base.png", u.ID)), DisplayURL: store.Canonical(key), CreatedAt: time.Now().UTC()}
	if err = repo.InsertPersonBase(t.Context(), u.ID, base); err != nil {
		t.Fatal(err)
	}
	if err = repo.ConfirmPersonBase(t.Context(), u.ID, base.ID); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	calls, uploads := 0, 0
	guard := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/body/fixed-guide" || !bytes.Equal(data, original) {
			t.Error("pose reference came from opaque base or generated parent")
		}
		w.Write(output.Bytes())
	}))
	defer guard.Close()
	s := New(repo, nil, coze.Client{Token: "fixture"}, store, "result")
	s.BodyGuard = &images.BodyGuard{Endpoint: guard.URL}
	s.coze.HTTP = &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
		uploads++
		r.ParseMultipartForm(6 << 20)
		f, _, e := r.FormFile("file")
		if e != nil {
			t.Fatal(e)
		}
		data, _ := io.ReadAll(f)
		f.Close()
		if r.URL.Path != "/v1/files/upload" || !bytes.Equal(data, output.Bytes()) {
			t.Fatal("guide changed before upload")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"code":0,"data":{"id":"731","bytes":%d}}`, len(data))))}, nil
	})}
	item := &domain.Consultation{UserID: u.ID, PhotoURL: base.BaseURL, ParentConsultationID: "generated-parent-must-never-be-loaded", Studio: &domain.StudioContext{BaseID: base.ID}}
	if _, err = s.fixedPoseReference(t.Context(), item); err != nil || calls != 1 || uploads != 1 {
		t.Fatal(err, calls, uploads)
	}
	item.UserID++
	if _, err = s.fixedPoseReference(t.Context(), item); err == nil {
		t.Fatal("foreign base used")
	}
	item.UserID = u.ID
	item.PhotoURL = "https://images.test/generated-parent.png"
	if _, err = s.fixedPoseReference(t.Context(), item); err == nil {
		t.Fatal("generated photo accepted as confirmed source")
	}
	item.PhotoURL = base.BaseURL
	base.ID = "unconfirmed"
	if err = repo.InsertPersonBase(t.Context(), u.ID, base); err != nil {
		t.Fatal(err)
	}
	item.Studio.BaseID = base.ID
	if _, err = s.fixedPoseReference(t.Context(), item); err == nil {
		t.Fatal("unconfirmed outline used")
	}
	if calls != 1 || uploads != 1 {
		t.Fatal("invalid base reached image service or supplier")
	}
}

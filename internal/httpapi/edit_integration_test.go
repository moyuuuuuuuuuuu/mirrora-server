package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/service"
	"mirror/server/internal/storage"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestEditAdmissionOwnershipLineageAndIdempotency(t *testing.T) {
	a, repo, user := apiFixture(t)
	ctx := t.Context()
	store := a.Store.(storage.Local)
	put := func(key string) string {
		t.Helper()
		u, e := store.Put(ctx, key, bytes.NewReader([]byte("image")), 5, "image/png", "")
		if e != nil {
			t.Fatal(e)
		}
		return u
	}
	original := put(fmt.Sprintf("uploads/%d/original.png", user.ID))
	parent := &domain.Consultation{ID: "0123456789abcdef01234567", UserID: user.ID, Module: "hair", PhotoURL: original, Presentation: "不限定", Status: domain.StatusSucceeded, Analysis: "自然发型", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	parent.ResultImageURL = put("result/2026/11/" + parent.ID + "/result.png")
	if err := repo.InsertConsultation(ctx, parent); err != nil {
		t.Fatal(err)
	}
	create := func(id, key string) (int, domain.Consultation, string) {
		body, _ := json.Marshal(map[string]any{"module": "hair", "parent_consultation_id": id, "photo_url": "https://untrusted.test/arbitrary.png", "presentation": "不限定", "preferences": "保留长度，发色稍浅", "adult_confirmed": true, "request_id": key})
		w := perform(a, "POST", "/v1/consultations", string(body), "fixture-token")
		var v domain.Consultation
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v, w.Body.String()
	}
	code, child, body := create(parent.ID, "edit-1")
	if code != 202 || child.ParentConsultationID != parent.ID {
		t.Fatalf("create: %d %s", code, body)
	}
	stored, err := repo.GetConsultation(ctx, user.ID, child.ID)
	if err != nil || stored.PhotoURL != original || stored.ParentConsultationID != parent.ID {
		t.Fatalf("lineage not stored: %#v %v", stored, err)
	}
	code, replay, body := create(parent.ID, "edit-1")
	if code != 202 || replay.ID != child.ID {
		t.Fatalf("replay: %d %s", code, body)
	}
	other, err := repo.CreateSession(ctx, "other@example.test", "other", "other-token", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.Service.Create(ctx, other.ID, "hair", "", "", "不限定", "", false, true, "foreign", parent.ID); err == nil || err.Error() != "invalid_parent_consultation" {
		t.Fatalf("foreign parent accepted: %v", err)
	}
	for _, status := range []domain.Status{domain.StatusFailed, domain.StatusQueued, domain.StatusRunning} {
		if _, err = repo.DB.ExecContext(ctx, "UPDATE consultations SET status=? WHERE id=?", status, parent.ID); err != nil {
			t.Fatal(err)
		}
		code, _, body = create(parent.ID, "blocked")
		if code != 422 {
			t.Fatalf("%s parent accepted: %d %s", status, code, body)
		}
	}
	var count int
	repo.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM consultations").Scan(&count)
	if count != 2 {
		t.Fatalf("invalid submissions consumed quota: %d", count)
	}
}

func TestCrossModeWorkerUsesSignedParentResult(t *testing.T) {
	a, repo, user := apiFixture(t)
	var encoded bytes.Buffer
	png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	store := a.Store.(storage.Local)
	original, err := store.Put(t.Context(), fmt.Sprintf("uploads/%d/photo.png", user.ID), bytes.NewReader(encoded.Bytes()), int64(encoded.Len()), "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	parent := &domain.Consultation{ID: "abcdef0123456789abcdef01", UserID: user.ID, Module: "hair", PhotoURL: original, Presentation: "不限定", Status: domain.StatusSucceeded, Analysis: "发型效果", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	parent.ResultImageURL, err = store.Put(t.Context(), "result/2026/11/"+parent.ID+"/result.png", bytes.NewReader(encoded.Bytes()), int64(encoded.Len()), "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.InsertConsultation(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	requests := make(chan map[string]any, 4)
	client := coze.Client{Token: "fixture", HTTP: &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		payload := encoded.String()
		if r.Method == http.MethodPost {
			var body struct {
				Parameters map[string]any `json:"parameters"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return nil, err
			}
			requests <- body.Parameters
			payload = `{"code":0,"data":{"analysis":"完成局部编辑","image":"https://images.example.test/result.png"}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})}}
	svc := service.New(repo, map[string]string{"makeup": "studio", "accessories": "studio", "tryon": "tryon"}, client, store, "result")
	svc.IdentityModules = map[string]bool{"makeup": true, "accessories": true, "tryon": true}
	ctx, cancel := context.WithCancel(t.Context())
	svc.Start(ctx)
	t.Cleanup(func() { cancel(); svc.Wait() })
	for i, module := range []string{"makeup", "accessories", "tryon"} {
		garment := ""
		if module == "tryon" {
			garment = original
		}
		child, err := svc.Create(t.Context(), user.ID, module, "", garment, "不限定", "只调整本次目标", false, true, fmt.Sprintf("chain-%d", i), parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case params := <-requests:
			photo, _ := params["photo_url"].(string)
			key, err := store.Key(photo)
			want, _ := store.Key(parent.ResultImageURL)
			if err != nil || key != want || !strings.Contains(photo, "?") {
				t.Fatalf("worker did not sign selected parent: %s", photo)
			}
			if !strings.Contains(params["preferences"].(string), "当前选中的形象版本") {
				t.Fatal("missing preservation instruction")
			}
			identity, _ := params["identity_url"].(string)
			identityKey, identityErr := store.Key(identity)
			originalKey, _ := store.Key(original)
			if identityErr != nil || identityKey != originalKey || identityKey == key || !strings.Contains(identity, "?") {
				t.Fatal("identity must always be the signed original, never a generated parent")
			}
			if module == "tryon" && params["garment_url"] == nil {
				t.Fatal("missing garment")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("worker never called provider")
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			v, err := repo.GetByID(t.Context(), child.ID)
			if err != nil {
				t.Fatal(err)
			}
			if v.Status == domain.StatusSucceeded {
				parent = v
				break
			}
			if v.Status == domain.StatusFailed || time.Now().After(deadline) {
				t.Fatalf("chain failed: %#v", v)
			}
			time.Sleep(20 * time.Millisecond)
		}
		if parent.PhotoURL != original {
			t.Fatal("original identity photo was lost")
		}
	}
}

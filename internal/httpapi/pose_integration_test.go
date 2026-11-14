package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/service"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPoseRequiresOwnedConfirmedBaseAndBodyValidationBeforeQueue(t *testing.T) {
	a, repo, user := apiFixture(t)
	raw, err := a.Store.Put(t.Context(), fmt.Sprintf("uploads/%d/person/base/base.png", user.ID), bytes.NewReader([]byte("fixture")), 7, "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	base := &domain.PersonBase{ID: "base", BaseURL: raw, OriginalURL: raw, DisplayURL: raw, MaskURL: raw, CreatedAt: time.Now()}
	if err = repo.InsertPersonBase(t.Context(), user.ID, base); err != nil {
		t.Fatal(err)
	}
	a.Service = service.New(repo, map[string]string{"pose": "native-pose"}, coze.Client{}, a.Store, "result")
	payload := map[string]any{"module": "pose", "photo_url": raw, "presentation": "不限定", "adult_confirmed": true, "request_id": "pose-test", "studio": domain.StudioContext{BaseID: "base", Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{}}}}
	send := func() *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		return perform(a, "POST", "/v1/consultations", string(b), "fixture-token")
	}
	if w := send(); w.Code != 422 || !bytes.Contains(w.Body.Bytes(), []byte("person_base_unconfirmed")) {
		t.Fatal(w.Code, w.Body)
	}
	repo.ConfirmPersonBase(t.Context(), user.ID, "base")
	if w := send(); w.Code != 503 || !bytes.Contains(w.Body.Bytes(), []byte("body_protection_unavailable")) {
		t.Fatal(w.Code, w.Body)
	}
	fail := true
	body := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/body/validate" {
			t.Error(r.URL.Path)
		}
		if fail {
			w.Header().Set("X-Body-Error", "body_not_clear")
			w.WriteHeader(422)
		} else {
			w.WriteHeader(204)
		}
	}))
	defer body.Close()
	a.Service.BodyGuard = &images.BodyGuard{Endpoint: body.URL}
	if w := send(); w.Code != 422 || !bytes.Contains(w.Body.Bytes(), []byte("body_not_clear")) {
		t.Fatal(w.Code, w.Body)
	}
	var count int
	repo.DB.QueryRow("SELECT COUNT(*) FROM consultations").Scan(&count)
	if count != 0 {
		t.Fatal("failed preflight consumed queue")
	}
	fail = false
	first := send()
	if first.Code != 202 {
		t.Fatal(first.Code, first.Body)
	}
	var job domain.Consultation
	json.Unmarshal(first.Body.Bytes(), &job)
	repeat := send()
	var replay domain.Consultation
	json.Unmarshal(repeat.Body.Bytes(), &replay)
	if replay.ID != job.ID {
		t.Fatal("duplicate pose task")
	}
	payload["studio"] = domain.StudioContext{BaseID: "foreign", Look: domain.LookState{Version: 1}}
	if w := send(); w.Code != 422 {
		t.Fatal("foreign base accepted", w.Code)
	}
	payload["studio"] = domain.StudioContext{BaseID: "base", Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{"hair": {}}}}
	if w := send(); w.Code != 422 {
		t.Fatal("pose cannot carry style changes", w.Code)
	}
}

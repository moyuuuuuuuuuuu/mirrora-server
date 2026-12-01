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

func TestSemanticUpperEditQueuesWithoutPolygon(t *testing.T) {
	a, repo, user := apiFixture(t)
	raw, err := a.Store.Put(t.Context(), fmt.Sprintf("uploads/%d/person/base/base.png", user.ID), bytes.NewReader([]byte("fixture")), 7, "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	base := &domain.PersonBase{ID: "base", BaseURL: raw, OriginalURL: raw, DisplayURL: raw, MaskURL: raw, CreatedAt: time.Now()}
	if err = repo.InsertPersonBase(t.Context(), user.ID, base); err != nil {
		t.Fatal(err)
	}
	if err = repo.ConfirmPersonBase(t.Context(), user.ID, "base"); err != nil {
		t.Fatal(err)
	}
	validation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/face/validate" && r.URL.Path != "/body/validate" {
			t.Error("unexpected generation call", r.URL.Path)
		}
		w.WriteHeader(204)
	}))
	defer validation.Close()
	a.Service = service.New(repo, map[string]string{"outfit": "fixture"}, coze.Client{}, a.Store, "result")
	a.Service.FixedWorkflow = "fixed"
	a.Service.FaceGuard = &images.FaceGuard{Endpoint: validation.URL}
	a.Service.BodyGuard = &images.BodyGuard{Endpoint: validation.URL}
	studio := domain.StudioContext{BaseID: "base", EditScope: "upper", Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{}}}
	payload := map[string]any{"module": "outfit", "photo_url": raw, "presentation": "不限定", "adult_confirmed": true, "studio": studio}
	send := func() *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		return perform(a, "POST", "/v1/consultations", string(b), "fixture-token")
	}
	if w := send(); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	studio.EditRegion = [][2]float64{{0, 0}, {1, 1}}
	payload["studio"] = studio
	if w := send(); w.Code != 422 {
		t.Fatal("invalid explicit boundary accepted", w.Code, w.Body)
	}
	studio.EditRegion = nil
	studio.EditScope = "full"
	payload["studio"] = studio
	if w := send(); w.Code != 422 {
		t.Fatal("invalid scope accepted", w.Code, w.Body)
	}
}

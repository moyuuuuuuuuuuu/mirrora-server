package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"mirror/server/internal/domain"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPersonUploadStoresProcessedImageAndFailsClosed(t *testing.T) {
	a, repo, _ := apiFixture(t)
	var raw, cutout bytes.Buffer
	png.Encode(&raw, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.Set(4, 4, color.NRGBA{R: 170, A: 255})
	png.Encode(&cutout, img)
	upload := func(rotation string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		f, _ := m.CreateFormFile("file", "photo.png")
		f.Write(raw.Bytes())
		m.WriteField("kind", "person")
		m.WriteField("rotation", rotation)
		m.Close()
		r := httptest.NewRequest("POST", "/v1/assets", &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Authorization", "Bearer fixture-token")
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	if w := upload("0"); w.Code != 503 {
		t.Fatal("missing processor accepted", w.Code)
	}
	a.PersonCutout = func(_ context.Context, in []byte) ([]byte, error) {
		if !bytes.Equal(in, raw.Bytes()) {
			t.Fatal("input changed")
		}
		return cutout.Bytes(), nil
	}
	if w := upload("NaN"); w.Code != 422 {
		t.Fatal("invalid correction accepted", w.Code)
	}
	w := upload("0")
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	var asset map[string]string
	json.Unmarshal(w.Body.Bytes(), &asset)
	result := perform(a, "GET", asset["url"], "", "")
	if result.Code != 200 || !bytes.Equal(result.Body.Bytes(), cutout.Bytes()) {
		t.Fatal("raw image stored instead of cutout")
	}
	var bundle struct {
		Base domain.PersonBase `json:"person_base"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	b := bundle.Base
	if b.Confirmed || b.ID == "" {
		t.Fatal("upload must await confirmation")
	}
	original := perform(a, "GET", b.OriginalURL, "", "")
	if original.Code != 200 || !bytes.Equal(original.Body.Bytes(), raw.Bytes()) {
		t.Fatal("original was not preserved")
	}
	seen := map[string]bool{}
	for _, u := range []string{b.OriginalURL, b.BaseURL, b.DisplayURL, b.MaskURL} {
		if seen[u] {
			t.Fatal("assets not separated")
		}
		seen[u] = true
		if perform(a, "GET", u, "", "").Code != 200 {
			t.Fatal("asset unreadable")
		}
	}
	repo.CreateSession(t.Context(), "other-base@example.test", "other", "other-base", time.Now().Add(time.Hour))
	for _, endpoint := range []string{"", "/confirm", "/prepare"} {
		method := "POST"
		if endpoint == "" {
			method = "GET"
		}
		if perform(a, method, "/v1/person-bases/"+b.ID+endpoint, `{}`, "other-base").Code != 404 {
			t.Fatal("foreign base accessible")
		}
	}
	payload := map[string]any{"module": "hair", "photo_url": b.BaseURL, "presentation": "不限定", "adult_confirmed": true, "request_id": "studio-test", "studio": domain.StudioContext{BaseID: b.ID, Look: domain.LookState{Version: 1, Slots: map[string]domain.LookSlot{"hair": {Items: []domain.LookItem{{ID: "natural", Name: "自然发型"}}, Refinements: []string{"保留长度"}}}}}}
	send := func() *httptest.ResponseRecorder {
		data, _ := json.Marshal(payload)
		return perform(a, "POST", "/v1/consultations", string(data), "fixture-token")
	}
	if response := send(); response.Code != 422 || !bytes.Contains(response.Body.Bytes(), []byte("person_base_unconfirmed")) {
		t.Fatal("unconfirmed generation accepted", response.Code, response.Body)
	}
	if perform(a, "POST", "/v1/person-bases/"+b.ID+"/confirm", `{}`, "fixture-token").Code != 200 {
		t.Fatal("confirmation failed")
	}
	first := send()
	if first.Code != 202 {
		t.Fatal(first.Code, first.Body)
	}
	var task domain.Consultation
	json.Unmarshal(first.Body.Bytes(), &task)
	retry := send()
	var repeated domain.Consultation
	json.Unmarshal(retry.Body.Bytes(), &repeated)
	if repeated.ID != task.ID {
		t.Fatal("duplicate task")
	}
	history := perform(a, "GET", "/v1/consultations/"+task.ID, "", "fixture-token")
	var restored domain.Consultation
	json.Unmarshal(history.Body.Bytes(), &restored)
	if restored.Studio == nil || restored.Studio.Look.Slots["hair"].Refinements[0] != "保留长度" {
		t.Fatal("look snapshot missing")
	}
	delete(payload, "studio")
	if response := send(); response.Code != 422 || !bytes.Contains(response.Body.Bytes(), []byte("person_base_required")) {
		t.Fatal("confirmation bypass accepted")
	}
	reprepared := perform(a, "POST", "/v1/person-bases/"+b.ID+"/prepare", `{"rotation":3,"perspective":0,"auto_correct":true}`, "fixture-token")
	if reprepared.Code != 201 {
		t.Fatal(reprepared.Code, reprepared.Body)
	}
	json.Unmarshal(reprepared.Body.Bytes(), &bundle)
	if bundle.Base.ID == b.ID || bundle.Base.Confirmed {
		t.Fatal("reprepare overwrote confirmed base")
	}
	a.PersonCutout = func(context.Context, []byte) ([]byte, error) { return nil, fmt.Errorf("person_cutout_failed") }
	if w := upload("0"); w.Code != 503 {
		t.Fatal("failed cutout fell back to raw image", w.Code)
	}
}

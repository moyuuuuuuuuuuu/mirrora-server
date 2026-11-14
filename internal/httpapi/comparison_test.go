package httpapi

import (
	"bytes"
	"image"
	"image/png"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestComparisonOwnershipAndTransientOutput(t *testing.T) {
	a, repo, u := apiFixture(t)
	var raw bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 80, 120))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	png.Encode(&raw, img)
	url, err := a.Store.Put(t.Context(), "uploads/compare.png", bytes.NewReader(raw.Bytes()), int64(raw.Len()), "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	item := &domain.Consultation{ID: "3334567890abcdef12345678", UserID: u.ID, Module: "outfit", Status: domain.StatusSucceeded, PhotoURL: url, ResultImageURL: url, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err = repo.InsertConsultation(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/face/compare" {
			t.Error(r.URL.Path)
		}
		w.Write(raw.Bytes())
	}))
	defer srv.Close()
	a.Service.FaceGuard = &images.FaceGuard{Endpoint: srv.URL}
	endpoint := "/v1/consultations/" + item.ID + "/comparison"
	if w := perform(a, "GET", endpoint, "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	_, err = repo.CreateSession(t.Context(), "other@example.test", "other", "other-token", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if w := perform(a, "GET", endpoint, "", "other-token"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if calls != 0 {
		t.Fatal("unauthorized image processing")
	}
	if w := perform(a, "GET", endpoint, "", "fixture-token"); w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Code, w.Body)
	}
	stored, err := repo.GetConsultation(t.Context(), u.ID, item.ID)
	if err != nil || stored.ResultImageURL != url {
		t.Fatal("saved result was changed", err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

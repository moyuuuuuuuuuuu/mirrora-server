package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/service"
	"mirror/server/internal/storage"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFaceProtectionAnchorsAndAdmission(t *testing.T) {
	a, repo, user := apiFixture(t)
	store := a.Store.(storage.Local)
	put := func(key, data string) string {
		t.Helper()
		raw, err := store.Put(t.Context(), key, strings.NewReader(data), int64(len(data)), "image/png", "")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	original := put(fmt.Sprintf("uploads/%d/original.png", user.ID), "original face")
	makeup := &domain.Consultation{ID: "1234567890abcdef12345678", UserID: user.ID, Module: "makeup", PhotoURL: original, Status: domain.StatusSucceeded, Analysis: "makeup", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	makeup.ResultImageURL = put("result/2026/11/"+makeup.ID+"/result.png", "intentional makeup")
	if err := repo.InsertConsultation(t.Context(), makeup); err != nil {
		t.Fatal(err)
	}
	outfit := *makeup
	outfit.ID = "2234567890abcdef12345678"
	outfit.Module = "outfit"
	outfit.ParentConsultationID = makeup.ID
	outfit.ResultImageURL = put("result/2026/11/"+outfit.ID+"/result.png", "regenerated clothing face")
	if err := repo.InsertConsultation(t.Context(), &outfit); err != nil {
		t.Fatal(err)
	}
	var inputs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		inputs = append(inputs, string(b))
		w.Header().Set("X-Face-Error", "face_not_clear")
		w.WriteHeader(422)
	}))
	defer server.Close()
	a.Service = service.New(repo, map[string]string{"outfit": "fixture"}, coze.Client{}, store, "result")
	a.Service.FaceGuard = &images.FaceGuard{Endpoint: server.URL}
	for _, parent := range []string{"", outfit.ID} {
		_, err := a.Service.Create(t.Context(), user.ID, "outfit", original, "", "不限定", "换外套", false, true, "", parent)
		if err == nil || err.Error() != "face_not_clear" {
			t.Fatal("unsafe face admitted", err)
		}
	}
	if len(inputs) != 2 || inputs[0] != "original face" || inputs[1] != "intentional makeup" {
		t.Fatal("wrong face anchor", inputs)
	}
	var count int
	repo.DB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM consultations").Scan(&count)
	if count != 2 {
		t.Fatal("failed face validation reserved a task", count)
	}
}

func TestFaceProtectionFailureNeverPublishesGeneratedFace(t *testing.T) {
	a, repo, user := apiFixture(t)
	store := a.Store.(storage.Local)
	var imageData bytes.Buffer
	png.Encode(&imageData, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	original, err := store.Put(t.Context(), fmt.Sprintf("uploads/%d/original.png", user.ID), bytes.NewReader(imageData.Bytes()), int64(imageData.Len()), "image/png", "")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/face/validate" {
			w.WriteHeader(204)
			return
		}
		w.Header().Set("X-Face-Error", "face_pose_changed")
		w.WriteHeader(422)
	}))
	defer server.Close()
	client := coze.Client{Token: "fixture", HTTP: &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		body := imageData.String()
		if r.Method == "POST" {
			body = `{"code":0,"data":{"analysis":"outfit","image":"https://images.example.test/result.png"}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}}
	svc := service.New(repo, map[string]string{"outfit": "fixture"}, client, store, "result")
	svc.FaceGuard = &images.FaceGuard{Endpoint: server.URL}
	ctx, cancel := context.WithCancel(t.Context())
	svc.Start(ctx)
	defer func() { cancel(); svc.Wait() }()
	item, err := svc.Create(ctx, user.ID, "outfit", original, "", "不限定", "换衣", false, true)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		got, e := repo.GetByID(ctx, item.ID)
		if e != nil {
			t.Fatal(e)
		}
		if got.Status == domain.StatusFailed {
			if got.ErrorCode != "face_pose_changed" || got.ResultImageURL != "" {
				t.Fatal("unsafe result exposed", got)
			}
			return
		}
		if got.Status == domain.StatusSucceeded {
			t.Fatal("unprotected generation marked successful")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("worker did not finish")
}

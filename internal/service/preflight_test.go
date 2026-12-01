package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

type workflowTransport func(*http.Request) (*http.Response, error)

func TestFixedIdentityRequiresConfirmedBaseAndFaceGuard(t *testing.T) {
	s, item, _ := preflightFixture(t, "outfit", 1, 1)
	s.FixedWorkflow = "fixed-fixture"
	if err := s.preflight(t.Context(), item); err == nil || err.Error() != "person_base_required" {
		t.Fatal("legacy bypass", err)
	}
	item.Studio = &domain.StudioContext{BaseID: "base"}
	if err := s.preflight(t.Context(), item); err == nil || err.Error() != "face_protection_unavailable" {
		t.Fatal("unprotected generation", err)
	}
}

func (f workflowTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFirstGenerationSignsOriginalAsIdentity(t *testing.T) {
	s, item, _ := preflightFixture(t, "outfit", 1, 1)
	s.NativeFixedFiles = true // Legacy workflows still receive signed URL inputs.
	s.IdentityModules = map[string]bool{"outfit": true}
	s.coze.HTTP = &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
		var request struct {
			Parameters map[string]any `json:"parameters"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		photo, _ := request.Parameters["photo_url"].(string)
		identity, _ := request.Parameters["identity_url"].(string)
		store := s.store.(storage.PrivateStore)
		photoKey, _ := store.Key(photo)
		identityKey, _ := store.Key(identity)
		if identityKey != photoKey || identityKey == "" || !strings.Contains(identity, "?") {
			t.Fatal("first generation must sign the original for both roles")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"analysis":"ok","image":"https://images.test/result.png"}}`))}, nil
	})}
	if _, err := s.executeWorkflow(t.Context(), item); err != nil {
		t.Fatal(err)
	}
}

func preflightFixture(t *testing.T, module string, personSize, garmentSize int64) (*Service, *domain.Consultation, *int) {
	t.Helper()
	store := storage.Local{Dir: t.TempDir(), PublicBase: "https://images.test", SigningKey: []byte(strings.Repeat("x", 32))}
	item := &domain.Consultation{UserID: 12, Module: module, Presentation: "不限定"}
	for i, size := range []int64{personSize, garmentSize} {
		key := fmt.Sprintf("uploads/12/reference-%d.jpg", i)
		filename := filepath.Join(store.Dir, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(filename), 0750); err != nil {
			t.Fatal(err)
		}
		if size >= 0 {
			f, err := os.Create(filename)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Truncate(size); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		if i == 0 {
			item.PhotoURL = store.Canonical(key)
		} else {
			item.GarmentURL = store.Canonical(key)
		}
	}
	calls := new(int)
	client := coze.Client{Token: "fixture-token", HTTP: &http.Client{Transport: workflowTransport(func(r *http.Request) (*http.Response, error) {
		*calls++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"analysis":"advice","image":"https://images.test/result.jpg"}}`))}, nil
	})}}
	return New(nil, map[string]string{"hair": "hair", "skin": "skin", "outfit": "outfit", "makeup": "makeup", "tryon": "tryon"}, client, store, "result"), item, calls
}

func TestPreflightPreventsInvalidInputsFromReachingCoze(t *testing.T) {
	for _, tc := range []struct {
		name, module   string
		photo, garment int64
		code           string
	}{
		{"oversized portrait", "hair", coze.MaxResourceBytes + 1, 1, "coze_photo_too_large"},
		{"oversized try-on portrait", "tryon", coze.MaxResourceBytes + 1, 1, "coze_photo_too_large"},
		{"oversized garment", "tryon", 1, coze.MaxResourceBytes + 1, "coze_garment_too_large"},
		{"missing asset", "skin", -1, 1, "asset_unavailable"},
		{"empty asset", "outfit", 0, 1, "asset_unavailable"},
		{"unknown module", "unknown", 1, 1, "workflow_not_configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, item, calls := preflightFixture(t, tc.module, tc.photo, tc.garment)
			_, err := s.executeWorkflow(t.Context(), item)
			if err == nil || err.Error() != tc.code {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
			if *calls != 0 {
				t.Fatal("invalid input reached Coze")
			}
		})
	}
}

func TestPreflightAllowsBoundaryPerFileAndAllAdvisorContracts(t *testing.T) {
	for _, module := range []string{"hair", "skin", "outfit", "makeup", "tryon"} {
		t.Run(module, func(t *testing.T) {
			s, item, calls := preflightFixture(t, module, coze.MaxResourceBytes, coze.MaxResourceBytes)
			if _, err := s.executeWorkflow(t.Context(), item); err != nil {
				t.Fatal(err)
			}
			if *calls != 1 {
				t.Fatal("expected one workflow execution")
			}
		})
	}
}

func TestPreflightChecksParametersOwnershipAndSizeBeforeQuotaReservation(t *testing.T) {
	s, item, calls := preflightFixture(t, "hair", coze.MaxResourceBytes+1, 1)
	_, err := s.Create(context.Background(), item.UserID, item.Module, item.PhotoURL, "", item.Presentation, "", false, true)
	if err == nil || err.Error() != "coze_photo_too_large" {
		t.Fatalf("oversized input must be rejected before SQL reservation: %v", err)
	}
	item.Presentation = "invalid"
	if _, err := s.executeWorkflow(t.Context(), item); err == nil || err.Error() != "invalid_presentation" {
		t.Fatalf("presentation: %v", err)
	}
	item.Presentation = "男"
	item.Preferences = strings.Repeat("x", 8001)
	if _, err := s.executeWorkflow(t.Context(), item); err == nil || err.Error() != "invalid_preferences" {
		t.Fatalf("preferences: %v", err)
	}
	item.Preferences = ""
	item.UserID = 13
	if _, err := s.executeWorkflow(t.Context(), item); err == nil || err.Error() != "invalid_photo" {
		t.Fatalf("ownership: %v", err)
	}
	if *calls != 0 {
		t.Fatal("rejected inputs reached Coze")
	}
}

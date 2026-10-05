package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBOSSizeReadsAuthenticatedMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.Header.Get("Authorization") == "" {
			t.Errorf("expected authenticated HEAD")
		}
		w.Header().Set("Content-Length", "5242881")
	}))
	defer server.Close()
	store, err := NewBOS("fixture-ak", "fixture-sk", server.URL, "fixture", "https://fixture.bj.bcebos.com")
	if err != nil {
		t.Fatal(err)
	}
	store.Client.BosContext.PathStyleEnable = true
	size, err := store.Size(t.Context(), store.Canonical("uploads/12/photo.png"))
	if err != nil || size != 5242881 {
		t.Fatalf("metadata size: %d %v", size, err)
	}
}

func TestLocalSignaturesAndOwnershipPaths(t *testing.T) {
	store := Local{PublicBase: "http://localhost:8080", SigningKey: []byte(strings.Repeat("x", 32))}
	key := "uploads/12/2026/10/photo.png"
	raw, err := store.Sign(context.Background(), store.Canonical(key), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if !store.Verify(key, u.Query()) {
		t.Fatal("valid signature rejected")
	}
	if store.Verify("uploads/13/2026/10/photo.png", u.Query()) {
		t.Fatal("signature usable for another user")
	}
	if store.Verify(key, url.Values{}) {
		t.Fatal("unsigned access accepted")
	}
	for _, raw := range []string{"http://attacker.test/assets/" + key, "http://localhost:8080/assets/uploads/12/../13/p.png", "http://localhost:8080/assets/static/public.png", "http://localhost:8080/assets/uploads/12/%2e%2e/13/p.png"} {
		if _, err := store.Key(raw); err == nil {
			t.Errorf("untrusted source accepted: %s", raw)
		}
	}
}
func TestBOSSignUsesHTTPSAndRejectsForeignOrigins(t *testing.T) {
	store, err := NewBOS("fixture-ak", "fixture-sk", "https://bj.bcebos.com", "fixture", "https://fixture.bj.bcebos.com")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := store.Sign(context.Background(), store.Canonical("uploads/12/photo.png"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if u.Scheme != "https" || u.Query().Get("authorization") == "" {
		t.Fatal("missing HTTPS or signature")
	}
	key, err := store.Key(raw)
	if err != nil || key != "uploads/12/photo.png" {
		t.Fatalf("round trip: %q %v", key, err)
	}
	if _, err := store.Key("https://attacker.test/uploads/12/photo.png"); err == nil {
		t.Fatal("foreign source accepted")
	}
}

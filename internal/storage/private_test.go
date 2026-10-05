package storage

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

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

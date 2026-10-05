package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIPTrustsOnlyConfiguredProxy(t *testing.T) {
	a := API{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("172.18.0.0/24")}}
	r := httptest.NewRequest("POST", "http://example.test", nil)
	r.Header.Set("X-Real-IP", "203.0.113.9")
	r.RemoteAddr = "198.51.100.7:123"
	if a.clientIP(r) != "198.51.100.7" {
		t.Fatal("untrusted spoofed header accepted")
	}
	r.RemoteAddr = "172.18.0.2:123"
	if a.clientIP(r) != "203.0.113.9" {
		t.Fatal("trusted forwarded address ignored")
	}
	r.Header.Set("X-Real-IP", "invalid")
	if a.clientIP(r) != "172.18.0.2" {
		t.Fatal("invalid forwarded address accepted")
	}
}
func TestEmailLengthBeforeParsing(t *testing.T) {
	if _, err := normalizeEmail(strings.Repeat("x", 8000) + "@example.test"); err == nil {
		t.Fatal("long email accepted")
	}
}

package safehttp

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"testing"
)

func TestRejectPrivateAndNonHTTPS(t *testing.T) {
	for _, raw := range []string{"http://example.com/a", "https://127.0.0.1/a", "https://[::1]/", "https://[::ffff:192.168.1.1]/", "https://100.64.0.1/", "https://169.254.169.254/", "https://192.168.1.1/", "https://example.com:8080/", "https://user:pass@example.com/"} {
		u, _ := url.Parse(raw)
		if Validate(u) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !PublicIP(netip.MustParseAddr(raw)) {
			t.Errorf("rejected public IP %s", raw)
		}
	}
	if _, err := dial(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", "443")); err == nil {
		t.Fatal("private dial accepted")
	}
}
func TestRedirectAndProxyCannotBypassChecks(t *testing.T) {
	c := Client(&http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}})
	for _, raw := range []string{"http://example.com/image", "https://192.168.1.1/image"} {
		u, _ := url.Parse(raw)
		if c.CheckRedirect(&http.Request{URL: u}, nil) == nil {
			t.Fatal("unsafe redirect accepted")
		}
	}
	transport := c.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.DialContext == nil {
		t.Fatal("unvalidated proxy/dial")
	}
}

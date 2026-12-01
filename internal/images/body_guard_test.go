package images

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBodyFailureKeepsCodeAndPrivateReport(t *testing.T) {
	report := `{"version":1,"joints":[{"index":26,"source_patch_exact":true}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Body-Error", "body_proportions_changed")
		w.WriteHeader(422)
		w.Write([]byte(report))
	}))
	defer server.Close()
	g := BodyGuard{Endpoint: server.URL}
	for _, payload := range []string{report, `not json`, strings.Repeat("x", (64<<10)+1)} {
		report = payload
		err := g.Check(t.Context(), []byte("original"), []byte("result"), false)
		if err == nil || err.Error() != "body_proportions_changed" {
			t.Fatal("failure changed", err)
		}
		var detail *BodyCheckError
		valid := strings.HasPrefix(payload, `{"version"`)
		if errors.As(err, &detail) != valid {
			t.Fatal("invalid report handling")
		}
	}
}

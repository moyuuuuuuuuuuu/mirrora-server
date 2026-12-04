package mailgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayRetryPreservesMessageAndKey(t *testing.T) {
	token := strings.Repeat("a", 43)
	var keys, bodies []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect gateway request")
		}
		body, _ := io.ReadAll(r.Body)
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		bodies = append(bodies, string(body))
		if len(keys) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"id":"accepted-message"}`)
	}))
	defer server.Close()
	client := Client{Endpoint: server.URL + "/v1/send", Token: token, HTTPClient: server.Client()}
	if err := client.Send(context.Background(), "test@example.com", "验证码", "test-only-code", ""); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] || bodies[0] != bodies[1] {
		t.Fatal("retry changed the logical message")
	}
	var message map[string]string
	if json.Unmarshal([]byte(bodies[0]), &message) != nil || message["to"] != "test@example.com" || message["text"] != "test-only-code" || message["from"] != "" {
		t.Fatal("incorrect gateway payload")
	}
}

func TestGatewayRejectsFailureAndDoesNotExposeResponse(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusTemporaryRedirect, http.StatusAccepted} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Location", "/unexpected-redirect")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":"do-not-expose-code-or-token"}`)
			}))
			defer server.Close()
			client := Client{Endpoint: server.URL, Token: strings.Repeat("b", 43), HTTPClient: server.Client()}
			err := client.Send(context.Background(), "test@example.com", "Test", "Test body", "notice_123")
			if err == nil || strings.Contains(err.Error(), "do-not-expose") || calls != 1 {
				t.Fatalf("unexpected error handling or redirect/retry: calls=%d", calls)
			}
		})
	}
}

func TestGatewayConfigurationRequiresHTTPSAndValidCredential(t *testing.T) {
	for _, endpoint := range []string{"http://example.com/v1/send", "https://user:password@example.com/v1/send", "https://example.com/v1/send?token=secret", "https://example.com/v1/send#secret", ""} {
		if (Client{Endpoint: endpoint, Token: strings.Repeat("c", 43)}).Validate() == nil {
			t.Fatal("accepted unsafe gateway configuration")
		}
	}
	if (Client{Endpoint: "https://example.com/v1/send", Token: "invalid\r\ncredential"}).Validate() == nil {
		t.Fatal("accepted invalid credential")
	}
}

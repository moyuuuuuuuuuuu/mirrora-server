package mailgateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// Client talks only to the configured HTTPS mail gateway. It never follows redirects.
type Client struct {
	Endpoint, Token string
	HTTPClient      *http.Client
}

func (c Client) Validate() error {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("MAIL_GATEWAY_URL must be an HTTPS endpoint without credentials or query parameters")
	}
	if !tokenPattern.MatchString(c.Token) {
		return fmt.Errorf("MAIL_PROJECT_TOKEN is missing or invalid")
	}
	return nil
}

// Send accepts an optional stable logical-message key. Retries reuse the exact body and key.
func (c Client) Send(ctx context.Context, recipient, subject, text, key string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	address, err := mail.ParseAddress(recipient)
	if err != nil || address.Address != recipient || strings.ContainsAny(recipient, "\r\n") || strings.TrimSpace(subject) == "" || len(subject) > 255 || strings.ContainsAny(subject, "\r\n") || strings.TrimSpace(text) == "" || len(text) > 100000 {
		return fmt.Errorf("invalid mail gateway message")
	}
	if key == "" {
		var random [16]byte
		if _, err = rand.Read(random[:]); err != nil {
			return fmt.Errorf("mail message ID generation failed")
		}
		key = "mail_" + hex.EncodeToString(random[:])
	}
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("invalid mail message ID")
	}
	body, err := json.Marshal(struct {
		To      string `json:"to"`
		Subject string `json:"subject"`
		Text    string `json:"text"`
	}{recipient, subject, text})
	if err != nil {
		return fmt.Errorf("mail message encoding failed")
	}
	client := http.Client{Timeout: 10 * time.Second}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
		if client.Timeout <= 0 || client.Timeout > 10*time.Second {
			client.Timeout = 10 * time.Second
		}
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("mail gateway request creation failed")
		}
		request.Header.Set("Authorization", "Bearer "+c.Token)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json")
		request.Header.Set("Idempotency-Key", key)
		response, err := client.Do(request)
		if err != nil {
			if attempt == 0 && ctx.Err() == nil {
				continue
			}
			return fmt.Errorf("mail gateway connection failed")
		}
		payload, readErr := io.ReadAll(io.LimitReader(response.Body, 4097))
		_ = response.Body.Close()
		if response.StatusCode >= 500 && attempt == 0 && ctx.Err() == nil {
			continue
		}
		if response.StatusCode != http.StatusAccepted {
			return fmt.Errorf("mail gateway rejected message (HTTP %d)", response.StatusCode)
		}
		var accepted struct {
			ID string `json:"id"`
		}
		if readErr != nil || len(payload) > 4096 || json.Unmarshal(payload, &accepted) != nil || strings.TrimSpace(accepted.ID) == "" {
			return fmt.Errorf("mail gateway did not confirm message acceptance")
		}
		return nil
	}
	return fmt.Errorf("mail gateway request failed")
}

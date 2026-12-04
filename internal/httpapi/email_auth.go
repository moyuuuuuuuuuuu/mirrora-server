package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"mirror/server/internal/database"
	"mirror/server/internal/mailgateway"
)

type EmailAuth struct {
	Repo                                 *database.Store
	Host, Port, Username, Password, From string
	Gateway                              *mailgateway.Client
}

func NewEmailAuth(repo *database.Store, host, port, username, password, from string) *EmailAuth {
	return &EmailAuth{Repo: repo, Host: host, Port: port, Username: username, Password: password, From: from}
}
func normalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) > 254 {
		return "", fmt.Errorf("invalid_email")
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 {
		return "", fmt.Errorf("invalid_email")
	}
	return value, nil
}
func (a *EmailAuth) Send(ctx context.Context, email, ip string) error {
	if a.Gateway == nil && (a.Host == "" || a.Port == "" || a.Username == "" || a.Password == "" || a.From == "") {
		return fmt.Errorf("email_auth_not_configured")
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	var bytes [3]byte
	if _, err = rand.Read(bytes[:]); err != nil {
		return fmt.Errorf("code_generation_failed")
	}
	code := fmt.Sprintf("%06d", (int(bytes[0])<<16|int(bytes[1])<<8|int(bytes[2]))%1000000)
	now := time.Now().UTC()
	hash := sha256.Sum256([]byte(code))
	if err = a.Repo.SaveEmailCode(ctx, email, hash, now.Add(10*time.Minute), now, ip); err != nil {
		return err
	}
	subject := "Mirror verification code"
	text := "Your verification code is " + code + ". It expires in 10 minutes.\r\n"
	if a.Gateway != nil {
		err = a.Gateway.Send(ctx, email, subject, text, "")
	} else {
		body := []byte("From: " + a.From + "\r\nTo: " + email + "\r\nSubject: " + subject + "\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + text)
		err = a.sendMail(ctx, email, body)
	}
	if err != nil {
		log.Printf("Email send failed: %v", err)
		a.Repo.DeleteEmailCode(ctx, email)
		return fmt.Errorf("email_send_failed")
	}
	return nil
}
func (a *EmailAuth) sendMail(ctx context.Context, recipient string, body []byte) error {
	auth := smtp.PlainAuth("", a.Username, a.Password, a.Host)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	tlsConfig := &tls.Config{ServerName: a.Host, MinVersion: tls.VersionTLS12}
	if a.Port == "465" {
		d := tls.Dialer{NetDialer: &dialer, Config: tlsConfig}
		conn, err = d.DialContext(ctx, "tcp", net.JoinHostPort(a.Host, a.Port))
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", net.JoinHostPort(a.Host, a.Port))
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	client, err := smtp.NewClient(conn, a.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if a.Port != "465" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("SMTP server requires TLS")
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if err = client.Auth(auth); err != nil {
		return err
	}
	if err = client.Mail(a.From); err != nil {
		return err
	}
	if err = client.Rcpt(recipient); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = writer.Write(body); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}
func (a *EmailAuth) Verify(ctx context.Context, email, code string) (map[string]string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err = a.Repo.ConsumeEmailCode(ctx, email, strings.TrimSpace(code)); err != nil {
		return nil, err
	}
	var tokenBytes [32]byte
	if _, err = rand.Read(tokenBytes[:]); err != nil {
		return nil, fmt.Errorf("token_generation_failed")
	}
	nickname := strings.Split(email, "@")[0]
	token := hex.EncodeToString(tokenBytes[:])
	user, err := a.Repo.CreateSession(ctx, email, nickname, token, time.Now().UTC().Add(30*24*time.Hour))
	if err != nil {
		return nil, err
	}
	return loginResult(token, user), nil
}

func (a *EmailAuth) PasswordLogin(ctx context.Context, email, password string) (map[string]string, error) {
	email, err := normalizeEmail(email)
	if err != nil || len(password) < 8 || len(password) > 72 {
		return nil, fmt.Errorf("invalid_credentials")
	}
	user, passwordHash, err := a.Repo.GetUserPassword(ctx, email)
	if err != nil || len(passwordHash) == 0 || bcrypt.CompareHashAndPassword(passwordHash, []byte(password)) != nil {
		return nil, fmt.Errorf("invalid_credentials")
	}
	var tokenBytes [32]byte
	if _, err = rand.Read(tokenBytes[:]); err != nil {
		return nil, fmt.Errorf("token_generation_failed")
	}
	token := hex.EncodeToString(tokenBytes[:])
	if err = a.Repo.CreateUserSession(ctx, user.ID, token, time.Now().UTC().Add(30*24*time.Hour), passwordHash); err != nil {
		return nil, err
	}
	return loginResult(token, user), nil
}

func (a *EmailAuth) SetPassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	if len(newPassword) < 8 || len(newPassword) > 72 {
		return fmt.Errorf("invalid_password")
	}
	passwordHash, err := a.Repo.GetPasswordHash(ctx, userID)
	if err != nil {
		return err
	}
	if len(passwordHash) > 0 && bcrypt.CompareHashAndPassword(passwordHash, []byte(currentPassword)) != nil {
		return fmt.Errorf("invalid_current_password")
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return a.Repo.SetPasswordHash(ctx, userID, newHash, passwordHash)
}

func loginResult(token string, user *database.User) map[string]string {
	return map[string]string{"token": token, "email": user.Email, "nickname": user.Nickname, "avatar": user.AvatarURL}
}
func (a *EmailAuth) Authenticate(ctx context.Context, header string) (int64, bool) {
	if a == nil || !strings.HasPrefix(header, "Bearer ") {
		return 0, false
	}
	return a.Repo.Authenticate(ctx, strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
}

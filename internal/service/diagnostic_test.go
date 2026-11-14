package service

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"mirror/server/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestDiagnosticRetainsRawOnFailureOnlyForAllowlistedUser(t *testing.T) {
	s := &Service{DiagnosticDir: t.TempDir(), DiagnosticUserID: 8}
	item := &domain.Consultation{ID: "0123456789abcdef01234567", UserID: 8}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	raw := buf.Bytes()
	out, err := s.diagnosticStage(item, "raw", nil)(t.Context(), raw)
	if err != nil || !bytes.Equal(raw, out) {
		t.Fatal(err)
	}
	_, err = s.diagnosticStage(item, "body", func(context.Context, []byte) ([]byte, error) { return nil, fmt.Errorf("body_proportions_changed") })(t.Context(), raw)
	if err == nil {
		t.Fatal("failure swallowed")
	}
	saved, err := os.ReadFile(filepath.Join(s.DiagnosticDir, item.ID, "raw.png"))
	if err != nil || !bytes.Equal(saved, raw) {
		t.Fatal("raw lost", err)
	}
	if _, err = os.Stat(filepath.Join(s.DiagnosticDir, item.ID, "failure.json")); err != nil {
		t.Fatal(err)
	}
	item.UserID = 9
	item.ID = "1123456789abcdef01234567"
	if s.diagnosticStage(item, "raw", nil) != nil {
		t.Fatal("unrelated user retained")
	}
}

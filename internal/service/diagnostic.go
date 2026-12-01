package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"os"
	"path/filepath"
	"regexp"
)

var diagnosticID = regexp.MustCompile(`^[a-f0-9]{24}$`)

// Explicitly allowlisted local test account only; never exposes artifacts via API
// or falls back to retaining all users' photos. Disabled unless both are set.
func (s *Service) diagnosticStage(item *domain.Consultation, stage string, next images.Processor) images.Processor {
	if s.DiagnosticDir == "" || s.DiagnosticUserID <= 0 || item.UserID != s.DiagnosticUserID {
		return next
	}
	return func(ctx context.Context, data []byte) ([]byte, error) {
		if !diagnosticID.MatchString(item.ID) {
			return nil, fmt.Errorf("diagnostic_invalid_id")
		}
		dir := filepath.Join(s.DiagnosticDir, item.ID)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("diagnostic_storage_failed")
		}
		output := data
		var err error
		if next != nil {
			output, err = next(ctx, data)
		}
		if err != nil {
			var bodyError *images.BodyCheckError
			if errors.As(err, &bodyError) && json.Valid(bodyError.Report) {
				if e := os.WriteFile(filepath.Join(dir, "body-report.json"), bodyError.Report, 0600); e != nil {
					return nil, fmt.Errorf("diagnostic_storage_failed")
				}
			}
			meta, _ := json.Marshal(map[string]string{"stage": stage, "error": err.Error()})
			if e := os.WriteFile(filepath.Join(dir, "failure.json"), meta, 0600); e != nil {
				return nil, fmt.Errorf("diagnostic_storage_failed")
			}
			return nil, err
		}
		_, ext, e := images.Validate(output)
		if e != nil {
			return nil, e
		}
		if e = os.WriteFile(filepath.Join(dir, stage+"."+ext), output, 0600); e != nil {
			return nil, fmt.Errorf("diagnostic_storage_failed")
		}
		return output, nil
	}
}

package service

import (
	"context"

	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

// The confirmed transparent DisplayURL supplies the same original coordinates
// and visible outline as bodyProcessor. The opaque PhotoURL has no silhouette.
// Never derive a guide from a generated parent or use the reposing endpoint.
func (s *Service) fixedPoseReference(ctx context.Context, item *domain.Consultation) (string, error) {
	base, err := s.repo.GetPersonBase(ctx, item.UserID, item.Studio.BaseID)
	if err != nil || !base.Confirmed || base.BaseURL != item.PhotoURL {
		return "", invalidInput("invalid_studio_state")
	}
	source, err := storage.ReadPrivate(ctx, s.store, base.DisplayURL)
	if err != nil {
		return "", invalidInput("asset_unavailable")
	}
	return s.uploadFixedPoseReference(ctx, item, source)
}

func (s *Service) uploadFixedPoseReference(ctx context.Context, item *domain.Consultation, source []byte) (string, error) {
	if s.BodyGuard == nil {
		return "", invalidInput("body_protection_unavailable")
	}
	guide, err := s.BodyGuard.FixedGuide(ctx, source)
	if err != nil {
		return "", err
	}
	if err = s.diagnosticRecord(item, "input-pose.png", guide); err != nil {
		return "", err
	}
	file, err := s.coze.UploadImage(ctx, guide)
	if err != nil {
		return "", err
	}
	if err = s.diagnosticRecord(item, "upload-pose.txt", []byte(file.Diagnostic)); err != nil {
		return "", err
	}
	return coze.FileInput(file.ID), nil
}

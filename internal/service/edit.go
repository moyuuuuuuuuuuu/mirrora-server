package service

import (
	"context"
	"strings"

	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

// A result is usable only through its successful, user-owned database record.
// Never authorize an arbitrary result URL supplied by the client.
func (s *Service) editParent(ctx context.Context, userID int64, id string) (*domain.Consultation, error) {
	if len(id) != 24 || strings.Trim(id, "0123456789abcdef") != "" || s.repo == nil {
		return nil, invalidInput("invalid_parent_consultation")
	}
	parent, err := s.repo.GetConsultation(ctx, userID, id)
	if err != nil || parent == nil || parent.Status != domain.StatusSucceeded || domain.ResultFailure(parent.Analysis, parent.ResultImageURL) != "" {
		return nil, invalidInput("invalid_parent_consultation")
	}
	store, ok := s.store.(storage.PrivateStore)
	if !ok {
		return nil, invalidInput("asset_unavailable")
	}
	key, err := store.Key(parent.ResultImageURL)
	parts := strings.Split(key, "/")
	if err != nil || len(parts) != 5 || parts[0] != s.resultPrefix || parts[3] != parent.ID {
		return nil, invalidInput("invalid_parent_consultation")
	}
	parent.ResultImageURL = store.Canonical(key)
	return parent, nil
}

func (s *Service) inputPhoto(ctx context.Context, item *domain.Consultation) (string, error) {
	if s.fixedBase(item) || item.Module == "pose" {
		return s.ownedUpload(item.UserID, item.PhotoURL, "uploads")
	}
	if item.ParentConsultationID == "" {
		return s.ownedUpload(item.UserID, item.PhotoURL, "uploads")
	}
	parent, err := s.editParent(ctx, item.UserID, item.ParentConsultationID)
	if err != nil {
		return "", err
	}
	if parent.PhotoURL != item.PhotoURL {
		return "", invalidInput("invalid_parent_consultation")
	}
	return parent.ResultImageURL, nil
}

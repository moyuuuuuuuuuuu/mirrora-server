package service

import (
	"bytes"
	"context"
	"fmt"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
	"time"
)

func bodyProtected(item *domain.Consultation) bool {
	return item.Studio != nil && (item.Module == "tryon" || item.Module == "outfit" || item.Module == "accessories" || item.Module == "pose")
}
func (s *Service) bodyProcessor(item *domain.Consultation) images.Processor {
	if !bodyProtected(item) {
		return nil
	}
	return func(ctx context.Context, result []byte) ([]byte, error) {
		if s.BodyGuard == nil {
			return nil, invalidInput("body_protection_unavailable")
		}
		// Compare the original alpha asset with the alpha result. PhotoURL is
		// the warm, opaque model-input copy; mixing those two representations
		// makes even an unchanged person produce different pose measurements.
		base, err := s.repo.GetPersonBase(ctx, item.UserID, item.Studio.BaseID)
		if err != nil {
			return nil, err
		}
		source, err := storage.ReadPrivate(ctx, s.store, base.DisplayURL)
		if err != nil {
			return nil, err
		}
		if item.Studio.EditScope == "upper" && (item.Module == "tryon" || item.Module == "outfit") {
			preserved := source
			if item.ParentConsultationID != "" {
				parent, e := s.editParent(ctx, item.UserID, item.ParentConsultationID)
				if e != nil {
					return nil, e
				}
				if parent.Studio == nil || parent.Studio.BaseID != item.Studio.BaseID {
					return nil, invalidInput("invalid_parent_consultation")
				}
				preserved, err = storage.ReadPrivate(ctx, s.store, parent.ResultImageURL)
				if err != nil {
					return nil, err
				}
			}
			err = s.BodyGuard.CheckUpperFromBase(ctx, source, preserved, result)
		} else {
			err = s.BodyGuard.Check(ctx, source, result, item.Module == "pose")
		}
		if err != nil {
			return nil, err
		}
		return result, nil
	}
}
func (s *Service) poseReference(ctx context.Context, item *domain.Consultation) (string, error) {
	source, err := storage.ReadPrivate(ctx, s.store, item.PhotoURL)
	if err != nil {
		return "", err
	}
	if s.BodyGuard == nil {
		return "", invalidInput("body_protection_unavailable")
	}
	guide, err := s.BodyGuard.Guide(ctx, source)
	if err != nil {
		return "", invalidInput(err.Error())
	}
	raw, err := s.store.Put(ctx, fmt.Sprintf("uploads/%d/person/%s/pose-guide.png", item.UserID, item.ID), bytes.NewReader(guide), int64(len(guide)), "image/png", "private, max-age=0")
	if err != nil {
		return "", err
	}
	return s.store.(storage.PrivateStore).Sign(ctx, raw, 15*time.Minute)
}
func (s *Service) savePoseCandidate(ctx context.Context, item *domain.Consultation, result string) error {
	original, err := s.repo.GetPersonBase(ctx, item.UserID, item.Studio.BaseID)
	if err != nil {
		return err
	}
	display, err := storage.ReadPrivate(ctx, s.store, result)
	if err != nil {
		return err
	}
	neutral, mask, err := images.PersonAssets(display)
	if err != nil {
		return err
	}
	candidate := &domain.PersonBase{ID: item.ID, OriginalURL: original.OriginalURL, Preparation: "pose", CreatedAt: time.Now().UTC()}
	for _, asset := range []struct {
		name   string
		data   []byte
		target *string
	}{{"base", neutral, &candidate.BaseURL}, {"display", display, &candidate.DisplayURL}, {"mask", mask, &candidate.MaskURL}} {
		*asset.target, err = s.store.Put(ctx, fmt.Sprintf("uploads/%d/person/%s/%s.png", item.UserID, item.ID, asset.name), bytes.NewReader(asset.data), int64(len(asset.data)), "image/png", "private, max-age=0")
		if err != nil {
			return err
		}
	}
	return s.repo.InsertPersonBase(ctx, item.UserID, candidate)
}

package service

import (
	"context"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

func (s *Service) regionProcessor(item *domain.Consultation) images.Processor {
	if item.Studio == nil || item.Studio.EditScope != "upper" {
		return nil
	}
	return func(ctx context.Context, result []byte) ([]byte, error) {
		if item.Module != "tryon" && item.Module != "outfit" {
			return nil, invalidInput("invalid_edit_region")
		}
		base, err := s.repo.GetPersonBase(ctx, item.UserID, item.Studio.BaseID)
		if err != nil {
			return nil, err
		}
		sourceURL := base.DisplayURL
		if item.ParentConsultationID != "" {
			parent, e := s.editParent(ctx, item.UserID, item.ParentConsultationID)
			if e != nil {
				return nil, e
			}
			if parent.Studio == nil || parent.Studio.BaseID != item.Studio.BaseID {
				return nil, invalidInput("invalid_parent_consultation")
			}
			sourceURL = parent.ResultImageURL
		}
		source, err := storage.ReadPrivate(ctx, s.store, sourceURL)
		if err != nil {
			return nil, err
		}
		if s.FaceGuard == nil {
			return nil, invalidInput("face_protection_unavailable")
		}
		reference := source
		if sourceURL != base.DisplayURL {
			reference, err = storage.ReadPrivate(ctx, s.store, base.DisplayURL)
			if err != nil {
				return nil, err
			}
		}
		garment, err := s.FaceGuard.GarmentUpperFromBase(ctx, source, reference, result)
		if err != nil {
			return nil, err
		}
		if len(item.Studio.EditRegion) == 0 {
			return garment, nil
		}
		return images.RegionComposite(source, garment, item.Studio.EditRegion)
	}
}

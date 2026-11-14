package service

import (
	"context"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

func (s *Service) regionProcessor(item *domain.Consultation) images.Processor {
	if item.Studio == nil || len(item.Studio.EditRegion) == 0 {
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
		garment, err := s.FaceGuard.GarmentUpper(ctx, source, result)
		if err != nil {
			return nil, err
		}
		return images.RegionComposite(source, garment, item.Studio.EditRegion)
	}
}

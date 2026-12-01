package service

import (
	"context"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

func (s *Service) regionProcessor(item *domain.Consultation) images.Processor {
	if item.Studio == nil || (item.Studio.EditScope != "upper" && !(s.fixedBase(item) && (item.Module == "tryon" || item.Module == "outfit"))) {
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
		if item.Studio.EditScope == "" {
			return s.FaceGuard.GarmentFullFromBase(ctx, source, reference, result)
		}
		plateURL, err := s.garmentUnderlayerURL(ctx, item, base.DisplayURL)
		if err != nil {
			return nil, err
		}
		plate := reference
		if plateURL != base.DisplayURL {
			plate, err = storage.ReadPrivate(ctx, s.store, plateURL)
			if err != nil {
				return nil, err
			}
		}
		garment, err := s.FaceGuard.GarmentUpperWithUnderlayer(ctx, source, reference, plate, result)
		if err != nil {
			return nil, err
		}
		if len(item.Studio.EditRegion) == 0 {
			return garment, nil
		}
		return images.RegionComposite(source, garment, item.Studio.EditRegion)
	}
}

// A prior full outfit owns the current lower styling; intervening upper edits
// must not replace its pixels with a model's re-rendered trousers. Anatomy is
// still supplied separately from the immutable base.
func (s *Service) garmentUnderlayerURL(ctx context.Context, item *domain.Consultation, baseURL string) (string, error) {
	return resolveGarmentUnderlayer(item.ParentConsultationID, item.Studio.BaseID, baseURL, func(id string) (*domain.Consultation, error) { return s.editParent(ctx, item.UserID, id) })
}

func resolveGarmentUnderlayer(parentID, baseID, baseURL string, load func(string) (*domain.Consultation, error)) (string, error) {
	seen := map[string]bool{}
	for depth := 0; parentID != ""; depth++ {
		if depth >= 64 || seen[parentID] {
			return "", invalidInput("invalid_parent_consultation")
		}
		seen[parentID] = true
		parent, err := load(parentID)
		if err != nil {
			return "", err
		}
		if parent == nil || parent.Status != domain.StatusSucceeded || parent.Studio == nil || parent.Studio.BaseID != baseID {
			return "", invalidInput("invalid_parent_consultation")
		}
		if (parent.Module == "tryon" || parent.Module == "outfit") && parent.Studio.EditScope == "" {
			return parent.ResultImageURL, nil
		}
		parentID = parent.ParentConsultationID
	}
	return baseURL, nil
}

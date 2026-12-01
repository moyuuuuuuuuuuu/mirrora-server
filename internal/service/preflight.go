package service

import (
	"context"
	"strings"
	"time"

	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

type preflightError struct{ code string }

func (e *preflightError) Error() string { return e.code }
func invalidInput(code string) error    { return &preflightError{code: code} }

// Check stored inputs rather than trusting caller-provided file sizes. This is
// used before quota reservation and again when a queued task actually executes.
func (s *Service) preflight(ctx context.Context, item *domain.Consultation) error {
	if item.Studio != nil && (item.Studio.EditScope != "" || len(item.Studio.EditRegion) > 0) {
		if images.ValidateEditScope(item.Studio.EditScope, item.Studio.EditRegion) != nil || (item.Module != "tryon" && item.Module != "outfit") || !s.fixedBase(item) || s.FaceGuard == nil {
			return invalidInput("invalid_edit_region")
		}
	}
	if s.FixedWorkflow != "" && faceProtectedModule(item.Module) && item.Studio == nil {
		return invalidInput("person_base_required")
	}
	if s.FixedWorkflow != "" && faceProtectedModule(item.Module) && s.FaceGuard == nil {
		return invalidInput("face_protection_unavailable")
	}
	if !map[string]bool{"pose": true, "hair": true, "skin": true, "outfit": true, "makeup": true, "tryon": true, "accessories": true}[item.Module] || strings.TrimSpace(s.workflows[item.Module]) == "" {
		return invalidInput("workflow_not_configured")
	}
	if !map[string]bool{"男": true, "女": true, "中性": true, "不限定": true}[item.Presentation] {
		return invalidInput("invalid_presentation")
	}
	if len(item.Preferences) > 8000 {
		return invalidInput("invalid_preferences")
	}
	store, ok := s.store.(storage.PrivateStore)
	if !ok {
		return invalidInput("asset_unavailable")
	}
	photo, err := s.inputPhoto(ctx, item)
	if err != nil {
		if item.ParentConsultationID == "" {
			return invalidInput("invalid_photo")
		}
		return err
	}
	assets := []struct{ raw, invalid, tooLarge string }{{photo, "invalid_photo", "coze_photo_too_large"}}
	if s.IdentityModules[item.Module] {
		assets = append(assets, struct{ raw, invalid, tooLarge string }{item.PhotoURL, "invalid_photo", "coze_photo_too_large"})
	}
	if item.Module == "tryon" {
		assets = append(assets, struct{ raw, invalid, tooLarge string }{item.GarmentURL, "invalid_garment", "coze_garment_too_large"})
	}
	for i, asset := range assets {
		owned, err := asset.raw, error(nil)
		if i != 0 {
			owned, err = s.ownedUpload(item.UserID, asset.raw, "uploads")
		}
		if err != nil {
			return invalidInput(asset.invalid)
		}
		size, err := store.Size(ctx, owned)
		if err != nil || size <= 0 {
			return invalidInput("asset_unavailable")
		}
		if size > coze.MaxResourceBytes {
			return invalidInput(asset.tooLarge)
		}
	}
	if s.FaceGuard != nil && faceProtectedModule(item.Module) {
		source, err := s.faceSource(ctx, item)
		if err != nil {
			return err
		}
		if err := s.FaceGuard.Validate(ctx, source); err != nil {
			return invalidInput(err.Error())
		}
	}
	if bodyProtected(item) {
		if s.BodyGuard == nil {
			return invalidInput("body_protection_unavailable")
		}
		source, err := storage.ReadPrivate(ctx, s.store, item.PhotoURL)
		if err != nil {
			return invalidInput("asset_unavailable")
		}
		if err = s.BodyGuard.Validate(ctx, source); err != nil {
			return invalidInput(err.Error())
		}
	}
	return nil
}

func (s *Service) executeWorkflow(ctx context.Context, item *domain.Consultation) (coze.Result, error) {
	if err := s.preflight(ctx, item); err != nil {
		return coze.Result{}, err
	}
	inputs := *item
	photo, err := s.inputPhoto(ctx, item)
	if err != nil {
		return coze.Result{}, err
	}
	inputs.PhotoURL = photo
	store := s.store.(storage.PrivateStore)
	resources := []*string{&inputs.PhotoURL}
	identityURL := ""
	if s.IdentityModules[item.Module] || s.fixedBase(item) {
		// This original belongs to the lineage, not a caller-selected result.
		identityURL = item.PhotoURL
		resources = append(resources, &identityURL)
	}
	if s.fixedBase(item) {
		inputs.GarmentURL = photo
		for _, garment := range item.Studio.Look.Slots["tryon"].Items {
			if garment.AssetURL != "" {
				inputs.GarmentURL = garment.AssetURL
				break
			}
		}
	}
	if item.Module == "tryon" || s.fixedBase(item) {
		resources = append(resources, &inputs.GarmentURL)
	}
	for i, value := range resources {
		source, err := *value, error(nil)
		if i != 0 {
			source, err = s.ownedUpload(item.UserID, *value, "uploads")
		}
		if err != nil {
			return coze.Result{}, invalidInput("invalid_asset_owner")
		}
		signed, err := store.Sign(ctx, source, 15*time.Minute)
		if err != nil {
			return coze.Result{}, invalidInput("asset_unavailable")
		}
		*value = signed
	}
	params := workflowParameters(&inputs, identityURL)
	if s.fixedBase(item) {
		params = fixedParameters(&inputs, identityURL)
	}
	if item.Module == "pose" {
		reference, err := s.poseReference(ctx, item)
		if err != nil {
			return coze.Result{}, err
		}
		params["pose_reference"] = reference
	}
	return s.coze.Run(ctx, s.workflowID(item), params)
}

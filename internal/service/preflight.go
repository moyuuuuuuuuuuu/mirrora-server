package service

import (
	"context"
	"strings"
	"time"

	"mirror/server/internal/coze"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

type preflightError struct{ code string }

func (e *preflightError) Error() string { return e.code }
func invalidInput(code string) error    { return &preflightError{code: code} }

// Check stored inputs rather than trusting caller-provided file sizes. This is
// used before quota reservation and again when a queued task actually executes.
func (s *Service) preflight(ctx context.Context, item *domain.Consultation) error {
	if !map[string]bool{"hair": true, "skin": true, "outfit": true, "makeup": true, "tryon": true}[item.Module] || strings.TrimSpace(s.workflows[item.Module]) == "" {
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
	assets := []struct{ raw, invalid, tooLarge string }{{item.PhotoURL, "invalid_photo", "coze_photo_too_large"}}
	if item.Module == "tryon" {
		assets = append(assets, struct{ raw, invalid, tooLarge string }{item.GarmentURL, "invalid_garment", "coze_garment_too_large"})
	}
	for _, asset := range assets {
		owned, err := s.ownedUpload(item.UserID, asset.raw, "uploads")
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
	return nil
}

func (s *Service) executeWorkflow(ctx context.Context, item *domain.Consultation) (coze.Result, error) {
	if err := s.preflight(ctx, item); err != nil {
		return coze.Result{}, err
	}
	inputs := *item
	store := s.store.(storage.PrivateStore)
	resources := []*string{&inputs.PhotoURL}
	if item.Module == "tryon" {
		resources = append(resources, &inputs.GarmentURL)
	}
	for _, value := range resources {
		source, err := s.ownedUpload(item.UserID, *value, "uploads")
		if err != nil {
			return coze.Result{}, invalidInput("invalid_asset_owner")
		}
		signed, err := store.Sign(ctx, source, 15*time.Minute)
		if err != nil {
			return coze.Result{}, invalidInput("asset_unavailable")
		}
		*value = signed
	}
	return s.coze.Run(ctx, s.workflows[item.Module], workflowParameters(&inputs))
}

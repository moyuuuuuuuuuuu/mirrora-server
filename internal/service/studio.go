package service

import (
	"context"
	"encoding/json"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
	"strings"
	"time"
)

type studioKey struct{}

func WithStudio(ctx context.Context, studio *domain.StudioContext) context.Context {
	return context.WithValue(ctx, studioKey{}, studio)
}

func (s *Service) normalizeStudio(ctx context.Context, userID int64, studio *domain.StudioContext) (*domain.StudioContext, string, error) {
	if studio == nil {
		return nil, "", nil
	}
	encoded, err := json.Marshal(studio)
	if err != nil || len(encoded) > 24000 {
		return nil, "", invalidInput("invalid_studio_state")
	}
	var out domain.StudioContext
	json.Unmarshal(encoded, &out)
	if (len(out.EditRegion) > 0 && out.EditScope != "upper") || (len(out.EditRegion) == 0 && out.EditScope != "") {
		return nil, "", invalidInput("invalid_edit_region")
	}
	if len(out.EditRegion) > 0 {
		if err := images.ValidateRegion(out.EditRegion); err != nil {
			return nil, "", invalidInput("invalid_edit_region")
		}
	}
	if out.Look.Version != 1 || len(out.Look.Slots) > 4 {
		return nil, "", invalidInput("invalid_studio_state")
	}
	base, err := s.repo.GetPersonBase(ctx, userID, out.BaseID)
	if err != nil {
		return nil, "", invalidInput("invalid_studio_state")
	}
	if !base.Confirmed {
		return nil, "", invalidInput("person_base_unconfirmed")
	}
	for name, slot := range out.Look.Slots {
		if !map[string]bool{"tryon": true, "hair": true, "makeup": true, "accessories": true}[name] || len(slot.Items) > 8 || len(slot.Refinements) > 20 || len(slot.Tone) > 100 {
			return nil, "", invalidInput("invalid_studio_state")
		}
		for _, note := range slot.Refinements {
			if len(note) > 800 {
				return nil, "", invalidInput("invalid_studio_state")
			}
		}
		for i, item := range slot.Items {
			if len(item.ID) > 100 || len(item.Name) > 120 || len(item.Prompt) > 1200 {
				return nil, "", invalidInput("invalid_studio_state")
			}
			if item.AssetURL != "" {
				canonical, e := s.ownedUpload(userID, item.AssetURL, "uploads")
				if e != nil {
					return nil, "", invalidInput("invalid_studio_state")
				}
				size, e := s.store.(storage.PrivateStore).Size(ctx, canonical)
				if e != nil || size <= 0 || size > 5<<20 {
					return nil, "", invalidInput("invalid_studio_state")
				}
				slot.Items[i].AssetURL = canonical
			}
		}
		out.Look.Slots[name] = slot
	}
	return &out, base.BaseURL, nil
}

func (s *Service) signStudio(ctx context.Context, studio *domain.StudioContext) (*domain.StudioContext, error) {
	if studio == nil {
		return nil, nil
	}
	data, _ := json.Marshal(studio)
	var out domain.StudioContext
	json.Unmarshal(data, &out)
	for name, slot := range out.Look.Slots {
		for i, item := range slot.Items {
			if item.AssetURL != "" {
				signed, err := s.store.(storage.PrivateStore).Sign(ctx, item.AssetURL, 20*time.Minute)
				if err != nil {
					return nil, err
				}
				slot.Items[i].AssetURL = signed
			}
		}
		out.Look.Slots[name] = slot
	}
	return &out, nil
}

func lookDescription(studio *domain.StudioContext) string {
	if studio == nil {
		return ""
	}
	var parts []string
	for _, name := range []string{"tryon", "hair", "makeup", "accessories"} {
		slot, ok := studio.Look.Slots[name]
		if !ok {
			continue
		}
		var items []string
		for _, item := range slot.Items {
			items = append(items, item.Name+"："+item.Prompt)
		}
		if len(items) == 0 {
			items = append(items, "无已选方案")
		}
		if slot.Tone != "" {
			items = append(items, "色调："+slot.Tone)
		}
		items = append(items, slot.Refinements...)
		parts = append(parts, name+"="+strings.Join(items, "；"))
	}
	return strings.Join(parts, "\n")
}

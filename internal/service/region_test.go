package service

import (
	"fmt"
	"mirror/server/internal/domain"
	"testing"
)

func TestGarmentUnderlayerRetainsLastFullOutfitAcrossUpperAndHairEdits(t *testing.T) {
	records := map[string]*domain.Consultation{}
	add := func(id, parent, module, scope string) {
		records[id] = &domain.Consultation{ID: id, ParentConsultationID: parent, Module: module, Status: domain.StatusSucceeded, ResultImageURL: id + "-image", Studio: &domain.StudioContext{BaseID: "base", EditScope: scope}}
	}
	add("full", "", "outfit", "")
	add("hair", "full", "hair", "")
	add("upper", "hair", "tryon", "upper")
	load := func(id string) (*domain.Consultation, error) {
		r := records[id]
		if r == nil {
			return nil, fmt.Errorf("missing")
		}
		return r, nil
	}
	got, err := resolveGarmentUnderlayer("upper", "base", "base-image", load)
	if err != nil || got != "full-image" {
		t.Fatal(got, err)
	}
	records["hair"].ParentConsultationID = ""
	got, err = resolveGarmentUnderlayer("upper", "base", "base-image", load)
	if err != nil || got != "base-image" {
		t.Fatal(got, err)
	}
	records["upper"].Studio.BaseID = "another-base"
	if _, err = resolveGarmentUnderlayer("upper", "base", "base-image", load); err == nil {
		t.Fatal("foreign base accepted")
	}
	records["upper"].Studio.BaseID = "base"
	records["upper"].Status = domain.StatusFailed
	if _, err = resolveGarmentUnderlayer("upper", "base", "base-image", load); err == nil {
		t.Fatal("failed parent accepted")
	}
	records["upper"].Status = domain.StatusSucceeded
	records["hair"].ParentConsultationID = "upper"
	if _, err = resolveGarmentUnderlayer("upper", "base", "base-image", load); err == nil {
		t.Fatal("cyclic lineage accepted")
	}
	if _, err = resolveGarmentUnderlayer("missing", "base", "base-image", load); err == nil {
		t.Fatal("missing parent accepted")
	}
}

package service

import (
	"mirror/server/internal/domain"
	"reflect"
	"testing"
)

func TestWorkflowParametersMatchPublishedContracts(t *testing.T) {
	for _, module := range []string{"hair", "skin", "outfit", "makeup", "tryon"} {
		t.Run(module, func(t *testing.T) {
			item := &domain.Consultation{Module: module, PhotoURL: "https://images.test/person.jpg", GarmentURL: "https://images.test/garment.jpg", Presentation: "不限定", Preferences: "自然松弛", IncludeBeauty: true}
			want := map[string]any{"photo_url": item.PhotoURL, "preferences": item.Preferences}
			if module == "tryon" {
				want["garment_url"] = item.GarmentURL
				want["garment_type"] = "auto"
				want["presentation"] = item.Presentation
				want["adult_confirmed"] = true
			} else {
				want["gender"] = item.Presentation
				want["include_beauty"] = module == "hair"
			}
			if got := workflowParameters(item); !reflect.DeepEqual(got, want) {
				t.Fatalf("parameters: got %#v, want %#v", got, want)
			}
		})
	}
}

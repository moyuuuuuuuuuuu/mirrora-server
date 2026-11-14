package service

import (
	"mirror/server/internal/domain"
	"reflect"
	"strings"
	"testing"
)

func TestWorkflowParametersMatchPublishedContracts(t *testing.T) {
	for _, module := range []string{"hair", "skin", "outfit", "makeup", "tryon", "accessories"} {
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
			got := workflowParameters(item)
			if faceProtectedModule(module) {
				if !strings.Contains(got["preferences"].(string), "不可编辑保护区") || !strings.Contains(got["preferences"].(string), item.Preferences) {
					t.Fatal("missing face preservation constraint")
				}
				want["preferences"] = got["preferences"]
			}
			if module != "skin" && module != "tryon" {
				if !strings.Contains(got["preferences"].(string), "本次编辑范围") || !strings.Contains(got["preferences"].(string), item.Preferences) {
					t.Fatal("missing editing scope or user instruction")
				}
				want["preferences"] = got["preferences"]
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("parameters: got %#v, want %#v", got, want)
			}
		})
	}
}

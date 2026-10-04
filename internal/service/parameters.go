package service

import "mirror/server/internal/domain"

// Advisor and try-on workflows have different published input contracts.
func workflowParameters(item *domain.Consultation) map[string]any {
	params := map[string]any{"photo_url": item.PhotoURL, "preferences": item.Preferences}
	if item.Module == "tryon" {
		params["garment_url"] = item.GarmentURL
		params["garment_type"] = "auto"
		params["presentation"] = item.Presentation
		params["adult_confirmed"] = true
	} else {
		params["gender"] = item.Presentation
		params["include_beauty"] = item.Module == "hair" && item.IncludeBeauty
	}
	return params
}

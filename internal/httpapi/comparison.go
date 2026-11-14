package httpapi

import (
	"encoding/base64"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
	"net/http"
)

// Comparison is a transient display derivative. It never changes saved results.
func (a *API) comparison(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	item, err := a.EmailAuth.Repo.GetConsultation(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		problem(w, 404, "consultation_not_found")
		return
	}
	if item.Status != "succeeded" || item.ResultImageURL == "" || a.Service.FaceGuard == nil {
		problem(w, 422, "comparison_unavailable")
		return
	}
	sourceURL := item.PhotoURL
	if item.Studio != nil && item.Studio.BaseID != "" {
		b, e := a.EmailAuth.Repo.GetPersonBase(r.Context(), userID, item.Studio.BaseID)
		if e != nil {
			problem(w, 422, "comparison_unavailable")
			return
		}
		sourceURL = b.DisplayURL
	}
	source, err := storage.ReadPrivate(r.Context(), a.Store, sourceURL)
	if err != nil {
		problem(w, 503, "asset_unavailable")
		return
	}
	result, err := storage.ReadPrivate(r.Context(), a.Store, item.ResultImageURL)
	if err != nil {
		problem(w, 503, "asset_unavailable")
		return
	}
	aligned, err := a.Service.FaceGuard.Compare(r.Context(), source, result)
	if err != nil {
		problem(w, 422, "comparison_unavailable")
		return
	}
	source, aligned, err = images.SharedComparisonFrame(source, aligned)
	if err != nil {
		problem(w, 422, "comparison_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// Old records can contain JPEG sources; retain the actual MIME type.
	write(w, 200, map[string]string{"original": "data:" + http.DetectContentType(source) + ";base64," + base64.StdEncoding.EncodeToString(source), "result": "data:image/png;base64," + base64.StdEncoding.EncodeToString(aligned)})
}

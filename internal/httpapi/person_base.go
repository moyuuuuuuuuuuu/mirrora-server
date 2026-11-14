package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
	"net/http"
	"time"
)

// Reprocessing always starts from the immutable original, never a generated result.
func (a *API) preparePersonBase(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	base, err := a.EmailAuth.Repo.GetPersonBase(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		problem(w, 404, "person_base_not_found")
		return
	}
	var input struct {
		Rotation    float64 `json:"rotation"`
		Perspective float64 `json:"perspective"`
		Auto        bool    `json:"auto_correct"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || math.IsNaN(input.Rotation) || math.IsInf(input.Rotation, 0) || math.Abs(input.Rotation) > 12 || math.IsNaN(input.Perspective) || math.IsInf(input.Perspective, 0) || math.Abs(input.Perspective) > 0.2 {
		problem(w, 422, "invalid_photo_correction")
		return
	}
	if a.PersonCutout == nil {
		problem(w, 503, "person_cutout_unavailable")
		return
	}
	raw, err := storage.ReadPrivate(r.Context(), a.Store, base.OriginalURL)
	if err != nil {
		problem(w, 503, "asset_unavailable")
		return
	}
	ct, ext, err := images.Validate(raw)
	if err != nil {
		problem(w, 422, "invalid_photo")
		return
	}
	c := images.Correction{Rotation: input.Rotation, Perspective: input.Perspective, Auto: input.Auto}
	display, err := a.PersonCutout(images.WithCorrection(r.Context(), c), raw)
	if err != nil {
		problem(w, 503, "person_cutout_failed")
		return
	}
	a.savePersonBase(w, r, userID, raw, display, ct, ext, c)
}

func (a *API) savePersonBase(w http.ResponseWriter, r *http.Request, userID int64, raw, display []byte, rawType, rawExt string, c images.Correction) {
	baseImage, mask, err := images.PersonAssets(display)
	if err != nil {
		problem(w, 503, "person_cutout_failed")
		return
	}
	var random [12]byte
	if _, err = rand.Read(random[:]); err != nil {
		problem(w, 500, "storage_error")
		return
	}
	base := &domain.PersonBase{ID: hex.EncodeToString(random[:]), Preparation: "cutout", Rotation: c.Rotation, Perspective: c.Perspective, AutoCorrect: c.Auto, CreatedAt: time.Now().UTC()}
	if a.Service != nil && a.Service.BodyGuard != nil {
		if checkErr := a.Service.BodyGuard.Validate(r.Context(), baseImage); checkErr != nil {
			base.BodyStatus = checkErr.Error()
		} else {
			base.BodyStatus = "ready"
		}
	}
	for _, asset := range []struct {
		name, ext, contentType string
		data                   []byte
		target                 *string
	}{
		{"original", rawExt, rawType, raw, &base.OriginalURL}, {"base", "png", "image/png", baseImage, &base.BaseURL},
		{"display", "png", "image/png", display, &base.DisplayURL}, {"mask", "png", "image/png", mask, &base.MaskURL},
	} {
		key := fmt.Sprintf("%s/%d/person/%s/%s.%s", a.UploadPrefix, userID, base.ID, asset.name, asset.ext)
		*asset.target, err = a.Store.Put(r.Context(), key, bytes.NewReader(asset.data), int64(len(asset.data)), asset.contentType, "private, max-age=0")
		if err != nil {
			problem(w, 500, "storage_error")
			return
		}
	}
	if err = a.EmailAuth.Repo.InsertPersonBase(r.Context(), userID, base); err != nil {
		problem(w, 500, "storage_error")
		return
	}
	if err = a.signPersonBase(r, base); err != nil {
		problem(w, 503, "asset_unavailable")
		return
	}
	write(w, 201, map[string]any{"url": base.DisplayURL, "person_base": base})
}

func (a *API) signPersonBase(r *http.Request, base *domain.PersonBase) error {
	store, ok := a.Store.(storage.PrivateStore)
	if !ok {
		return fmt.Errorf("asset_unavailable")
	}
	for _, url := range []*string{&base.OriginalURL, &base.BaseURL, &base.DisplayURL, &base.MaskURL} {
		var err error
		*url, err = store.Sign(r.Context(), *url, 20*time.Minute)
		if err != nil {
			return err
		}
	}
	return nil
}
func (a *API) personBase(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.userID(r)
	if !ok {
		problem(w, 401, "login_required")
		return
	}
	base, err := a.EmailAuth.Repo.GetPersonBase(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		problem(w, 404, "person_base_not_found")
		return
	}
	if r.Method == http.MethodPost {
		if err = a.EmailAuth.Repo.ConfirmPersonBase(r.Context(), userID, base.ID); err != nil {
			problem(w, 500, "storage_error")
			return
		}
		base.Confirmed = true
	}
	if err = a.signPersonBase(r, base); err != nil {
		problem(w, 503, "asset_unavailable")
		return
	}
	write(w, 200, base)
}

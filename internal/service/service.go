package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/domain"
	"mirror/server/internal/storage"
)

type Service struct {
	repo         *database.Store
	workflows    map[string]string
	coze         coze.Client
	store        storage.Store
	resultPrefix string
}

func New(repo *database.Store, workflows map[string]string, c coze.Client, s storage.Store, resultPrefix string) *Service {
	return &Service{repo: repo, workflows: workflows, coze: c, store: s, resultPrefix: strings.Trim(resultPrefix, "/")}
}
func id() string { b := make([]byte, 12); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (s *Service) Create(ctx context.Context, userID int64, module, photoURL, garmentURL, presentation, preferences string, includeBeauty, consent bool) (*domain.Consultation, error) {
	if !consent {
		return nil, fmt.Errorf("consent_required")
	}
	workflow, ok := s.workflows[module]
	if !ok || strings.TrimSpace(workflow) == "" {
		return nil, fmt.Errorf("workflow_not_configured")
	}
	if photoURL == "" || !strings.HasPrefix(photoURL, "https://") {
		return nil, fmt.Errorf("invalid_photo")
	}
	if module == "tryon" {
		if garmentURL == "" || !strings.HasPrefix(garmentURL, "https://") {
			return nil, fmt.Errorf("invalid_garment")
		}
	} else {
		garmentURL = ""
	}
	if !map[string]bool{"男": true, "女": true, "中性": true, "不限定": true}[presentation] {
		return nil, fmt.Errorf("invalid_presentation")
	}
	now := time.Now().UTC()
	item := &domain.Consultation{ID: id(), UserID: userID, Module: module, PhotoURL: photoURL, GarmentURL: garmentURL, Presentation: presentation, Preferences: preferences, IncludeBeauty: module == "hair" && includeBeauty, Status: domain.StatusQueued, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.InsertConsultation(ctx, item); err != nil {
		return nil, fmt.Errorf("persist_consultation: %w", err)
	}
	go s.run(item.ID)
	return item, nil
}
func (s *Service) Get(ctx context.Context, userID int64, id string) (*domain.Consultation, bool) {
	v, err := s.repo.GetConsultation(ctx, userID, id)
	return v, err == nil
}
func (s *Service) List(ctx context.Context, userID int64, page, pageSize int, module string) ([]*domain.Consultation, int64, []string, error) {
	items, total, err := s.repo.ListConsultations(ctx, userID, page, pageSize, module)
	if err != nil {
		return nil, 0, nil, err
	}
	completedModules, err := s.repo.SucceededModules(ctx, userID)
	if err != nil {
		return nil, 0, nil, err
	}
	return items, total, completedModules, nil
}
func (s *Service) ResumePending(ctx context.Context) error {
	items, err := s.repo.Pending(ctx)
	if err != nil {
		return err
	}
	for _, item := range items {
		go s.run(item.ID)
	}
	return nil
}
func (s *Service) run(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	item, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return
	}
	item.Status = domain.StatusRunning
	item.UpdatedAt = time.Now().UTC()
	if err = s.repo.UpdateConsultation(ctx, item); err != nil {
		log.Printf("start consultation %s: %v", id, err)
		return
	}
	params := map[string]any{"photo_url": item.PhotoURL, "gender": item.Presentation, "presentation": item.Presentation, "preferences": item.Preferences, "adult_confirmed": true, "include_beauty": item.IncludeBeauty}
	if item.Module == "tryon" {
		params["garment_url"] = item.GarmentURL
		params["garment_type"] = "auto"
	}
	r, err := s.coze.Run(ctx, s.workflows[item.Module], params)
	if err != nil {
		item.Status = domain.StatusFailed
		item.ErrorCode = err.Error()
		if runErr, ok := err.(*coze.RunError); ok {
			item.ErrorDetail = runErr.Detail
		}
		s.save(item)
		return
	}
	image := r.Image
	if strings.HasPrefix(image, "https://") {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, image, nil)
		if e == nil {
			resp, e := http.DefaultClient.Do(req)
			if e == nil {
				defer resp.Body.Close()
				if resp.StatusCode/100 == 2 && resp.ContentLength > 0 && resp.ContentLength <= 20<<20 {
					ct := resp.Header.Get("Content-Type")
					ext := "jpg"
					if strings.Contains(ct, "png") {
						ext = "png"
					} else if strings.Contains(ct, "webp") {
						ext = "webp"
					}
					key := fmt.Sprintf("%s/%s/%s/result.%s", s.resultPrefix, time.Now().Format("2006/01"), id, ext)
					if u, e := s.store.Put(ctx, key, resp.Body, resp.ContentLength, ct, "private, max-age=0"); e == nil {
						image = u
					}
				}
			}
		}
	}
	item.Status = domain.StatusSucceeded
	item.Analysis = r.Analysis
	item.ResultImageURL = image
	item.ErrorCode = ""
	item.ErrorDetail = ""
	s.save(item)
}
func (s *Service) save(v *domain.Consultation) {
	v.UpdatedAt = time.Now().UTC()
	if err := s.repo.UpdateConsultation(context.Background(), v); err != nil {
		log.Printf("persist consultation %s: %v", v.ID, err)
	}
}

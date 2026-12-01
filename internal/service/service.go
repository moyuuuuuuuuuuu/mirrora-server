package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"mirror/server/internal/coze"
	"mirror/server/internal/database"
	"mirror/server/internal/domain"
	"mirror/server/internal/images"
	"mirror/server/internal/storage"
)

type Service struct {
	DiagnosticDir     string
	DiagnosticUserID  int64
	FixedWorkflow     string
	FixedBodyWorkflow string
	NativeFixedFiles  bool
	IdentityModules   map[string]bool
	PersonCutout      images.Processor
	FaceGuard         *images.FaceGuard
	BodyGuard         *images.BodyGuard
	repo              *database.Store
	workflows         map[string]string
	coze              coze.Client
	store             storage.Store
	resultPrefix      string
	Limits            database.ConsultationLimits
	start             sync.Once
	workers           sync.WaitGroup
}

func New(repo *database.Store, workflows map[string]string, c coze.Client, s storage.Store, resultPrefix string) *Service {
	return &Service{repo: repo, workflows: workflows, coze: c, store: s, resultPrefix: strings.Trim(resultPrefix, "/"), Limits: database.ConsultationLimits{PerUserDaily: 10, GlobalDaily: 100, PerUserActive: 1, QueueSize: 50, Concurrency: 2}}
}
func id() string { b := make([]byte, 12); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (s *Service) Create(ctx context.Context, userID int64, module, photoURL, garmentURL, presentation, preferences string, includeBeauty, consent bool, requestIDs ...string) (*domain.Consultation, error) {
	if !consent {
		return nil, fmt.Errorf("consent_required")
	}
	workflow, ok := s.workflows[module]
	if !ok || strings.TrimSpace(workflow) == "" {
		return nil, fmt.Errorf("workflow_not_configured")
	}
	var err error
	studio, _ := ctx.Value(studioKey{}).(*domain.StudioContext)
	parentID := ""
	if len(requestIDs) > 1 {
		parentID = requestIDs[1]
	}
	if parentID != "" {
		parent, err := s.editParent(ctx, userID, parentID)
		if err != nil {
			return nil, err
		}
		photoURL = parent.PhotoURL
		if studio == nil {
			studio = parent.Studio
		} else if parent.Studio == nil || studio.BaseID != parent.Studio.BaseID {
			return nil, invalidInput("invalid_studio_state")
		}
	}
	studio, baseURL, err := s.normalizeStudio(ctx, userID, studio)
	if err != nil {
		return nil, err
	}
	if module == "pose" && (studio == nil || parentID != "" || len(studio.Look.Slots) != 0) {
		return nil, invalidInput("invalid_studio_state")
	}
	if studio != nil {
		if parentID != "" && photoURL != baseURL {
			return nil, invalidInput("invalid_studio_state")
		}
		photoURL = baseURL
	}
	photoURL, err = s.ownedUpload(userID, photoURL, "uploads")
	if err != nil {
		return nil, fmt.Errorf("invalid_photo")
	}
	if studio == nil && strings.Contains(photoURL, "/person/") {
		return nil, invalidInput("person_base_required")
	}
	if module == "tryon" {
		garmentURL, err = s.ownedUpload(userID, garmentURL, "uploads")
		if err != nil {
			return nil, fmt.Errorf("invalid_garment")
		}
		if studio != nil {
			items := studio.Look.Slots["tryon"].Items
			if len(items) != 1 || items[0].AssetURL != garmentURL {
				return nil, invalidInput("invalid_studio_state")
			}
		}
	} else {
		garmentURL = ""
	}
	requestKey := ""
	if len(requestIDs) > 0 {
		requestKey = requestIDs[0]
	}
	if len(requestKey) > 64 {
		return nil, fmt.Errorf("invalid_request_id")
	}
	for _, r := range requestKey {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return nil, fmt.Errorf("invalid_request_id")
		}
	}
	if len(preferences) > 8000 {
		return nil, fmt.Errorf("invalid_preferences")
	}
	if !map[string]bool{"男": true, "女": true, "中性": true, "不限定": true}[presentation] {
		return nil, fmt.Errorf("invalid_presentation")
	}
	now := time.Now().UTC()
	item := &domain.Consultation{ID: id(), UserID: userID, Module: module, PhotoURL: photoURL, GarmentURL: garmentURL, Presentation: presentation, Preferences: preferences, IncludeBeauty: module == "hair" && includeBeauty, Status: domain.StatusQueued, CreatedAt: now, UpdatedAt: now}
	item.ParentConsultationID = parentID
	item.Studio = studio
	if studio != nil {
		data, _ := json.Marshal(studio)
		item.StudioJSON = string(data)
	}
	if err := s.preflight(ctx, item); err != nil {
		return nil, err
	}
	fingerprint := database.Hash(fmt.Sprintf("%q|%q|%q|%q|%q|%t", module, photoURL, garmentURL, presentation, preferences, item.IncludeBeauty))
	if parentID != "" {
		fingerprint = database.Hash(fmt.Sprintf("%x|%q", fingerprint, parentID))
	}
	if item.StudioJSON != "" {
		fingerprint = database.Hash(fmt.Sprintf("%x|%s", fingerprint, item.StudioJSON))
	}
	reserved, err := s.repo.ReserveConsultation(ctx, item, requestKey, fingerprint, s.Limits)
	if err != nil {
		return nil, err
	}
	return s.present(ctx, reserved)

}
func (s *Service) Get(ctx context.Context, userID int64, id string) (*domain.Consultation, bool) {
	v, err := s.repo.GetConsultation(ctx, userID, id)
	if err != nil {
		return nil, false
	}
	v, err = s.present(ctx, v)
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
	for i, item := range items {
		items[i], err = s.present(ctx, item)
		if err != nil {
			return nil, 0, nil, err
		}
	}
	return items, total, completedModules, nil
}

// Start owns a bounded worker pool. SQL claims enforce the same concurrency cap
// across replicas; running rows are never blindly replayed after a restart.
func (s *Service) Start(ctx context.Context) {
	s.start.Do(func() {
		for i := 0; i < s.Limits.Concurrency; i++ {
			s.workers.Add(1)
			go func() { defer s.workers.Done(); s.worker(ctx) }()
		}
		s.workers.Add(1)
		go func() {
			defer s.workers.Done()
			timer := time.NewTicker(time.Minute)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
					if err := s.repo.CleanupExpired(ctx); err != nil {
						log.Printf("cleanup expired records: %v", err)
					}
				}
			}
		}()
	})
}
func (s *Service) Wait() { s.workers.Wait() }
func (s *Service) worker(ctx context.Context) {
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		item, err := s.repo.ClaimConsultation(ctx, s.Limits.Concurrency)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("claim consultation: %v", err)
			}
		} else if item != nil {
			s.run(ctx, item)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (s *Service) ownedUpload(userID int64, raw, root string) (string, error) {
	signer, ok := s.store.(storage.PrivateStore)
	if !ok {
		return "", fmt.Errorf("private_storage_required")
	}
	key, err := signer.Key(raw)
	if err != nil || !strings.HasPrefix(key, fmt.Sprintf("%s/%d/", root, userID)) {
		return "", fmt.Errorf("invalid_asset_owner")
	}
	return signer.Canonical(key), nil
}
func (s *Service) present(ctx context.Context, v *domain.Consultation) (*domain.Consultation, error) {
	classified := *v
	if classified.Status == domain.StatusSucceeded {
		if code := domain.ResultFailure(classified.Analysis, classified.ResultImageURL); code != "" {
			classified.Status = domain.StatusFailed
			classified.ErrorCode = code
		}
	}
	v = &classified
	signer, ok := s.store.(storage.PrivateStore)
	if !ok {
		return v, nil
	}
	result := *v
	if result.Module == "pose" && result.Status == domain.StatusSucceeded {
		result.CandidateBaseID = result.ID
	}
	signedStudio, studioErr := s.signStudio(ctx, v.Studio)
	if studioErr != nil {
		return nil, studioErr
	}
	result.Studio = signedStudio
	for _, value := range []*string{&result.PhotoURL, &result.GarmentURL} {
		if *value == "" {
			continue
		}
		source, err := s.ownedUpload(v.UserID, *value, "uploads")
		if err != nil {
			*value = ""
			result.Status = domain.StatusFailed
			result.ErrorCode = "invalid_asset_owner"
			continue
		}
		signed, err := signer.Sign(ctx, source, 20*time.Minute)
		if err != nil {
			return nil, err
		}
		*value = signed
	}
	if result.ResultImageURL != "" {
		key, err := signer.Key(result.ResultImageURL)
		parts := strings.Split(key, "/")
		if err != nil || len(parts) != 5 || parts[0] != "result" || parts[3] != v.ID {
			result.ResultImageURL = ""
			result.Status = domain.StatusFailed
			result.ErrorCode = "invalid_asset_owner"
		} else {
			signed, err := signer.Sign(ctx, result.ResultImageURL, 20*time.Minute)
			if err != nil {
				return nil, err
			}
			result.ResultImageURL = signed
		}
	}
	result.ErrorDetail = "" // Provider diagnostics stay server-side.
	return &result, nil
}
func (s *Service) run(parent context.Context, item *domain.Consultation) {
	ctx, cancel := context.WithTimeout(parent, 9*time.Minute)
	defer cancel()
	r, err := s.executeWorkflow(ctx, item)
	if err != nil {
		item.Status = domain.StatusFailed
		if parent.Err() != nil {
			item.ErrorCode = "execution_interrupted"
		} else if ctx.Err() != nil {
			item.ErrorCode = "execution_timeout"
		} else {
			item.ErrorCode = "workflow_failed"
		}
		if _, ok := err.(*coze.RunError); ok {
			item.ErrorCode = err.Error()
		}
		if _, ok := err.(*preflightError); ok {
			item.ErrorCode = err.Error()
		}
		if runErr, ok := err.(*coze.RunError); ok {
			item.ErrorDetail = runErr.Detail
		}
		s.save(item)
		return
	}
	image, err := persistResultImage(ctx, s.coze.HTTP, s.store, s.resultPrefix, item.ID, r.Image,
		s.diagnosticStage(item, "raw", nil), s.diagnosticStage(item, "cutout", s.PersonCutout),
		s.diagnosticStage(item, "face", s.faceProcessor(item)), s.diagnosticStage(item, "region", s.regionProcessor(item)), s.diagnosticStage(item, "body", s.bodyProcessor(item)))
	if err == nil && item.Module == "pose" {
		err = s.savePoseCandidate(ctx, item, image)
		if err != nil {
			err = invalidInput("person_preparation_failed")
		}
	}
	trace, _ := json.Marshal(map[string]string{"workflow_id": s.workflowID(item), "execute_id": r.ExecuteID, "debug_url": r.DebugURL})
	item.WorkflowTrace = string(trace)
	if err != nil {
		item.Status = domain.StatusFailed
		item.ErrorCode = err.Error()
		item.Analysis = r.Analysis
		item.ErrorDetail = "workflow returned advice, but its result image could not be verified and saved"
		s.save(item)
		return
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.repo.UpdateConsultation(ctx, v); err != nil {
		log.Printf("persist consultation %s: %v", v.ID, err)
	}
}

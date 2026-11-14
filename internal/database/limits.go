package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"mirror/server/internal/domain"
)

// Counters survive code consumption, SMTP failures and application restarts.
type Limit struct {
	Key    string
	Max    int
	Window time.Duration
}

func lock(ctx context.Context, tx *sql.Tx, key string) error {
	h := Hash(key)
	clear(h[2:]) // Bound lock rows to 65,536 even under arbitrary email/IP input.
	_, err := tx.ExecContext(ctx, "INSERT INTO operation_locks(lock_key) VALUES(?) ON DUPLICATE KEY UPDATE lock_key=VALUES(lock_key)", h[:])
	if err != nil {
		return err
	}
	var value []byte
	return tx.QueryRowContext(ctx, "SELECT lock_key FROM operation_locks WHERE lock_key=? FOR UPDATE", h[:]).Scan(&value)
}

func takeLimits(ctx context.Context, tx *sql.Tx, now time.Time, limits []Limit) error {
	sort.Slice(limits, func(i, j int) bool {
		a, b := Hash("rate:"+limits[i].Key), Hash("rate:"+limits[j].Key)
		return hex.EncodeToString(a[:]) < hex.EncodeToString(b[:])
	})
	for _, limit := range limits {
		if limit.Max < 1 || limit.Window <= 0 {
			return fmt.Errorf("invalid_limit")
		}
		if err := lock(ctx, tx, "rate:"+limit.Key); err != nil {
			return err
		}
		h := Hash(limit.Key)
		var count int
		var expires time.Time
		err := tx.QueryRowContext(ctx, "SELECT uses,expires_at FROM rate_limits WHERE limit_key=?", h[:]).Scan(&count, &expires)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == sql.ErrNoRows || !now.Before(expires) {
			count = 0
			expires = now.Add(limit.Window)
		}
		if count >= limit.Max {
			return fmt.Errorf("rate_limited")
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO rate_limits(limit_key,uses,expires_at) VALUES(?,?,?) ON DUPLICATE KEY UPDATE uses=VALUES(uses),expires_at=VALUES(expires_at)", h[:], count+1, expires); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) TakeLimits(ctx context.Context, limits ...Limit) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = takeLimits(ctx, tx, time.Now().UTC(), limits); err != nil {
		return err
	}
	return tx.Commit()
}

type ConsultationLimits struct{ PerUserDaily, GlobalDaily, PerUserActive, QueueSize, Concurrency int }

// One short admission transaction covers deduplication, quotas and insertion.
func (s *Store) ReserveConsultation(ctx context.Context, v *domain.Consultation, key string, fingerprint [32]byte, limits ConsultationLimits) (*domain.Consultation, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lock(ctx, tx, "consultations"); err != nil {
		return nil, err
	}
	if key != "" {
		var existingID string
		var existingHash []byte
		err = tx.QueryRowContext(ctx, "SELECT id,request_hash FROM consultations WHERE user_id=? AND request_key=?", v.UserID, key).Scan(&existingID, &existingHash)
		if err == nil {
			if hex.EncodeToString(existingHash) != hex.EncodeToString(fingerprint[:]) {
				return nil, fmt.Errorf("idempotency_conflict")
			}
			existing, err := scanConsultation(tx.QueryRowContext(ctx, "SELECT "+consultationColumns+" FROM consultations WHERE id=?", existingID))
			if err != nil {
				return nil, err
			}
			return existing, tx.Commit()
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
	}
	var userDaily, totalDaily, userActive, active int
	since := time.Now().UTC().Add(-24 * time.Hour)
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(user_id=?),0) FROM consultations WHERE created_at>=?", v.UserID, since).Scan(&totalDaily, &userDaily); err != nil {
		return nil, err
	}
	if userDaily >= limits.PerUserDaily || totalDaily >= limits.GlobalDaily {
		return nil, fmt.Errorf("consultation_quota_exceeded")
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(user_id=?),0) FROM consultations WHERE status IN ('queued','running')", v.UserID).Scan(&active, &userActive); err != nil {
		return nil, err
	}
	if userActive >= limits.PerUserActive {
		return nil, fmt.Errorf("consultation_in_progress")
	}
	if active >= limits.QueueSize {
		return nil, fmt.Errorf("consultation_queue_full")
	}
	var requestKey any
	if key != "" {
		requestKey = key
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO consultations(studio_json,parent_consultation_id,id,user_id,module,photo_url,garment_url,presentation,preferences,include_beauty,status,analysis,result_image_url,error_code,error_detail,workflow_trace,created_at,updated_at,request_key,request_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.StudioJSON, v.ParentConsultationID, v.ID, v.UserID, v.Module, v.PhotoURL, v.GarmentURL, v.Presentation, v.Preferences, v.IncludeBeauty, v.Status, v.Analysis, v.ResultImageURL, v.ErrorCode, v.ErrorDetail, v.WorkflowTrace, v.CreatedAt, v.UpdatedAt, requestKey, fingerprint[:])
	if err != nil {
		return nil, err
	}
	return v, tx.Commit()
}

// Running jobs are never replayed automatically: a lost response may already
// have been charged by the provider. After the hard timeout, mark them failed.
func (s *Store) ClaimConsultation(ctx context.Context, concurrency int) (*domain.Consultation, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lock(ctx, tx, "consultations"); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE consultations SET status='failed',error_code='execution_interrupted',error_detail='',updated_at=UTC_TIMESTAMP(6) WHERE status='running' AND updated_at<?", time.Now().UTC().Add(-11*time.Minute)); err != nil {
		return nil, err
	}
	var running int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM consultations WHERE status='running'").Scan(&running); err != nil {
		return nil, err
	}
	if running >= concurrency {
		return nil, tx.Commit()
	}
	v, err := scanConsultation(tx.QueryRowContext(ctx, "SELECT "+consultationColumns+" FROM consultations WHERE status='queued' ORDER BY created_at,id LIMIT 1 FOR UPDATE"))
	if err == sql.ErrNoRows {
		return nil, tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	v.Status = domain.StatusRunning
	v.UpdatedAt = time.Now().UTC()
	if _, err = tx.ExecContext(ctx, "UPDATE consultations SET status=?,updated_at=? WHERE id=? AND status='queued'", v.Status, v.UpdatedAt, v.ID); err != nil {
		return nil, err
	}
	return v, tx.Commit()
}

func (s *Store) CleanupExpired(ctx context.Context) error {
	for _, statement := range []string{"DELETE FROM rate_limits WHERE expires_at<UTC_TIMESTAMP(6)", "DELETE FROM email_codes WHERE expires_at<UTC_TIMESTAMP(6)", "DELETE FROM sessions WHERE expires_at<UTC_TIMESTAMP(6)"} {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

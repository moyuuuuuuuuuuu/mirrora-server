package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"mirror/server/internal/domain"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "mirrora_fix_test" {
		t.Fatal("tests require the isolated mirrora_fix_test database")
	}
	cfg.DBName = ""
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	name := "mirrora_test_" + strings.ToLower(fmt.Sprintf("%x", time.Now().UnixNano()))
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	cfg.DBName = name
	store, err := Open(cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close(); admin.Exec("DROP DATABASE " + name); admin.Close() })
	return store
}
func user(t *testing.T, s *Store, number int) *User {
	t.Helper()
	u, err := s.CreateSession(t.Context(), fmt.Sprintf("user%d@example.test", number), "fixture", fmt.Sprintf("token%d", number), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return u
}
func consultation(u *User, number int) *domain.Consultation {
	now := time.Now().UTC()
	return &domain.Consultation{ID: fmt.Sprintf("%024d", number), UserID: u.ID, Module: "hair", PhotoURL: fmt.Sprintf("https://fixture.bj.bcebos.com/uploads/%d/photo.png", u.ID), Presentation: "不限定", Status: domain.StatusQueued, CreatedAt: now, UpdatedAt: now}
}
func TestEmailLimitsSurviveConsumptionAndConcurrentRequests(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	if err := s.SaveEmailCode(ctx, "cooldown@example.test", Hash("123456"), now.Add(time.Minute), now, "ip-a"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConsumeEmailCode(ctx, "cooldown@example.test", "123456"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveEmailCode(ctx, "cooldown@example.test", Hash("123456"), now.Add(time.Minute), now.Add(time.Second), "ip-b"); err == nil {
		t.Fatal("consumption cleared cooldown")
	}
	for i := 0; i < 10; i++ {
		email := fmt.Sprintf("quota%d@example.test", i)
		if err := s.SaveEmailCode(ctx, email, Hash("123456"), now.Add(time.Hour), now, "ip-c"); err != nil {
			t.Fatal(err)
		}
		if err := s.ConsumeEmailCode(ctx, email, "123456"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveEmailCode(ctx, "quota11@example.test", Hash("123456"), now.Add(time.Hour), now, "ip-c"); err == nil {
		t.Fatal("consumption cleared IP quota")
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.SaveEmailCode(ctx, "race@example.test", Hash("123456"), now.Add(time.Hour), now, "ip-race")
			if err == nil {
				accepted.Add(1)
			} else if err.Error() != "rate_limited" {
				t.Errorf("unexpected concurrent error: %v", err)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted concurrent sends: %d", accepted.Load())
	}
}
func TestAtomicAdmissionAndIdempotency(t *testing.T) {
	s := fixture(t)
	u := user(t, s, 1)
	limits := ConsultationLimits{PerUserDaily: 10, GlobalDaily: 100, PerUserActive: 1, QueueSize: 50, Concurrency: 2}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.ReserveConsultation(t.Context(), consultation(u, i+1), fmt.Sprintf("request-%d", i), Hash(fmt.Sprintf("request-%d", i)), limits)
			if err == nil {
				accepted.Add(1)
			} else if err.Error() != "consultation_in_progress" {
				t.Errorf("unexpected admission error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted active jobs: %d", accepted.Load())
	}
	s.DB.Exec("UPDATE consultations SET status='succeeded'")
	first, err := s.ReserveConsultation(t.Context(), consultation(u, 100), "stable-request", Hash("body"), limits)
	if err != nil {
		t.Fatal(err)
	}
	same, err := s.ReserveConsultation(t.Context(), consultation(u, 101), "stable-request", Hash("body"), limits)
	if err != nil || first.ID != same.ID {
		t.Fatalf("retry not deduplicated: %v", err)
	}
	if _, err := s.ReserveConsultation(t.Context(), consultation(u, 102), "stable-request", Hash("different"), limits); err == nil {
		t.Fatal("changed body accepted under same request key")
	}
}
func TestQuotaAcrossUsersAndWorkerClaims(t *testing.T) {
	s := fixture(t)
	u := user(t, s, 1)
	v := user(t, s, 2)
	limits := ConsultationLimits{PerUserDaily: 1, GlobalDaily: 2, PerUserActive: 1, QueueSize: 50, Concurrency: 1}
	if _, err := s.ReserveConsultation(t.Context(), consultation(u, 1), "a", Hash("a"), limits); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReserveConsultation(t.Context(), consultation(v, 2), "b", Hash("b"), limits); err != nil {
		t.Fatal(err)
	}
	claimed := make(chan *domain.Consultation, 20)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := s.ClaimConsultation(t.Context(), 1)
			if err != nil {
				t.Error(err)
			} else if item != nil {
				claimed <- item
			}
		}()
	}
	wg.Wait()
	close(claimed)
	if len(claimed) != 1 {
		t.Fatalf("claims beyond global concurrency: %d", len(claimed))
	}
	for item := range claimed {
		s.DB.Exec("UPDATE consultations SET updated_at=? WHERE id=?", time.Now().Add(-12*time.Minute), item.ID)
		next, err := s.ClaimConsultation(t.Context(), 1)
		if err != nil || next == nil || next.ID == item.ID {
			t.Fatalf("stale running task replayed: %v", err)
		}
		old, err := s.GetByID(t.Context(), item.ID)
		if err != nil || old.Status != domain.StatusFailed || old.ErrorCode != "execution_interrupted" {
			t.Fatal("stale task not terminated")
		}
		item.Status = domain.StatusSucceeded
		if err = s.UpdateConsultation(t.Context(), item); err != nil {
			t.Fatal(err)
		}
		old, _ = s.GetByID(t.Context(), item.ID)
		if old.Status != domain.StatusFailed {
			t.Fatal("late worker overwrote terminated task")
		}
	}
	s.DB.Exec("UPDATE consultations SET status='succeeded'")
	if _, err := s.ReserveConsultation(t.Context(), consultation(u, 3), "c", Hash("c"), limits); err == nil {
		t.Fatal("daily quota bypassed")
	}
	w := user(t, s, 3)
	if _, err := s.ReserveConsultation(t.Context(), consultation(w, 4), "d", Hash("d"), limits); err == nil {
		t.Fatal("global quota bypassed")
	}
}
func TestProfileNoOpAndPasswordRevocation(t *testing.T) {
	s := fixture(t)
	u := user(t, s, 1)
	if _, err := s.UpdateUser(t.Context(), u.ID, "fixture", ""); err != nil {
		t.Fatalf("no-op profile rejected: %v", err)
	}
	if _, ok := s.Authenticate(t.Context(), "token1"); !ok {
		t.Fatal("missing original session")
	}
	if err := s.SetPasswordHash(t.Context(), u.ID, []byte("fixture-password-hash")); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(t.Context(), "token1"); ok {
		t.Fatal("old token survived password change")
	}
}
func TestLimitCounterAcrossStoreInstances(t *testing.T) {
	s := fixture(t)
	other := &Store{DB: s.DB}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := s
			if i%2 == 0 {
				store = other
			}
			err := store.TakeLimits(context.Background(), Limit{"shared", 10, time.Minute}, Limit{"global", 20, time.Minute})
			if err == nil {
				accepted.Add(1)
			} else if err.Error() != "rate_limited" {
				t.Errorf("unexpected counter error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 10 {
		t.Fatalf("accepted requests across instances: %d", accepted.Load())
	}
}

func TestPasswordChangeRejectsStaleVerification(t *testing.T) {
	s := fixture(t)
	u := user(t, s, 1)
	old := []byte("old-hash")
	newHash := []byte("new-hash")
	if err := s.SetPasswordHash(t.Context(), u.ID, old, []byte(nil)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPasswordHash(t.Context(), u.ID, newHash, old); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUserSession(t.Context(), u.ID, "stale-token", time.Now().Add(time.Hour), old); err == nil {
		t.Fatal("old verified password created session after reset")
	}
	if err := s.SetPasswordHash(t.Context(), u.ID, []byte("parallel-change"), old); err == nil {
		t.Fatal("parallel stale password change overwrote new password")
	}
	if err := s.CreateUserSession(t.Context(), u.ID, "fresh-token", time.Now().Add(time.Hour), newHash); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(t.Context(), "fresh-token"); !ok {
		t.Fatal("current verification rejected")
	}
}

func TestConcurrentStartupMigrations(t *testing.T) {
	s := fixture(t)
	var name string
	if err := s.DB.QueryRow("SELECT DATABASE()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("ALTER TABLE consultations DROP INDEX idx_consultations_request, DROP COLUMN request_key, DROP COLUMN request_hash, DROP INDEX idx_consultations_created"); err != nil {
		t.Fatal(err)
	}
	cfg, err := mysql.ParseDSN(os.Getenv("TEST_DATABASE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = name
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other, err := Open(cfg.FormatDSN())
			if err != nil {
				t.Errorf("simultaneous migration: %v", err)
				return
			}
			other.Close()
		}()
	}
	wg.Wait()
}

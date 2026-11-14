package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"mirror/server/internal/domain"
)

var ErrNotFound = errors.New("not found")

type Store struct{ DB *sql.DB }

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect mysql: %w", err)
	}
	s := &Store{DB: db}
	migrationCtx, migrationCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer migrationCancel()
	if err = s.migrate(migrationCtx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate(ctx context.Context) error {
	// Keep the advisory lock on one connection for all DDL operations, so
	// simultaneous replica starts cannot race column/index creation.
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var acquired int
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT('mirrora:',LEFT(SHA2(DATABASE(),256),32)),10)").Scan(&acquired); err != nil || acquired != 1 {
		return fmt.Errorf("cannot acquire migration lock")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(releaseCtx, "DO RELEASE_LOCK(CONCAT('mirrora:',LEFT(SHA2(DATABASE(),256),32)))")
	}()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS operation_locks(lock_key BINARY(32) NOT NULL PRIMARY KEY) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS rate_limits(limit_key BINARY(32) NOT NULL PRIMARY KEY, uses INT NOT NULL, expires_at DATETIME(6) NOT NULL, INDEX idx_rate_expires(expires_at)) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS users (
			id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
			email VARCHAR(254) NOT NULL UNIQUE,
			nickname VARCHAR(120) NOT NULL,
			avatar_url TEXT NOT NULL,
			password_hash VARBINARY(60) NULL,
			created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS email_codes (
			email VARCHAR(254) NOT NULL PRIMARY KEY,
			code_hash BINARY(32) NOT NULL,
			expires_at DATETIME(6) NOT NULL,
			sent_at DATETIME(6) NOT NULL,
			attempts TINYINT UNSIGNED NOT NULL DEFAULT 0,
			request_ip VARCHAR(45) NOT NULL,
			INDEX idx_email_codes_ip_sent (request_ip, sent_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash BINARY(32) NOT NULL PRIMARY KEY,
			user_id BIGINT NOT NULL,
			expires_at DATETIME(6) NOT NULL,
			created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
			CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			INDEX idx_sessions_user (user_id), INDEX idx_sessions_expires (expires_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS person_bases(id CHAR(24) PRIMARY KEY,user_id BIGINT NOT NULL,data MEDIUMTEXT NOT NULL,confirmed BOOLEAN NOT NULL DEFAULT FALSE,created_at DATETIME(6) NOT NULL,INDEX idx_person_base_user(user_id),CONSTRAINT fk_person_base_user FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS consultations (
			id CHAR(24) NOT NULL PRIMARY KEY,
			user_id BIGINT NOT NULL,
			module VARCHAR(20) NOT NULL,
			photo_url TEXT NOT NULL,
			garment_url TEXT NOT NULL,
			presentation VARCHAR(20) NOT NULL,
			preferences TEXT NOT NULL,
			include_beauty BOOLEAN NOT NULL DEFAULT FALSE,
			status VARCHAR(20) NOT NULL,
			analysis MEDIUMTEXT NOT NULL,
			result_image_url TEXT NOT NULL,
			error_code VARCHAR(255) NOT NULL,
			error_detail MEDIUMTEXT NOT NULL,
			created_at DATETIME(6) NOT NULL,
			updated_at DATETIME(6) NOT NULL,
			CONSTRAINT fk_consultations_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			INDEX idx_consultations_user_created (user_id, created_at), INDEX idx_consultations_status (status)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}
	for _, statement := range statements {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate mysql: %w", err)
		}
	}
	var avatarColumnCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='users' AND COLUMN_NAME='avatar_url'`).Scan(&avatarColumnCount); err != nil {
		return fmt.Errorf("inspect users avatar column: %w", err)
	}
	if avatarColumnCount == 0 {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE users ADD COLUMN avatar_url TEXT NOT NULL AFTER nickname`); err != nil {
			return fmt.Errorf("add users avatar column: %w", err)
		}
	}
	var passwordColumnCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='users' AND COLUMN_NAME='password_hash'`).Scan(&passwordColumnCount); err != nil {
		return fmt.Errorf("inspect users password column: %w", err)
	}
	if passwordColumnCount == 0 {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE users ADD COLUMN password_hash VARBINARY(60) NULL AFTER avatar_url`); err != nil {
			return fmt.Errorf("add users password column: %w", err)
		}
	}
	var errorDetailColumnCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='consultations' AND COLUMN_NAME='error_detail'`).Scan(&errorDetailColumnCount); err != nil {
		return fmt.Errorf("inspect consultations error detail column: %w", err)
	}
	if errorDetailColumnCount == 0 {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE consultations ADD COLUMN error_detail MEDIUMTEXT NOT NULL AFTER error_code`); err != nil {
			return fmt.Errorf("add consultations error detail column: %w", err)
		}
	}
	var traceColumnCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='consultations' AND COLUMN_NAME='workflow_trace'`).Scan(&traceColumnCount); err != nil {
		return fmt.Errorf("inspect consultations workflow trace column: %w", err)
	}
	if traceColumnCount == 0 {
		if _, err := s.DB.ExecContext(ctx, `ALTER TABLE consultations ADD COLUMN workflow_trace TEXT NOT NULL AFTER error_detail`); err != nil {
			return fmt.Errorf("add consultations workflow trace column: %w", err)
		}
	}

	for _, column := range []struct{ name, definition string }{
		{"studio_json", "MEDIUMTEXT NULL"},
		{"parent_consultation_id", "VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''"},
		{"request_key", "VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL"},
		{"request_hash", "BINARY(32) NULL"},
	} {
		var count int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='consultations' AND COLUMN_NAME=?`, column.name).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := s.DB.ExecContext(ctx, "ALTER TABLE consultations ADD COLUMN "+column.name+" "+column.definition); err != nil {
				return err
			}
		}
	}
	for _, index := range []struct{ name, definition string }{
		{"idx_consultations_request", "UNIQUE INDEX idx_consultations_request(user_id,request_key)"},
		{"idx_consultations_created", "INDEX idx_consultations_created(created_at)"},
	} {
		var indexCount int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='consultations' AND INDEX_NAME=?`, index.name).Scan(&indexCount); err != nil {
			return err
		}
		if indexCount == 0 {
			if _, err := s.DB.ExecContext(ctx, "ALTER TABLE consultations ADD "+index.definition); err != nil {
				return err
			}
		}
	}
	return nil
}

func Hash(value string) [32]byte { return sha256.Sum256([]byte(value)) }

func (s *Store) SaveEmailCode(ctx context.Context, email string, hash [32]byte, expiresAt, sentAt time.Time, ip string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = takeLimits(ctx, tx, sentAt, []Limit{{"email:cooldown:" + email, 1, time.Minute}, {"email:ip:" + ip, 10, time.Hour}, {"email:global", 100, time.Hour}}); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO email_codes(email,code_hash,expires_at,sent_at,attempts,request_ip) VALUES(?,?,?,?,0,?) ON DUPLICATE KEY UPDATE code_hash=VALUES(code_hash),expires_at=VALUES(expires_at),sent_at=VALUES(sent_at),attempts=0,request_ip=VALUES(request_ip)`, email, hash[:], expiresAt, sentAt, ip)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteEmailCode(ctx context.Context, email string) {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM email_codes WHERE email=?`, email)
}

func (s *Store) ConsumeEmailCode(ctx context.Context, email, code string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hash []byte
	var expires time.Time
	var attempts int
	if err = tx.QueryRowContext(ctx, `SELECT code_hash,expires_at,attempts FROM email_codes WHERE email=? FOR UPDATE`, email).Scan(&hash, &expires, &attempts); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("invalid_or_expired_code")
		}
		return err
	}
	if time.Now().After(expires) || attempts >= 5 {
		_, _ = tx.ExecContext(ctx, `DELETE FROM email_codes WHERE email=?`, email)
		_ = tx.Commit()
		return fmt.Errorf("invalid_or_expired_code")
	}
	want := Hash(code)
	if subtle.ConstantTimeCompare(hash, want[:]) != 1 {
		_, _ = tx.ExecContext(ctx, `UPDATE email_codes SET attempts=attempts+1 WHERE email=?`, email)
		_ = tx.Commit()
		return fmt.Errorf("invalid_or_expired_code")
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM email_codes WHERE email=?`, email); err != nil {
		return err
	}
	return tx.Commit()
}

type User struct {
	ID          int64  `json:"-"`
	Email       string `json:"email"`
	Nickname    string `json:"nickname"`
	AvatarURL   string `json:"avatar"`
	HasPassword bool   `json:"has_password"`
}

func (s *Store) CreateSession(ctx context.Context, email, nickname, token string, expires time.Time) (*User, error) {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users(email,nickname,avatar_url) VALUES(?,?,'') ON DUPLICATE KEY UPDATE email=VALUES(email)`, email, nickname)
	if err != nil {
		return nil, err
	}
	user := new(User)
	if err = s.DB.QueryRowContext(ctx, `SELECT id,email,nickname,avatar_url,password_hash IS NOT NULL AND LENGTH(password_hash)>0 FROM users WHERE email=?`, email).Scan(&user.ID, &user.Email, &user.Nickname, &user.AvatarURL, &user.HasPassword); err != nil {
		return nil, err
	}
	err = s.CreateUserSession(ctx, user.ID, token, expires)
	return user, err
}

func (s *Store) GetUser(ctx context.Context, id int64) (*User, error) {
	user := new(User)
	err := s.DB.QueryRowContext(ctx, `SELECT id,email,nickname,avatar_url,password_hash IS NOT NULL AND LENGTH(password_hash)>0 FROM users WHERE id=?`, id).Scan(&user.ID, &user.Email, &user.Nickname, &user.AvatarURL, &user.HasPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return user, err
}

func (s *Store) GetUserPassword(ctx context.Context, email string) (*User, []byte, error) {
	user := new(User)
	var passwordHash []byte
	err := s.DB.QueryRowContext(ctx, `SELECT id,email,nickname,avatar_url,password_hash IS NOT NULL AND LENGTH(password_hash)>0,password_hash FROM users WHERE email=?`, email).Scan(&user.ID, &user.Email, &user.Nickname, &user.AvatarURL, &user.HasPassword, &passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	return user, passwordHash, err
}

func (s *Store) GetPasswordHash(ctx context.Context, id int64) ([]byte, error) {
	var passwordHash []byte
	err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id=?`, id).Scan(&passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return passwordHash, err
}

func (s *Store) SetPasswordHash(ctx context.Context, id int64, passwordHash []byte, expected ...[]byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lock(ctx, tx, fmt.Sprintf("user:%d", id)); err != nil {
		return err
	}
	var current []byte
	if err = tx.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=? FOR UPDATE", id).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if len(expected) > 0 && !bytes.Equal(current, expected[0]) {
		return fmt.Errorf("invalid_current_password")
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET password_hash=? WHERE id=?`, passwordHash, id)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateUserSession(ctx context.Context, userID int64, token string, expires time.Time, expected ...[]byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lock(ctx, tx, fmt.Sprintf("user:%d", userID)); err != nil {
		return err
	}
	if len(expected) > 0 {
		var current []byte
		if err = tx.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=? FOR UPDATE", userID).Scan(&current); err != nil {
			return err
		}
		if !bytes.Equal(current, expected[0]) {
			return fmt.Errorf("invalid_credentials")
		}
	}
	h := Hash(token)
	if _, err = tx.ExecContext(ctx, `INSERT INTO sessions(token_hash,user_id,expires_at) VALUES(?,?,?)`, h[:], userID, expires); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateUser(ctx context.Context, id int64, nickname, avatarURL string) (*User, error) {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET nickname=?,avatar_url=? WHERE id=?`, nickname, avatarURL, id)
	if err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

func (s *Store) Authenticate(ctx context.Context, token string) (int64, bool) {
	if token == "" {
		return 0, false
	}
	h := Hash(token)
	var id int64
	var expires time.Time
	err := s.DB.QueryRowContext(ctx, `SELECT user_id,expires_at FROM sessions WHERE token_hash=?`, h[:]).Scan(&id, &expires)
	if err != nil || time.Now().After(expires) {
		if err == nil {
			_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, h[:])
		}
		return 0, false
	}
	return id, true
}

func (s *Store) InsertConsultation(ctx context.Context, v *domain.Consultation) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO consultations(studio_json,parent_consultation_id,id,user_id,module,photo_url,garment_url,presentation,preferences,include_beauty,status,analysis,result_image_url,error_code,error_detail,workflow_trace,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.StudioJSON, v.ParentConsultationID, v.ID, v.UserID, v.Module, v.PhotoURL, v.GarmentURL, v.Presentation, v.Preferences, v.IncludeBeauty, v.Status, v.Analysis, v.ResultImageURL, v.ErrorCode, v.ErrorDetail, v.WorkflowTrace, v.CreatedAt, v.UpdatedAt)
	return err
}

func scanConsultation(row interface{ Scan(...any) error }) (*domain.Consultation, error) {
	v := new(domain.Consultation)
	err := row.Scan(&v.StudioJSON, &v.ParentConsultationID, &v.ID, &v.UserID, &v.Module, &v.PhotoURL, &v.GarmentURL, &v.Presentation, &v.Preferences, &v.IncludeBeauty, &v.Status, &v.Analysis, &v.ResultImageURL, &v.ErrorCode, &v.ErrorDetail, &v.WorkflowTrace, &v.CreatedAt, &v.UpdatedAt)
	if err == nil && v.StudioJSON != "" {
		err = json.Unmarshal([]byte(v.StudioJSON), &v.Studio)
	}
	return v, err
}

const consultationColumns = `COALESCE(studio_json,''),parent_consultation_id,id,user_id,module,photo_url,garment_url,presentation,preferences,include_beauty,status,analysis,result_image_url,error_code,error_detail,workflow_trace,created_at,updated_at`

func (s *Store) GetConsultation(ctx context.Context, userID int64, id string) (*domain.Consultation, error) {
	v, err := scanConsultation(s.DB.QueryRowContext(ctx, `SELECT `+consultationColumns+` FROM consultations WHERE id=? AND user_id=?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}
func (s *Store) GetByID(ctx context.Context, id string) (*domain.Consultation, error) {
	v, err := scanConsultation(s.DB.QueryRowContext(ctx, `SELECT `+consultationColumns+` FROM consultations WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}
func (s *Store) ListConsultations(ctx context.Context, userID int64, page, pageSize int, module string) ([]*domain.Consultation, int64, error) {
	where := ` WHERE user_id=?`
	args := []any{userID}
	if module != "" {
		where += ` AND module=?`
		args = append(args, module)
	}
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM consultations`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.DB.QueryContext(ctx, `SELECT `+consultationColumns+` FROM consultations`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*domain.Consultation{}
	for rows.Next() {
		v, e := scanConsultation(rows)
		if e != nil {
			return nil, 0, e
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

func (s *Store) SucceededModules(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT module,analysis,result_image_url FROM consultations WHERE user_id=? AND status=?`, userID, domain.StatusSucceeded)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	modules := []string{}
	seen := map[string]bool{}
	for rows.Next() {
		var module, analysis, image string
		if err := rows.Scan(&module, &analysis, &image); err != nil {
			return nil, err
		}
		if !seen[module] && domain.ResultFailure(analysis, image) == "" {
			modules = append(modules, module)
			seen[module] = true
		}
	}
	return modules, rows.Err()
}
func (s *Store) Pending(ctx context.Context) ([]*domain.Consultation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+consultationColumns+` FROM consultations WHERE status IN ('queued','running')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Consultation{}
	for rows.Next() {
		v, e := scanConsultation(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) UpdateConsultation(ctx context.Context, v *domain.Consultation) error {
	// Claiming another queued job can deadlock with a terminal status update.
	// Retry only this idempotent SQL write, never the paid provider call.
	for attempt := 0; ; attempt++ {
		_, err := s.DB.ExecContext(ctx, `UPDATE consultations SET status=?,analysis=?,result_image_url=?,error_code=?,error_detail=?,workflow_trace=?,updated_at=? WHERE id=? AND status='running'`, v.Status, v.Analysis, v.ResultImageURL, v.ErrorCode, v.ErrorDetail, v.WorkflowTrace, v.UpdatedAt, v.ID)
		var dbErr *mysql.MySQLError
		if attempt >= 2 || !errors.As(err, &dbErr) || dbErr.Number != 1213 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
		}
	}
}

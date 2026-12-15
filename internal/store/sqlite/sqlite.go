package sqlite

import (
	"context"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/store"
)

//go:embed migrations/0001_init.sql
var initMigrationSQL string

const (
	timeLayout               = "2006-01-02T15:04:05.000000000Z"
	idempotencyTTL           = 24 * time.Hour
	maxIdempotencyKeysPerUsr = 100
	maxAuditLogRows          = 10000
	maxRefreshGraceUses      = 3
)

// SQLiteStore implements store.Store backed by SQLite with WAL, secure_delete, and immediate write locks.
type SQLiteStore struct {
	db       *sql.DB
	filePath string
}

// Open opens and migrates the SQLite database with production-safe pragmas and 0600 file permissions.
func Open(ctx context.Context, dsn string) (*SQLiteStore, error) {
	filePath, isFileBacked := extractSQLiteFilePath(dsn)
	if isFileBacked {
		if err := ensureParentDir(filePath); err != nil {
			return nil, err
		}
	}

	fullDSN := applyPragmasToDSN(dsn, isFileBacked)
	db, err := sql.Open("sqlite", fullDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single open connection guarantees SQLite write safety and keeps :memory: DBs alive.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	pragmas := []string{
		`PRAGMA foreign_keys = ON;`,
		`PRAGMA busy_timeout = 5000;`,
		`PRAGMA secure_delete = ON;`,
		`PRAGMA temp_store = MEMORY;`,
		`PRAGMA cache_size = -8000;`,
	}
	if isFileBacked {
		pragmas = append(pragmas,
			`PRAGMA journal_mode = WAL;`,
			`PRAGMA synchronous = NORMAL;`,
			`PRAGMA journal_size_limit = 67108864;`,
		)
	}
	for _, stmt := range pragmas {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply sqlite pragma %q: %w", stmt, err)
		}
	}

	if _, err := db.ExecContext(ctx, initMigrationSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply migration 0001: %w", err)
	}

	if err := ensureSchemaUpgrades(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade sqlite schema: %w", err)
	}

	if isFileBacked {
		if err := enforceFilePermissions(filePath); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("chmod sqlite file: %w", err)
		}
	}

	return &SQLiteStore{db: db, filePath: filePath}, nil
}

func extractSQLiteFilePath(dsn string) (string, bool) {
	if config.IsInMemorySQLiteDSN(dsn) {
		return "", false
	}
	trimmed := strings.TrimSpace(dsn)
	pathPart := trimmed
	if idx := strings.IndexByte(pathPart, '?'); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	if strings.HasPrefix(strings.ToLower(pathPart), "file:") {
		pathPart = pathPart[len("file:"):]
		if strings.HasPrefix(pathPart, "//localhost/") {
			pathPart = pathPart[len("//localhost"):]
		} else if strings.HasPrefix(pathPart, "///") {
			pathPart = pathPart[2:]
		}
	}
	pathPart = strings.TrimSpace(pathPart)
	if pathPart == "" || strings.EqualFold(pathPart, ":memory:") {
		return "", false
	}
	return pathPart, true
}

func ensureParentDir(filePath string) error {
	dir := filepath.Dir(filePath)
	if dir == "" || dir == "." {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create sqlite parent directory %q: %w", dir, err)
	}
	return nil
}

func enforceFilePermissions(filePath string) error {
	if _, err := os.Stat(filePath); err == nil {
		if err := os.Chmod(filePath, 0o600); err != nil {
			return err
		}
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := filePath + suffix
		if _, err := os.Stat(sidecar); err == nil {
			_ = os.Chmod(sidecar, 0o600)
		}
	}
	return nil
}

func applyPragmasToDSN(dsn string, isFileBacked bool) string {
	pragmas := "_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=secure_delete(1)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)"
	if isFileBacked {
		pragmas += "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(67108864)"
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&" + pragmas
	}
	return dsn + "?" + pragmas
}

// ensureSchemaUpgrades safely adds columns, tables, and indexes introduced across releases
// when opening pre-existing local SQLite databases.
func ensureSchemaUpgrades(ctx context.Context, db *sql.DB) error {
	upgrades := []struct {
		table  string
		column string
		alter  string
	}{
		{"otp_challenges", "purpose", `ALTER TABLE otp_challenges ADD COLUMN purpose TEXT NOT NULL DEFAULT 'login'`},
		{"refresh_tokens", "grace_used_count", `ALTER TABLE refresh_tokens ADD COLUMN grace_used_count INTEGER NOT NULL DEFAULT 0`},
		{"idempotency_keys", "request_sha256", `ALTER TABLE idempotency_keys ADD COLUMN request_sha256 TEXT NOT NULL DEFAULT ''`},
		{"idempotency_keys", "expires_at", `ALTER TABLE idempotency_keys ADD COLUMN expires_at TEXT NOT NULL DEFAULT ''`},
		{"users", "quota_bytes_override", `ALTER TABLE users ADD COLUMN quota_bytes_override INTEGER`},
		{"users", "disabled_at", `ALTER TABLE users ADD COLUMN disabled_at TEXT`},
		{"audit_logs", "user_id", `ALTER TABLE audit_logs ADD COLUMN user_id TEXT NOT NULL DEFAULT ''`},
	}

	for _, u := range upgrades {
		exists, err := columnExists(ctx, db, u.table, u.column)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := db.ExecContext(ctx, u.alter); err != nil {
				return fmt.Errorf("alter %s add %s: %w", u.table, u.column, err)
			}
		}
	}

	ddlStatements := []string{
		`CREATE TABLE IF NOT EXISTS admin_revoked_sessions (
			sid TEXT PRIMARY KEY,
			expires_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS admin_sessions (
			id TEXT PRIMARY KEY,
			ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			revoked_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS daily_metrics (
			day TEXT NOT NULL,
			metric TEXT NOT NULL,
			count INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (day, metric)
		)`,
		`CREATE TABLE IF NOT EXISTS system_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_admin_revoked_sessions_expires ON admin_revoked_sessions (expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_admin_sessions_active ON admin_sessions (revoked_at, expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_users_created_at ON users (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_users_disabled_at ON users (disabled_at)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_blobs_updated_at ON vault_blobs (updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_blobs_slot_size ON vault_blobs (slot, byte_size)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_blobs_user_summary ON vault_blobs (user_id, slot, revision, etag, byte_size, updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_snapshots_slot_size ON vault_snapshots (slot, byte_size)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_snapshots_user_id_size ON vault_snapshots (user_id, id, byte_size)`,
		`CREATE INDEX IF NOT EXISTS idx_vault_snapshots_created_at ON vault_snapshots (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user_id ON refresh_tokens (user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_refresh_tokens_expires ON refresh_tokens (expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_refresh_tokens_revoked ON refresh_tokens (revoked_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions (expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_revoked ON sessions (revoked_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_created_at ON sessions (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_last_used_at ON sessions (last_used_at)`,
		`CREATE INDEX IF NOT EXISTS idx_otp_challenges_expires ON otp_challenges (expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_action_id ON audit_logs (action, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_status_id ON audit_logs (status, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_id ON audit_logs (actor, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_user_id ON audit_logs (user_id, id DESC)`,
	}
	for _, stmt := range ddlStatements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply schema upgrade DDL: %w", err)
		}
	}
	return nil
}

func columnExists(ctx context.Context, db *sql.DB, table, column string) (bool, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *SQLiteStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *SQLiteStore) Close() error {
	if s.db != nil {
		_, _ = s.db.Exec(`PRAGMA optimize;`)
	}
	return s.db.Close()
}

// CheckpointWAL truncates the SQLite WAL file, updates query planner stats, and re-enforces 0600 permissions.
func (s *SQLiteStore) CheckpointWAL(ctx context.Context) (domain.DBSizeStats, error) {
	if s.filePath != "" {
		if _, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE);`); err != nil {
			return domain.DBSizeStats{}, fmt.Errorf("wal checkpoint: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `PRAGMA optimize;`); err != nil {
			return domain.DBSizeStats{}, fmt.Errorf("pragma optimize: %w", err)
		}
		if err := enforceFilePermissions(s.filePath); err != nil {
			return domain.DBSizeStats{}, fmt.Errorf("enforce file permissions: %w", err)
		}
	}
	return s.dbSizeStats(ctx), nil
}

// BackupToFile writes a transactionally consistent, compacted SQLite backup via VACUUM INTO with 0600 perms.
func (s *SQLiteStore) BackupToFile(ctx context.Context, destPath string) error {
	if strings.TrimSpace(destPath) == "" {
		return errors.New("backup destination path must not be empty")
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		_ = os.Remove(destPath)
		return fmt.Errorf("chmod backup file: %w", err)
	}
	return nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func parseTime(v string) (time.Time, error) {
	if t, err := time.Parse(timeLayout, v); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, v)
}

func (s *SQLiteStore) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// --- Auth & Sessions ---

func (s *SQLiteStore) CreateOTPChallenge(ctx context.Context, ch domain.OTPChallenge) error {
	purpose := ch.Purpose
	if purpose == "" {
		purpose = domain.OTPPurposeLogin
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(ch.CreatedAt)
		// Invalidate any older unconsumed challenges for the same (email, purpose).
		if _, err := tx.ExecContext(ctx,
			`UPDATE otp_challenges SET consumed_at = ? WHERE email = ? AND purpose = ? AND consumed_at IS NULL`,
			nowStr, ch.Email, purpose,
		); err != nil {
			return fmt.Errorf("invalidate prior otp challenges: %w", err)
		}

		_, err := tx.ExecContext(ctx,
			`INSERT INTO otp_challenges (id, email, purpose, code_hash, attempts, max_attempts, expires_at, consumed_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
			ch.ID, ch.Email, purpose, ch.CodeHash, ch.Attempts, ch.MaxAttempts, formatTime(ch.ExpiresAt), nowStr,
		)
		if err != nil {
			return fmt.Errorf("insert otp challenge: %w", err)
		}
		return nil
	})
}

// VerifyAndConsumeOTP atomically verifies and consumes or increments an OTP challenge
// inside a single IMMEDIATE transaction, eliminating TOCTOU race conditions.
func (s *SQLiteStore) VerifyAndConsumeOTP(ctx context.Context, email, purpose, expectedHash string, now time.Time) (store.VerifyOTPStatus, error) {
	if purpose == "" {
		purpose = domain.OTPPurposeLogin
	}
	var status store.VerifyOTPStatus
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var (
			id          string
			codeHash    string
			attempts    int
			maxAttempts int
			expiresStr  string
		)
		err := tx.QueryRowContext(ctx,
			`SELECT id, code_hash, attempts, max_attempts, expires_at
			 FROM otp_challenges
			 WHERE email = ? AND purpose = ? AND consumed_at IS NULL
			 ORDER BY created_at DESC
			 LIMIT 1`,
			email, purpose,
		).Scan(&id, &codeHash, &attempts, &maxAttempts, &expiresStr)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				status = store.VerifyOTPNotFound
				return nil
			}
			return fmt.Errorf("lookup otp challenge: %w", err)
		}

		expiresAt, err := parseTime(expiresStr)
		if err != nil {
			return err
		}
		nowStr := formatTime(now)

		// Enforce expires_at > now
		if !expiresAt.After(now) {
			if _, err := tx.ExecContext(ctx,
				`UPDATE otp_challenges SET consumed_at = ? WHERE id = ? AND consumed_at IS NULL`,
				nowStr, id,
			); err != nil {
				return err
			}
			status = store.VerifyOTPExpired
			return nil
		}

		// Enforce attempts < max_attempts
		if attempts >= maxAttempts {
			if _, err := tx.ExecContext(ctx,
				`UPDATE otp_challenges SET consumed_at = ? WHERE id = ? AND consumed_at IS NULL`,
				nowStr, id,
			); err != nil {
				return err
			}
			status = store.VerifyOTPMaxAttempts
			return nil
		}

		if subtle.ConstantTimeCompare([]byte(expectedHash), []byte(codeHash)) == 1 {
			res, err := tx.ExecContext(ctx,
				`UPDATE otp_challenges
				 SET consumed_at = ?
				 WHERE id = ? AND consumed_at IS NULL AND attempts < max_attempts`,
				nowStr, id,
			)
			if err != nil {
				return err
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if affected != 1 {
				status = store.VerifyOTPNotFound
				return nil
			}
			status = store.VerifyOTPMatched
			return nil
		}

		// Mismatch: atomically increment attempts and consume if exhausted.
		exhausted := attempts+1 >= maxAttempts
		if _, err := tx.ExecContext(ctx,
			`UPDATE otp_challenges
			 SET attempts = attempts + 1,
			     consumed_at = CASE WHEN attempts + 1 >= max_attempts THEN ? ELSE consumed_at END
			 WHERE id = ? AND consumed_at IS NULL`,
			nowStr, id,
		); err != nil {
			return err
		}
		if exhausted {
			status = store.VerifyOTPMaxAttempts
		} else {
			status = store.VerifyOTPMismatch
		}
		return nil
	})
	return status, err
}

func scanUserRow(scanner interface{ Scan(...any) error }) (domain.User, error) {
	var (
		u           domain.User
		quotaOvr    sql.NullInt64
		disabledStr sql.NullString
		createdStr  string
		updatedStr  string
	)
	if err := scanner.Scan(&u.ID, &u.Email, &quotaOvr, &disabledStr, &createdStr, &updatedStr); err != nil {
		return domain.User{}, err
	}
	if quotaOvr.Valid && quotaOvr.Int64 > 0 {
		v := quotaOvr.Int64
		u.QuotaBytesOverride = &v
	}
	if disabledStr.Valid && disabledStr.String != "" {
		t, err := parseTime(disabledStr.String)
		if err != nil {
			return domain.User{}, err
		}
		u.DisabledAt = &t
	}
	var err error
	if u.CreatedAt, err = parseTime(createdStr); err != nil {
		return domain.User{}, err
	}
	if u.UpdatedAt, err = parseTime(updatedStr); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *SQLiteStore) UpsertUserByEmail(ctx context.Context, id, email string, now time.Time) (domain.User, error) {
	var u domain.User
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)
		_, err := tx.ExecContext(ctx,
			`INSERT INTO users (id, email, created_at, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(email) DO UPDATE SET updated_at = excluded.updated_at`,
			id, email, nowStr, nowStr,
		)
		if err != nil {
			return fmt.Errorf("upsert user: %w", err)
		}

		u, err = scanUserRow(tx.QueryRowContext(ctx,
			`SELECT id, email, quota_bytes_override, disabled_at, created_at, updated_at FROM users WHERE email = ?`, email,
		))
		if err != nil {
			return fmt.Errorf("select user: %w", err)
		}
		return nil
	})
	return u, err
}

func (s *SQLiteStore) GetUserByID(ctx context.Context, userID string) (domain.User, error) {
	u, err := scanUserRow(s.db.QueryRowContext(ctx,
		`SELECT id, email, quota_bytes_override, disabled_at, created_at, updated_at FROM users WHERE id = ?`, userID,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, store.ErrNotFound
		}
		return domain.User{}, err
	}
	return u, nil
}

func (s *SQLiteStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	u, err := scanUserRow(s.db.QueryRowContext(ctx,
		`SELECT id, email, quota_bytes_override, disabled_at, created_at, updated_at FROM users WHERE email = ?`, email,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, store.ErrNotFound
		}
		return domain.User{}, err
	}
	return u, nil
}

func (s *SQLiteStore) CountUsers(ctx context.Context) (int64, error) {
	var cnt int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}

// SetUserSuspended suspends or re-enables a user account. Suspending atomically revokes
// all active device sessions and refresh tokens for the user.
func (s *SQLiteStore) SetUserSuspended(ctx context.Context, userID string, suspended bool, now time.Time) (*time.Time, error) {
	var disabledAt *time.Time
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		nowUTC := now.UTC()
		nowStr := formatTime(nowUTC)
		var val any
		if suspended {
			val = nowStr
			t := nowUTC
			disabledAt = &t
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE users SET disabled_at = ?, updated_at = ? WHERE id = ?`,
			val, nowStr, userID,
		)
		if err != nil {
			return fmt.Errorf("update user suspension: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return store.ErrNotFound
		}
		if suspended {
			if _, err := tx.ExecContext(ctx,
				`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
				nowStr, userID,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE user_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
				nowStr, userID,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return disabledAt, err
}

// DeleteUserAccount atomically deletes the user (cascading sessions, refresh_tokens,
// vault_meta, vault_blobs, vault_snapshots, usage_quotas, idempotency_keys) AND
// deletes all otp_challenges rows associated with the user's email.
func (s *SQLiteStore) DeleteUserAccount(ctx context.Context, userID, email string) error {
	if err := s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM otp_challenges WHERE email = ?`, email); err != nil {
			return fmt.Errorf("delete user otp challenges: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	_, _ = s.CheckpointWAL(ctx)
	return nil
}

func (s *SQLiteStore) CreateSessionWithRefresh(ctx context.Context, sess domain.Session, rt domain.RefreshTokenRecord, maxSessions int, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)

		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (id, user_id, family_id, device_name, platform, created_at, last_used_at, expires_at, revoked_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			sess.ID, sess.UserID, sess.FamilyID, sess.DeviceName, sess.Platform,
			formatTime(sess.CreatedAt), formatTime(sess.LastUsedAt), formatTime(sess.ExpiresAt),
		)
		if err != nil {
			return fmt.Errorf("insert session: %w", err)
		}

		_, err = tx.ExecContext(ctx,
			`INSERT INTO refresh_tokens (token_hash, session_id, family_id, user_id, created_at, expires_at, rotated_at, grace_until, grace_next_token_enc, grace_used_count, revoked_at)
			 VALUES (?, ?, ?, ?, ?, ?, NULL, NULL, '', 0, NULL)`,
			rt.TokenHash, rt.SessionID, rt.FamilyID, rt.UserID,
			formatTime(rt.CreatedAt), formatTime(rt.ExpiresAt),
		)
		if err != nil {
			return fmt.Errorf("insert refresh token: %w", err)
		}

		// Evict oldest active sessions beyond maxSessions.
		if maxSessions > 0 {
			rows, err := tx.QueryContext(ctx,
				`SELECT id FROM sessions
				 WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?
				 ORDER BY last_used_at DESC, created_at DESC, id DESC`,
				sess.UserID, nowStr,
			)
			if err != nil {
				return fmt.Errorf("list active sessions: %w", err)
			}
			var activeIDs []string
			for rows.Next() {
				var sid string
				if err := rows.Scan(&sid); err != nil {
					_ = rows.Close()
					return err
				}
				activeIDs = append(activeIDs, sid)
			}
			_ = rows.Close()

			if len(activeIDs) > maxSessions {
				for _, evictID := range activeIDs[maxSessions:] {
					if _, err := tx.ExecContext(ctx,
						`UPDATE sessions SET revoked_at = ? WHERE id = ?`, nowStr, evictID,
					); err != nil {
						return err
					}
					if _, err := tx.ExecContext(ctx,
						`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE session_id = ? AND revoked_at IS NULL`,
						nowStr, evictID,
					); err != nil {
						return err
					}
				}
			}
		}

		return nil
	})
}

func (s *SQLiteStore) RotateRefreshToken(ctx context.Context, p store.RotateRefreshParams) (store.RotateRefreshOutcome, error) {
	var out store.RotateRefreshOutcome
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var (
			sessionID         string
			familyID          string
			userID            string
			expiresStr        string
			rotatedStr        sql.NullString
			graceUntilStr     sql.NullString
			graceNextTokenEnc string
			graceUsedCount    int
			tokenRevokedStr   sql.NullString
			sessCreatedStr    string
			sessRevokedStr    sql.NullString
			sessExpiresStr    string
			userEmail         string
			userDisabledStr   sql.NullString
		)

		err := tx.QueryRowContext(ctx,
			`SELECT rt.session_id, rt.family_id, rt.user_id, rt.expires_at,
			        rt.rotated_at, rt.grace_until, rt.grace_next_token_enc, rt.grace_used_count, rt.revoked_at,
			        s.created_at, s.revoked_at, s.expires_at, u.email, u.disabled_at
			 FROM refresh_tokens rt
			 JOIN sessions s ON s.id = rt.session_id
			 JOIN users u ON u.id = rt.user_id
			 WHERE rt.token_hash = ?`,
			p.TokenHash,
		).Scan(
			&sessionID, &familyID, &userID, &expiresStr,
			&rotatedStr, &graceUntilStr, &graceNextTokenEnc, &graceUsedCount, &tokenRevokedStr,
			&sessCreatedStr, &sessRevokedStr, &sessExpiresStr, &userEmail, &userDisabledStr,
		)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return store.ErrNotFound
			}
			return fmt.Errorf("lookup refresh token: %w", err)
		}

		if userDisabledStr.Valid && userDisabledStr.String != "" {
			return domain.ErrAccountSuspended()
		}

		nowStr := formatTime(p.Now)

		// Already revoked token or session.
		if tokenRevokedStr.Valid || sessRevokedStr.Valid {
			return domain.ErrUnauthorized("session or refresh token revoked")
		}

		tokenExp, err := parseTime(expiresStr)
		if err != nil {
			return err
		}
		sessCreated, err := parseTime(sessCreatedStr)
		if err != nil {
			return err
		}
		sessExp, err := parseTime(sessExpiresStr)
		if err != nil {
			return err
		}

		if p.Now.After(tokenExp) || p.Now.After(sessExp) {
			return domain.ErrUnauthorized("refresh token expired")
		}

		// Enforce absolute max session lifetime (e.g. 90 days from session creation).
		var absMaxExp time.Time
		if p.MaxSessionLifetime > 0 {
			absMaxExp = sessCreated.Add(p.MaxSessionLifetime)
			if !p.Now.Before(absMaxExp) {
				if _, err := tx.ExecContext(ctx,
					`UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
					nowStr, sessionID,
				); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx,
					`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE session_id = ? AND revoked_at IS NULL`,
					nowStr, sessionID,
				); err != nil {
					return err
				}
				return domain.ErrUnauthorized("session maximum lifetime exceeded")
			}
		}

		// Already rotated: allow up to maxRefreshGraceUses (3) idempotent grace retries strictly
		// within the grace window (handles 2-3 concurrent browser tabs refreshing simultaneously)
		// and only if no subsequent rotation occurred; otherwise revoke the entire family!
		if rotatedStr.Valid {
			if graceUntilStr.Valid && graceNextTokenEnc != "" && graceUsedCount < maxRefreshGraceUses {
				graceUntil, err := parseTime(graceUntilStr.String)
				if err != nil {
					return err
				}
				if !p.Now.After(graceUntil) {
					nextUsed := graceUsedCount + 1
					if nextUsed >= maxRefreshGraceUses {
						if _, err := tx.ExecContext(ctx,
							`UPDATE refresh_tokens
							 SET grace_used_count = ?,
							     grace_until = NULL,
							     grace_next_token_enc = ''
							 WHERE token_hash = ?`,
							nextUsed, p.TokenHash,
						); err != nil {
							return fmt.Errorf("consume final refresh grace window: %w", err)
						}
					} else {
						if _, err := tx.ExecContext(ctx,
							`UPDATE refresh_tokens
							 SET grace_used_count = ?
							 WHERE token_hash = ?`,
							nextUsed, p.TokenHash,
						); err != nil {
							return fmt.Errorf("increment refresh grace window: %w", err)
						}
					}
					out = store.RotateRefreshOutcome{
						SessionID:         sessionID,
						UserID:            userID,
						UserEmail:         userEmail,
						GraceHit:          true,
						GraceNextTokenEnc: graceNextTokenEnc,
						RefreshExpiresAt:  sessExp,
					}
					return nil
				}
			}

			// Replay outside grace window, after grace already used, or after child rotated -> revoke entire session family atomically.
			if _, err := tx.ExecContext(ctx,
				`UPDATE sessions SET revoked_at = ? WHERE family_id = ? AND revoked_at IS NULL`,
				nowStr, familyID,
			); err != nil {
				return fmt.Errorf("revoke family sessions: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE family_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
				nowStr, familyID,
			); err != nil {
				return fmt.Errorf("revoke family refresh tokens: %w", err)
			}

			out.ReplayDetected = true
			return nil
		}

		// Active token: clear grace window on all prior tokens of this session (prevents grace-window chaining!).
		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens
			 SET grace_until = NULL, grace_next_token_enc = ''
			 WHERE session_id = ? AND token_hash != ?`,
			sessionID, p.TokenHash,
		); err != nil {
			return fmt.Errorf("clear prior grace windows: %w", err)
		}

		newExp := p.Now.Add(p.RefreshTTL)
		if !absMaxExp.IsZero() && newExp.After(absMaxExp) {
			newExp = absMaxExp
		}
		newExpStr := formatTime(newExp)
		graceUntil := formatTime(p.Now.Add(p.GraceWindow))

		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens
			 SET rotated_at = ?, grace_until = ?, grace_next_token_enc = ?, grace_used_count = 0
			 WHERE token_hash = ?`,
			nowStr, graceUntil, p.GraceNextEnc, p.TokenHash,
		); err != nil {
			return fmt.Errorf("mark old refresh rotated: %w", err)
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO refresh_tokens (token_hash, session_id, family_id, user_id, created_at, expires_at, rotated_at, grace_until, grace_next_token_enc, grace_used_count, revoked_at)
			 VALUES (?, ?, ?, ?, ?, ?, NULL, NULL, '', 0, NULL)`,
			p.NewTokenHash, sessionID, familyID, userID, nowStr, newExpStr,
		); err != nil {
			return fmt.Errorf("insert rotated refresh token: %w", err)
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET last_used_at = ?, expires_at = ? WHERE id = ?`,
			nowStr, newExpStr, sessionID,
		); err != nil {
			return fmt.Errorf("touch session: %w", err)
		}

		out = store.RotateRefreshOutcome{
			SessionID:        sessionID,
			UserID:           userID,
			UserEmail:        userEmail,
			RefreshExpiresAt: newExp,
		}
		return nil
	})
	return out, err
}

func (s *SQLiteStore) IsSessionActive(ctx context.Context, sessionID, userID string, now time.Time) (bool, error) {
	var (
		revokedStr      sql.NullString
		expiresStr      string
		userDisabledStr sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT s.revoked_at, s.expires_at, u.disabled_at
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.id = ? AND s.user_id = ?`,
		sessionID, userID,
	).Scan(&revokedStr, &expiresStr, &userDisabledStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if userDisabledStr.Valid && userDisabledStr.String != "" {
		return false, domain.ErrAccountSuspended()
	}
	if revokedStr.Valid {
		return false, nil
	}
	exp, err := parseTime(expiresStr)
	if err != nil {
		return false, err
	}
	return !now.After(exp), nil
}

func (s *SQLiteStore) ListActiveSessions(ctx context.Context, userID string, now time.Time) ([]domain.Session, error) {
	nowStr := formatTime(now)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, family_id, device_name, platform, created_at, last_used_at, expires_at
		 FROM sessions
		 WHERE user_id = ? AND revoked_at IS NULL AND expires_at > ?
		 ORDER BY last_used_at DESC, created_at DESC`,
		userID, nowStr,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sessions := make([]domain.Session, 0)
	for rows.Next() {
		var (
			sess        domain.Session
			createdStr  string
			lastUsedStr string
			expiresStr  string
		)
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.FamilyID, &sess.DeviceName, &sess.Platform, &createdStr, &lastUsedStr, &expiresStr); err != nil {
			return nil, err
		}
		if sess.CreatedAt, err = parseTime(createdStr); err != nil {
			return nil, err
		}
		if sess.LastUsedAt, err = parseTime(lastUsedStr); err != nil {
			return nil, err
		}
		if sess.ExpiresAt, err = parseTime(expiresStr); err != nil {
			return nil, err
		}
		sessions = append(sessions, sess)
	}
	return sessions, rows.Err()
}

func (s *SQLiteStore) RevokeSession(ctx context.Context, sessionID string, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			nowStr, sessionID,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE session_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
			nowStr, sessionID,
		); err != nil {
			return err
		}
		return nil
	})
}

func (s *SQLiteStore) RevokeSessionForUser(ctx context.Context, userID, sessionID string, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM sessions WHERE id = ? AND user_id = ?`,
			sessionID, userID,
		).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return store.ErrNotFound
			}
			return err
		}
		nowStr := formatTime(now)
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
			nowStr, sessionID, userID,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE session_id = ? AND user_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
			nowStr, sessionID, userID,
		); err != nil {
			return err
		}
		return nil
	})
}

func (s *SQLiteStore) RevokeAllUserSessions(ctx context.Context, userID string, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
			nowStr, userID,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE user_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
			nowStr, userID,
		); err != nil {
			return err
		}
		return nil
	})
}

// --- Vault ---

func (s *SQLiteStore) HasInitializedVault(ctx context.Context, userID string) (bool, error) {
	var initialized int
	err := s.db.QueryRowContext(ctx,
		`SELECT initialized FROM vault_meta WHERE user_id = ?`, userID,
	).Scan(&initialized)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return initialized == 1, nil
}

func loadVaultMetaTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID string) (domain.VaultMetaRecord, bool, error) {
	var (
		rec         domain.VaultMetaRecord
		initialized int
		updatedStr  string
	)
	err := q.QueryRowContext(ctx,
		`SELECT user_id, initialized, next_vault_version, vault_id, vault_version, key_wrap_version,
		        kdf_alg, kdf_iterations, kdf_salt_b64,
		        wrapped_vmk_cipher, wrapped_vmk_iv_b64, wrapped_vmk_ciphertext_b64,
		        etag, updated_at
		 FROM vault_meta WHERE user_id = ?`,
		userID,
	).Scan(
		&rec.UserID, &initialized, &rec.NextVaultVersion, &rec.VaultID, &rec.VaultVersion, &rec.KeyWrapVersion,
		&rec.KDF.Alg, &rec.KDF.Iterations, &rec.KDF.SaltB64,
		&rec.WrappedVMK.Cipher, &rec.WrappedVMK.IVB64, &rec.WrappedVMK.CiphertextB64,
		&rec.ETag, &updatedStr,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.VaultMetaRecord{UserID: userID, NextVaultVersion: 1}, false, nil
		}
		return domain.VaultMetaRecord{}, false, err
	}
	rec.Initialized = initialized == 1
	if rec.NextVaultVersion < 1 {
		rec.NextVaultVersion = 1
	}
	if rec.UpdatedAt, err = parseTime(updatedStr); err != nil {
		return domain.VaultMetaRecord{}, false, err
	}
	return rec, true, nil
}

func loadSlotSummaries(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, userID string) ([]domain.SlotSummary, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT slot, revision, etag, byte_size, updated_at
		 FROM vault_blobs
		 WHERE user_id = ?
		 ORDER BY slot ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	slots := make([]domain.SlotSummary, 0)
	for rows.Next() {
		var s domain.SlotSummary
		if err := rows.Scan(&s.Slot, &s.Revision, &s.ETag, &s.ByteSize, &s.UpdatedAt); err != nil {
			return nil, err
		}
		slots = append(slots, s)
	}
	return slots, rows.Err()
}

func (s *SQLiteStore) GetVaultMeta(ctx context.Context, userID string) (domain.VaultMetaRecord, []domain.SlotSummary, error) {
	rec, found, err := loadVaultMetaTx(ctx, s.db, userID)
	if err != nil {
		return domain.VaultMetaRecord{}, nil, err
	}
	if !found || !rec.Initialized {
		return rec, nil, domain.ErrVaultNotInitialized(rec.NextVaultVersion)
	}
	slots, err := loadSlotSummaries(ctx, s.db, userID)
	if err != nil {
		return domain.VaultMetaRecord{}, nil, err
	}
	return rec, slots, nil
}

func (s *SQLiteStore) PutVaultMeta(ctx context.Context, p store.PutVaultMetaParams) (store.PutVaultMetaResult, error) {
	var result store.PutVaultMetaResult
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		cur, _, err := loadVaultMetaTx(ctx, tx, p.UserID)
		if err != nil {
			return err
		}

		isInit := strings.TrimSpace(p.IfNoneMatch) == "*"
		ifMatch := strings.TrimSpace(p.IfMatch)

		if !isInit && ifMatch == "" {
			return domain.ErrPreconditionFailed("If-None-Match: * or If-Match header is required", map[string]any{
				"current_etag":     cur.ETag,
				"vault_version":    cur.VaultVersion,
				"key_wrap_version": cur.KeyWrapVersion,
			})
		}

		nowStr := formatTime(p.Now)
		var statusCode int

		if isInit {
			if cur.Initialized {
				return domain.ErrPreconditionFailed("vault is already initialized", map[string]any{
					"current_etag":     cur.ETag,
					"vault_version":    cur.VaultVersion,
					"key_wrap_version": cur.KeyWrapVersion,
				})
			}
			expectedVV := cur.NextVaultVersion
			if expectedVV < 1 {
				expectedVV = 1
			}
			if p.Req.VaultVersion != expectedVV {
				return domain.ErrVaultVersionMismatch(cur.VaultVersion, expectedVV)
			}
			if p.Req.KeyWrapVersion != 1 {
				return domain.ErrInvalidRequest("key_wrap_version must be 1 on vault initialization", map[string]any{
					"expected_key_wrap_version": 1,
				})
			}
			statusCode = http.StatusCreated
		} else {
			if !cur.Initialized {
				return domain.ErrVaultNotInitialized(cur.NextVaultVersion)
			}
			if ifMatch != cur.ETag {
				return domain.ErrPreconditionFailed("vault meta ETag mismatch", map[string]any{
					"current_etag":     cur.ETag,
					"vault_version":    cur.VaultVersion,
					"key_wrap_version": cur.KeyWrapVersion,
				})
			}
			if p.Req.VaultVersion != cur.VaultVersion {
				return domain.ErrVaultVersionMismatch(cur.VaultVersion, cur.NextVaultVersion)
			}
			if p.Req.VaultID != cur.VaultID {
				return domain.ErrInvalidRequest("vault_id cannot change during key re-wrap", nil)
			}
			if p.Req.KeyWrapVersion != cur.KeyWrapVersion+1 {
				return domain.ErrInvalidRequest("key_wrap_version must increment by 1 on key re-wrap", map[string]any{
					"expected_key_wrap_version": cur.KeyWrapVersion + 1,
				})
			}
			statusCode = http.StatusOK
		}

		newETag := fmt.Sprintf(`"vv-%d-kw-%d"`, p.Req.VaultVersion, p.Req.KeyWrapVersion)
		nextVV := p.Req.VaultVersion + 1

		_, err = tx.ExecContext(ctx,
			`INSERT INTO vault_meta (
				user_id, initialized, next_vault_version, vault_id, vault_version, key_wrap_version,
				kdf_alg, kdf_iterations, kdf_salt_b64,
				wrapped_vmk_cipher, wrapped_vmk_iv_b64, wrapped_vmk_ciphertext_b64,
				etag, updated_at
			) VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET
				initialized = 1,
				next_vault_version = excluded.next_vault_version,
				vault_id = excluded.vault_id,
				vault_version = excluded.vault_version,
				key_wrap_version = excluded.key_wrap_version,
				kdf_alg = excluded.kdf_alg,
				kdf_iterations = excluded.kdf_iterations,
				kdf_salt_b64 = excluded.kdf_salt_b64,
				wrapped_vmk_cipher = excluded.wrapped_vmk_cipher,
				wrapped_vmk_iv_b64 = excluded.wrapped_vmk_iv_b64,
				wrapped_vmk_ciphertext_b64 = excluded.wrapped_vmk_ciphertext_b64,
				etag = excluded.etag,
				updated_at = excluded.updated_at`,
			p.UserID, nextVV, p.Req.VaultID, p.Req.VaultVersion, p.Req.KeyWrapVersion,
			p.Req.KDF.Alg, p.Req.KDF.Iterations, p.Req.KDF.SaltB64,
			p.Req.WrappedVMK.Cipher, p.Req.WrappedVMK.IVB64, p.Req.WrappedVMK.CiphertextB64,
			newETag, nowStr,
		)
		if err != nil {
			return fmt.Errorf("upsert vault_meta: %w", err)
		}

		// Ensure usage_quotas row exists for user.
		_, err = tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO usage_quotas (user_id, active_bytes, snapshot_bytes, slot_count, snapshot_count, updated_at)
			 VALUES (?, 0, 0, 0, 0, ?)`,
			p.UserID, nowStr,
		)
		if err != nil {
			return fmt.Errorf("init usage_quotas: %w", err)
		}

		slots, err := loadSlotSummaries(ctx, tx, p.UserID)
		if err != nil {
			return err
		}

		result = store.PutVaultMetaResult{
			StatusCode: statusCode,
			ETag:       newETag,
			Meta: domain.VaultMetaResponse{
				Format:         domain.VaultMetaFormat,
				Version:        1,
				VaultID:        p.Req.VaultID,
				VaultVersion:   p.Req.VaultVersion,
				KeyWrapVersion: p.Req.KeyWrapVersion,
				KDF:            p.Req.KDF,
				WrappedVMK:     p.Req.WrappedVMK,
				Slots:          slots,
			},
		}
		return nil
	})
	return result, err
}

func (s *SQLiteStore) ResetVault(ctx context.Context, userID, keepSessionID string, expectedVersion int, now time.Time) (int, error) {
	var nextVV int
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		cur, found, err := loadVaultMetaTx(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !found || !cur.Initialized {
			return domain.ErrVaultNotInitialized(cur.NextVaultVersion)
		}
		if cur.VaultVersion != expectedVersion {
			return domain.ErrVaultVersionMismatch(cur.VaultVersion, cur.NextVaultVersion)
		}

		nowStr := formatTime(now)
		nextVV = expectedVersion + 1

		if _, err := tx.ExecContext(ctx, `DELETE FROM vault_blobs WHERE user_id = ?`, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM vault_snapshots WHERE user_id = ?`, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE user_id = ?`, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO usage_quotas (user_id, active_bytes, snapshot_bytes, slot_count, snapshot_count, updated_at)
			 VALUES (?, 0, 0, 0, 0, ?)
			 ON CONFLICT(user_id) DO UPDATE SET
				active_bytes = 0,
				snapshot_bytes = 0,
				slot_count = 0,
				snapshot_count = 0,
				updated_at = excluded.updated_at`,
			userID, nowStr,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE vault_meta SET
				initialized = 0,
				next_vault_version = ?,
				vault_id = '',
				vault_version = 0,
				key_wrap_version = 0,
				kdf_alg = '',
				kdf_iterations = 0,
				kdf_salt_b64 = '',
				wrapped_vmk_cipher = '',
				wrapped_vmk_iv_b64 = '',
				wrapped_vmk_ciphertext_b64 = '',
				etag = '',
				updated_at = ?
			 WHERE user_id = ?`,
			nextVV, nowStr, userID,
		); err != nil {
			return err
		}

		// Revoke all other active sessions (or ALL sessions when keepSessionID == "" for admin reset).
		if keepSessionID != "" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND id != ? AND revoked_at IS NULL`,
				nowStr, userID, keepSessionID,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE user_id = ? AND session_id != ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
				nowStr, userID, keepSessionID,
			); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
				nowStr, userID,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE refresh_tokens SET revoked_at = ?, grace_until = NULL, grace_next_token_enc = '' WHERE user_id = ? AND (revoked_at IS NULL OR grace_next_token_enc != '')`,
				nowStr, userID,
			); err != nil {
				return err
			}
		}

		return nil
	})
	if err == nil {
		_, _ = s.CheckpointWAL(ctx)
	}
	return nextVV, err
}

func (s *SQLiteStore) GetSlot(ctx context.Context, userID, slot string) (domain.VaultBlobRecord, error) {
	meta, found, err := loadVaultMetaTx(ctx, s.db, userID)
	if err != nil {
		return domain.VaultBlobRecord{}, err
	}
	if !found || !meta.Initialized {
		return domain.VaultBlobRecord{}, domain.ErrVaultNotInitialized(meta.NextVaultVersion)
	}

	var (
		blob       domain.VaultBlobRecord
		updatedStr string
	)
	err = s.db.QueryRowContext(ctx,
		`SELECT user_id, slot, vault_version, revision, etag, payload, byte_size, sha256_hex, updated_at
		 FROM vault_blobs
		 WHERE user_id = ? AND slot = ?`,
		userID, slot,
	).Scan(&blob.UserID, &blob.Slot, &blob.VaultVersion, &blob.Revision, &blob.ETag, &blob.Payload, &blob.ByteSize, &blob.SHA256Hex, &updatedStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.VaultBlobRecord{}, domain.ErrSlotNotFound(slot)
		}
		return domain.VaultBlobRecord{}, err
	}
	if blob.UpdatedAt, err = parseTime(updatedStr); err != nil {
		return domain.VaultBlobRecord{}, err
	}
	return blob, nil
}

func computeUsageTx(ctx context.Context, tx *sql.Tx, userID string) (activeBytes, snapshotBytes int64, slotCount, snapshotCount int, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_blobs WHERE user_id = ?`,
		userID,
	).Scan(&activeBytes, &slotCount)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	err = tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(byte_size), 0), COUNT(*) FROM vault_snapshots WHERE user_id = ?`,
		userID,
	).Scan(&snapshotBytes, &snapshotCount)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	return activeBytes, snapshotBytes, slotCount, snapshotCount, nil
}

func updateUsageQuotasTx(ctx context.Context, tx *sql.Tx, userID string, activeBytes, snapshotBytes int64, slotCount, snapshotCount int, nowStr string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO usage_quotas (user_id, active_bytes, snapshot_bytes, slot_count, snapshot_count, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET
			active_bytes = excluded.active_bytes,
			snapshot_bytes = excluded.snapshot_bytes,
			slot_count = excluded.slot_count,
			snapshot_count = excluded.snapshot_count,
			updated_at = excluded.updated_at`,
		userID, activeBytes, snapshotBytes, slotCount, snapshotCount, nowStr,
	)
	return err
}

func (s *SQLiteStore) PutSlot(ctx context.Context, p store.PutSlotParams) (store.PutSlotResult, error) {
	var result store.PutSlotResult
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		// 1. Check idempotency key first if provided (enforcing TTL and request_sha256 match).
		if p.IdempotencyKey != "" {
			var (
				rec        domain.IdempotencyRecord
				expiresStr string
			)
			err := tx.QueryRowContext(ctx,
				`SELECT status_code, etag, vault_version, revision, request_sha256, response_json, expires_at
				 FROM idempotency_keys
				 WHERE user_id = ? AND slot = ? AND idem_key = ?`,
				p.UserID, p.Slot, p.IdempotencyKey,
			).Scan(&rec.StatusCode, &rec.ETag, &rec.VaultVersion, &rec.Revision, &rec.RequestSHA256, &rec.ResponseJSON, &expiresStr)
			if err == nil {
				expired := false
				if expiresStr != "" {
					if expTime, parseErr := parseTime(expiresStr); parseErr == nil && !expTime.After(p.Now) {
						expired = true
					}
				}
				if expired {
					if _, delErr := tx.ExecContext(ctx,
						`DELETE FROM idempotency_keys WHERE user_id = ? AND slot = ? AND idem_key = ?`,
						p.UserID, p.Slot, p.IdempotencyKey,
					); delErr != nil {
						return delErr
					}
				} else {
					if rec.RequestSHA256 != "" && p.RequestSHA256 != "" && rec.RequestSHA256 != p.RequestSHA256 {
						return domain.ErrIdempotencyConflict("Idempotency-Key already used with a different request payload or preconditions")
					}
					result = store.PutSlotResult{
						StatusCode:   rec.StatusCode,
						ETag:         rec.ETag,
						VaultVersion: rec.VaultVersion,
						Revision:     rec.Revision,
						ReplayedJSON: rec.ResponseJSON,
					}
					return nil
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}

		// 2. Verify vault exists and version matches.
		meta, found, err := loadVaultMetaTx(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if !found || !meta.Initialized {
			// If the vault was previously reset, tell stale devices clearly when they send an old X-Vault-Version.
			if found && p.VaultVersion > 0 && p.VaultVersion < meta.NextVaultVersion {
				return domain.ErrVaultVersionMismatch(0, meta.NextVaultVersion)
			}
			return domain.ErrVaultNotInitialized(meta.NextVaultVersion)
		}
		if p.VaultVersion != meta.VaultVersion {
			return domain.ErrVaultVersionMismatch(meta.VaultVersion, meta.NextVaultVersion)
		}
		if p.VaultID != meta.VaultID {
			return domain.ErrInvalidEnvelope("envelope vault_id does not match active vault", map[string]any{
				"expected_vault_id": meta.VaultID,
			})
		}

		// Snapshot prior usage and resolve effective per-user quota before applying changes.
		effectiveMaxStorage := p.MaxUserStorageBytes
		var quotaOverride sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT quota_bytes_override FROM users WHERE id = ?`, p.UserID).Scan(&quotaOverride); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if quotaOverride.Valid && quotaOverride.Int64 > 0 {
			effectiveMaxStorage = quotaOverride.Int64
		}
		priorActiveBytes, priorSnapBytes, priorSlotCount, _, err := computeUsageTx(ctx, tx, p.UserID)
		if err != nil {
			return err
		}

		// 3. Load current active blob if any and check preconditions.
		var (
			curBlob   domain.VaultBlobRecord
			curExists bool
		)
		var curUpdated string
		err = tx.QueryRowContext(ctx,
			`SELECT user_id, slot, vault_version, revision, etag, payload, byte_size, sha256_hex, updated_at
			 FROM vault_blobs
			 WHERE user_id = ? AND slot = ?`,
			p.UserID, p.Slot,
		).Scan(&curBlob.UserID, &curBlob.Slot, &curBlob.VaultVersion, &curBlob.Revision, &curBlob.ETag, &curBlob.Payload, &curBlob.ByteSize, &curBlob.SHA256Hex, &curUpdated)
		if err == nil {
			curExists = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		isCreate := strings.TrimSpace(p.IfNoneMatch) == "*"
		ifMatch := strings.TrimSpace(p.IfMatch)

		if !isCreate && ifMatch == "" {
			return domain.ErrPreconditionFailed("If-Match or If-None-Match: * header is required", map[string]any{
				"current_etag":     curBlob.ETag,
				"current_revision": curBlob.Revision,
				"vault_version":    meta.VaultVersion,
			})
		}

		var (
			expectedRev int
			statusCode  int
		)
		if !curExists {
			if !isCreate {
				return domain.ErrPreconditionFailed("slot does not exist; use If-None-Match: * to create", map[string]any{
					"current_etag":     "",
					"current_revision": 0,
					"vault_version":    meta.VaultVersion,
				})
			}
			if priorSlotCount >= p.MaxSlotsPerUser {
				return domain.ErrMaxSlotsReached(priorActiveBytes+priorSnapBytes, effectiveMaxStorage, int64(len(p.RawPayload)), p.MaxSlotsPerUser)
			}
			expectedRev = 1
			statusCode = http.StatusCreated
		} else {
			if isCreate || ifMatch != curBlob.ETag {
				return domain.ErrPreconditionFailed("slot ETag mismatch", map[string]any{
					"current_etag":     curBlob.ETag,
					"current_revision": curBlob.Revision,
					"vault_version":    meta.VaultVersion,
				})
			}
			expectedRev = curBlob.Revision + 1
			statusCode = http.StatusOK
		}

		if p.Revision != expectedRev {
			return domain.ErrInvalidEnvelope("envelope revision does not match expected next revision", map[string]any{
				"expected_revision": expectedRev,
				"got_revision":      p.Revision,
			})
		}

		nowStr := formatTime(p.Now)
		incomingBytes := int64(len(p.RawPayload))
		newETag := fmt.Sprintf(`"v%d-r%d"`, meta.VaultVersion, expectedRev)

		// Fast pre-check: if active blobs alone would exceed effectiveMaxStorage even after
		// pruning all archived snapshots, reject BEFORE writing to WAL or zero-filling snapshots.
		projectedActiveBytes := priorActiveBytes - curBlob.ByteSize + incomingBytes
		if projectedActiveBytes > effectiveMaxStorage {
			return domain.ErrQuotaExceeded(priorActiveBytes+priorSnapBytes, effectiveMaxStorage, incomingBytes)
		}

		// 4. Archive old active blob to vault_snapshots if replacing.
		maxArchivedPerSlot := p.MaxSnapshotsPerSlot - 1
		if maxArchivedPerSlot < 0 {
			maxArchivedPerSlot = 0
		}
		if curExists && maxArchivedPerSlot > 0 {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO vault_snapshots (user_id, slot, vault_version, revision, etag, payload, byte_size, sha256_hex, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				curBlob.UserID, curBlob.Slot, curBlob.VaultVersion, curBlob.Revision, curBlob.ETag,
				curBlob.Payload, curBlob.ByteSize, curBlob.SHA256Hex, nowStr,
			)
			if err != nil {
				return fmt.Errorf("archive previous slot snapshot: %w", err)
			}
		}

		// 5. Upsert active blob.
		_, err = tx.ExecContext(ctx,
			`INSERT INTO vault_blobs (user_id, slot, vault_version, revision, etag, payload, byte_size, sha256_hex, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(user_id, slot) DO UPDATE SET
				vault_version = excluded.vault_version,
				revision = excluded.revision,
				etag = excluded.etag,
				payload = excluded.payload,
				byte_size = excluded.byte_size,
				sha256_hex = excluded.sha256_hex,
				updated_at = excluded.updated_at`,
			p.UserID, p.Slot, meta.VaultVersion, expectedRev, newETag,
			p.RawPayload, incomingBytes, p.SHA256Hex, nowStr,
		)
		if err != nil {
			return fmt.Errorf("upsert vault_blobs: %w", err)
		}

		// 6. Trim per-slot snapshots to at most max_snapshots_per_slot - 1 archived.
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM vault_snapshots
			 WHERE id IN (
				SELECT id FROM vault_snapshots
				WHERE user_id = ? AND slot = ?
				ORDER BY id DESC
				LIMIT -1 OFFSET ?
			 )`,
			p.UserID, p.Slot, maxArchivedPerSlot,
		); err != nil {
			return fmt.Errorf("trim per-slot snapshots: %w", err)
		}

		// 7. Recompute snapshot usage once via covering index and batch-prune oldest snapshots if over user quota.
		activeBytes := projectedActiveBytes
		slotCount := priorSlotCount
		if !curExists {
			slotCount++
		}

		type snapEntry struct {
			id       int64
			byteSize int64
		}
		snapRows, err := tx.QueryContext(ctx,
			`SELECT id, byte_size FROM vault_snapshots WHERE user_id = ? ORDER BY id ASC`,
			p.UserID,
		)
		if err != nil {
			return fmt.Errorf("list user snapshots for quota check: %w", err)
		}
		var (
			snaps         []snapEntry
			snapshotBytes int64
		)
		for snapRows.Next() {
			var se snapEntry
			if err := snapRows.Scan(&se.id, &se.byteSize); err != nil {
				_ = snapRows.Close()
				return err
			}
			snaps = append(snaps, se)
			snapshotBytes += se.byteSize
		}
		if err := snapRows.Err(); err != nil {
			_ = snapRows.Close()
			return err
		}
		_ = snapRows.Close()

		snapshotCount := len(snaps)
		if activeBytes+snapshotBytes > effectiveMaxStorage && snapshotCount > 0 {
			var toDelete []any
			var placeholders []string
			for _, se := range snaps {
				if activeBytes+snapshotBytes <= effectiveMaxStorage {
					break
				}
				toDelete = append(toDelete, se.id)
				placeholders = append(placeholders, "?")
				snapshotBytes -= se.byteSize
				snapshotCount--
			}
			if len(toDelete) > 0 {
				delSQL := fmt.Sprintf(`DELETE FROM vault_snapshots WHERE id IN (%s)`, strings.Join(placeholders, ","))
				if _, err := tx.ExecContext(ctx, delSQL, toDelete...); err != nil {
					return fmt.Errorf("batch prune user snapshots: %w", err)
				}
			}
		}

		// If active blobs alone still exceed max storage, rollback and return 507 QUOTA_EXCEEDED.
		if activeBytes+snapshotBytes > effectiveMaxStorage {
			return domain.ErrQuotaExceeded(priorActiveBytes+priorSnapBytes, effectiveMaxStorage, incomingBytes)
		}

		// Enforce optional global instance storage cap atomically on net storage growth.
		if p.MaxTotalStorageBytes > 0 {
			netDelta := (activeBytes + snapshotBytes) - (priorActiveBytes + priorSnapBytes)
			if netDelta > 0 {
				var globalBlobs, globalSnaps int64
				if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0) FROM vault_blobs`).Scan(&globalBlobs); err != nil {
					return err
				}
				if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size), 0) FROM vault_snapshots`).Scan(&globalSnaps); err != nil {
					return err
				}
				globalTotal := globalBlobs + globalSnaps
				if globalTotal > p.MaxTotalStorageBytes {
					return domain.ErrInstanceStorageFull(globalTotal-netDelta, p.MaxTotalStorageBytes, incomingBytes)
				}
			}
		}

		// 8. Persist updated usage_quotas & daily sync upload metric.
		if err := updateUsageQuotasTx(ctx, tx, p.UserID, activeBytes, snapshotBytes, slotCount, snapshotCount, nowStr); err != nil {
			return fmt.Errorf("update usage_quotas: %w", err)
		}
		dayKey := p.Now.UTC().Format("2006-01-02")
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO daily_metrics (day, metric, count) VALUES (?, 'sync_uploads', 1)
			 ON CONFLICT(day, metric) DO UPDATE SET count = count + 1`,
			dayKey,
		); err != nil {
			return fmt.Errorf("increment daily sync metric: %w", err)
		}

		resp := domain.SlotPutResponse{
			Slot:         p.Slot,
			VaultVersion: meta.VaultVersion,
			Revision:     expectedRev,
			ETag:         newETag,
			ByteSize:     incomingBytes,
			UpdatedAt:    nowStr,
			Quota: domain.QuotaStatus{
				ActiveBytes:         activeBytes,
				SnapshotBytes:       snapshotBytes,
				TotalBytes:          activeBytes + snapshotBytes,
				MaxStorageBytes:     effectiveMaxStorage,
				MaxPayloadBytes:     p.MaxPayloadBytes,
				SlotCount:           slotCount,
				MaxSlots:            p.MaxSlotsPerUser,
				SnapshotCount:       snapshotCount,
				MaxSnapshotsPerSlot: p.MaxSnapshotsPerSlot,
			},
		}

		// 9. Store idempotency result with 24h TTL and bounded per-user row cap (max 100).
		if p.IdempotencyKey != "" {
			respJSON, err := json.Marshal(resp)
			if err != nil {
				return err
			}
			expiresAtStr := formatTime(p.Now.Add(idempotencyTTL))
			_, err = tx.ExecContext(ctx,
				`INSERT OR REPLACE INTO idempotency_keys (user_id, slot, idem_key, status_code, etag, vault_version, revision, request_sha256, response_json, created_at, expires_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				p.UserID, p.Slot, p.IdempotencyKey, statusCode, newETag, meta.VaultVersion, expectedRev, p.RequestSHA256, respJSON, nowStr, expiresAtStr,
			)
			if err != nil {
				return fmt.Errorf("store idempotency key: %w", err)
			}
			// Enforce per-user cap (prune oldest beyond maxIdempotencyKeysPerUsr).
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM idempotency_keys
				 WHERE rowid IN (
					SELECT rowid FROM idempotency_keys
					WHERE user_id = ?
					ORDER BY created_at DESC, rowid DESC
					LIMIT -1 OFFSET ?
				 )`,
				p.UserID, maxIdempotencyKeysPerUsr,
			); err != nil {
				return fmt.Errorf("prune idempotency keys: %w", err)
			}
		}

		result = store.PutSlotResult{
			StatusCode:   statusCode,
			ETag:         newETag,
			VaultVersion: meta.VaultVersion,
			Revision:     expectedRev,
			Response:     resp,
		}
		return nil
	})
	return result, err
}

func (s *SQLiteStore) DeleteSlot(ctx context.Context, userID, slot, ifMatch string, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		meta, found, err := loadVaultMetaTx(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !found || !meta.Initialized {
			return domain.ErrVaultNotInitialized(meta.NextVaultVersion)
		}

		var (
			curETag string
			curRev  int
		)
		err = tx.QueryRowContext(ctx,
			`SELECT etag, revision FROM vault_blobs WHERE user_id = ? AND slot = ?`,
			userID, slot,
		).Scan(&curETag, &curRev)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrSlotNotFound(slot)
			}
			return err
		}

		if strings.TrimSpace(ifMatch) == "" || strings.TrimSpace(ifMatch) != curETag {
			return domain.ErrPreconditionFailed("slot ETag mismatch on delete", map[string]any{
				"current_etag":     curETag,
				"current_revision": curRev,
				"vault_version":    meta.VaultVersion,
			})
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM vault_blobs WHERE user_id = ? AND slot = ?`, userID, slot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM vault_snapshots WHERE user_id = ? AND slot = ?`, userID, slot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE user_id = ? AND slot = ?`, userID, slot); err != nil {
			return err
		}

		activeBytes, snapshotBytes, slotCount, snapshotCount, err := computeUsageTx(ctx, tx, userID)
		if err != nil {
			return err
		}
		return updateUsageQuotasTx(ctx, tx, userID, activeBytes, snapshotBytes, slotCount, snapshotCount, formatTime(now))
	})
}

func (s *SQLiteStore) GetQuota(ctx context.Context, userID string, maxStorageBytes, maxPayloadBytes int64, maxSlots, maxSnapshots int) (domain.QuotaStatus, error) {
	effectiveMax := maxStorageBytes
	var quotaOverride sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT quota_bytes_override FROM users WHERE id = ?`, userID).Scan(&quotaOverride); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.QuotaStatus{}, err
	}
	if quotaOverride.Valid && quotaOverride.Int64 > 0 {
		effectiveMax = quotaOverride.Int64
	}

	var (
		activeBytes   int64
		snapshotBytes int64
		slotCount     int
		snapshotCount int
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT active_bytes, snapshot_bytes, slot_count, snapshot_count FROM usage_quotas WHERE user_id = ?`,
		userID,
	).Scan(&activeBytes, &snapshotBytes, &slotCount, &snapshotCount)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.QuotaStatus{}, err
	}

	return domain.QuotaStatus{
		ActiveBytes:         activeBytes,
		SnapshotBytes:       snapshotBytes,
		TotalBytes:          activeBytes + snapshotBytes,
		MaxStorageBytes:     effectiveMax,
		MaxPayloadBytes:     maxPayloadBytes,
		SlotCount:           slotCount,
		MaxSlots:            maxSlots,
		SnapshotCount:       snapshotCount,
		MaxSnapshotsPerSlot: maxSnapshots,
	}, nil
}

// PurgeExpired removes stale PII/metadata rows and scrubs expired refresh grace ciphertexts.
func (s *SQLiteStore) PurgeExpired(ctx context.Context, now time.Time) (store.PurgeStats, error) {
	var stats store.PurgeStats
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)
		cutoff24h := formatTime(now.Add(-24 * time.Hour))
		cutoff7d := formatTime(now.Add(-7 * 24 * time.Hour))

		// 1. Purge expired or consumed otp_challenges older than 24h.
		res, err := tx.ExecContext(ctx,
			`DELETE FROM otp_challenges
			 WHERE expires_at <= ?
			    OR (consumed_at IS NOT NULL AND consumed_at <= ?)`,
			cutoff24h, cutoff24h,
		)
		if err != nil {
			return fmt.Errorf("purge otp_challenges: %w", err)
		}
		stats.OTPChallengesDeleted, _ = res.RowsAffected()

		// 2. Purge expired or revoked refresh_tokens older than 7d.
		res, err = tx.ExecContext(ctx,
			`DELETE FROM refresh_tokens
			 WHERE expires_at <= ?
			    OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			cutoff7d, cutoff7d,
		)
		if err != nil {
			return fmt.Errorf("purge refresh_tokens: %w", err)
		}
		stats.RefreshTokensDeleted, _ = res.RowsAffected()

		// 3. Purge expired or revoked sessions older than 7d.
		res, err = tx.ExecContext(ctx,
			`DELETE FROM sessions
			 WHERE expires_at <= ?
			    OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			cutoff7d, cutoff7d,
		)
		if err != nil {
			return fmt.Errorf("purge sessions: %w", err)
		}
		stats.SessionsDeleted, _ = res.RowsAffected()

		// 4. Purge expired idempotency_keys (>24h).
		res, err = tx.ExecContext(ctx,
			`DELETE FROM idempotency_keys
			 WHERE (expires_at != '' AND expires_at <= ?)
			    OR (expires_at = '' AND created_at <= ?)`,
			nowStr, cutoff24h,
		)
		if err != nil {
			return fmt.Errorf("purge idempotency_keys: %w", err)
		}
		stats.IdempotencyKeysDeleted, _ = res.RowsAffected()

		// 5. Immediately scrub grace_next_token_enc once grace_until < now.
		res, err = tx.ExecContext(ctx,
			`UPDATE refresh_tokens
			 SET grace_until = NULL, grace_next_token_enc = ''
			 WHERE grace_next_token_enc != ''
			   AND (grace_until IS NULL OR grace_until < ?)`,
			nowStr,
		)
		if err != nil {
			return fmt.Errorf("scrub expired grace tokens: %w", err)
		}
		stats.GraceTokensScrubbed, _ = res.RowsAffected()

		// 6. Purge audit_logs older than 30 days AND cap total rows at maxAuditLogRows (10,000).
		cutoff30d := formatTime(now.Add(-30 * 24 * time.Hour))
		res, err = tx.ExecContext(ctx,
			`DELETE FROM audit_logs WHERE created_at <= ?`,
			cutoff30d,
		)
		if err != nil {
			return fmt.Errorf("purge audit_logs: %w", err)
		}
		deletedOldAudit, _ := res.RowsAffected()

		res, err = tx.ExecContext(ctx,
			`DELETE FROM audit_logs
			 WHERE id < (
				SELECT id FROM audit_logs ORDER BY id DESC LIMIT 1 OFFSET ?
			 )`,
			maxAuditLogRows-1,
		)
		if err != nil {
			return fmt.Errorf("cap audit_logs rows: %w", err)
		}
		deletedExcessAudit, _ := res.RowsAffected()
		stats.AuditLogsDeleted = deletedOldAudit + deletedExcessAudit

		// 7. Purge expired admin_revoked_sessions and stale admin_sessions (>7d).
		res, err = tx.ExecContext(ctx,
			`DELETE FROM admin_revoked_sessions WHERE expires_at <= ?`,
			nowStr,
		)
		if err != nil {
			return fmt.Errorf("purge admin_revoked_sessions: %w", err)
		}
		delAdminRevoked, _ := res.RowsAffected()

		res, err = tx.ExecContext(ctx,
			`DELETE FROM admin_sessions
			 WHERE expires_at <= ?
			    OR (revoked_at IS NOT NULL AND revoked_at <= ?)`,
			cutoff7d, cutoff7d,
		)
		if err != nil {
			return fmt.Errorf("purge admin_sessions: %w", err)
		}
		delAdminSessions, _ := res.RowsAffected()
		stats.AdminRevokedDeleted = delAdminRevoked + delAdminSessions

		// 8. Prune daily_metrics older than 90 days (keeps analytics table tiny).
		cutoff90dDay := now.UTC().AddDate(0, 0, -90).Format("2006-01-02")
		if _, err := tx.ExecContext(ctx, `DELETE FROM daily_metrics WHERE day < ?`, cutoff90dDay); err != nil {
			return fmt.Errorf("prune daily_metrics: %w", err)
		}

		// Record last GC timestamp in system_meta.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO system_meta (key, value, updated_at) VALUES ('last_gc_at', ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			now.UTC().Format(time.RFC3339), nowStr,
		); err != nil {
			return fmt.Errorf("record last_gc_at: %w", err)
		}

		return nil
	})
	if err == nil {
		totalChanged := stats.OTPChallengesDeleted + stats.SessionsDeleted + stats.RefreshTokensDeleted +
			stats.IdempotencyKeysDeleted + stats.GraceTokensScrubbed + stats.AuditLogsDeleted + stats.AdminRevokedDeleted
		if totalChanged > 0 {
			_, _ = s.CheckpointWAL(ctx)
		}
	}
	return stats, err
}

func (s *SQLiteStore) CreateAdminSession(ctx context.Context, sess domain.AdminSessionRecord) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO admin_sessions (id, ip, user_agent, created_at, last_seen_at, expires_at, revoked_at)
		 VALUES (?, ?, ?, ?, ?, ?, NULL)
		 ON CONFLICT(id) DO UPDATE SET
		   ip = excluded.ip,
		   user_agent = excluded.user_agent,
		   last_seen_at = excluded.last_seen_at,
		   expires_at = excluded.expires_at,
		   revoked_at = NULL`,
		sess.ID, sess.IP, sess.UserAgent,
		formatTime(sess.CreatedAt), formatTime(sess.LastSeenAt), formatTime(sess.ExpiresAt),
	)
	return err
}

func (s *SQLiteStore) TouchAdminSession(ctx context.Context, sid string, now time.Time) error {
	// Throttle writes: only update last_seen_at if older than 30s.
	threshold := formatTime(now.Add(-30 * time.Second))
	_, err := s.db.ExecContext(ctx,
		`UPDATE admin_sessions
		 SET last_seen_at = ?
		 WHERE id = ? AND revoked_at IS NULL AND last_seen_at < ?`,
		formatTime(now), sid, threshold,
	)
	return err
}

func (s *SQLiteStore) ListActiveAdminSessions(ctx context.Context, now time.Time) ([]domain.AdminSessionRecord, error) {
	nowStr := formatTime(now)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ip, user_agent, created_at, last_seen_at, expires_at
		 FROM admin_sessions
		 WHERE revoked_at IS NULL AND expires_at > ?
		 ORDER BY last_seen_at DESC, created_at DESC`,
		nowStr,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.AdminSessionRecord, 0)
	for rows.Next() {
		var (
			rec         domain.AdminSessionRecord
			createdStr  string
			lastSeenStr string
			expiresStr  string
		)
		if err := rows.Scan(&rec.ID, &rec.IP, &rec.UserAgent, &createdStr, &lastSeenStr, &expiresStr); err != nil {
			return nil, err
		}
		if rec.CreatedAt, err = parseTime(createdStr); err != nil {
			return nil, err
		}
		if rec.LastSeenAt, err = parseTime(lastSeenStr); err != nil {
			return nil, err
		}
		if rec.ExpiresAt, err = parseTime(expiresStr); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) RevokeAdminSession(ctx context.Context, sid string, expiresAt time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(time.Now().UTC())
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO admin_revoked_sessions (sid, expires_at) VALUES (?, ?)
			 ON CONFLICT(sid) DO UPDATE SET expires_at = excluded.expires_at`,
			sid, formatTime(expiresAt),
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE admin_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			nowStr, sid,
		); err != nil {
			return err
		}
		return nil
	})
}

func (s *SQLiteStore) RevokeAdminSessionByID(ctx context.Context, sid string, now time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var expiresStr string
		err := tx.QueryRowContext(ctx,
			`SELECT expires_at FROM admin_sessions WHERE id = ?`,
			sid,
		).Scan(&expiresStr)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return store.ErrNotFound
			}
			return err
		}
		nowStr := formatTime(now)
		if _, err := tx.ExecContext(ctx,
			`UPDATE admin_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			nowStr, sid,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO admin_revoked_sessions (sid, expires_at) VALUES (?, ?)
			 ON CONFLICT(sid) DO UPDATE SET expires_at = excluded.expires_at`,
			sid, expiresStr,
		); err != nil {
			return err
		}
		return nil
	})
}

func (s *SQLiteStore) RevokeOtherAdminSessions(ctx context.Context, keepSID string, now time.Time) (int64, error) {
	var revokedCount int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		nowStr := formatTime(now)
		var (
			rows *sql.Rows
			err  error
		)
		if keepSID == "" {
			rows, err = tx.QueryContext(ctx,
				`SELECT id, expires_at FROM admin_sessions WHERE revoked_at IS NULL AND expires_at > ?`,
				nowStr,
			)
		} else {
			rows, err = tx.QueryContext(ctx,
				`SELECT id, expires_at FROM admin_sessions WHERE id != ? AND revoked_at IS NULL AND expires_at > ?`,
				keepSID, nowStr,
			)
		}
		if err != nil {
			return err
		}
		type targetSess struct {
			id  string
			exp string
		}
		var targets []targetSess
		for rows.Next() {
			var t targetSess
			if err := rows.Scan(&t.id, &t.exp); err != nil {
				_ = rows.Close()
				return err
			}
			targets = append(targets, t)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		for _, t := range targets {
			if _, err := tx.ExecContext(ctx,
				`UPDATE admin_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
				nowStr, t.id,
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO admin_revoked_sessions (sid, expires_at) VALUES (?, ?)
				 ON CONFLICT(sid) DO UPDATE SET expires_at = excluded.expires_at`,
				t.id, t.exp,
			); err != nil {
				return err
			}
			revokedCount++
		}
		return nil
	})
	return revokedCount, err
}

func (s *SQLiteStore) IsAdminSessionRevoked(ctx context.Context, sid string, now time.Time) (bool, error) {
	var expiresStr string
	err := s.db.QueryRowContext(ctx,
		`SELECT expires_at FROM admin_revoked_sessions WHERE sid = ?`,
		sid,
	).Scan(&expiresStr)
	if err == nil {
		exp, parseErr := parseTime(expiresStr)
		if parseErr != nil {
			return true, nil
		}
		if exp.After(now) {
			return true, nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}

	var revokedStr sql.NullString
	err = s.db.QueryRowContext(ctx,
		`SELECT revoked_at FROM admin_sessions WHERE id = ?`,
		sid,
	).Scan(&revokedStr)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return revokedStr.Valid && revokedStr.String != "", nil
}

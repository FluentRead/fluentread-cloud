package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"fluentread-cloud/internal/domain"
)

func TestOpenUpgradesLegacyV11Schema(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-v11.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw legacy db: %v", err)
	}
	legacyDDL := `
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    quota_bytes_override INTEGER,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE otp_challenges (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL,
    purpose TEXT NOT NULL DEFAULT 'login',
    code_hash TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5,
    expires_at TEXT NOT NULL,
    consumed_at TEXT,
    created_at TEXT NOT NULL
);
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id TEXT NOT NULL,
    device_name TEXT NOT NULL DEFAULT '',
    platform TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    last_used_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    revoked_at TEXT
);
CREATE TABLE refresh_tokens (
    token_hash TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    family_id TEXT NOT NULL,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    rotated_at TEXT,
    grace_until TEXT,
    grace_next_token_enc TEXT NOT NULL DEFAULT '',
    grace_used_count INTEGER NOT NULL DEFAULT 0,
    revoked_at TEXT
);
CREATE TABLE vault_meta (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    initialized INTEGER NOT NULL DEFAULT 0,
    next_vault_version INTEGER NOT NULL DEFAULT 1,
    vault_id TEXT NOT NULL DEFAULT '',
    vault_version INTEGER NOT NULL DEFAULT 0,
    key_wrap_version INTEGER NOT NULL DEFAULT 0,
    kdf_alg TEXT NOT NULL DEFAULT '',
    kdf_iterations INTEGER NOT NULL DEFAULT 0,
    kdf_salt_b64 TEXT NOT NULL DEFAULT '',
    wrapped_vmk_cipher TEXT NOT NULL DEFAULT '',
    wrapped_vmk_iv_b64 TEXT NOT NULL DEFAULT '',
    wrapped_vmk_ciphertext_b64 TEXT NOT NULL DEFAULT '',
    etag TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);
CREATE TABLE vault_blobs (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slot TEXT NOT NULL,
    vault_version INTEGER NOT NULL,
    revision INTEGER NOT NULL,
    etag TEXT NOT NULL,
    payload BLOB NOT NULL,
    byte_size INTEGER NOT NULL,
    sha256_hex TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (user_id, slot)
);
CREATE TABLE vault_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slot TEXT NOT NULL,
    vault_version INTEGER NOT NULL,
    revision INTEGER NOT NULL,
    etag TEXT NOT NULL,
    payload BLOB NOT NULL,
    byte_size INTEGER NOT NULL,
    sha256_hex TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE usage_quotas (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    active_bytes INTEGER NOT NULL DEFAULT 0,
    snapshot_bytes INTEGER NOT NULL DEFAULT 0,
    slot_count INTEGER NOT NULL DEFAULT 0,
    snapshot_count INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
CREATE TABLE idempotency_keys (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slot TEXT NOT NULL,
    idem_key TEXT NOT NULL,
    status_code INTEGER NOT NULL,
    etag TEXT NOT NULL,
    vault_version INTEGER NOT NULL,
    revision INTEGER NOT NULL,
    request_sha256 TEXT NOT NULL DEFAULT '',
    response_json BLOB NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, slot, idem_key)
);
CREATE TABLE audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'ok',
    detail TEXT NOT NULL DEFAULT ''
);
INSERT INTO users (id, email, created_at, updated_at)
VALUES ('u_legacy', 'legacy@fluentread.app', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z');
`
	if _, err := rawDB.ExecContext(ctx, legacyDDL); err != nil {
		rawDB.Close()
		t.Fatalf("seed legacy schema: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open on legacy v1.1 DB failed: %v", err)
	}
	defer st.Close()

	hasDisabledAt, err := columnExists(ctx, st.db, "users", "disabled_at")
	if err != nil || !hasDisabledAt {
		t.Fatalf("expected users.disabled_at after upgrade, exists=%v err=%v", hasDisabledAt, err)
	}
	hasAuditUserID, err := columnExists(ctx, st.db, "audit_logs", "user_id")
	if err != nil || !hasAuditUserID {
		t.Fatalf("expected audit_logs.user_id after upgrade, exists=%v err=%v", hasAuditUserID, err)
	}
	u, err := st.GetUserByID(ctx, "u_legacy")
	if err != nil || u.Email != "legacy@fluentread.app" || u.DisabledAt != nil {
		t.Fatalf("expected preserved legacy user, got user=%+v err=%v", u, err)
	}

	// Verify v1.3 analytics, audit, user detail, and storage queries run cleanly on upgraded legacy DB.
	now := time.Now().UTC()
	if _, err := st.GetAdminAnalytics(ctx, now, 14, 512000); err != nil {
		t.Fatalf("GetAdminAnalytics failed on upgraded legacy DB: %v", err)
	}
	if _, _, _, err := st.ListAuditLogs(ctx, domain.AuditLogFilter{Limit: 10}); err != nil {
		t.Fatalf("ListAuditLogs failed on upgraded legacy DB: %v", err)
	}
	if _, err := st.GetAdminUserDetail(ctx, "u_legacy", now, 512000); err != nil {
		t.Fatalf("GetAdminUserDetail failed on upgraded legacy DB: %v", err)
	}
	if _, err := st.GetAdminStorageStats(ctx, now); err != nil {
		t.Fatalf("GetAdminStorageStats failed on upgraded legacy DB: %v", err)
	}
	if _, err := st.ListActiveAdminSessions(ctx, now); err != nil {
		t.Fatalf("ListActiveAdminSessions failed on upgraded legacy DB: %v", err)
	}
}

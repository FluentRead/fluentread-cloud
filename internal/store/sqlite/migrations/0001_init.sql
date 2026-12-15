-- FluentRead Cloud SQLite Schema

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    quota_bytes_override INTEGER,
    disabled_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_users_created_at
    ON users (created_at);

CREATE TABLE IF NOT EXISTS otp_challenges (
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

CREATE INDEX IF NOT EXISTS idx_otp_challenges_email_purpose_created
    ON otp_challenges (email, purpose, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_otp_challenges_expires
    ON otp_challenges (expires_at);

CREATE TABLE IF NOT EXISTS sessions (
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

CREATE INDEX IF NOT EXISTS idx_sessions_user_active
    ON sessions (user_id, revoked_at, last_used_at ASC);

CREATE INDEX IF NOT EXISTS idx_sessions_family
    ON sessions (family_id);

CREATE INDEX IF NOT EXISTS idx_sessions_expires
    ON sessions (expires_at);

CREATE INDEX IF NOT EXISTS idx_sessions_revoked
    ON sessions (revoked_at);

CREATE INDEX IF NOT EXISTS idx_sessions_created_at
    ON sessions (created_at);

CREATE INDEX IF NOT EXISTS idx_sessions_last_used_at
    ON sessions (last_used_at);

CREATE TABLE IF NOT EXISTS refresh_tokens (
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

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_session
    ON refresh_tokens (session_id);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family
    ON refresh_tokens (family_id);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user_id
    ON refresh_tokens (user_id);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_expires
    ON refresh_tokens (expires_at);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_revoked
    ON refresh_tokens (revoked_at);

CREATE TABLE IF NOT EXISTS vault_meta (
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

CREATE TABLE IF NOT EXISTS vault_blobs (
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

CREATE INDEX IF NOT EXISTS idx_vault_blobs_updated_at
    ON vault_blobs (updated_at);

CREATE INDEX IF NOT EXISTS idx_vault_blobs_slot_size
    ON vault_blobs (slot, byte_size);

CREATE INDEX IF NOT EXISTS idx_vault_blobs_user_summary
    ON vault_blobs (user_id, slot, revision, etag, byte_size, updated_at);

CREATE TABLE IF NOT EXISTS vault_snapshots (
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

CREATE INDEX IF NOT EXISTS idx_vault_snapshots_user_slot_id
    ON vault_snapshots (user_id, slot, id ASC);

CREATE INDEX IF NOT EXISTS idx_vault_snapshots_user_id
    ON vault_snapshots (user_id, id ASC);

CREATE INDEX IF NOT EXISTS idx_vault_snapshots_slot_size
    ON vault_snapshots (slot, byte_size);

CREATE INDEX IF NOT EXISTS idx_vault_snapshots_user_id_size
    ON vault_snapshots (user_id, id, byte_size);

CREATE INDEX IF NOT EXISTS idx_vault_snapshots_created_at
    ON vault_snapshots (created_at);

CREATE TABLE IF NOT EXISTS usage_quotas (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    active_bytes INTEGER NOT NULL DEFAULT 0,
    snapshot_bytes INTEGER NOT NULL DEFAULT 0,
    slot_count INTEGER NOT NULL DEFAULT 0,
    snapshot_count INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS idempotency_keys (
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

CREATE INDEX IF NOT EXISTS idx_idempotency_keys_user_created
    ON idempotency_keys (user_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_idempotency_keys_expires
    ON idempotency_keys (expires_at);

CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'ok',
    detail TEXT NOT NULL DEFAULT '',
    user_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created
    ON audit_logs (created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_action
    ON audit_logs (action, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_action_id
    ON audit_logs (action, id DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_status_id
    ON audit_logs (status, id DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_id
    ON audit_logs (actor, id DESC);

CREATE TABLE IF NOT EXISTS daily_metrics (
    day TEXT NOT NULL,
    metric TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (day, metric)
);

CREATE TABLE IF NOT EXISTS system_meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_revoked_sessions (
    sid TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_admin_revoked_sessions_expires
    ON admin_revoked_sessions (expires_at);

CREATE TABLE IF NOT EXISTS admin_sessions (
    id TEXT PRIMARY KEY,
    ip TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    revoked_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_admin_sessions_active
    ON admin_sessions (revoked_at, expires_at);

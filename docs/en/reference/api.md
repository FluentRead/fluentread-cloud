# HTTP API Reference

All `/v1/*` and `/api/admin/*` responses include `Cache-Control: no-store`, `Pragma: no-cache`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Permissions-Policy`, `X-Permitted-Cross-Domain-Policies`, and `X-Request-Id` (plus `Strict-Transport-Security` in `prod`).

Error responses follow a uniform JSON envelope:

```json
{
  "error": {
    "code": "ERROR_CODE",
    "message": "Human-readable description",
    "details": {}
  }
}
```

---

## 1. Health Probes & Public Portal

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/healthz` | None | Liveness probe (`200 {"status":"ok","env":"..."}`) |
| `GET` | `/readyz` | None | SQLite readiness probe (IP rate-limited) |
| `GET` | `/api/public/info` | None | Non-sensitive instance status, version, `uptime_sec`, quota limits, `admin_enabled`, `show_admin_link` (controlled by `PUBLIC_SHOW_ADMIN_LINK`, default `false` in `prod`), `registration_mode`, plus optional `docs_url` and `homepage_url` (never exposes `mailer_mode` or secrets) |
| `GET` | `/api/status` | None | Compatible alias for `/api/public/info` |

---

## 2. Client Auth & Account Lifecycle (`/v1/auth/*` & `/v1/account`)

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `POST` | `/v1/auth/otp/request` | None | Request a 6-digit login OTP (`202 {"expires_in_sec": 600}`) |
| `POST` | `/v1/auth/otp/verify` | None | Atomically verify OTP and mint access JWT (15m) + rotating refresh token (30d) |
| `POST` | `/v1/auth/refresh` | Refresh Token | Rotate refresh token (15s grace window for up to 3 concurrent tabs; replay revokes session family) |
| `POST` | `/v1/auth/step-up/request` | Bearer JWT | Request purpose-bound step-up OTP (`"vault_reset"` or `"account_delete"`) |
| `GET` | `/v1/auth/sessions` | Bearer JWT | List active device sessions for the current user |
| `DELETE` | `/v1/auth/sessions/{id}` | Bearer JWT | Revoke a single owned device session (`204`, `404` if not owned) |
| `POST` | `/v1/auth/logout` | Bearer JWT | Revoke current session (`204`) |
| `POST` | `/v1/auth/logout-all` | Bearer JWT | Revoke all active sessions for the current user (`204`) |
| `DELETE` | `/v1/account` | Bearer + Step-Up OTP | Permanently erase account, vault, sessions, and OTP history (`204`) |

---

## 3. Zero-Knowledge Encrypted Vault (`/v1/vault/*`)

Allowed `{slot}` values: `settings`, `vocabulary`, `corrections`, `materials`.

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/v1/vault/meta` | Bearer JWT | Fetch vault metadata (`kdf`, `wrapped_vmk`, `vault_version`, slot summaries) + `ETag` |
| `PUT` | `/v1/vault/meta` | Bearer JWT | Initialize vault (`If-None-Match: *`) or rotate passphrase wrap (`If-Match`) |
| `POST` | `/v1/vault/reset` | Bearer + Step-Up OTP | Wipe all slots/snapshots, bump `next_vault_version`, revoke other sessions, send alert email |
| `GET` | `/v1/vault/slots/{slot}` | Bearer JWT | Download opaque encrypted slot envelope (`If-None-Match` → `304`) |
| `PUT` | `/v1/vault/slots/{slot}` | Bearer JWT | Upload canonical encrypted envelope (`X-Vault-Version`, `If-Match` / `If-None-Match: *`) |
| `DELETE` | `/v1/vault/slots/{slot}` | Bearer JWT | Delete active slot and its snapshots (`If-Match` required, `204`) |
| `GET` | `/v1/vault/quota` | Bearer JWT | Fetch active/snapshot byte usage and effective per-user limits |

---

## 4. Built-in Admin Console API (`/api/admin/*`)

::: warning Security Requirements
Disabled (`503 ADMIN_DISABLED`) unless `ADMIN_TOKEN` is set. Every state-changing request (`POST` / `PATCH` / `DELETE`) requires the signed `HttpOnly; SameSite=Strict` session cookie, `X-Requested-With: FluentRead-Admin`, and same-origin validation.
:::

### 4.1 Admin Sessions & Brute-Force Lockout

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/session` | Optional Cookie | Returns `{ admin_enabled, authenticated, expires_at }` |
| `POST` | `/api/admin/login` | Token + CSRF | Constant-time `ADMIN_TOKEN` check and sets signed session cookie. Per-IP lockout after 5 consecutive failures in 15m (`429` + `Retry-After`, logs `admin_login_locked`) |
| `POST` | `/api/admin/logout` | Cookie + CSRF | Revokes current admin session and clears cookie (`204`) |
| `GET` | `/api/admin/sessions` | Admin Cookie | Lists active admin sessions: `{ sessions: [{ id, is_current, ip, user_agent, created_at, last_seen_at, expires_at }], total }` |
| `DELETE` | `/api/admin/sessions/{id}` | Cookie + CSRF | Revokes a specific admin session (`204`; clears cookie if current; logs `admin_session_revoke`) |
| `DELETE` | `/api/admin/sessions` | Cookie + CSRF | Revokes all other active admin sessions (or all with `?include_current=true`), returning `{ revoked_count, include_current }` and logging `admin_sessions_revoke_others` / `admin_sessions_revoke_all` |

### 4.2 Overview & Analytics

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/overview` | Admin Cookie | Operational overview, runtime/DB health, security posture, and analytics (`?days=7\|14\|30`, default `14`) |
| `GET` | `/api/admin/analytics` | Admin Cookie | Standalone analytics payload for fast chart window switching (`?days=7\|14\|30`) |

Key response sections:
- `stats`: total/suspended users, active users (`active_users_24h` / `active_users_7d` / `active_users_30d`), `audit_events_24h`, `audit_errors_24h`, SQLite sizes & page internals (`db_page_size`, `db_page_count`, `db_freelist_count`), `table_row_counts`, `last_gc_at` / `last_checkpoint_at` / `last_backup_at`, and `top_consumers[]` (with `utilization_pct` and `status`).
- `analytics`:
  - `days`, `generated_at`, `active_users: { d1, d7, d30 }`
  - `trends[]`: `{ date, new_users, logins, sync_uploads, audit_ok, audit_warn, audit_error }`
  - `quota_buckets[]`: `0-25%`, `25-50%`, `50-80%`, `80-100%`, `100%+` user counts and byte totals
  - `audit_summary_window`: `{ total, ok, warn, error, error_rate_pct, top_actions }`

### 4.3 Users & Quotas

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/users` | Admin Cookie | Searchable, filterable, sortable, paginated user metadata. Query params: `q`, `filter` (or `status`: `all\|active\|suspended\|near_quota\|uninit`), `sort` (`storage_desc\|storage_asc\|last_active_desc\|created_desc\|snapshots_desc`), `page`, `limit`. Returns `users` (with `quota_utilization_pct` & `last_active_at`), `total`, `page`, `limit`, `has_more`, `sort`, `default_quota` |
| `GET` | `/api/admin/users/{id}` | Admin Cookie | Single user safe metadata + `recent_audit` (latest 20 events). **Zero raw ciphertext or key material** (strictly omits `ciphertext`, `wrapped_vmk`, `kdf_salt`, `iv_b64`); `slots[]` and `snapshots[]` expose `vault_version`, `schema_version`, `sha256_prefix` (12 hex), `cipher_fingerprint` (8+4 truncated hex), and `is_opaque_ciphertext: true` |
| `PATCH` | `/api/admin/users/{id}/quota` | Cookie + CSRF | Set per-user `quota_bytes` override (`64 KiB`–`1 GiB`) or explicit `null` for global default |
| `PATCH` | `/api/admin/users/{id}/status` | Cookie + CSRF | Suspend or re-enable user (`{"status": "active" \| "suspended", "reason"?: "..."}`; suspending revokes all sessions; convenience aliases `POST /api/admin/users/{id}/suspend` & `/unsuspend`) |
| `POST` | `/api/admin/users/{id}/revoke-sessions` | Cookie + CSRF | Immediately revoke all active sessions for the user (optional `{"reason"?: "..."}`, max 240 chars) |
| `DELETE` | `/api/admin/users/{id}/sessions/{sessionId}` | Cookie + CSRF | Revoke a single device session (`204`) |
| `POST` | `/api/admin/users/{id}/reset-vault` | Cookie + CSRF | Wipe user's encrypted vault and revoke sessions (`{"confirm_email": "<email>", "reason"?: "..."}`; alias `POST /api/admin/users/{id}/vault/reset`), keeping account & quota |
| `DELETE` | `/api/admin/users/{id}` | Cookie + CSRF | Permanently delete user and purge all ciphertext & metadata (`204`; optional JSON body `{"reason"?: "..."}`) |

### 4.4 Storage & Maintenance

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/storage` | Admin Cookie | Per-slot ciphertext distribution, SQLite internals (`journal_mode`, `page_size`, `page_count`, `freelist_count`, `secure_delete`, `file_backed`), `table_row_counts`, reclaimable GC estimates (`expired_grace_tokens`, `expired_admin_revoked`, `total_rows`, `estimated_reclaim_bytes`), and `maintenance` (`last_gc_at`, `last_checkpoint_at`, `last_backup_at`, `estimated_backup_bytes`) |
| `GET` | `/api/admin/maintenance/gc/preview` | Admin Cookie | Dry-run GC preview returning `{ dry_run: true, reclaimed, total_rows, estimated_reclaim_bytes, checked_at }` |
| `POST` | `/api/admin/maintenance/gc` | Cookie + CSRF | Run immediate garbage collection (alias `POST /api/admin/gc`); supports `?dry_run=true` preview mode; live execution returns `reclaimed`, `total_rows`, `ran_at`, `db_sizes_before`, and `db_sizes_after` |
| `POST` | `/api/admin/maintenance/checkpoint` | Cookie + CSRF | Run `PRAGMA wal_checkpoint(TRUNCATE)` + `PRAGMA optimize`, returning `before`, `after`, and `reclaimed_wal_bytes` |
| `GET` | `/api/admin/maintenance/backup` | Admin Cookie | Stream a transactionally consistent `VACUUM INTO` SQLite `.db` backup download (always records `admin_backup_download` with byte size & operator IP) |

### 4.5 Audit Log, Config & Mailer Test

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/audit` | Admin Cookie | Searchable, paginated privacy-masked audit log. Params: `q`, `actor_type` (or `actor`: `admin\|user\|system`), `action`, `status` (`ok\|warn\|failed\|error`), `from`, `to` (`YYYY-MM-DD` or RFC3339), `page`, `limit`. Returns `entries`, `total`, `page`, `limit`, `has_more`, and `summary` (`total_filtered`, `by_status`, `top_actions`, `available_actions`) |
| `GET` | `/api/admin/audit/export` | Admin Cookie | Export filtered audit logs (`?format=csv\|json&limit=5000` + all `/audit` filter params). CSV output includes formula-injection protection and always records `admin_audit_export` |
| `GET` | `/api/admin/config` | Admin Cookie | Read-only sanitized runtime configuration (secrets strictly boolean configured status only), including `runtime.docs_url` / `runtime.homepage_url` and the 10-item `checklist[]` |
| `POST` | `/api/admin/mailer/test` | Cookie + CSRF | Send a live test email via configured SMTP/Resend mailer (rate-limited), returning `{ sent, mailer_mode, to, latency_ms, tested_at, diagnostics }` (non-secret diagnostics also attached to `502` `error.details`) |

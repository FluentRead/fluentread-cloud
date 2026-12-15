# HTTP API Reference

> Full interactive documentation is available on the [FluentRead Cloud Official Docs](https://fluentread.github.io/fluentread-cloud/en/reference/api) ([中文文档](https://fluentread.github.io/fluentread-cloud/reference/api)).

All `/v1/*` and `/api/admin/*` responses include `Cache-Control: no-store`, `Pragma: no-cache`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Permissions-Policy`, `X-Permitted-Cross-Domain-Policies`, and `X-Request-Id` (plus `Strict-Transport-Security` in `prod`).

---

## Health & Public Portal

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/healthz` | None | Liveness probe (`200 {"status":"ok","env":"..."}`) |
| `GET` | `/readyz` | None | SQLite readiness probe (IP rate-limited) |
| `GET` | `/api/public/info` | None | Non-sensitive instance status, version, `uptime_sec`, limits, `admin_enabled`, `show_admin_link`, `registration_mode`, optional `docs_url` and `homepage_url` |
| `GET` | `/api/status` | None | Compatible alias for `/api/public/info` |

---

## Client Auth & Account Lifecycle (`/v1/auth/*`)

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `POST` | `/v1/auth/otp/request` | None | Request a 6-digit login OTP (`202 {"expires_in_sec": 600}`) |
| `POST` | `/v1/auth/otp/verify` | None | Atomically verify OTP and mint access JWT (15m) + rotating refresh token (30d) |
| `POST` | `/v1/auth/refresh` | Refresh Token | Rotate refresh token (15s grace window for up to 3 concurrent tabs; reuse revokes session family) |
| `POST` | `/v1/auth/step-up/request` | Bearer | Request purpose-bound step-up OTP (`"vault_reset"` or `"account_delete"`) |
| `GET` | `/v1/auth/sessions` | Bearer | List active device sessions for the current user |
| `DELETE` | `/v1/auth/sessions/{id}` | Bearer | Revoke a single owned device session (`204`, `404` if not owned) |
| `POST` | `/v1/auth/logout` | Bearer | Revoke current session (`204`) |
| `POST` | `/v1/auth/logout-all` | Bearer | Revoke all active sessions for the current user (`204`) |
| `DELETE` | `/v1/account` | Bearer + Step-Up OTP | Permanently erase account, vault, sessions, and OTP history (`204`) |

---

## Zero-Knowledge Encrypted Vault (`/v1/vault/*`)

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/v1/vault/meta` | Bearer | Fetch vault metadata (`kdf`, `wrapped_vmk`, `vault_version`, slot summaries) + `ETag` |
| `PUT` | `/v1/vault/meta` | Bearer | Initialize vault (`If-None-Match: *`) or rotate passphrase wrap (`If-Match`) |
| `POST` | `/v1/vault/reset` | Bearer + Step-Up OTP | Wipe all slots/snapshots, bump `next_vault_version`, revoke other sessions, send alert |
| `GET` | `/v1/vault/slots/{slot}` | Bearer | Download opaque encrypted slot envelope (`If-None-Match` → `304`) |
| `PUT` | `/v1/vault/slots/{slot}` | Bearer | Upload canonical encrypted envelope (`X-Vault-Version`, `If-Match` / `If-None-Match: *`) |
| `DELETE` | `/v1/vault/slots/{slot}` | Bearer | Delete active slot and its snapshots (`If-Match` required, `204`) |
| `GET` | `/v1/vault/quota` | Bearer | Fetch active/snapshot byte usage and effective per-user limits |

Allowed `{slot}` names: `settings`, `vocabulary`, `corrections`, `materials`.

---

## Built-in Admin Console API (`/api/admin/*`)

> Disabled (`503 ADMIN_DISABLED`) unless the `ADMIN_TOKEN` environment variable is set. All mutations require `X-Requested-With: FluentRead-Admin` and same-origin validation alongside the signed `HttpOnly; SameSite=Strict` session cookie.

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/api/admin/session` | Optional Cookie | Returns `{ admin_enabled, authenticated, expires_at }` |
| `POST` | `/api/admin/login` | Token + CSRF | Verifies `ADMIN_TOKEN` (constant-time; 5 failures / 15m triggers `429` + `Retry-After` + `admin_login_locked`) and sets session cookie |
| `POST` | `/api/admin/logout` | Cookie + CSRF | Revokes current admin session and clears cookie (`204`) |
| `GET` | `/api/admin/sessions` | Admin Cookie | Lists active admin sessions (`id`, `is_current`, `ip`, `user_agent`, `created_at`, `last_seen_at`, `expires_at`) |
| `DELETE` | `/api/admin/sessions/{id}` | Cookie + CSRF | Revokes a single admin session (`204`, logs `admin_session_revoke`) |
| `DELETE` | `/api/admin/sessions` | Cookie + CSRF | Revokes all other active admin sessions (or all with `?include_current=true`, logs `admin_sessions_revoke_others` / `admin_sessions_revoke_all`) |
| `GET` | `/api/admin/overview` | Admin Cookie | KPI metrics (`active_users_24h/7d/30d`, `suspended_users`, SQLite page/WAL/freelist stats, `table_row_counts`), `top_consumers`, runtime & security posture, plus `analytics` (`?days=7\|14\|30`) |
| `GET` | `/api/admin/analytics` | Admin Cookie | Standalone `analytics` payload (`trends`, `quota_buckets`, `audit_summary_window`) for `?days=7\|14\|30` |
| `GET` | `/api/admin/users` | Admin Cookie | Searchable, filterable, sortable, paginated user metadata (`?q=&filter=active\|suspended\|near_quota\|uninit&sort=storage_desc\|storage_asc\|last_active_desc\|created_desc\|snapshots_desc&page=&limit=`) |
| `GET` | `/api/admin/users/{id}` | Admin Cookie | Single user safe metadata + `recent_audit` (latest 20 events); strictly zero raw ciphertext, `wrapped_vmk`, or `kdf_salt` — exposes `schema_version`, `sha256_prefix`, `cipher_fingerprint`, `is_opaque_ciphertext: true` |
| `PATCH` | `/api/admin/users/{id}/quota` | Admin Cookie + CSRF | Set per-user `quota_bytes` override (`64 KiB..1 GiB`) or explicit `null` for default |
| `PATCH` | `/api/admin/users/{id}/status` | Admin Cookie + CSRF | Suspend/re-enable user (`{"status": "active" \| "suspended", "reason"?: "..."}`; aliases `POST .../suspend` & `/unsuspend`; suspending revokes all sessions) |
| `POST` | `/api/admin/users/{id}/revoke-sessions` | Admin Cookie + CSRF | Immediately revoke all active sessions for the user (optional `{"reason"?: "..."}`) |
| `DELETE` | `/api/admin/users/{id}/sessions/{sessionId}` | Admin Cookie + CSRF | Revoke a single device session for the user (`204`) |
| `POST` | `/api/admin/users/{id}/reset-vault` | Admin Cookie + CSRF | Wipe user's encrypted vault and revoke sessions (`{"confirm_email": "<email>", "reason"?: "..."}`; alias `POST .../vault/reset`) while preserving account & quota |
| `DELETE` | `/api/admin/users/{id}` | Admin Cookie + CSRF | Permanently delete user and purge all ciphertext & metadata (`204`; optional `{"reason"?: "..."}`) |
| `GET` | `/api/admin/storage` | Admin Cookie | Per-slot ciphertext distribution, SQLite internals, `table_row_counts`, reclaimable GC counts/bytes, and `maintenance` timestamps |
| `GET` | `/api/admin/maintenance/gc/preview` | Admin Cookie | Dry-run GC preview returning reclaimable row counts and estimated bytes |
| `POST` | `/api/admin/maintenance/gc` | Admin Cookie + CSRF | Trigger GC (supports `?dry_run=true` preview; alias `POST /api/admin/gc`) and return before/after DB sizes & reclaimed rows |
| `POST` | `/api/admin/maintenance/checkpoint` | Admin Cookie + CSRF | Run `PRAGMA wal_checkpoint(TRUNCATE)` + `PRAGMA optimize` and return before/after sizes & `reclaimed_wal_bytes` |
| `GET` | `/api/admin/maintenance/backup` | Admin Cookie | Stream a transactionally consistent `VACUUM INTO` SQLite `.db` backup download (always records `admin_backup_download` with byte size & IP) |
| `GET` | `/api/admin/audit` | Admin Cookie | Searchable, paginated privacy-masked audit log (`?q=&actor_type=&action=&status=&from=&to=&page=&limit=`) with `summary` |
| `GET` | `/api/admin/audit/export` | Admin Cookie | Export filtered audit logs (`?format=csv\|json&limit=5000` + audit filter params; CSV formula-injection safe; always records `admin_audit_export`) |
| `GET` | `/api/admin/config` | Admin Cookie | Read-only sanitized runtime config (secrets strictly boolean status only) + 10-point security `checklist` |
| `POST` | `/api/admin/mailer/test` | Admin Cookie + CSRF | Send a live test email via configured SMTP/Resend mailer with `latency_ms` & non-secret `diagnostics` |

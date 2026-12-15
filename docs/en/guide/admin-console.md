# Admin Console Guide

FluentRead Cloud ships with a modern, self-contained Admin Console (`/admin`) compiled straight into the Go binary — zero external frontend processes and zero third-party CDN requests.

::: warning Safe & Disabled by Default
All `/api/admin/*` routes stay completely disabled (`503 ADMIN_DISABLED`) unless you configure `ADMIN_TOKEN` via environment variable (`>= 24` chars in `prod`).
:::

---

## 1. Signing In & Session Hardening

1. Navigate to `https://cloud.yourdomain.com/admin`.
2. Enter your configured `ADMIN_TOKEN`.
3. The server validates the token in constant time (SHA-256 comparison with brute-force rate limiting) and issues a signed `HttpOnly; SameSite=Strict` session cookie (8-hour default TTL).
4. Every state-changing admin request enforces `X-Requested-With: FluentRead-Admin` and same-origin checks to block CSRF.

::: tip Public Portal Shortcut
`PORTAL_SHOW_ADMIN_LINK` defaults to `false` in `prod` so the public `/` Status Portal stays clean. You can always open `/admin` directly or set `PORTAL_SHOW_ADMIN_LINK=true`.
:::

---

## 2. Overview & Analytics

Get an instant view of instance health, user engagement, and capacity trends:

- **Live KPI Cards**: Total users, active users (`24h` / `7d` / `30d`), suspended users, total ciphertext storage, active device sessions, and 24-hour audit & error counts.
- **Interactive Trend Charts (`7d` / `14d` / `30d`)**:
  - Daily new registrations (`new_users`)
  - Daily logins (`logins`)
  - Daily encrypted slot uploads (`sync_uploads`)
  - Daily audit outcomes (`ok` / `warn` / `error`)
- **Quota Utilization Buckets & Top Consumers**: Distribution across `0-25%`, `25-50%`, `50-80%`, `80-100%`, and `100%+` alongside top storage consumers so you can spot accounts nearing capacity early.
- **Runtime & SQLite Health**: Server uptime, Go & app versions, SQLite main / WAL / freelist byte sizes, table row counts, and timestamps of the latest GC, checkpoint, and backup.

---

## 3. Users & Quotas

Manage every registered account while strictly honoring zero-knowledge privacy (ciphertext metadata only — zero plaintext):

- **Search, Filter & Sort**:
  - Search by email (`q`).
  - Filter by `all`, `active`, `suspended`, `near_quota`, or `uninit`.
  - Sort by storage (high/low), last active time, registration date, or snapshot count.
- **User Detail Drawer**: Click any user to open their metadata & lifecycle controls:
  - **Per-User Quota Override**: Assign a custom quota between `64 KiB` and `1 GiB`, or reset to the global default.
  - **Suspend / Unsuspend**: Suspending immediately revokes all active device sessions and blocks login/sync.
  - **Per-Device Session Revoke / Revoke All**: Inspect each device name, platform, and last activity timestamp, and kick individual sessions.
  - **Admin Vault Reset**: Wipe encrypted slots & revoke sessions while preserving the user's account and custom quota (requires typing the user's email to confirm).
  - **Permanent User Deletion**: Purge account, vault, snapshots, sessions, and OTP records.
  - **Recent User Audit Trail**: Inspect the latest 20 audit events scoped to that user.

---

## 4. Storage & Maintenance

First-class online SQLite maintenance tools right inside the console:

- **Slot Distribution & SQLite Internals**: View storage breakdown across `settings`, `vocabulary`, `corrections`, and `materials`, table row counts, and SQLite pragmas (`journal_mode`, `page_size`, `page_count`, `freelist_count`, `secure_delete`).
- **Garbage Collection (Dry-Run Preview + Run)**:
  - Run a **Dry-Run Preview** first to inspect reclaimable expired OTPs, expired sessions, rotated grace tokens, expired idempotency keys, and 30d+ audit rows along with estimated reclaim bytes.
  - Execute **Run GC** and immediately compare before/after database sizes.
- **WAL Checkpoint & Optimize**: Run `PRAGMA wal_checkpoint(TRUNCATE)` + `PRAGMA optimize` online to shrink `.db-wal` and view reclaimed WAL bytes.
- **One-Click `VACUUM INTO` Backup**: Stream a transactionally consistent, compact SQLite `.db` backup file directly to your browser (automatically recorded in the audit log).

---

## 5. Security, Audit Log & Mailer Diagnostics

- **Privacy-Masked Audit Log**:
  - Filter by free-text search (`q`), actor type (`admin` / `user` / `system`), action, status (`ok` / `warn` / `failed` / `error`), and date range (`from` / `to`).
  - View filtered summary counts and top actions.
  - **Export CSV or JSON** (with formula-injection protection built into CSV output).
- **Read-Only Runtime Config & Security Readiness Checklist**:
  - Automated 10-point production security checklist (`prod_mode`, `secrets_hardened`, `admin_token`, `https_public_url`, `cors_pinned`, `mailer_production`, `trusted_proxies`, `sqlite_hardened`, `janitor_active`, `registration_policy`) with `pass` / `warn` / `fail` indicators.
  - All secrets are strictly redacted to boolean configured status only.
- **Live Mailer Test**: Send a real test email through your configured SMTP or Resend mailer and inspect round-trip latency (`latency_ms`) plus non-secret TLS/host diagnostics.

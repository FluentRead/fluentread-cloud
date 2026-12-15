# Admin Console Guide

FluentRead Cloud ships with a self-contained, zero-knowledge Admin Console (`/admin`) aligned with FluentRead's `DESIGN.md` and compiled directly into the Go binary — zero external frontend processes and zero third-party CDN requests.

::: warning Safe & Disabled by Default
All `/api/admin/*` routes stay completely disabled (`503 ADMIN_DISABLED`) unless you configure `ADMIN_TOKEN` via environment variable (`>= 24` chars in `prod`).
:::

---

## 1. Login Hardening, Brute-Force Lockout & Privacy Mask

1. Navigate to `https://cloud.yourdomain.com/admin` and sign in with `ADMIN_TOKEN`.
2. **Per-IP Brute-Force Lockout**: After **5 consecutive failed login attempts within 15 minutes** from the same IP, the server locks login with HTTP `429 Too Many Requests` + `Retry-After` and records an `admin_login_locked` warning in the audit log. A successful login immediately clears the counter.
3. **Session & CSRF Protection**: Constant-time SHA-256 token verification, signed `HttpOnly; SameSite=Strict` session cookies (8h default TTL), plus mandatory `X-Requested-With: FluentRead-Admin` and same-origin validation on every mutation.
4. **Privacy Mask (Default ON)**: A one-click Privacy Mask toggle in the header (enabled by default, persisted in `sessionStorage`) automatically redacts emails and identifiers (e.g., `al***@fluentread.dev`) across Overview, Users, and Audit Logs so operators never accidentally leak PII when sharing screens or screenshots. Individual emails can also be temporarily revealed inside the User Drawer.

::: tip Public Portal Link Hidden by Default in Production
`PUBLIC_SHOW_ADMIN_LINK` defaults to `false` in `prod` (with `PORTAL_SHOW_ADMIN_LINK` kept as legacy fallback), keeping the public `/` Status Portal focused on extension users without advertising `/admin`. Operators can always visit `/admin` directly or opt in by setting `PUBLIC_SHOW_ADMIN_LINK=true`.
:::

---

## 2. Overview & Analytics

High-signal operational overview with zero clutter:

- **4 Crisp KPI Cards**: Registered accounts (with 7d active & suspended badge when non-zero), encrypted storage utilization vs global cap, 24h encrypted syncs & active device sessions, and service/audit health (24h error count & rate).
- **Interactive Trend Charts (`7d` / `14d` / `30d`)**: Daily encrypted syncs, logins, and signups alongside quota utilization buckets (`0-25%` to `100%+`) and clickable top consumers (respecting Privacy Mask).

---

## 3. Users, Quotas & Zero-Knowledge Envelope Inspector

- **Search, Filter & Sort**: Search by email (`/` shortcut), filter by `all`, `active`, `suspended`, `near_quota`, or `uninit`, and sort by storage, last active time, registration date, or snapshot count.
- **Unit-Aware Quota Editor**: Pick clean presets (`500 KB`, `1 MB`, `2 MB`, `5 MB`, `10 MB`, `25 MB`) or enter an exact integer with a `KB / MB` unit toggle — no floating-point quirks.
- **Zero-Knowledge Envelope Inspector**: Clicking any encrypted slot (`settings`, `vocabulary`, `corrections`, `materials`) inside the User Drawer shows safe cryptographic verification metadata:
  - `schema_version`, `revision`, `etag`, `byte_size`, `updated_at`
  - `sha256_prefix` (12 hex chars) and `cipher_fingerprint` (strictly 8 leading hex + `...` + 4 trailing hex)
  - **Strictly withholds** raw ciphertext, `kdf_salt`, and `wrapped_vmk` so even a compromised admin session cannot run offline GPU brute-force attacks.
- **Operator Reason Audit Trails**: Destructive actions (Suspend/Unsuspend, Vault Reset, Revoke Sessions, Delete Account) accept an optional operator `reason` (up to 240 characters) recorded directly in the audit trail.
- **Per-Device Revocation & Recent Audit**: Kick individual device sessions and inspect the latest 20 audit events for that user.

---

## 4. Storage Maintenance & Backup Security Hygiene

- **Primary Operational Actions**: Slot ciphertext breakdown, Data Minimization GC (always run **Dry-Run Preview** first to see reclaimable rows & estimated bytes before **Run Cleanup**), WAL Checkpoint (`PRAGMA wal_checkpoint(TRUNCATE)` with before/after delta), and `VACUUM INTO` hot backups.
- **Backup Security Warning & Mandatory Audit**:
  - Before downloading a `VACUUM INTO` SQLite backup, the console displays a security warning modal reminding operators that **the `.db` archive contains user emails, `wrapped_vmk`, `kdf_salt`, and full ciphertext** — always encrypt downloaded backups at rest (e.g., with `age` or GPG) and never store them in shared/unencrypted folders.
  - Every backup download writes an `admin_backup_download` audit entry recording file byte size and operator IP.
- **Collapsible SQLite Diagnostics**: Low-frequency database internals (page size, freelist counts, raw table row counts) are neatly tucked inside a single-line collapsible disclosure (collapsed by default).

---

## 5. Security Governance, Active Admin Sessions & Audit Logs

- **Privacy-Masked Audit Logs & Audited Export**:
  - Filter by free-text search (`q`), actor type (`admin` / `user` / `system`), action, status, and date range (`from` / `to`), displaying operator reasons and respecting Privacy Mask.
  - Downloading CSV (formula-injection protected) or JSON automatically logs an `admin_audit_export` event with format, filter summary, row count, and operator IP.
- **Active Admin Sessions**:
  - View all active SQLite-backed admin sessions (`is_current`, IP, User-Agent, created/last-seen/expiry timestamps).
  - Revoke a specific session (`admin_session_revoke`) or sign out all other admin sessions at once (`admin_sessions_revoke_others`).
- **10-Point Security Readiness Checklist & Runtime Info**: Automated pass/warn/fail checks for production readiness alongside server version, Go version, and uptime.
- **Live Mailer Test**: Verify SMTP or Resend delivery with round-trip latency (`latency_ms`) and non-secret TLS diagnostics.

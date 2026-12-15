# Zero-Knowledge Security Architecture

FluentRead Cloud is built around one uncompromising guarantee: **even if the server host or an Admin Console session is compromised, an attacker recovers zero plaintext settings, API keys, or vocabulary — and Admin APIs never expose offline brute-force material.**

---

## 1. Cryptographic Data Flow

Select any stage below to inspect the browser-side cryptography and zero-knowledge governance boundary:

<E2eeFlowDiagram lang="en" />

### Cryptographic Primitives

| Stage | Algorithm & Parameters | Execution Zone |
|---|---|---|
| Key Derivation (KEK) | `PBKDF2-SHA256`, `600,000` iterations, 32-byte random salt | Browser Extension Only |
| Vault Master Key (VMK) | 256-bit cryptographically secure random key | Browser Extension Only |
| Master Key Wrapping (`wrapped_vmk`) | `AES-256-GCM` (KEK wraps VMK) | Browser Extension Only |
| Per-Upload Content Key | `HKDF-SHA256` derived from VMK + fresh per-upload salt | Browser Extension Only |
| Slot Payload Encryption | `AES-256-GCM` (12-byte random IV + AAD binding slot & `vault_version`) | Browser Extension Only |
| Transport Security | HTTPS / TLS 1.2+ (`Strict-Transport-Security` in `prod`) | Client ↔ Reverse Proxy |

---

## 2. Why Exposing Raw Ciphertext in an Admin UI Is NOT Harmless

A common misconception in self-hosted apps is: *"Since the blobs are AES-encrypted, letting the Admin Console view raw ciphertext doesn't matter."* **That assumption is dangerous in practice:**

1. **Offline GPU Brute-Force Risk**: If an attacker steals an admin cookie and the Admin API returns `kdf_salt`, `wrapped_vmk`, and raw ciphertext, the attacker can copy those bytes offline and run unthrottled GPU passphrase-cracking attacks against weaker passphrases.
2. **Metadata Is Still PII**: Email addresses, device names, and sync timestamps are sensitive personal metadata that should not sit unmasked during routine operations or screen sharing.

FluentRead Cloud enforces **Zero-Knowledge Admin Governance**:
- **Zero Raw Ciphertext or Key Material in Admin APIs**: Every `/api/admin/*` endpoint strictly omits `ciphertext`, `ciphertext_b64`, `wrapped_vmk`, `kdf_salt`, `salt_b64`, and `iv_b64` (guarded by automated security regression tests).
- **Truncated Integrity Proof Only**: The User Drawer's Zero-Knowledge Envelope Inspector exposes only `schema_version`, `etag`, `byte_size`, `sha256_prefix` (12 hex chars), and `cipher_fingerprint` (strictly 8 leading hex + `...` + 4 trailing hex) — proving slots are opaque ciphertext without leaking brute-forceable payloads.
- **Privacy Mask On by Default**: The Admin Console redacts emails across views by default.

---

## 3. Privacy Boundary Matrix

| Data Category | Server & Admin Visibility | Details |
|---|---|---|
| **Passphrase, KEK, VMK, HKDF subkeys** | **Never visible** | Stays strictly inside browser memory |
| **Settings, API keys, rules, vocabulary** | **Never visible** | Client-side `AES-256-GCM` ciphertext envelopes only |
| **`wrapped_vmk`, `kdf_salt`, raw ciphertext** | **Client unlock only; withheld from `/api/admin/*`** | Prevents offline GPU brute-force if an admin session leaks |
| **Email address** | **Stored (identity)** | Used solely for OTP login, step-up alerts, and registration policy; masked by Privacy Mask & in audit logs |
| **Device name & platform** | **Stored (sessions)** | Displayed so users & admins can inspect and revoke individual devices |
| **Slot names, sizes, truncated fingerprints** | **Stored (metadata)** | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`) for ETag CAS, quotas, and safe integrity proof |
| **Client IP address** | **RAM-only for sync rate limits** | Extension auth/sync rate-limit IPs are never persisted (IPv6 `/64` bucketed); admin session & sensitive backup/export audits record operator IP for accountability |
| **Access JWT claims** | **Zero email PII** | Opaque `sub` (user ID) and `sid` (session ID) only |

---

## 4. Threat Model & Defense-in-Depth

### Atomic OTP Verification & Anti-Enumeration
- 6-digit OTP codes are stored as `HMAC-SHA256(OTP_PEPPER, code)` digests (10m TTL, max 5 attempts) and verified atomically inside an `IMMEDIATE` SQLite transaction with uniform error responses.

### Step-Up OTP for Destructive Operations
- Both `POST /v1/vault/reset` and `DELETE /v1/account` require a fresh purpose-bound OTP (`vault_reset` / `account_delete`) and explicit confirmation string.

### Rotating Refresh Tokens & Replay Detection
- Refresh tokens carry a 30-day TTL and 90-day hard session cap, rotating on every refresh with a 15s grace window for up to 3 concurrent tabs. Replaying an already-rotated token revokes the entire session family.

### Admin Isolation, Brute-Force Lockout & Session Governance
- **Disabled + Unadvertised by Default**: `/api/admin/*` returns `503` unless `ADMIN_TOKEN` is set; `PUBLIC_SHOW_ADMIN_LINK` defaults to `false` in `prod` so `/` does not advertise `/admin`.
- **Per-IP Brute-Force Lockout**: `POST /api/admin/login` locks an IP after **5 consecutive failed attempts within 15 minutes** (HTTP `429` + `Retry-After`) and logs `admin_login_locked`.
- **Active Admin Sessions**: Admin sessions are tracked in SQLite; operators can inspect all active sessions (`GET /api/admin/sessions`) and revoke single or all other sessions immediately.
- **High-Sensitivity Audits & Operator Reasons**: Every SQLite backup download (`admin_backup_download`) and audit export (`admin_audit_export`) is audited; destructive user actions accept an optional operator `reason` stored in the audit trail.
- **CSRF & Header Hardening**: Constant-time SHA-256 verification, `HttpOnly; SameSite=Strict` cookies, `X-Requested-With: FluentRead-Admin` + same-origin checks, strict CSP (`frame-ancestors 'none'`), `Permissions-Policy`, and `X-Permitted-Cross-Domain-Policies`.

### SQLite Backup Security Hygiene
- A `VACUUM INTO` backup downloaded via `GET /api/admin/maintenance/backup` contains the complete SQLite database (user emails, `wrapped_vmk`, `kdf_salt`, and full ciphertext).
- Always encrypt downloaded backups at rest (e.g., `age`, GPG, or encrypted volume storage) and treat them with the same care as production disk snapshots.

### Zero-Fill Erasure & Background Garbage Collection
- SQLite runs with `PRAGMA secure_delete = ON` and `0600` file permissions so deleted rows are overwritten with zeroes.
- A background janitor runs every 10 minutes to purge expired OTPs, sessions, rotated grace tokens, idempotency keys, and audit logs older than 30 days (logging `system_gc_run`).

---

## 5. Vulnerability Disclosure

Please report suspected security vulnerabilities privately following `SECURITY.md` in the repository root rather than opening a public GitHub issue.

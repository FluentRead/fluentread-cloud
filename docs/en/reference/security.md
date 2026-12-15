# Zero-Knowledge Security Architecture

FluentRead Cloud is designed around one strict principle: **even if the server host, SQLite database, or Admin Console session is fully compromised, an attacker recovers zero plaintext settings, API keys, or vocabulary.**

---

## 1. Cryptographic Data Flow

Select any stage below to inspect the exact browser-side cryptography and zero-knowledge boundary:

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

## 2. Privacy Boundary Matrix

| Data Category | Server & Admin Visibility | Details |
|---|---|---|
| **Passphrase, KEK, VMK, HKDF subkeys** | **Never visible** | Stays strictly inside browser memory |
| **Settings, API keys, rules, vocabulary** | **Never visible** | Client-side `AES-256-GCM` ciphertext envelopes only |
| **Email address** | **Stored (identity)** | Used solely for OTP login, step-up verification, and alerts; masked in audit logs |
| **Device name & platform** | **Stored (sessions)** | Shown so users & admins can inspect and revoke individual devices |
| **Slot names, byte sizes, revisions** | **Stored (metadata)** | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`) for ETag CAS & quotas |
| **Client IP address** | **RAM only** | Ephemeral rate-limiting only (IPv6 `/64` bucketed); never persisted to SQLite or logs |
| **Access JWT claims** | **Zero email PII** | Opaque `sub` (user ID) and `sid` (session ID) only |

---

## 3. Threat Model & Defense-in-Depth

### Atomic OTP Verification & Anti-Enumeration
- 6-digit OTP codes are stored as `HMAC-SHA256(OTP_PEPPER, code)` digests with a 10-minute TTL and 5-attempt ceiling.
- Verification executes atomically inside an `IMMEDIATE` SQLite transaction to eliminate race conditions, with uniform error responses to prevent account enumeration.

### Step-Up OTP for Destructive Operations
- Both `POST /v1/vault/reset` and `DELETE /v1/account` require a fresh purpose-bound OTP (`vault_reset` / `account_delete`) and explicit confirmation string.

### Rotating Refresh Tokens & Replay Detection
- Refresh tokens carry a 30-day TTL and a 90-day hard session cap, rotating on every refresh.
- A 15-second grace window accommodates up to 3 concurrent browser tabs; replaying an already-rotated token outside the grace window revokes the entire session family immediately.

### Admin Console Isolation
- Completely disabled (`503`) unless `ADMIN_TOKEN` is configured.
- Constant-time SHA-256 token verification, login brute-force limiting, `HttpOnly; SameSite=Strict` signed cookies, strict CSP (`frame-ancestors 'none'`), and mandatory `X-Requested-With: FluentRead-Admin` + same-origin validation on every mutation.

### Zero-Fill Erasure & Background Garbage Collection
- SQLite runs with `PRAGMA secure_delete = ON` and `0600` file permissions so deleted rows are overwritten with zeroes.
- A background janitor runs every 10 minutes to purge expired OTPs, sessions, rotated grace tokens, expired idempotency keys, and audit logs older than 30 days.

---

## 4. Vulnerability Disclosure

Please report suspected security vulnerabilities privately following `SECURITY.md` in the repository root rather than opening a public GitHub issue.

# Zero-Knowledge Architecture & Privacy Boundary

> Full interactive documentation is available on the [FluentRead Cloud Official Docs](https://fluentread.github.io/fluentread-cloud/en/reference/security) ([中文文档](https://fluentread.github.io/fluentread-cloud/reference/security)).

FluentRead Cloud is designed so that **neither the server operator nor the Admin Console can read your data — and Admin APIs never expose offline brute-force material**.

---

## Cryptographic Flow

```mermaid
flowchart LR
    subgraph Client["FluentRead Extension (Trusted Zone)"]
        direction TB
        Pass["Sync Passphrase + 32B Random Salt"] -->|"PBKDF2-SHA256 (600,000 iters)"| KEK["256-bit KEK"]
        VMK["Random 256-bit VMK"] -->|"AES-256-GCM Wrap"| WVMK["wrapped_vmk"]
        KEK --> WVMK
        VMK -->|"Per-Upload HKDF-SHA256"| SubKey["256-bit Content Key"]
        Plain["Settings / API Keys / Wordbooks"] -->|"AES-256-GCM (12B IV + AAD)"| Env["Canonical Ciphertext Envelope"]
        SubKey --> Env
    end

    subgraph Server["FluentRead Cloud Server (Zero-Knowledge Storage)"]
        direction TB
        API["Go 1.23 API (OTP / Rate Limits / CAS / Quota)"]
        DB["SQLite (WAL + secure_delete=1 + chmod 0600)"]
        API --> DB
    end

    WVMK -->|"PUT /v1/vault/meta (HTTPS)"| API
    Env -->|"PUT /v1/vault/slots/{slot} (HTTPS)"| API
```

---

## Why Raw Ciphertext Exposure in Admin UIs Is NOT Harmless

Even though user vaults are `AES-256-GCM` encrypted, leaking `kdf_salt`, `wrapped_vmk`, and raw ciphertext through an Admin API would allow an attacker with a stolen admin session to run offline GPU brute-force attacks against weak passphrases. FluentRead Cloud enforces **Zero-Knowledge Admin Governance**:
- All `/api/admin/*` endpoints **strictly omit** `ciphertext`, `ciphertext_b64`, `wrapped_vmk`, `kdf_salt`, `salt_b64`, and `iv_b64` (guarded by security regression tests).
- The Admin User Drawer exposes only safe integrity proofs (`schema_version`, `etag`, `byte_size`, 12-hex `sha256_prefix`, and 8+4 truncated `cipher_fingerprint`).
- The Admin Console enables **Privacy Mask** by default to redact user emails during routine operations.

---

## What the Server Can & Cannot See

| Data Category | Server & Admin Visibility | Details |
|---|---|---|
| **Passphrase, KEK, VMK, HKDF subkeys** | **Cannot see** | Never leaves browser memory |
| **Settings, API keys, custom rules, vocabulary** | **Cannot see** | Client-side `AES-256-GCM` ciphertext only |
| **`wrapped_vmk`, `kdf_salt`, raw ciphertext** | **Client unlock only; withheld from `/api/admin/*`** | Eliminates offline GPU brute-force surface in Admin Console |
| **Email address** | **Stored (identity)** | Used strictly for OTP login, step-up alerts, and registration policy; masked in Admin Privacy Mask & audit logs |
| **Device name & platform** | **Stored (sessions)** | Displayed so users & admins can inspect and revoke devices |
| **Slot names, sizes, truncated fingerprints** | **Stored (metadata)** | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`) for CAS, quotas & safe integrity proof |
| **Client IP address** | **RAM-only for sync rate limits** | Auth/sync rate-limit IPs never persisted (IPv6 `/64` bucketed); admin session & sensitive backup/export audits record operator IP |
| **Access JWT claims** | **No email PII** | Opaque `sub` (user ID) and `sid` (session ID) only |

---

## Defense-in-Depth Highlights

- **Atomic OTP Verification & Anti-Enumeration**: 6-digit OTPs are HMAC-SHA256 hashed with `OTP_PEPPER`, limited to 5 attempts and 10 minutes, verified atomically inside an `IMMEDIATE` SQLite transaction, with unified error responses.
- **Step-Up OTP for Destructive Actions**: `POST /v1/vault/reset` and `DELETE /v1/account` require a fresh purpose-bound OTP (`vault_reset` / `account_delete`) and explicit confirmation string.
- **Rotating Refresh Tokens**: Single-use 15s grace window for flaky retries; replaying an already-rotated token revokes the entire session family; hard 90-day session cap.
- **Admin Console Isolation & Session Governance**: Disabled (`503`) until `ADMIN_TOKEN` is set; `PUBLIC_SHOW_ADMIN_LINK=false` by default in `prod`; per-IP login lockout (5 failures / 15m → `429` + `Retry-After` + `admin_login_locked`); active SQLite-tracked admin sessions with single/bulk revocation (`GET/DELETE /api/admin/sessions`); mandatory `admin_backup_download` & `admin_audit_export` audit logs; optional operator `reason` on destructive user actions; constant-time SHA-256 comparison; `HttpOnly; SameSite=Strict` cookies; strict CSP (`frame-ancestors 'none'`), `Permissions-Policy`, `X-Permitted-Cross-Domain-Policies`, and CSRF header + same-origin validation.
- **SQLite Backup Security Hygiene**: Downloaded `VACUUM INTO` backups include emails, `wrapped_vmk`, `kdf_salt`, and ciphertext — always encrypt backups at rest (e.g., `age` or GPG).
- **Zero-Fill Erasure & Auto GC**: SQLite runs with `PRAGMA secure_delete = ON` (`0600` file permissions) plus a 10-minute background janitor purging expired OTPs, sessions, refresh tokens, idempotency keys, and audit logs (>30d).

For vulnerability disclosure, see [`SECURITY.md`](../SECURITY.md).

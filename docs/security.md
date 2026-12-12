# Zero-Knowledge Architecture & Privacy Boundary

FluentRead Cloud is designed so that **neither the server operator nor the Admin Console can read your data**.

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

## What the Server Can & Cannot See

| Data Category | Server & Admin Visibility | Details |
|---|---|---|
| **Passphrase, KEK, VMK, HKDF subkeys** | **Cannot see** | Never leaves browser memory |
| **Settings, API keys, custom rules, vocabulary** | **Cannot see** | Client-side `AES-256-GCM` ciphertext only |
| **Email address** | **Stored (identity)** | Used strictly for OTP login, step-up verification, and alerts; masked in audit logs |
| **Device name & platform** | **Stored (sessions)** | Displayed so users & admins can inspect and revoke devices |
| **Slot names, ciphertext sizes, revisions** | **Stored (metadata)** | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`) for CAS & quotas |
| **Client IP address** | **RAM only** | Transient rate-limiting only (IPv6 `/64` bucketed); never persisted to SQLite or logs |
| **Access JWT claims** | **No email PII** | Opaque `sub` (user ID) and `sid` (session ID) only |

---

## Defense-in-Depth Highlights

- **Atomic OTP Verification & Anti-Enumeration**: 6-digit OTPs are HMAC-SHA256 hashed with `OTP_PEPPER`, limited to 5 attempts and 10 minutes, verified atomically inside an `IMMEDIATE` SQLite transaction, with unified error responses.
- **Step-Up OTP for Destructive Actions**: `POST /v1/vault/reset` and `DELETE /v1/account` require a fresh purpose-bound OTP (`vault_reset` / `account_delete`) and explicit confirmation string.
- **Rotating Refresh Tokens**: Single-use 15s grace window for flaky retries; replaying an already-rotated token revokes the entire session family; hard 90-day session cap.
- **Admin Console Isolation**: Completely disabled until `ADMIN_TOKEN` is set; constant-time SHA-256 comparison, `HttpOnly; SameSite=Strict` signed cookies, strict CSP (`frame-ancestors 'none'`), CSRF header + origin validation, brute-force rate limiting, and zero plaintext access.
- **Zero-Fill Erasure & Auto GC**: SQLite runs with `PRAGMA secure_delete = ON` (`0600` file permissions) plus a 10-minute background janitor purging expired OTPs, sessions, refresh tokens, idempotency keys, and audit logs (>30d).

For vulnerability disclosure, see [`SECURITY.md`](../SECURITY.md).

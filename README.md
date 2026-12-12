[English](README.md) | [简体中文](README_ZH.md)

# FluentRead Cloud

[![Go Version](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Zero-Knowledge E2EE](https://img.shields.io/badge/Security-Zero--Knowledge%20E2EE-10B981)](#zero-knowledge-architecture)
[![Self-Hostable](https://img.shields.io/badge/Deployment-Self--Hostable%20Docker-2496ED?logo=docker&logoColor=white)](#quick-start)

**Open-source, zero-knowledge end-to-end encrypted (E2EE) cloud backup and multi-device sync backend for the [FluentRead](https://github.com/FluentRead/FluentRead) browser extension.**

Built with Go 1.23 standard library HTTP primitives and embedded SQLite (`WAL`, `_txlock=immediate`, `_foreign_keys=1`, `_secure_delete=1`, `0600` file permissions) — a single lightweight binary or Docker container with zero external database dependencies.

The server **never** sees your sync passphrase, Vault Master Key (VMK), API keys, translation settings, or vocabulary lists. All encryption and decryption happen strictly inside the FluentRead browser extension; this backend stores only authenticated `AES-256-GCM` ciphertext envelopes while enforcing passwordless OTP authentication, step-up verification for destructive actions, optimistic concurrency (`ETag` / `If-Match`), atomic storage quotas, and automated data-minimization garbage collection.

---

## Zero-Knowledge Architecture

```mermaid
flowchart LR
    subgraph Client["FluentRead Browser Extension (Trusted Zone)"]
        direction TB
        Pass["User Sync Passphrase + 32B Random Salt"] -->|"PBKDF2-SHA256 (600,000 iters)"| KEK["256-bit KEK"]
        VMK["Random 256-bit VMK"] -->|"AES-256-GCM Wrap (KEK + 12B IV)"| WVMK["wrapped_vmk"]
        KEK -->|"Wraps / Unwraps"| WVMK
        VMK -->|"Per-Upload HKDF-SHA256 (Fresh Salt + Slot Info)"| SubKey["Per-Upload 256-bit Content Key"]
        Plain["Plaintext Data (Settings / API Keys / Wordbooks)"] -->|"Optional gzip + AES-256-GCM (12B IV + AAD)"| Env["Canonical Ciphertext Envelope"]
        SubKey --> Env
    end

    subgraph Server["FluentRead Cloud Server (Untrusted Zero-Knowledge Storage)"]
        direction TB
        API["Go 1.23 HTTP API (OTP Auth / Rate Limits / CAS / Quota)"]
        DB["SQLite (WAL + secure_delete=1 + chmod 0600)"]
        API --> DB
    end

    WVMK -->|"PUT /v1/vault/meta (HTTPS)"| API
    Env -->|"PUT /v1/vault/slots/{slot} (HTTPS)"| API
```

- **Key Hierarchy**: Your passphrase never leaves your device. It derives a 256-bit Key Encryption Key (KEK) via `PBKDF2-SHA256` (600,000 iterations + 32-byte random salt) to wrap/unwrap a randomly generated 256-bit Vault Master Key (VMK) with `AES-256-GCM`.
- **Per-Upload Subkeys & AAD**: Every slot upload derives an isolated 256-bit encryption key via `HKDF-SHA256` with a fresh salt and domain-separated info, then encrypts the payload (`json` or `gzip+json`) using `AES-256-GCM` with a 12-byte IV and Additional Authenticated Data (AAD) binding vault ID, vault version, slot name, and revision.
- **Strict Canonical Envelope Validation**: The server parses uploads with `DisallowUnknownFields()` and zero-allocation canonical RFC 4648 base64 validation, then stores only canonical re-marshaled JSON envelopes — preventing smuggling of unencrypted metadata fields.

---

## What the Server Can & Cannot See

We believe in honest, verifiable privacy boundaries:

| Data Category | Server Visibility | Storage & Retention Details |
|---|---|---|
| **Sync passphrase, KEK, VMK, HKDF subkeys** | **Cannot see** | Never transmitted to the server; exists only in browser memory |
| **Settings, translator API keys, custom rules, vocabulary, corrections, materials** | **Cannot see** | Encrypted client-side into opaque `AES-256-GCM` envelopes before upload |
| **Email address** | **Stored (minimal identity)** | Normalized email in `users.email` solely for passwordless login OTP, step-up OTP, and security alerts |
| **Device / browser label & platform** | **Stored (session list)** | User-supplied `device_name`, `platform`, and session timestamps so you can inspect and revoke signed-in devices |
| **Slot names, ciphertext sizes, revisions, timestamps** | **Stored (sync metadata)** | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`), `ETag`, SHA-256 of ciphertext, and byte usage for quota & conflict detection |
| **Client IP address** | **RAM only (never persisted)** | Used transiently in-memory for rate limiting (IPv6 bucketed by `/64`, idle-evicted); **never** written to SQLite or access logs |
| **Access JWT contents** | **No email PII** | Contains only opaque `sub` (user ID) and `sid` (session ID) |

---

## Quick Start

### 1. One-Command Self-Hosting (Docker Compose)

Copy the environment template, generate strong random secrets, and start the hardened container:

```bash
cp .env.example .env
chmod 600 .env
```

Edit `.env` to set your secrets (`openssl rand -hex 32` for `JWT_SECRET` and `OTP_PEPPER`), pin your browser extension ID(s) or HTTPS origin(s) in `CORS_ORIGINS`, and configure SMTP or Resend. Then launch:

```bash
docker compose up -d --build
```

The container runs as non-root user `10001`, uses a read-only root filesystem with all Linux capabilities dropped, listens on `127.0.0.1:8080`, and persists SQLite data in the `fluentread_cloud_data` volume (`/data/fluentread-cloud.db`, mode `0600`).

### 2. Local Development (`dev` mode)

Requires Go 1.23+ and a C compiler (`gcc`/`clang`) for `mattn/go-sqlite3`:

```bash
make dev
```

- Listens on `127.0.0.1:8787` with SQLite at `./data/dev.db`.
- Uses `MAILER_MODE=console` — **prints 6-digit login and step-up OTP codes directly to your terminal** so you can test end-to-end without configuring email.
- Automatically allows local `chrome-extension://*`, `moz-extension://*`, `safari-web-extension://*`, and `localhost` origins.

### 3. Isolated Testing (`test` mode)

```bash
# Run all unit + black-box integration tests (in-memory SQLite, stub mailer)
make test

# Run full race-detector suite
make test-race

# Start a dedicated local test server (127.0.0.1:8788, ./data/test.db, high rate limits, OTP printed to terminal)
make test-server

# Build a standalone binary to ./bin/fluentread-cloud
make build
```

### 4. Production Deployment (HTTPS Reverse Proxy + Email)

Run `fluentread-cloud` bound to loopback (`127.0.0.1:8080`) behind a TLS-terminating reverse proxy and set `TRUSTED_PROXIES` to your proxy CIDR (for example, `127.0.0.1/32,::1/128` when running on the same host) so per-IP rate limiting reads the real client IP safely without trusting spoofed `X-Forwarded-For` headers.

#### Caddy Example (Automatic HTTPS)

```caddyfile
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

#### Nginx Example

```nginx
server {
    listen 443 ssl http2;
    server_name cloud.yourdomain.com;

    ssl_certificate     /etc/letsencrypt/live/cloud.yourdomain.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/cloud.yourdomain.com/privkey.pem;

    client_max_body_size 2m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

#### Email Providers (`prod` mode)

- **Standard SMTP (`MAILER_MODE=smtp`)** — recommended for self-hosters; supports STARTTLS (port `587`) and implicit TLS (port `465`). Set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, and `MAILER_FROM`.
- **Resend (`MAILER_MODE=resend`)** — set `MAILER_API_KEY` and `MAILER_FROM`.

Point your FluentRead extension's custom cloud endpoint to `https://cloud.yourdomain.com`.

---

## Environment Variables & CLI Flags

Configuration precedence: **CLI flags > environment variables > `APP_ENV` defaults**.

> [!IMPORTANT]
> **Secrets are environment-variable only:** `JWT_SECRET`, `OTP_PEPPER`, `MAILER_API_KEY`, and `SMTP_PASS` are **never** accepted as CLI flags so they cannot leak via `ps` or `/proc/<pid>/cmdline`.

Self-hosters can freely raise or tighten storage quotas (default **1 MiB** total storage and **1 MiB** max single payload), snapshot retention, session limits, and rate limits to fit their deployment. See [`.env.example`](.env.example) for a copy-ready template.

| Environment Variable | CLI Flag | `dev` Default | `test` Default | `prod` Default | Notes |
|---|---|---|---|---|---|
| `APP_ENV` | `--env` | `dev` | `test` | `prod` | Fail-fast validation in `prod` |
| `HTTP_ADDR` | `--addr` | `127.0.0.1:8787` | `127.0.0.1:0` | `:8080` | TCP listen address |
| `DB_DSN` | `--db-dsn` | `./data/dev.db` | `:memory:` | *(required)* | All `:memory:` / `mode=memory` forms rejected in `prod` |
| `JWT_SECRET` | *(env only)* | *(dev default)* | *(dev default)* | *(required, >=32B)* | Dev default rejected in `prod` |
| `OTP_PEPPER` | *(env only)* | *(dev default)* | *(dev default)* | *(required, >=32B)* | Dev default rejected in `prod` |
| `MAILER_MODE` | `--mailer` | `console` | `stub` | `resend` | `smtp` or `resend` in `prod`; `console`/`stub` rejected |
| `MAILER_FROM` | `--mailer-from` | `FluentRead Cloud <noreply@fluentread.app>` | same | same | Email `From` header |
| `MAILER_API_KEY` | *(env only)* | `""` | `""` | *(required for resend)* | Resend API key |
| `SMTP_HOST` | `--smtp-host` | `""` | `""` | *(required for smtp)* | SMTP hostname |
| `SMTP_PORT` | `--smtp-port` | `0` | `0` | *(required for smtp)* | `587` (STARTTLS) or `465` (implicit TLS) |
| `SMTP_USER` | `--smtp-user` | `""` | `""` | `""` | Optional SMTP username (`PLAIN` over TLS) |
| `SMTP_PASS` | *(env only)* | `""` | `""` | `""` | Optional SMTP password |
| `CORS_ORIGINS` | `--cors-origins` | extensions + localhost | extensions + localhost | *(required)* | Exact origins only in `prod` (no `*`, no `http://`) |
| `TRUSTED_PROXIES` | `--trusted-proxies` | `""` | `""` | `""` | Comma-separated proxy CIDRs; empty = ignore `X-Forwarded-For` |
| `MAX_USER_STORAGE_BYTES` | `--max-user-bytes` | `1048576` (1 MiB) | `1048576` | `1048576` | Total active + snapshot bytes per user (self-host configurable) |
| `MAX_PAYLOAD_BYTES` | `--max-payload-bytes` | `1048576` (1 MiB) | `1048576` | `1048576` | Max request payload per slot upload (`413` on overflow) |
| `MAX_SNAPSHOTS_PER_SLOT` | `--max-snapshots` | `5` | `5` | `5` | 1 active + 4 archived snapshots |
| `MAX_SLOTS_PER_USER` | `--max-slots` | `4` | `4` | `4` | Fixed allowlist: `settings`, `vocabulary`, `corrections`, `materials` |
| `MAX_SESSIONS_PER_USER` | `--max-sessions` | `10` | `10` | `10` | Oldest session evicted on overflow; 90-day absolute cap |
| `RATE_LIMIT_AUTH_IP_RPM` | `--rl-auth-ip` | `10` | `1000` | `10` | Auth endpoints per-IP RPM (IPv6 bucketed by `/64`) |
| `RATE_LIMIT_SYNC_USER_RPM` | `--rl-sync-user` | `30` | `1000` | `12` | Authenticated vault/account endpoints per-user RPM |
| `RATE_LIMIT_OTP_VERIFY_EMAIL_RPM` | `--rl-otp-verify-email` | `10` | `1000` | `10` | Per-email OTP verify RPM |
| `OTP_EMAIL_COOLDOWN_SEC` | `--otp-email-cooldown-sec` | `60` | `0` | `60` | Minimum seconds between OTP emails to the same address |
| `OTP_EMAIL_MAX_PER_HOUR` | `--otp-email-max-per-hour` | `5` | `1000` | `5` | Sliding-hour max OTP emails per address |

---

## REST API Summary

All `/v1/*` responses include `Cache-Control: no-store`, `Pragma: no-cache`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and `X-Request-Id` (plus `Strict-Transport-Security` in `prod`).

### Health & Readiness

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/healthz` | None | Liveness probe (`200 {"status":"ok","env":"..."}`) |
| `GET` | `/readyz` | None | SQLite connectivity readiness probe (IP rate-limited) |

### Authentication, Sessions & Account Lifecycle

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `POST` | `/v1/auth/otp/request` | None | Request a 6-digit login OTP (`202 {"expires_in_sec": 600}`) |
| `POST` | `/v1/auth/otp/verify` | None | Atomically verify OTP and mint access JWT (15m) + rotating refresh token (30d) |
| `POST` | `/v1/auth/refresh` | Refresh Token | Rotate refresh token (single-use 15s grace retry, family revocation on reuse, 90d cap) |
| `POST` | `/v1/auth/step-up/request` | Bearer | Request purpose-bound step-up OTP (`"vault_reset"` or `"account_delete"`) |
| `GET` | `/v1/auth/sessions` | Bearer | List active device sessions for the current user |
| `POST` | `/v1/auth/logout` | Bearer | Revoke the current session (`204`) |
| `POST` | `/v1/auth/logout-all` | Bearer | Revoke all active sessions for the current user (`204`) |
| `DELETE` | `/v1/account` | Bearer + Step-Up OTP | Permanently delete account, vault, sessions, and OTP history (`204`) |

### Zero-Knowledge Encrypted Vault

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| `GET` | `/v1/vault/meta` | Bearer | Fetch vault metadata (`kdf`, `wrapped_vmk`, `vault_version`, slot summaries) + `ETag` |
| `PUT` | `/v1/vault/meta` | Bearer | Initialize vault (`If-None-Match: *`) or rotate passphrase wrap (`If-Match`) |
| `POST` | `/v1/vault/reset` | Bearer + Step-Up OTP | Wipe all blobs/snapshots/idempotency keys, increment `next_vault_version`, revoke other sessions, send alert email |
| `GET` | `/v1/vault/slots/{slot}` | Bearer | Fetch opaque encrypted slot envelope (`If-None-Match` -> `304 Not Modified`) |
| `PUT` | `/v1/vault/slots/{slot}` | Bearer | Upload canonical encrypted slot envelope (`X-Vault-Version`, `If-Match` / `If-None-Match: *`, optional `Idempotency-Key`) |
| `DELETE` | `/v1/vault/slots/{slot}` | Bearer | Delete active slot, its snapshots, and its idempotency keys (`If-Match` required, `204`) |
| `GET` | `/v1/vault/quota` | Bearer | Fetch active/snapshot byte usage, slot/snapshot counts, and configured limits |

---

## Security & Anti-Abuse Highlights

- **Atomic OTP Verification & Anti-Enumeration**: 6-digit OTPs are HMAC-SHA256 hashed with `OTP_PEPPER`, limited to 5 attempts and 10-minute expiry, verified atomically inside an immediate SQLite transaction, and return unified error messages to prevent account enumeration.
- **Step-Up OTP for Destructive Actions**: `POST /v1/vault/reset` and `DELETE /v1/account` require a fresh, purpose-bound 6-digit OTP (`vault_reset` or `account_delete`) plus explicit confirmation string. Resetting a vault also revokes all other sessions and emails a security alert.
- **Rotating Refresh Tokens with Reuse Detection**: Refresh tokens rotate on every use with a single-use 15-second grace window for flaky mobile/extension retries; replaying an already-rotated token revokes the entire session family. Sessions have a hard 90-day absolute lifetime cap.
- **Smart Snapshot Auto-Pruning Before `507`**: When a slot upload would exceed `MAX_USER_STORAGE_BYTES`, the server atomically prunes the oldest archived snapshots first inside the same transaction — returning `507 Insufficient Storage` only if active blobs alone still exceed the quota.
- **Data Minimization & Zero-Fill Erasure**: SQLite runs with `PRAGMA secure_delete = ON` (`_secure_delete=1`) so deleted rows and freed pages are overwritten with zeros. A background GC janitor runs every 10 minutes to purge expired/consumed OTP challenges (>24h), expired/revoked sessions & refresh tokens (>7d), expired idempotency keys (>24h), and expired refresh grace ciphertexts.
- **Zero-Knowledge Logging & Hardening**: Structured `slog` access logs record only request ID, method, path, status, byte count, latency, and opaque user ID — never IPs, emails, tokens, `Authorization` headers, or request payloads. HTTP server enforces `MaxHeaderBytes` (16 KiB) and strict timeouts.

For full threat model details and responsible disclosure instructions, see [`SECURITY.md`](SECURITY.md).

---

## Companion Project & License

- **Browser Extension**: [FluentRead/FluentRead](https://github.com/FluentRead/FluentRead) — open-source bilingual web translation extension for Chrome, Edge, Firefox, and Safari.
- **Contributing**: See [`CONTRIBUTING.md`](CONTRIBUTING.md) to set up your local environment and submit pull requests.
- **License**: Released under the [MIT License](LICENSE).

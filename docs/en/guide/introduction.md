# Introduction & Core Features

**FluentRead Cloud** is the official open-source, self-hostable cloud backup and multi-device sync server for the [FluentRead](https://github.com/FluentRead/FluentRead) browser extension. It is built from the ground up for **True Zero-Knowledge End-to-End Encryption (E2EE)** and **60-second single-binary deployment**.

---

## What Does FluentRead Cloud Sync?

When you use FluentRead across multiple machines or browsers, it synchronizes four encrypted vault slots:

| Sync Slot | Stored Data | End-to-End Encrypted |
|---|---|---|
| `settings` | Translation providers, API keys, display styles, hotkeys, and site rules | Yes (Client-side AES-256-GCM) |
| `vocabulary` | Personal vocabulary book and learning progress | Yes (Client-side AES-256-GCM) |
| `corrections` | Custom terminology and personal translation overrides | Yes (Client-side AES-256-GCM) |
| `materials` | Bilingual study materials and reading snippets | Yes (Client-side AES-256-GCM) |

Every byte is encrypted **inside your browser before touching the network**. Neither the server operator nor the built-in Admin Console can decrypt your API keys, passphrases, or wordbooks.

---

## Five Core Capabilities

### 1. True Zero-Knowledge End-to-End Encryption
- Your sync passphrase never leaves the browser. FluentRead derives a 256-bit KEK using `PBKDF2-SHA256` (600,000 iterations + random 32-byte salt) and wraps a random 256-bit Vault Master Key (VMK) with `AES-256-GCM`.
- Every slot upload derives a fresh per-upload 256-bit content key via `HKDF-SHA256` and encrypts the payload with `AES-256-GCM` plus AAD binding the slot name and vault version.
- **Zero Offline Brute-Force Surface in Admin APIs**: Many systems mistakenly assume exposing encrypted blobs in an admin console is harmless—yet leaking `kdf_salt`, `wrapped_vmk`, and raw ciphertext together enables offline GPU passphrase cracking if an admin session is compromised. FluentRead Cloud strictly withholds raw ciphertext, salts, and wrapped keys from all `/api/admin/*` responses, exposing only truncated integrity fingerprints.
- Even a full SQLite dump or an authenticated Admin Console session yields zero plaintext.

### 2. Single Static Go Binary + Embedded SQLite
- Built with pure Go 1.23 `net/http` (`CGO_ENABLED=0`) and embedded SQLite (`WAL` mode, `PRAGMA secure_delete = ON`, `0600` file permissions).
- No PostgreSQL, MySQL, Redis, or external object storage required.
- Both the Public Status Portal (`/`) and Admin Console (`/admin`) are compiled straight into the binary with zero external CDN requests.

### 3. Built-in Status Portal & Zero-Knowledge Admin Console
- **Public Status Portal (`/`)**: Calm, FluentRead-native setup page with live health status, transparent privacy boundary, 3-step extension pairing guide, and one-click endpoint copy. In production, the admin link stays hidden by default (`PUBLIC_SHOW_ADMIN_LINK=false`) to avoid advertising `/admin`.
- **Opt-in Admin Console (`/admin`)**: Disabled by default (`503` when `ADMIN_TOKEN` is unset). Once enabled, it provides **Privacy Mask** (default ON), 4 crisp KPIs, 7/14/30-day trends, unit-aware `KB/MB` quota overrides, the Zero-Knowledge Envelope Inspector, Active Admin Sessions revocation, operator reason audit prompts, GC dry-run preview, security-warned audited `VACUUM INTO` backups, and audited CSV/JSON audit export.

### 4. Production Abuse & Quota Controls
- **Passwordless Email OTP**: 6-digit codes stored as HMAC-SHA256 hashes (10m TTL, max 5 attempts) with per-email cooldown and hourly caps.
- **Step-Up OTP for Destructive Actions**: Vault reset and permanent account deletion require a fresh purpose-bound OTP.
- **Flexible Registration Policies**: `open`, `allowlist` (exact emails or domains), or `closed` (existing active users can always sign in).
- **Default `500 KiB` Per-User Quota**: Automatically prunes the oldest archived snapshots before rejecting writes, and can be overridden per user in `/admin` (`64 KiB` – `1 GiB`).

### 5. Privacy-First Observability
- Client IPs stay strictly in RAM for rate limiting (IPv6 `/64` bucketed) and are never persisted to SQLite or log files.
- Access JWTs contain only opaque user/session IDs (no email PII).
- Audit logs automatically mask email addresses.

---

## Next Steps

- Ready to launch? Jump into the [60-Second Quick Start](/en/guide/quick-start)
- Server already running? Follow [Connect FluentRead Extension](/en/guide/connect-extension)
- Need deep ops or API specs? Explore [Production Deployment](/en/reference/deployment) and [HTTP API Reference](/en/reference/api)

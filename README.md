<div align="center">

# FluentRead Cloud

**Zero-knowledge end-to-end encrypted cloud backup & multi-device sync server for [FluentRead](https://github.com/FluentRead/FluentRead).**

Single Go binary · Embedded SQLite · Built-in Modern Web Console & Analytics · Self-Host in 60 Seconds

[![Official Website & Docs](https://img.shields.io/badge/Docs-Official%20Website-ef4776?logo=vitepress&logoColor=white)](https://fluentread.github.io/fluentread-cloud/en/)
[![Go 1.23+](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3 + Tailwind](https://img.shields.io/badge/Console-Vue%203%20%2B%20Tailwind-ef4776)](#built-in-web-console)
[![Zero-Knowledge E2EE](https://img.shields.io/badge/Security-Zero--Knowledge%20E2EE-10B981)](docs/security.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

English | [简体中文](README_ZH.md) · [Official Website](https://fluentread.github.io/fluentread-cloud/en/) · [Quick Start](https://fluentread.github.io/fluentread-cloud/en/guide/quick-start) · [API Reference](https://fluentread.github.io/fluentread-cloud/en/reference/api)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/admin-overview-dark.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/images/admin-overview-light.png" />
  <img alt="FluentRead Cloud Admin Console" src="docs/images/admin-overview-light.png" width="92%" />
</picture>

</div>

---

## Why FluentRead Cloud?

- **True Zero-Knowledge E2EE & Anti-Brute-Force Admin Governance** — Passphrases and keys never leave the FluentRead browser extension (`PBKDF2-SHA256` 600k → `AES-256-GCM` wrapped VMK → per-upload `HKDF-SHA256` subkeys). Admin APIs strictly withhold raw ciphertext, `kdf_salt`, and `wrapped_vmk`, exposing only truncated integrity fingerprints so even a compromised admin session cannot mount offline GPU cracking.
- **Single Binary, Zero External Dependencies** — Built with pure Go 1.23 `net/http` (`CGO_ENABLED=0`), embedded SQLite (`WAL`, `secure_delete=1`, `0600` perms), and an embedded Vue 3 + Tailwind CSS Web Console compiled straight into one static binary or hardened non-root Docker container.
- **Built-in Status Portal & Zero-Knowledge Admin Console** — Share `/` so extension users can copy your endpoint and inspect the transparent privacy boundary (admin link hidden by default in prod via `PUBLIC_SHOW_ADMIN_LINK=false`); optionally set `ADMIN_TOKEN` to unlock `/admin` with Privacy Mask (default ON), 7/14/30-day trends, unit-aware `KB/MB` quotas, Zero-Knowledge Envelope Inspector, Active Admin Sessions management, per-IP brute-force lockout, operator-reason audit trails, GC dry-run preview, audited `VACUUM INTO` backups, and CSV/JSON audit export.
- **Production Abuse & Access Control Built In** — Passwordless email OTP, step-up OTP for destructive actions, registration policies (`open` / `allowlist` / `closed`), global user & storage caps, rotating refresh tokens with reuse detection, `500 KiB` default per-user quota with smart snapshot auto-pruning, and automatic background garbage collection.

---

## Quick Start

### Option 1: Docker Compose (Recommended)

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env
```

Edit `.env` to fill in the required secrets (`openssl rand -hex 32` for `JWT_SECRET` and `OTP_PEPPER`), pin your extension ID in `CORS_ORIGINS`, configure SMTP or Resend, and optionally set `ADMIN_TOKEN` (`openssl rand -hex 24`). Then start:

```bash
docker compose up -d --build
```

The server listens on `127.0.0.1:8080`. Put Caddy or Nginx in front for HTTPS — see the [60-Second Quick Start](https://fluentread.github.io/fluentread-cloud/en/guide/quick-start) or [Production Deployment Guide](docs/deployment.md).

### Option 2: Local Development

Requires Go 1.23+ (pure Go, no C compiler required) and Node.js 22+ (for the embedded Web Console):

```bash
# 1. Build embedded Web Console assets
make web-install && make web-build

# 2. Start dev server (127.0.0.1:8787, ./data/dev.db, OTP printed to terminal)
ADMIN_TOKEN=dev-admin-token-change-me make dev
```

Open `http://127.0.0.1:8787` for the Status Portal or `http://127.0.0.1:8787/admin` for the Admin Console.

---

## Connect from FluentRead Extension

1. Open **FluentRead Options → Cloud Backup → FluentRead Cloud**.
2. Click the corner **⚙** icon, switch to **Custom**, and paste your server URL (e.g. `https://cloud.yourdomain.com`).
3. Sign in with your email verification code and set a local sync passphrase to start encrypted multi-device sync.

---

## Built-in Web Console

Both pages are embedded inside the Go binary with zero external CDN requests, Light/Dark themes, and English/Chinese switching:

| Route | Access | What It Does |
|---|---|---|
| `/` | Public | Instance status, uptime, copyable server endpoint, 3-step ZK visual guide, and quota limits |
| `/admin` | Opt-in (`ADMIN_TOKEN`) | Overview KPIs & 7/14/30d trend charts, Users (search, filter, sort, suspend/unsuspend, per-user quota, per-session revoke, vault reset), Storage (SQLite internals, GC dry-run preview & live GC, WAL checkpoint, `VACUUM INTO` backup), Searchable & Exportable Audit Log (CSV/JSON), Security Checklist, and Test Mailer with latency diagnostics |

> [!NOTE]
> **Safe by default:** When `ADMIN_TOKEN` is unset, all `/api/admin/*` endpoints remain disabled (`503`). Even when enabled, the Admin Console exposes **ciphertext metadata only** — never plaintext user data or keys.

<details>
<summary>Preview Status Portal, User Quota Drawer, Storage & Audit Logs</summary>
<br />
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/portal-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="docs/images/portal-light.png" />
    <img alt="FluentRead Cloud Status Portal" src="docs/images/portal-light.png" width="88%" />
  </picture>
</p>
<p align="center">
  <img alt="User Metadata & Per-User Quota Drawer" src="docs/images/admin-users-drawer.png" width="88%" />
</p>
<p align="center">
  <img alt="Storage & SQLite Maintenance" src="docs/images/admin-storage-light.png" width="88%" />
</p>
<p align="center">
  <img alt="Security Audit Logs & Export" src="docs/images/admin-audit-light.png" width="88%" />
</p>
</details>

---

## Essential Configuration

Only the core variables you need to get started. Secrets are **environment-variable only** (never CLI flags).

| Variable | Default (`prod`) | Purpose |
|---|---|---|
| `APP_ENV` | `prod` | `dev`, `test`, or `prod` (strict fail-fast validation) |
| `DB_DSN` | *(required)* | SQLite path, e.g. `/data/fluentread-cloud.db` |
| `JWT_SECRET` | *(required, ≥32B)* | Signs 15m access JWTs and admin cookies |
| `OTP_PEPPER` | *(required, ≥32B)* | HMAC pepper for 6-digit login & step-up OTPs |
| `ADMIN_TOKEN` | *(disabled)* | Optional ≥24-char token to enable `/admin` console |
| `CORS_ORIGINS` | *(required)* | Exact allowed extension IDs or HTTPS origins |
| `MAILER_MODE` | `resend` | `smtp` (recommended for self-hosting) or `resend` |
| `TRUSTED_PROXIES` | `""` | Reverse-proxy CIDRs (e.g. `127.0.0.1/32,::1/128`) |
| `MAX_USER_STORAGE_BYTES` | `512000` (500 KiB) | Default storage quota per user (overridable in `/admin`) |
| `REGISTRATION_MODE` | `open` | New-user registration policy: `open`, `allowlist`, or `closed` |
| `SITE_NAME` / `PUBLIC_URL` | `FluentRead Cloud` | Optional branding & copyable URL on `/` |

See the complete configuration & CLI flag reference on the [Official Docs](https://fluentread.github.io/fluentread-cloud/en/reference/configuration), in [`docs/configuration.md`](docs/configuration.md), or copy [`.env.example`](.env.example).

---

## Documentation

Browse the full interactive website at **[fluentread.github.io/fluentread-cloud](https://fluentread.github.io/fluentread-cloud/en/)** ([简体中文官网](https://fluentread.github.io/fluentread-cloud/)) or read the repository docs directly:

| Guide | Contents |
|---|---|
| [Official Website & Quick Start](https://fluentread.github.io/fluentread-cloud/en/guide/quick-start) | Interactive E2EE architecture diagram, 60-second deploy strip, and beginner guides |
| [Deployment Guide](docs/deployment.md) | Docker Compose, Caddy/Nginx/Traefik HTTPS, systemd, SMTP/Resend, SQLite backups |
| [Configuration Reference](docs/configuration.md) | Every environment variable, CLI flag, quota, and rate-limit option |
| [HTTP API Reference](docs/api.md) | Full Client `/v1/*` and Admin `/api/admin/*` analytics, GC, and export endpoints |
| [Security & Privacy Architecture](docs/security.md) | Cryptographic flow, zero-knowledge boundaries, and defense-in-depth |
| [Security Policy](SECURITY.md) & [Contributing](CONTRIBUTING.md) | Vulnerability reporting and local development workflow |

---

## License

Released under the [MIT License](LICENSE). Companion extension: [FluentRead/FluentRead](https://github.com/FluentRead/FluentRead).

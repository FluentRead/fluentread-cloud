# Configuration Reference

Configuration precedence: **CLI flags > environment variables > `APP_ENV` defaults**.

> [!IMPORTANT]
> **Secrets are environment-variable only:** `JWT_SECRET`, `OTP_PEPPER`, `ADMIN_TOKEN`, `MAILER_API_KEY`, and `SMTP_PASS` are never accepted as CLI flags so they cannot leak via `ps` or `/proc/<pid>/cmdline`.

Copy [`.env.example`](../.env.example) for a ready-to-edit template.

---

## Core Runtime & Portal

| Variable | CLI Flag | Default (`dev` / `prod`) | Description |
|---|---|---|---|
| `APP_ENV` | `--env` | `dev` / `prod` | Runtime mode (`dev`, `test`, `prod`). `prod` enforces fail-fast checks. |
| `HTTP_ADDR` | `--addr` | `127.0.0.1:8787` / `:8080` | TCP listen address. |
| `DB_DSN` | `--db-dsn` | `./data/dev.db` / *(required)* | SQLite file path. All `:memory:` forms are rejected in `prod`. |
| `SITE_NAME` | `--site-name` | `FluentRead Cloud` | Instance display name shown on the Status Portal (`<= 64` chars). |
| `PUBLIC_URL` | `--public-url` | *(auto-detected)* | Public HTTPS URL displayed on `/` for one-click copy (`https://` required in `prod`). |
| `PUBLIC_SHOW_ADMIN_LINK` | `--public-show-admin-link` | `true` / `false` | Show the Admin Console link on the public status portal (default `false` in `prod` to minimize admin surface; `/admin` remains directly accessible; legacy `PORTAL_SHOW_ADMIN_LINK` supported as fallback). |
| `DOCS_URL` | `--docs-url` | `""` | Optional documentation website URL surfaced on the Status Portal. |
| `HOMEPAGE_URL` | `--homepage-url` | `""` | Optional project homepage URL surfaced on the Status Portal. |

---

## Registration & Access Control

| Variable | CLI Flag | Default | Description |
|---|---|---|---|
| `REGISTRATION_MODE` | `--registration-mode` | `open` | New user policy: `open`, `allowlist`, or `closed`. Existing active users can always sign in. |
| `ALLOWED_EMAILS` | `--allowed-emails` | `""` | Comma-separated exact email addresses allowed under `REGISTRATION_MODE=allowlist`. |
| `ALLOWED_EMAIL_DOMAINS` | `--allowed-email-domains` | `""` | Comma-separated email domains allowed under `REGISTRATION_MODE=allowlist` (e.g. `company.com`). |

---

## Security Secrets & Network Boundary

| Variable | CLI Flag | Default (`dev` / `prod`) | Description |
|---|---|---|---|
| `JWT_SECRET` | *(env only)* | *(dev)* / *(required, >=32B)* | HMAC-SHA256 signing key for 15m access JWTs and admin cookies. |
| `OTP_PEPPER` | *(env only)* | *(dev)* / *(required, >=32B)* | HMAC-SHA256 pepper for hashing 6-digit email OTP codes. |
| `ADMIN_TOKEN` | *(env only)* | `""` (disabled) | Enables `/admin` console when set (`>= 24` chars required in `prod`). |
| `CORS_ORIGINS` | `--cors-origins` | extensions+localhost / *(required)* | Exact allowed origins in `prod` (no `*`, no `http://`). |
| `TRUSTED_PROXIES` | `--trusted-proxies` | `""` | Comma-separated proxy CIDRs (`0.0.0.0/0` and `::/0` rejected); empty ignores `X-Forwarded-For`. |

---

## Mailer Delivery

| Variable | CLI Flag | Default (`dev` / `prod`) | Description |
|---|---|---|---|
| `MAILER_MODE` | `--mailer` | `console` / `resend` | `smtp` or `resend` in `prod`; `console` prints OTPs to terminal in `dev`. |
| `MAILER_FROM` | `--mailer-from` | `FluentRead Cloud <noreply@fluentread.app>` | RFC 5322 `From` header address. |
| `SMTP_HOST` | `--smtp-host` | `""` | SMTP server hostname (required when `MAILER_MODE=smtp`). |
| `SMTP_PORT` | `--smtp-port` | `0` | `587` (STARTTLS) or `465` (implicit TLS). Cleartext is refused. |
| `SMTP_USER` | `--smtp-user` | `""` | Optional SMTP username (`PLAIN` over TLS). |
| `SMTP_PASS` | *(env only)* | `""` | Optional SMTP password. |
| `MAILER_API_KEY` | *(env only)* | `""` | Resend API key (required when `MAILER_MODE=resend`). |

---

## Quotas & Retention

Default quota is **500 KiB (`512000` bytes) per user** and can be customized globally here or overridden per user from the Admin Console (`/admin/users`).

| Variable | CLI Flag | Default | Description |
|---|---|---|---|
| `MAX_USERS` | `--max-users` | `0` (unlimited) | Optional global cap on total registered users (`503 REGISTRATION_LIMIT_REACHED`). |
| `MAX_TOTAL_STORAGE_BYTES` | `--max-total-storage-bytes` | `0` (unlimited) | Optional global cap on total ciphertext bytes across all users (`507 INSTANCE_STORAGE_FULL`). |
| `MAX_USER_STORAGE_BYTES` | `--max-user-bytes` | `512000` (500 KB) | Default active + snapshot byte cap per user. |
| `MAX_PAYLOAD_BYTES` | `--max-payload-bytes` | `512000` (500 KB) | Maximum encrypted envelope size per slot upload (`413` on overflow). |
| `MAX_SNAPSHOTS_PER_SLOT` | `--max-snapshots` | `5` | 1 active blob + 4 archived snapshots per slot. |
| `MAX_SLOTS_PER_USER` | `--max-slots` | `4` | Fixed allowlist (`settings`, `vocabulary`, `corrections`, `materials`). |
| `MAX_SESSIONS_PER_USER` | `--max-sessions` | `10` | Max concurrent device sessions (oldest evicted on overflow; 90d hard cap). |

---

## Rate Limiting & Anti-Abuse

| Variable | CLI Flag | Default (`dev` / `prod`) | Description |
|---|---|---|---|
| `RATE_LIMIT_AUTH_IP_RPM` | `--rl-auth-ip` | `10` / `10` | Auth endpoints per-IP RPM (IPv6 bucketed by `/64`). |
| `RATE_LIMIT_SYNC_USER_RPM` | `--rl-sync-user` | `30` / `12` | Authenticated vault endpoints per-user RPM. |
| `RATE_LIMIT_OTP_VERIFY_EMAIL_RPM` | `--rl-otp-verify-email` | `10` / `10` | Per-email OTP verification attempts per minute. |
| `OTP_EMAIL_COOLDOWN_SEC` | `--otp-email-cooldown-sec` | `60` / `60` | Minimum seconds between OTP emails to the same address. |
| `OTP_EMAIL_MAX_PER_HOUR` | `--otp-email-max-per-hour` | `5` / `5` | Sliding-hour max OTP emails per address and purpose. |
| `GLOBAL_OTP_MAX_PER_HOUR` | `--global-otp-max-per-hour` | `60` / `60` | Global sliding-hour cap across all OTP emails sent by the instance. |

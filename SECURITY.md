# Security Policy

## Supported Versions

Security fixes are maintained on the `main` branch and latest tagged release of `fluentread-cloud`. Self-hosters should track the latest release to receive security hardening updates.

| Version | Supported |
|---|---|
| `main` / latest release | Yes |
| Older releases | No |

---

## Zero-Knowledge Threat Model

FluentRead Cloud is designed as an **untrusted zero-knowledge storage and coordination backend** for the [FluentRead](https://github.com/FluentRead/FluentRead) browser extension.

### What the Cryptography Protects
- **Server or database compromise**: Even if an attacker obtains the full SQLite database (`fluentread-cloud.db`) and server memory, they **cannot** decrypt user settings, translator API keys, custom rules, or vocabulary lists without the user's sync passphrase.
  - Passphrases never leave the browser extension.
  - Key derivation uses `PBKDF2-SHA256` (600,000 iterations + 32-byte random salt) to derive a 256-bit KEK that wraps a random 256-bit Vault Master Key (VMK) with `AES-256-GCM`.
  - Every slot upload derives a fresh per-upload 256-bit key via `HKDF-SHA256` and encrypts payloads with `AES-256-GCM` + Additional Authenticated Data (AAD) binding vault ID, vault version, slot name, and revision.
- **Email inbox compromise**: An attacker who hijacks a user's email inbox can request login OTPs and download ciphertext blobs or trigger a destructive vault reset, **but still cannot decrypt existing ciphertext** without the user's sync passphrase.

### What the Server Enforces
- **Authentication & session safety**: 6-digit OTPs are HMAC-SHA256 hashed with `OTP_PEPPER`, expire after 10 minutes, allow at most 5 attempts, and are verified atomically inside an immediate SQLite transaction. Refresh tokens rotate on every use with a single-use 15-second grace retry window, full session-family revocation on reuse detection, and a 90-day absolute session cap.
- **Step-up verification**: Destructive operations (`POST /v1/vault/reset`, `DELETE /v1/account`) require a fresh, purpose-bound 6-digit OTP (`vault_reset` or `account_delete`) and explicit confirmation string. Vault resets also revoke all other active sessions and send a security alert email.
- **Data minimization & zero-fill deletion**: SQLite runs with `PRAGMA secure_delete = ON` (`_secure_delete=1`) and `0600` file permissions. Client IPs are never stored in SQLite or logs; access JWTs omit email PII; a background GC janitor purges expired OTP challenges, sessions, refresh tokens, and idempotency keys.

---

## Scope

### In Scope
- Authentication, OTP, step-up OTP, JWT, or refresh-token rotation bypasses
- Cross-user data access, IDOR, or vault concurrency / CAS bypasses
- Quota enforcement, storage exhaustion, or application-layer rate-limit bypasses
- `X-Forwarded-For` / `TRUSTED_PROXIES` or `CORS_ORIGINS` validation bypasses
- Envelope validation bypasses allowing unencrypted field smuggling
- SQL injection, header injection, panics/crashes via malformed input, or secret/PII leakage in logs or error responses
- Container privilege escalation or misconfiguration in `Dockerfile` / `docker-compose.yml`

### Out of Scope
- Offline brute-force attacks against weak user-chosen passphrases after a full database dump
- Compromise of a user's local device, operating system, or browser extension environment
- Volumetric network-layer DDoS attacks outside application-layer rate limiting
- Self-hosted deployments exposed over plain HTTP without a TLS reverse proxy, or running `APP_ENV=dev` / `test` in production

---

## Self-Hosting Security Hardening Checklist

1. **Always terminate TLS** in front of `fluentread-cloud` (Caddy, Nginx, or Traefik) and keep the backend bound to loopback (`127.0.0.1:8080`).
2. **Generate strong secrets** (`openssl rand -hex 32`) for `JWT_SECRET` and `OTP_PEPPER`, pass them strictly via environment variables (never CLI flags), and lock down `.env` (`chmod 600 .env`).
3. **Pin `CORS_ORIGINS`** to your exact browser extension ID(s) or HTTPS origin(s). Wildcards and `http://` are rejected automatically in `prod`.
4. **Configure `TRUSTED_PROXIES`** strictly to your reverse proxy CIDR(s) (e.g., `127.0.0.1/32,::1/128`). Leave it empty if no reverse proxy sits in front so `X-Forwarded-For` is ignored.
5. **Run with least privilege**: Use the provided `Dockerfile` and `docker-compose.yml` (non-root UID `10001`, read-only root filesystem, `no-new-privileges:true`, `cap_drop: [ALL]`).

---

## Reporting a Vulnerability

**Please do NOT report security vulnerabilities through public GitHub issues or pull requests.**

Instead, please report them privately using **GitHub Security Advisories**:

1. Navigate to the repository's **Security** tab on GitHub.
2. Click **Advisories** -> **Report a vulnerability**.
3. Provide a clear description, affected endpoint/file, reproduction steps or proof-of-concept, and potential impact.

If GitHub Security Advisories are unavailable, contact the maintainers privately via the security contact listed on the [FluentRead GitHub organization](https://github.com/FluentRead) profile.

### Response Timeline
- **Acknowledgement**: Within **72 hours** of report receipt.
- **Triage & fix plan**: Within **7 days** for confirmed vulnerabilities.
- **Coordinated disclosure**: We will coordinate release timing with the reporter once a fix is verified and credit researchers who wish to be acknowledged.

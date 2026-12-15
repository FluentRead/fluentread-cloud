# FAQ & Troubleshooting

Common questions and solutions for deploying, pairing, and operating FluentRead Cloud.

---

## 1. Startup & Configuration

### Why does the container refuse to start in `prod` mode?
In `APP_ENV=prod`, FluentRead Cloud runs strict **fail-fast validation** and exits immediately if any security baseline fails:
- `JWT_SECRET` or `OTP_PEPPER` is shorter than 32 bytes (use `openssl rand -hex 32`).
- `CORS_ORIGINS` is empty, contains `*`, or includes a non-HTTPS `http://` origin.
- `DB_DSN` is empty or uses `:memory:`.
- `MAILER_MODE` is not `smtp` or `resend`.
- `ADMIN_TOKEN` is set but shorter than 24 characters.
- `TRUSTED_PROXIES` contains `0.0.0.0/0` or `::/0`.

Check `docker compose logs fluentread-cloud` for the exact failing validation message.

### Why aren't `--jwt-secret` or `--admin-token` CLI flags accepted?
To prevent secrets from leaking through `ps` or `/proc/<pid>/cmdline`, **all secrets are environment-variable only** (`JWT_SECRET`, `OTP_PEPPER`, `ADMIN_TOKEN`, `SMTP_PASS`, `MAILER_API_KEY`).

---

## 2. Browser Extension & CORS

### The extension shows a CORS or network error when connecting
1. Verify the server URL in FluentRead Options has no trailing path (use `https://cloud.yourdomain.com`, not `https://cloud.yourdomain.com/v1`).
2. Confirm `CORS_ORIGINS` in `.env` matches your exact browser extension ID (`chrome-extension://<id>` or `moz-extension://<uuid>`).
3. Chrome Web Store, Edge Add-ons, Firefox, and unpacked dev builds each have distinct IDs — list all of them separated by commas.
4. Run `docker compose up -d` after editing `.env` so the container picks up the new values.

---

## 3. Email OTP Delivery

### OTP emails aren't arriving
1. If `/admin` is enabled, open **Security & Config → Test Mailer** to send a test message and see exact round-trip latency and non-secret SMTP/TLS diagnostics.
2. Check your SMTP port: FluentRead Cloud **rejects plaintext SMTP** and only permits port `587` (STARTTLS) or `465` (implicit TLS).
3. Confirm `MAILER_FROM` matches a verified sender address/domain on your SMTP provider or Resend account, and check your spam folder.
4. Check OTP rate limits: default limits are `60s` cooldown per email, `5` emails/hour per address, and `60` emails/hour globally.

---

## 4. Reverse Proxy & Rate Limiting

### All users appear to share the same IP rate-limit bucket
This happens when your reverse proxy's source IP is not listed in `TRUSTED_PROXIES`:
- When Caddy or Nginx runs on the host and FluentRead Cloud runs in Docker, the container sees the Docker bridge gateway IP (e.g., `172.17.0.1`).
- Untrusted peers have their `X-Forwarded-For` header ignored to prevent IP spoofing.
- Add your proxy subnet to `.env` (for example `TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12`) and ensure your proxy forwards `X-Forwarded-For`.

---

## 5. Passphrases, Quotas & Backups

### Can an administrator reset or recover a user's forgotten sync passphrase?
**No.** Passphrases and encryption keys never leave the browser extension. Nobody — including the server operator — can decrypt existing slots without the passphrase.
- If the user still has their data locally in FluentRead on one device, they can perform a **Cloud Vault Reset** (via Step-Up OTP) to wipe old cloud ciphertext and re-initialize with a new passphrase.

### A user hit the storage quota limit — what can I do?
- The default quota is `500 KiB` (`512000` bytes). Before rejecting a write, the server automatically prunes the oldest archived snapshots for that user.
- Admins can grant a higher per-user quota (up to `1 GiB`) directly inside `/admin` → **Users** → User Drawer, or adjust the global defaults via `MAX_USER_STORAGE_BYTES` and `MAX_PAYLOAD_BYTES`.

### How should I back up SQLite safely?
Never copy raw `.db` files while the server is writing in WAL mode. Either click **Download Online Backup (`VACUUM INTO`)** in `/admin` → **Storage**, or stop the container briefly and archive the `/data` volume. See [Production Deployment](/en/reference/deployment#backup-restore).

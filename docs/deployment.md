# Production Deployment Guide

This guide covers deploying FluentRead Cloud behind an HTTPS reverse proxy, configuring email delivery, enabling the optional Admin Console, and backing up your SQLite database.

---

## 1. Docker Compose Deployment (Recommended)

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env
chmod 600 .env
```

Generate strong secrets and fill `.env`:

```bash
# Generate 32-byte secrets for JWT_SECRET and OTP_PEPPER
openssl rand -hex 32
openssl rand -hex 32

# Optional: generate a 24-byte token to enable the /admin console
openssl rand -hex 24
```

Start the hardened container:

```bash
docker compose up -d --build
```

The container runs as non-root user `10001`, uses a read-only root filesystem, drops all Linux capabilities, listens on `127.0.0.1:8080`, and persists SQLite data in the `fluentread_cloud_data` volume (`/data/fluentread-cloud.db`, mode `0600`).

---

## 2. Reverse Proxy & HTTPS

Bind `fluentread-cloud` to loopback (`127.0.0.1:8080`) and terminate TLS with Caddy or Nginx. Set `TRUSTED_PROXIES=127.0.0.1/32,::1/128` so per-IP rate limiting reads the real client IP safely while ignoring spoofed `X-Forwarded-For` headers.

### Caddy (Automatic HTTPS)

```caddyfile
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

### Nginx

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

---

## 3. Email Delivery Setup

- **Standard SMTP (`MAILER_MODE=smtp`)** — recommended for self-hosters. Supports STARTTLS (`587`) and implicit TLS (`465`); plaintext SMTP is refused by default. Set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, and `MAILER_FROM`.
- **Resend API (`MAILER_MODE=resend`)** — set `MAILER_API_KEY` and `MAILER_FROM`.

> [!TIP]
> If you enabled the Admin Console (`ADMIN_TOKEN`), open `/admin/security` → **Test Mailer** to send a live test email and confirm your SMTP/Resend settings immediately.

---

## 4. Finding Your Extension ID for `CORS_ORIGINS`

In `prod` mode, `CORS_ORIGINS` requires exact origins (no `*` wildcards):

- **Chrome / Edge**: open `chrome://extensions`, enable Developer mode, copy the extension ID → `chrome-extension://<32-char-id>`.
- **Firefox**: open `about:debugging#/runtime/this-firefox`, copy the Internal UUID → `moz-extension://<uuid>`.
- Separate multiple allowed origins with commas. The built-in Web Console (`/` and `/admin`) is same-origin and does not require an extra CORS entry.

---

## 5. SQLite Backup & Restore

Because SQLite runs in WAL mode, always use SQLite's online backup API (never copy raw files while writes are active):

```bash
# Safe online backup from Docker volume
docker exec fluentread-cloud sh -c 'sqlite3 /data/fluentread-cloud.db ".backup /tmp/backup.db"'
docker cp fluentread-cloud:/tmp/backup.db ./fluentread-cloud-backup.db
```

Alternatively, stop the container briefly (`docker compose stop`) and archive the `fluentread_cloud_data` volume.

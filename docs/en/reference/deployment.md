# Production Deployment & Operations

This reference covers production deployment with hardened Docker Compose, HTTPS reverse proxies (Caddy, Nginx, Traefik), bare-metal single-binary systemd hosting, SQLite online backups, and safe upgrades.

---

## 1. Hardened Docker Compose (Recommended)

The repository includes a multi-stage `Dockerfile` and hardened `docker-compose.yml`:
- Runs as non-root UID `10001`
- Uses a read-only root filesystem (`read_only: true`) with an ephemeral `/tmp` tmpfs
- Sets `no-new-privileges:true` and drops all Linux capabilities (`cap_drop: [ALL]`)
- Binds only to `127.0.0.1:8080` by default for safe reverse-proxy TLS termination
- Persists SQLite data in the `fluentread_cloud_data` named volume (`/data/fluentread-cloud.db`, mode `0600`)

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env && chmod 600 .env
```

After filling secrets, `PUBLIC_URL`, `CORS_ORIGINS`, `TRUSTED_PROXIES`, and mailer settings in `.env`:

```bash
docker compose up -d --build
docker compose ps
docker compose logs --tail=50 fluentread-cloud
```

---

## 2. HTTPS Reverse Proxy & `TRUSTED_PROXIES`

Always terminate TLS in front of FluentRead Cloud and configure `TRUSTED_PROXIES`:
- `X-Forwarded-For` is ignored unless the direct TCP peer IP matches a CIDR in `TRUSTED_PROXIES`.
- When running the reverse proxy on the host and FluentRead Cloud in Docker, include your Docker bridge subnet (e.g., `TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12`).

### Caddy (Automatic HTTPS)

```txt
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

    # Leave headroom above MAX_PAYLOAD_BYTES for JSON envelope overhead
    client_max_body_size 2m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 60s;
    }
}
```

### Traefik (Docker Labels)

```yaml
labels:
  - "traefik.enable=true"
  - "traefik.http.routers.fluentread-cloud.rule=Host(`cloud.yourdomain.com`)"
  - "traefik.http.routers.fluentread-cloud.entrypoints=websecure"
  - "traefik.http.routers.fluentread-cloud.tls.certresolver=letsencrypt"
  - "traefik.http.services.fluentread-cloud.loadbalancer.server.port=8080"
```

---

## 3. Single Static Binary + systemd

If you prefer bare-metal hosting without Docker, compile the embedded Web Console and pure-Go server into a single static binary (`CGO_ENABLED=0`):

```bash
# 1. Build embedded Web Console assets
make web-install && make web-build

# 2. Build static binary
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o fluentread-cloud ./cmd/server

# 3. Install binary and create dedicated system user & state directory
sudo useradd --system --no-create-home --shell /usr/sbin/nologin fluentread
sudo install -m 0755 fluentread-cloud /usr/local/bin/fluentread-cloud
sudo mkdir -p /var/lib/fluentread-cloud /etc/fluentread-cloud
sudo chown fluentread:fluentread /var/lib/fluentread-cloud
sudo chmod 0700 /var/lib/fluentread-cloud
```

Store your environment variables in `/etc/fluentread-cloud/env` (`chmod 600`, owned by `fluentread`), then create `/etc/systemd/system/fluentread-cloud.service`:

```ini
[Unit]
Description=FluentRead Cloud Zero-Knowledge Sync Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=fluentread
Group=fluentread
EnvironmentFile=/etc/fluentread-cloud/env
ExecStart=/usr/local/bin/fluentread-cloud
Restart=on-failure
RestartSec=3s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/fluentread-cloud

[Install]
WantedBy=multi-user.target
```

Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now fluentread-cloud
sudo systemctl status fluentread-cloud
```

---

## 4. Email Delivery

Production mode requires either `smtp` or `resend`:
- **SMTP (`MAILER_MODE=smtp`)**: Recommended for self-hosting. Enforces encrypted transport on port `587` (STARTTLS) or `465` (implicit TLS); cleartext SMTP is refused.
- **Resend (`MAILER_MODE=resend`)**: Set `MAILER_API_KEY` and `MAILER_FROM`.

Use `/admin` → **Security & Config** → **Test Mailer** after deployment to confirm live delivery, round-trip latency, and TLS negotiation.

---

## 5. SQLite Backup & Restore {#backup-restore}

Because SQLite runs in `WAL` mode, **never copy a live `.db` file directly** while the server is running.

### Option A: One-Click Online Backup via Admin Console
Open `/admin` → **Storage & Maintenance** → **Download Online Backup**. This invokes `GET /api/admin/maintenance/backup`, streaming a transactionally consistent `VACUUM INTO` `.db` snapshot while recording an audit event.

### Option B: CLI Archive Backup

```bash
docker compose stop fluentread-cloud
docker run --rm \
  -v fluentread-cloud_fluentread_cloud_data:/data:ro \
  -v "$(pwd)/backups:/backups" \
  alpine tar czf "/backups/fluentread-cloud-$(date +%Y%m%d-%H%M%S).tar.gz" -C /data .
docker compose start fluentread-cloud
```

### Restore Procedure

```bash
docker compose stop fluentread-cloud
docker run --rm \
  -v fluentread-cloud_fluentread_cloud_data:/data \
  -v "$(pwd)/backups:/backups:ro" \
  alpine sh -c 'rm -f /data/fluentread-cloud.db* && cp /backups/fluentread-cloud-backup.db /data/fluentread-cloud.db && chmod 600 /data/fluentread-cloud.db && chown 10001:10001 /data/fluentread-cloud.db'
docker compose up -d
```

---

## 6. Upgrading

1. Back up your SQLite database first.
2. Pull the latest release and rebuild:
   ```bash
   git pull origin main
   docker compose up -d --build
   ```
3. Startup runs idempotent SQLite schema & index migrations automatically without breaking existing production data.
4. Verify `/healthz`, `/readyz`, and the `/admin` Security Readiness Checklist.

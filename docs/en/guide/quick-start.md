# 60-Second Quick Start

Get your private FluentRead Cloud instance running in one minute. Use **Docker Compose** for production self-hosting, or **Local Dev Mode** to explore everything on your laptop without configuring email.

---

## Option 1: Docker Compose (Recommended for Production)

### Step 1: Clone & Create `.env`

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud
cp .env.example .env
chmod 600 .env
```

### Step 2: Generate Secrets & Fill the Essential Variables

Generate strong cryptographic secrets with `openssl`:

```bash
openssl rand -hex 32   # -> JWT_SECRET
openssl rand -hex 32   # -> OTP_PEPPER
openssl rand -hex 24   # -> ADMIN_TOKEN (optional, unlocks /admin console)
```

Edit `.env` and fill in the minimal production settings:

```dotenv
# 1. Required secrets (>= 32 bytes each)
JWT_SECRET=<64-char-hex-from-above>
OTP_PEPPER=<64-char-hex-from-above>

# 2. Optional Admin Console token (>= 24 chars; leave empty to keep /admin disabled)
ADMIN_TOKEN=<48-char-hex-from-above>

# 3. Your public HTTPS URL (shown on / for one-click copy)
PUBLIC_URL=https://cloud.yourdomain.com

# 4. Exact browser extension origin(s) allowed in prod (no '*' allowed)
CORS_ORIGINS=chrome-extension://YOUR_32_CHAR_EXTENSION_ID

# 5. Mailer (SMTP recommended for self-hosting; Resend also supported)
MAILER_MODE=smtp
MAILER_FROM="FluentRead Cloud <noreply@yourdomain.com>"
SMTP_HOST=smtp.yourdomain.com
SMTP_PORT=587
SMTP_USER=noreply@yourdomain.com
SMTP_PASS=<your-smtp-password>

# 6. Reverse-proxy CIDRs (include Docker bridge subnet when proxying from host)
TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12
```

::: tip How to find your Extension ID?
Open `chrome://extensions` in Chrome or Edge, enable **Developer mode**, copy the 32-character ID under FluentRead, and set `chrome-extension://<ID>`. See [Connect FluentRead Extension](/en/guide/connect-extension) for Firefox and multi-browser setups.
:::

### Step 3: Start the Hardened Container & Verify Health

```bash
docker compose up -d --build
```

By default the container binds only to loopback (`127.0.0.1:8080`). Verify health:

```bash
curl -s http://127.0.0.1:8080/healthz
# Expected: {"status":"ok","env":"prod"}

curl -s http://127.0.0.1:8080/readyz
# Expected: {"status":"ready"}
```

### Step 4: Put HTTPS in Front

With Caddy (automatic Let's Encrypt TLS), 3 lines are enough:

```txt
cloud.yourdomain.com {
    reverse_proxy 127.0.0.1:8080
}
```

See [Production Deployment](/en/reference/deployment) for Nginx, Traefik, and bare-metal systemd guides.

---

## Option 2: Try Locally in 30 Seconds (No Mailer Required)

Requires **Go 1.23+** and **Node.js 22+**:

```bash
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud

# 1. Build embedded Web Console assets
make web-install && make web-build

# 2. Start dev server (SQLite at ./data/dev.db, OTP codes printed straight to terminal)
ADMIN_TOKEN=dev-admin-token-change-me make dev
```

Open your browser:
- **Public Status Portal**: `http://127.0.0.1:8787`
- **Admin Console**: `http://127.0.0.1:8787/admin` (sign in with `ADMIN_TOKEN`)

::: warning Development Mode Only
`APP_ENV=dev` prints OTP codes to stdout and relaxes local CORS rules. Always use `APP_ENV=prod` behind HTTPS for real deployments.
:::

---

## Next Steps

- Connect your browser: [Connect FluentRead Extension](/en/guide/connect-extension)
- Explore metrics, user quotas, backups, and mailer testing: [Admin Console Guide](/en/guide/admin-console)

# Local Development & Contributing

Contributions to **FluentRead Cloud** — from security hardening and backend optimizations to Admin Console polish and documentation improvements — are warmly welcomed!

---

## 1. Prerequisites

- **Go 1.23+** (pure Go SQLite driver, `CGO_ENABLED=0` supported with zero external DB services)
- **Node.js 22+** & **npm** (for building the embedded Web Console in `web/` and the VitePress website in `docs/`)
- **Docker** *(optional, for testing hardened multi-stage image builds)*

---

## 2. Repository Structure

```text
fluentread-cloud/
├── cmd/server/                 # Process entrypoint, HTTP lifecycle, graceful shutdown, GC janitor
├── internal/
│   ├── config/                 # Env/flag parsing, precedence rules, and fail-fast prod validation
│   ├── domain/                 # Shared domain models, slot allowlist, and typed API errors
│   ├── httpapi/                # Go 1.23 ServeMux routing, client/admin handlers, CORS, security headers
│   ├── mailer/                 # Console, stub, SMTP (STARTTLS/TLS), and Resend mailers
│   ├── service/                # OTP/JWT/refresh rotation, envelope validation, analytics, rate limiters
│   └── store/
│       ├── store.go            # Storage interface contract
│       └── sqlite/             # SQLite implementation, pragmas, idempotent migrations, atomic transactions
├── web/                        # Embedded Vue 3 + Tailwind CSS Status Portal & Admin Console
├── docs/                       # VitePress Official Website & bilingual (ZH / EN) documentation
├── test/integration/           # End-to-end black-box HTTP integration test suite
├── .github/workflows/          # GitHub Actions CI & GitHub Pages deployment workflows
├── Dockerfile                  # Hardened non-root multi-stage container build
├── docker-compose.yml          # Production self-hosting stack
└── Makefile                    # Dev, build, vet, test, and race-detector targets
```

---

## 3. Common Development & Verification Commands

### Backend & Embedded Web Console

```bash
# Install dependencies and compile embedded Web Console assets into web/dist
make web-install
make web-build

# Start local dev server (127.0.0.1:8787, ./data/dev.db, OTP printed to terminal)
ADMIN_TOKEN=dev-admin-token-change-me make dev

# Optional hot-reload frontend dev server
make web-dev
```

### Static Analysis & Test Suite

Run all checks locally before opening a pull request:

```bash
# Static analysis
make vet

# Unit + end-to-end integration tests
make test

# Race detector suite (required by CI)
make test-race

# Web Console typecheck + production bundle
make web-build

# Compile single static binary with embedded Web Console
make build
```

### Official Website & Docs (VitePress)

```bash
cd docs
npm ci

# Local dev server with hot reload
npm run dev

# Production build (checks dead links automatically)
npm run build

# Preview production build locally
npm run preview
```

`DOCS_BASE` defaults to `/fluentread-cloud/` for GitHub Pages project sites. Override it with `DOCS_BASE=/` when deploying to a custom root domain.

---

## 4. Core Engineering & Security Invariants

Please preserve these five invariants in every contribution:

1. **Zero-Knowledge Guarantee**: Never expect, parse, or log plaintext user settings, passphrases, or keys; strictly reject unknown JSON fields on encrypted slot envelopes.
2. **Privacy-Preserving Logs**: Never log client IP addresses, raw email addresses, OTP codes, `Authorization` headers, JWTs, refresh tokens, or request/response bodies.
3. **Env-Only Secrets**: Any new secret must be read exclusively from environment variables (never CLI flags).
4. **Atomic SQLite Writes**: Multi-step transitions (OTP verify, refresh rotation, quota enforcement + snapshot pruning, vault reset, account deletion) must execute atomically inside SQLite transactions.
5. **Minimal Dependencies**: Prefer Go standard library packages over third-party dependencies wherever practical.

---

## 5. Commit & Pull Request Workflow

- Follow [Conventional Commits](https://www.conventionalcommits.org/), e.g.:
  - `feat: add 30-day sync upload trend analytics`
  - `fix: enforce strict origin validation on admin mutations`
  - `docs: update reverse proxy trusted CIDR guide`
  - `test: add concurrent refresh token grace window race test`
- Keep pull requests focused on one logical change and include matching unit or integration tests.

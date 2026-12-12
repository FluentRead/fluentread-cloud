# Contributing to FluentRead Cloud

Thank you for your interest in contributing to **FluentRead Cloud**! We welcome bug reports, security hardening improvements, documentation updates, and well-tested pull requests.

---

## Prerequisites

- **Go 1.23+**
- **C compiler toolchain** (`gcc` on Linux, Xcode Command Line Tools on macOS) — required by `github.com/mattn/go-sqlite3` (CGO)
- **Docker** *(optional, for testing container builds)*

---

## Local Development Setup

```bash
# Clone the repository
git clone https://github.com/FluentRead/fluentread-cloud.git
cd fluentread-cloud

# Run the local development server (127.0.0.1:8787, ./data/dev.db, OTP printed to terminal)
make dev
```

### Verification Commands

Before opening a pull request, please ensure all checks pass locally:

```bash
# Static analysis
go vet ./...

# Unit + black-box integration tests
make test

# Race-detector test suite (required for CI)
make test-race

# Build the server binary
make build
```

You can also spin up an isolated local test server (`127.0.0.1:8788`, relaxed rate limits, console OTP mailer) with:

```bash
make test-server
```

---

## Project Structure

```text
fluentread-cloud/
├── cmd/server/                 # Process entrypoint, HTTP server lifecycle, and GC janitor
├── internal/
│   ├── config/                 # Env/flag parsing, precedence rules, and fail-fast prod validation
│   ├── domain/                 # Shared domain models, slot allowlist, and typed API errors
│   ├── httpapi/                # Go 1.23 ServeMux routing, handlers, CORS, security headers, IP extraction
│   ├── mailer/                 # Console, stub, SMTP (STARTTLS/TLS), and Resend mailers
│   ├── service/                # Auth/OTP/JWT/refresh logic, vault envelope validation, rate limiters
│   └── store/
│       ├── store.go            # Storage interface contract
│       └── sqlite/             # SQLite implementation, pragmas, migrations, atomic transactions
├── test/integration/           # End-to-end black-box HTTP integration test suite
├── Dockerfile                  # Hardened multi-stage Debian Bookworm container build
├── docker-compose.yml          # Self-hosting deployment stack
└── Makefile                    # Dev, test, race-test, and build targets
```

---

## Engineering & Security Guidelines

When contributing code, please preserve these core invariants:

1. **Zero-Knowledge Guarantee**: Never expect, parse, or log plaintext user settings, passphrases, or keys. Reject unknown JSON fields on encrypted slot envelopes.
2. **Privacy-Preserving Logs**: Never log client IP addresses, email addresses, OTP codes, `Authorization` headers, JWTs, refresh tokens, or request/response bodies.
3. **Env-Only Secrets**: Any new secret configuration must be read strictly from environment variables (never CLI flags).
4. **Atomic SQLite Writes**: Multi-step state transitions (OTP verification, refresh rotation, quota enforcement + snapshot pruning, vault reset, account deletion) must remain atomic inside SQLite transactions.
5. **Minimal Dependencies**: Prefer Go standard library packages over adding third-party dependencies unless strictly necessary.

---

## Pull Request & Commit Guidelines

- **Branching**: Fork the repository and create a feature or fix branch off `main`.
- **Commit Messages**: Follow [Conventional Commits](https://www.conventionalcommits.org/), e.g.:
  - `feat: add support for custom SMTP timeout`
  - `fix: handle trailing whitespace in If-Match header`
  - `security: tighten CORS origin host validation`
  - `docs: clarify Nginx reverse proxy config`
  - `test: add concurrent refresh grace window race test`
- **Tests**: Include unit and/or integration tests for bug fixes and new features.
- **Focused PRs**: Keep pull requests scoped to one logical change and describe what changed and how it was tested.
- **Security Bugs**: Never open a public PR or issue for a security vulnerability — see [`SECURITY.md`](SECURITY.md) instead.

---
name: Bug report
about: Report a bug or unexpected behavior in FluentRead Cloud
title: "[Bug]: "
labels: bug
assignees: ""
---

> **Security notice:** Do **NOT** report security vulnerabilities here. Please use GitHub Security Advisories as described in [`SECURITY.md`](../../SECURITY.md). Also make sure to redact secrets (`JWT_SECRET`, `OTP_PEPPER`, SMTP/Resend credentials, tokens, and personal email addresses) before submitting.

## Description
A concise summary of the bug and what you expected to happen.

## Steps to Reproduce
1. ...
2. ...
3. ...

## Environment
- **Deployment method**: (e.g., Docker Compose / standalone binary / `make dev`)
- **Go version** *(if built from source)*:
- **OS / Architecture**: (e.g., Linux amd64 / macOS arm64)
- **Reverse proxy** *(if any)*: (e.g., Caddy / Nginx / Traefik)
- **Mailer mode**: (`smtp` / `resend` / `console`)

## Logs & Error Response
Paste relevant structured logs (with any sensitive values redacted) or HTTP status / error JSON here.

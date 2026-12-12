# syntax=docker/dockerfile:1

# Stage 1: Build Vue 3 + Tailwind CSS Web Console
FROM node:22-alpine AS web-builder

WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run typecheck && npm run build

# Stage 2: Compile single Go binary with embedded Web Console
FROM golang:1.23-bookworm AS go-builder

WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev && rm -rf /var/lib/apt/lists/*

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist

RUN CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/fluentread-cloud ./cmd/server

# Stage 3: Hardened non-root runtime image
FROM debian:bookworm-slim AS runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 fluentread \
    && useradd --uid 10001 --gid fluentread --home-dir /data --shell /usr/sbin/nologin fluentread \
    && mkdir -p /data \
    && chown 10001:10001 /data \
    && chmod 0700 /data

COPY --from=go-builder /out/fluentread-cloud /usr/local/bin/fluentread-cloud

ENV APP_ENV=prod \
    HTTP_ADDR=:8080 \
    DB_DSN=/data/fluentread-cloud.db

USER 10001:10001
WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/fluentread-cloud"]

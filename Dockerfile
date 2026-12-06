# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Build Embedded React Web Console
# ==============================================================================
FROM node:20-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# ==============================================================================
# Stage 2: Build ONEhub Proxy Go Binary (CGO enabled for C-ABI dynamic plugins)
# ==============================================================================
FROM golang:1.25-bookworm AS go-builder
ENV GOTOOLCHAIN=auto
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web-builder /src/internal/onehubui/dist ./internal/onehubui/dist

ARG VERSION=render
ARG COMMIT=none
ARG BUILD_DATE=unknown

RUN CGO_ENABLED=1 go build \
    -trimpath \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildDate=${BUILD_DATE}" \
    -o /out/onehub-proxy ./cmd/server

# ==============================================================================
# Stage 3: Minimal Production Runtime (Render / Cloud Run / Fly.io / VPS)
# ==============================================================================
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    tzdata \
    curl \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

RUN mkdir -p /app/data/auths /app/plugins

COPY --from=go-builder /out/onehub-proxy /app/onehub-proxy
COPY config.simple.yaml /app/config.simple.yaml
COPY config.example.yaml /app/config.example.yaml
COPY scripts/docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/onehub-proxy /app/docker-entrypoint.sh

ENV HOST=0.0.0.0 \
    PORT=10000 \
    ONEHUB_DATA_DIR=/app/data

EXPOSE 10000 8317

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD curl -fsS "http://127.0.0.1:${PORT:-10000}/healthz" || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]

# Multi-stage Dockerfile
# Builder: compile the Go binary
FROM golang:1.26.2-trixie AS builder
WORKDIR /src
COPY . .
RUN go mod download

# Build a static, optimized Go binary (CGO disabled)
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /detube ./cmd/detube
RUN chmod +x /detube || true

### Final image: debian-based runtime with yt-dlp and ffmpeg
FROM debian:trixie-slim AS runtime

# python3 runs yt-dlp, ffmpeg merges separate video+audio streams (required
# by the default format selection), deno is the JavaScript runtime yt-dlp
# 2026+ needs for YouTube challenge solving, curl is the healthcheck probe.
RUN apt-get update \
    && apt-get upgrade -y \
    && apt-get autoremove -y \
    && apt-get install -y --no-install-recommends ca-certificates curl python3 ffmpeg unzip \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Pinned yt-dlp release binary (zipimport, runs on the system python3).
# SHA256 verified against the release's SHA2-256SUMS; bump both together.
ARG YTDLP_VERSION=2026.12.12
ARG YTDLP_SHA256=64dc23fcd1838b1c085d20b4e60c63add7d8847f93348f58f28dc91ddf9a07cf
RUN curl -fsSL -o /usr/local/bin/yt-dlp \
      "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp" \
    && echo "${YTDLP_SHA256}  /usr/local/bin/yt-dlp" | sha256sum -c - \
    && chmod a+rx /usr/local/bin/yt-dlp

# Pinned deno release binary: the JavaScript runtime yt-dlp 2026+ needs for
# YouTube challenge solving (deno is yt-dlp's default runtime; without a JS
# runtime, YouTube downloads fail with HTTP 403). SHA256 verified against
# the release's published .sha256sum; bump both together.
ARG DENO_VERSION=v2.9.10
ARG DENO_SHA256=8ce63c0f2940d01c56d01c24669876398f2308ace98791f0648e882e09cb2b63
RUN curl -fsSL -o /tmp/deno.zip \
      "https://github.com/denoland/deno/releases/download/${DENO_VERSION}/deno-x86_64-unknown-linux-gnu.zip" \
    && echo "${DENO_SHA256}  /tmp/deno.zip" | sha256sum -c - \
    && unzip -o /tmp/deno.zip -d /usr/local/bin \
    && chmod a+rx /usr/local/bin/deno \
    && rm /tmp/deno.zip

COPY --from=builder /detube /usr/local/bin/detube

# Ensure TLS libs in Go find the CA bundle
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt

# Storage directory: host-mounted (see docker-compose.yml). All persistent
# data (urls.txt, metadata, media, generated site) lives here; the path can
# be overridden via DETUBE_DATA_DIR.
ENV DETUBE_DATA_DIR=/data
RUN mkdir -p /data && chown 1000:1000 /data

# yt-dlp and python need a writable HOME (cache directory) and must not
# write bytecode into the read-only root filesystem.
ENV HOME=/tmp
ENV PYTHONDONTWRITEBYTECODE=1

# Default runtime environment variables (fallbacks only). Real configuration
# is injected at runtime from the gitignored .env file:
#   docker run --env-file .env ...   or   docker compose up (env_file).
# The .env file is never copied into the image (enforced by .dockerignore).
# The healthcheck below expands ${PORT} at container runtime, so it follows
# the injected PORT automatically.
ENV PORT=8080
ENV RATE_LIMIT_RPS=10
ENV RATE_LIMIT_BURST=20
ENV TRUSTED_PROXIES=

# Run as non-root numeric UID (no passwd file required)
USER 1000
ENTRYPOINT ["/usr/local/bin/detube"]
# Default subcommand: the HTTP server. One-shot jobs override this, e.g.
#   docker compose run --rm --no-deps detube run
CMD ["serve"]

# Docker healthcheck: probe the internal HTTP health endpoint
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD curl -f "http://localhost:${PORT:-8080}/healthz" || exit 1

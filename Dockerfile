# Build the static binary.
FROM golang:1.26.2-trixie AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /detube ./cmd/detube

# Runtime: yt-dlp, ffmpeg, deno, and curl.
FROM debian:trixie-slim AS runtime
RUN apt-get update \
    && apt-get upgrade -y \
    && apt-get autoremove -y \
    && apt-get install -y --no-install-recommends ca-certificates curl python3 ffmpeg unzip \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Update version and SHA256 together.
ARG YTDLP_VERSION=2026.12.12
ARG YTDLP_SHA256=64dc23fcd1838b1c085d20b4e60c63add7d8847f93348f58f28dc91ddf9a07cf
RUN curl -fsSL -o /usr/local/bin/yt-dlp \
      "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp" \
    && echo "${YTDLP_SHA256}  /usr/local/bin/yt-dlp" | sha256sum -c - \
    && chmod a+rx /usr/local/bin/yt-dlp

# deno is linux/amd64; update version and SHA256 together.
ARG DENO_VERSION=v2.9.10
ARG DENO_SHA256=8ce63c0f2940d01c56d01c24669876398f2308ace98791f0648e882e09cb2b63
RUN curl -fsSL -o /tmp/deno.zip \
      "https://github.com/denoland/deno/releases/download/${DENO_VERSION}/deno-x86_64-unknown-linux-gnu.zip" \
    && echo "${DENO_SHA256}  /tmp/deno.zip" | sha256sum -c - \
    && unzip -o /tmp/deno.zip -d /usr/local/bin \
    && chmod a+rx /usr/local/bin/deno \
    && rm /tmp/deno.zip

COPY --from=builder /detube /usr/local/bin/detube
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
ENV DETUBE_DATA_DIR=/data
RUN mkdir -p /data && chown 1000:1000 /data

# Writable cache home for the read-only runtime.
ENV HOME=/tmp
ENV PYTHONDONTWRITEBYTECODE=1
ENV PORT=8080
ENV RATE_LIMIT_RPS=10
ENV RATE_LIMIT_BURST=20
ENV TRUSTED_PROXIES=

USER 1000
ENTRYPOINT ["/usr/local/bin/detube"]
CMD ["serve"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD curl -f "http://localhost:${PORT:-8080}/healthz" || exit 1

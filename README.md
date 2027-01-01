# detube

Personal YouTube archiver. Edit one URL file, download with
[yt-dlp](https://github.com/yt-dlp/yt-dlp), and watch the generated static site
without ads, tracking, or an algorithmic feed.

```text
urls.txt → archive (yt-dlp + markdown metadata) → sitegen → HTTP server
                                                          / and /media/
```

Developer conventions: [AGENT.md](AGENT.md). Decisions: [PLAYBOOK.md](PLAYBOOK.md).

## Setup

```bash
cp .env.example .env
make build                 # local binary: bin/detube
mkdir -p data
touch data/urls.txt
```

Local runs need yt-dlp, ffmpeg, and deno or node. The Docker image includes
them. Add URLs to `data/urls.txt`:

```text
# Channels
https://www.youtube.com/@somechannel
https://www.youtube.com/channel/UCxxxxxxxx

# Single videos and playlists ("other" section)
https://www.youtube.com/watch?v=xxxxxxxxxxx
https://www.youtube.com/playlist?list=PLxxxxxxxx
```

`/@handle`, `/channel/<id>`, `/c/<name>`, and `/user/<name>` are channels;
other URLs go to "other". Channels default to their `/videos` tab. `#` starts
a comment. Raw internal whitespace is invalid; encode spaces as `%20`.

## Commands

```bash
./bin/detube serve     # website + media (default)
./bin/detube archive   # download, prune, check size, update metadata
./bin/detube sitegen   # rebuild the static site
./bin/detube run       # archive → sitegen
./bin/detube notify    # Telegram digest
./bin/detube import    # import up to 10 YouTube URLs from Miniflux
```

Logs are structured text on stdout; help stays on stderr. Treat logs as
private because errors can contain URLs. `status.md` records each executed
command; `archive-status.md` records the last archive report for Stats.

## Configuration

All settings and defaults are in [`.env.example`](.env.example). `.env` is
gitignored; never commit or log it. Real environment variables override the
file. `ENV_FILE` must be set in the real environment, not inside the file.

Important behavior:

- Downloads are sequential, with delays, retries, and a 15M bandwidth limit in
  `<data>/yt-dlp.conf`. By default, the 10 newest videos per channel are
  considered; videos shorter than 600 seconds are skipped (`DETUBE_MAX_VIDEOS`,
  `DETUBE_MIN_DURATION_SECONDS`).
- `DETUBE_MAX_CHANNELS_PER_RUN` rotates through channels using
  `channel-cursor`, including duplicate URLs, so later channels are not starved.
- Already downloaded IDs in `archive.txt` are skipped. Other playlists continue
  on later runs instead of being truncated.
- `DETUBE_MAX_KEEP_PER_CHANNEL` optionally deletes the oldest videos. Pruned IDs
  stay in `archive.txt` and are never downloaded again.
- Missing media is re-queued automatically. Partial `.part` and `.f<format>`
  files are not playable media; orphaned fragments may need manual cleanup.
- Miniflux import deduplicates before its 10-URL cap and never downloads media.
  Playlists with deterministic channel-encoding IDs (`UU`, `UULF`, `UUSH`, `UULV`,
  `UUMO`) resolve to channels instantly without a yt-dlp lookup. Other playlists
  are verified via yt-dlp: complete single-channel listings up to 100 entries become
  channel subscriptions; mixed, larger, incomplete, or failed lookups remain playlists.
  Each import performs at most 10 yt-dlp lookups and defers further playlists;
  successful mappings are cached in `.cache/miniflux-playlists.json` without
  revalidation or eviction. Existing `@handle` and `/channel/<id>` forms are not
  merged automatically. Use HTTPS for `MINIFLUX_URL`.
- Telegram sends the newest unnotified videos. `WEB_BASE_URL` must be reachable
  from readers, not localhost on a remote server.

`BIND_ADDRESS` controls only Compose publishing. Keep it at `127.0.0.1` behind
a reverse proxy or VPN; the archive has no authentication. The Go server itself
listens on all interfaces. Set `TRUSTED_PROXIES` only for trusted reverse-proxy
CIDRs; forwarding headers are otherwise ignored.

## Docker

```bash
make data-dir
make docker-build         # local detube:latest
make docker-run           # compose up --build
make logs
```

The container runs as UID 1000 and mounts `./data` at `/data`; ensure that UID
can write it. For GHCR, replace `build:` with
`image: ghcr.io/exiguus/detube:latest`, then run `docker compose pull` and
`docker compose up -d`.

One-shot jobs use the same image and data:

```bash
docker compose run --rm --no-deps detube run
docker compose run --rm --no-deps detube archive
docker compose run --rm --no-deps detube sitegen
docker compose run --rm --no-deps detube notify
```

## Cron

Copy `scripts/crontab.example` into `crontab -e` and adjust its paths:

```text
0 */6 * * *   archive-update.sh   # archive + site
0 4 * * *     site-rebuild.sh     # site only
0 18 * * *    daily-notify.sh     # Telegram digest
```

The wrappers share one data lock; a held lock skips successfully. Do not run
direct `archive`, `run`, or `import` commands concurrently with each other or a
wrapper. Cron logs go directly to `/var/log/detube-*.log`; the cron user needs
write access and host logrotate rules.

## Data

```text
data/
  urls.txt, yt-dlp.conf, archive.txt, channel-cursor
  status.md, archive-status.md, notify-state.md
  channels/*.md, videos/*.md       metadata + descriptions
  media/channels/, media/other/    videos, images, info.json, subtitles
  site/                            generated website
  .cache/                          yt-dlp, WebP, and import caches
  corrupt/                         quarantined invalid metadata
```

Metadata is markdown with YAML frontmatter. Writes use synced temporary files
and atomic renames. Invalid or ID-mismatched metadata is quarantined. Sitegen
builds a sibling directory and swaps it into place, so readers never see a
partial site. Media is served from `/media/` with Range support, not copied
into `site/`.

## HTTP

- `/` — website
- `/stats/` — usage and last archive run
- `/media/...` — videos and images
- `/healthz`, `/health` — probes
- `/api/v1/status` — rate-limited status

Pages use `noindex, nofollow, noarchive`; `robots.txt` forbids crawlers.

## Troubleshooting

### YouTube bot confirmation

Docker cannot use `--cookies-from-browser`; it has no browser profile. See
[yt-dlp's YouTube cookie instructions][yt-dlp-cookies], then configure
`--cookies /data/cookies.txt` in `data/yt-dlp.conf`. Never commit the file.

If bot checks persist, see [yt-dlp's PO Token guide][yt-dlp-po-token]; the
server IP may also be blocked.

[yt-dlp-cookies]: https://github.com/yt-dlp/yt-dlp/wiki/Extractors#exporting-youtube-cookies
[yt-dlp-po-token]: https://github.com/yt-dlp/yt-dlp/wiki/PO-Token-Guide

## Development

```bash
make all          # lint, test, race, scripts, coverage, secrets, build
make benchmark
make fuzz
```

Archive tests use fake yt-dlp and make no live YouTube requests. After
template, CSS, or fixture changes, regenerate goldens:

```bash
GOLDEN_UPDATE=1 go test ./internal/sitegen/ -run TestGoldenSite
```

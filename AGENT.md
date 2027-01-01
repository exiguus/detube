# AGENT.md — detube developer guide

Keep changes small, preserve the invariants below, and run `make all`.

## Architecture

| Path | Purpose |
|---|---|
| `main.go`, `cmd/detube/` | HTTP server and executable entrypoint. |
| `internal/cli/` | Commands, dotenv, logging, status files. |
| `internal/config/` | Defaults, validation, warnings, trusted proxies. |
| `internal/urls/` | URL parsing, classification, deduplicating imports. |
| `internal/ytdlp/` | yt-dlp execution, JSON parsing, default config. |
| `internal/archiver/` | Downloads, metadata scans, healing, retention. |
| `internal/storage/` | Markdown/YAML persistence, safe names, size metrics. |
| `internal/atomicfile/` | Synced temporary-file and atomic-rename writes. |
| `internal/sitegen/` | Templates, atomic site builds, WebP conversion/cache. |
| `internal/handler/` | Static, media, health, status, client IP handlers. |
| `internal/miniflux/` | Feed client and bounded URL import. |
| `internal/notify/` | Telegram digest and size warnings. |
| `internal/model/` | Frontmatter domain types. |
| `internal/ratelimit/` | Per-client API limiting. |
| `scripts/` | Cron wrappers, shared lock/logging, isolated tests. |

`README.md` covers installation and data layout. `.env.example` is the
configuration reference.

## Invariants

- `urls.txt` is the only write interface; there is no HTTP write endpoint.
- Downloads are sequential. The download archive makes runs idempotent.
- The channel cap rotates with an atomic URL/occurrence cursor; duplicates must
  not starve later channels.
- First archive wins: a video keeps its original section and download time.
- Retention is opt-in. Pruned IDs stay in `archive.txt`; other videos are never
  pruned by that limit.
- Missing media is re-queued. Info.json alone, `.part`, and `.f<format>` files
  are not playable media. Orphan fragments may require manual cleanup.
- Per-URL failures are logged and counted; systemic I/O/config failures abort.
- Metadata is markdown with YAML frontmatter. Persistent writes are atomic and
  idempotent. Corrupt or ID-mismatched files go to `corrupt/`.
- Safe names follow the 200-byte budget; longer names use SHA-256. Legacy names
  remain readable, and canonical documents win.
- Sitegen activates a complete sibling directory with rollback. Source media is
  never modified or copied into the site.
- Media serving supports Range requests. Do not add a server `WriteTimeout`.
- Miniflux import adds at most 10 deduplicated URLs and never downloads media.
  Playlists with deterministic channel-encoding IDs (`UU`, `UULF`, `UUSH`, `UULV`,
  `UUMO`) resolve to channels without a yt-dlp lookup or entry cap. Other playlists
  resolve only when complete single-channel listings have up to 100 entries;
  mixed, incomplete, oversized, or failed lookups remain playlists. yt-dlp lookups
  are capped at 10 per import, further playlists are deferred, and successful mappings
  are cached in `.cache/miniflux-playlists.json` without revalidation or eviction.
  Handle and channel-ID forms are not merged automatically. Tokens use `X-Auth-Token`;
  redirects are refused.
- Telegram state prevents routine duplicates. `WEB_BASE_URL` must be publicly
  reachable from digest readers.
- Application logs use `slog` on stdout. Logs and `data/urls.txt` are private.
- Cron wrappers share the data `flock`. Direct archive/run/import commands
  bypass it and must not overlap with each other or a wrapper.
- Never commit `.env` or real data. Tests use fake services; live downloads need
  explicit owner authorization.

## Commands

```bash
make all           # required quality gate
make benchmark
make fuzz
make docker-build
```

CLI commands: `serve` (default), `archive`, `sitegen`, `run`, `notify`,
`import`, `help`. One-shot Compose form:

```bash
docker compose run --rm --no-deps detube run
```

After template, CSS, or fixture changes, regenerate goldens:

```bash
GOLDEN_UPDATE=1 go test ./internal/sitegen/ -run TestGoldenSite
```

Bump `internal/version.Version` for releases and regenerate goldens because the
generator meta changes.

## Style

`.golangci.yml` is authoritative. In particular:

- Use `log/slog`, no global loggers or package variables, and named constants.
- Wrap errors with `%w`; use contexts for HTTP and cancelable work.
- Initialize every struct field explicitly (`exhaustruct`).
- Keep functions small and tests in separate `xxx_test` packages.
- Keep comments minimal: document non-obvious constraints, not restatements.
  Comments end with a period; lines are at most 120 characters.
- Preserve fuzz seed corpora and regression tests.

## Definition of done

- `make all` passes, including race, scripts, coverage, gitleaks, and build.
- Docker entrypoint/CMD and one-shot commands work with scratch data.
- Scratch e2e checks health, site, media, and a Range request. Never use real
  data for destructive tests.
- No credentials, private URLs, or real proxy addresses enter committed files.
- Update concise docs when behavior or conventions change.

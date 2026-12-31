# AGENT.md — how to work on detube

This file is the working agreement for anyone (human or agent) changing this
repo. Review and adjust it freely; keep it up to date when conventions or the
structure change.

## Mission

detube is a **personal YouTube archiver**. It should:

1. Download the newest videos of the channels listed in a URL file
   (`urls.txt`) with yt-dlp, plus any single video or playlist URLs posted
   there ("other" section).
2. Store all persistent state as markdown files with YAML frontmatter in the
   data directory; media files (videos, thumbnails, subtitles) live below
   `media/`.
3. Generate a static website from the markdown data and a pre-rebuild
   filesystem metrics snapshot: a landing page with 6 newest channel-mixed
   videos above all channels plus the other-section preview/list, one page per
   channel (avatar, newest video with inline preview, all others listed and linked,
   then the About description), video pages with top-of-content Prev/Next channel
   navigation and ellipsized titles, and a Stats page with usage, limits, the last
   archive run and per-channel statistics.
4. Serve the website and the media files (`/media/`, Range requests for
   seeking) from a small Go HTTP server, so the archive can be watched in
   the browser without opening youtube.com.
5. Run everything in Docker (image includes yt-dlp + ffmpeg); storage is a
   host-mounted `/data` volume; archive updates and site rebuilds are
   triggered from host cron jobs.
6. Optionally import up to 10 previously unlisted YouTube URLs per run from
   Miniflux feed subscriptions into the same URL file; import never starts
   downloads itself.

The point of the project is privacy and independence: no ads, no tracking,
no algorithmic feed — just the videos their owner explicitly archived.

## Current state

All core packages are implemented, tested and lint-clean:

- **CLI** (`internal/cli`): subcommands `serve` (default), `archive`,
  `sitegen`, `run` (pipeline: archive → sitegen), `notify` (Telegram
  digest), `import` (bounded Miniflux URL import), `help`. Loads `.env`,
  builds config/logger/storage, validates
  the configuration for the command at startup (`Config.Validate` hard
  errors, `FallbackWarnings` warnings), dispatches, and writes `status.md`
  after every command. `archive`/`run` also write `archive-status.md` with
  the last archive report, including validation failures, before any sitegen
  step; sitegen/notify/import leave it untouched. `archive`/`run` additionally
  check the total media size against the cap and send a Telegram warning when
  above (best effort, never fails the run).
- **HTTP server** (root package `detube`, `main.go`): `Run(cfg, logger)`
  with graceful shutdown; serves `GET /healthz`, `GET /health`,
  `GET /api/v1/status` (rate-limited), the generated static website at `/`
  (`internal/handler/static.go`, placeholder page until the first sitegen
  run) and the media files at `/media/` (`internal/handler/media.go`,
  explicit Content-Type table because slim images may lack
  `/etc/mime.types`; Range requests via the file server). Deliberately no
  `WriteTimeout`: video streaming must not be cut off.
- **`internal/urls`**: URL list file parsing (one URL per line, `#`
  comments, blank lines skipped, bad lines collected as `LineError` and
  skipped with a warning) and URL classification: channel URLs
  (youtube.com `@handle`, `/channel/<id>`, `/c/<name>`, `/user/<name>`) get
  normalized to the channel's `/videos` tab (newest first; an explicit tab
  like `/shorts` is kept); everything else (watch, youtu.be, playlists,
  shorts, other sites) is "other". Missing schemes default to https.
  `AppendYouTube` preserves existing content, deduplicates channel roots and
  their `/videos` tabs, applies the import cap after deduplication, and writes
  additions atomically only when the file changes.
- **`internal/ytdlp`**: yt-dlp runner (exec with context, working directory
  = data dir, structural args on the command line: `--ignore-config` and
  `--config-locations` (only the archive's own conf file is loaded; user
  and system yt-dlp configs cannot override it), `--download-archive`,
  `--write-info-json`, `--write-thumbnail`, output
  templates, `--playlist-end`, and the `--match-filter` for downloads — no
  livestreams, minimum duration from `DETUBE_MIN_DURATION_SECONDS`; the
  filter is deliberately NOT applied to flat listings, whose entries carry
  no reliable duration) + JSON types/parsers for flat-playlist listings and
  info.json documents (field names verified against real yt-dlp 2026.12.12
  output). `DefaultConf` is the yt-dlp.conf written on first run, modeled
  after rebane2001/sensible-yt-dlp-archive-scripts: gentle sleeps and
  exponential retry backoff (HTTP errors incl. 429), ignore-errors, subs,
  and a size/quality format selection (h264+aac in mp4, video capped at
  1080p, audio at 160 kbit/s, faststart via `--postprocessor-args
  "Merger+ffmpeg_o:-movflags +faststart"` so browsers start playback
  immediately).
- **`internal/archiver`**: archive run orchestration — ensures
  `yt-dlp.conf` exists, loads the URL file, re-queues videos whose media
  files went missing (self-heal via `archive.txt` rewrite), processes each
  URL (channel: listing → channel metadata upsert (name, description, avatar)
  → download → media dir scan; other: download → media dir scan) with a pause
  between entries
  (`DETUBE_CHANNEL_DELAY_SECONDS`) and a per-run channel cap
  (`DETUBE_MAX_CHANNELS_PER_RUN`, further channels are deferred), prunes
  channels over their keep limit (`DETUBE_MAX_KEEP_PER_CHANNEL`, oldest
  first; media + metadata deleted, IDs stay in `archive.txt`), measures the
  total media size through the shared storage implementation
  (`MediaSizeBytes`), upserts video metadata from
  info.json files (first archive wins: section and download timestamp are
  preserved), and refreshes channel video counts (channel-section videos
  only).
- **`internal/notify`**: Telegram Bot API sender (`sendMessage`, HTML parse
  mode, timeout, message truncation; API base injectable for tests) plus
  pure digest logic: newest not-yet-notified videos, digest and size
  warning message builders, and the notify-state transitions (sent IDs
  capped at 500, size warning cooldown 24 h).
- **`internal/miniflux`**: Miniflux REST client and feed-import orchestration.
  `GET /v1/feeds` uses the `X-Auth-Token` header, a timeout, a bounded response
  and no redirects. Site URLs are preferred over feed URLs; YouTube
  `videos.xml` endpoints are converted to channel, user or playlist pages.
  Non-YouTube/unusable feeds are skipped. Import appends at most 10 new URLs
  per run through `urls.AppendYouTube` and never invokes yt-dlp.
- **`internal/sitegen`**: static website generator (html/template +
  goldmark safe-mode markdown) into `<data>/site/`: landing page (up to 6
  newest videos interleaved round-robin in channel-list order, then the
  other-section preview/list), channel pages,
  video pages with top-of-content Prev/Next channel navigation, Stats page,
  shared CSS (dark theme), a robots.txt forbidding all crawlers, deterministically
  generated icons (play-button triangle, `icon.go`), video thumbnails converted
  to lossy WebP (max 640px) and channel avatars to WebP (max 256px) in
  `image.go`; source files never modified). Channel pages show the stored name
  and avatar, with the safe-rendered About description after the All videos
  list; landing channel rows show avatars, video counts and media sizes.
  Channels with videos but no metadata file get a synthesized page. All links
  are site-absolute (`/...`): the site is served from the server root. Stats
  snapshots the last archive report and filesystem sizes before removing the
  old site: data-directory size is the logical sum
  of all files then present, while total/per-channel media sizes count
  video/audio files only. Rebuilds the directory from scratch each run (stale
  pages disappear). Every page carries `noindex, nofollow, noarchive` meta tags,
  a generator meta and a date meta; video pages carry OpenGraph tags built from
  `WEB_BASE_URL`. Pages include a skip link, one labelled main landmark,
  labelled navigation, meaningful image/link names, scoped table headers and
  visible focus styles. Prev/Next labels remain visible while title spans
  ellipsize at a maximum of 50% per link. Browser loading uses lazy/asynchronous
  images (with an eager channel-header avatar), intrinsic thumbnail and player
  dimensions, posters, and contextual preload: `none` for embedded previews and
  `metadata` for main video pages. `media.go` reads generated thumbnail sizes
  and optional sibling info.json dimensions; missing values are omitted without
  failing generation. These measures are not a complete WCAG or caption audit;
  the current archive has no subtitle files.
- **`internal/storage`**, **`internal/model`**: markdown+YAML-frontmatter
  store (atomic writes, corrupt-file quarantine, idempotent upserts), domain
  types (Channel, Video, RunStatus, NotifyState), separate ordinary/archive
  status persistence, and shared data/media/per-channel size measurement.
- **`internal/humanize`**: shared human-readable byte formatting for Telegram
  messages and generated statistics.
- **Tooling**: Makefile, multi-stage Dockerfile (debian slim + python3 +
  ffmpeg + pinned SHA256-verified yt-dlp binary, non-root UID 1000,
  `HOME=/tmp`, `PYTHONDONTWRITEBYTECODE=1`), docker-compose (env_file +
  `./data:/data` mount, 2G memory limit for ffmpeg), host cron scripts in
  `scripts/` + `scripts/crontab.example`, strict golangci-lint, gitleaks,
  GitHub workflows (lint/test/gitleaks/image build/e2e/trivy/GHCR publish,
  fuzzing). Dependencies: `goldmark` (safe-mode markdown), `yaml.v3`
  (frontmatter), `golang.org/x/image` + `github.com/deepteams/webp`
  (thumbnail conversion), `golang.org/x/time` (rate limiter).

## Project structure

| Path | Purpose |
|---|---|
| `main.go` | Root package `detube`: `Run(cfg, logger)` server bootstrap + `newMux` handler tree. |
| `cmd/detube/main.go` | Executable entrypoint: `os.Exit(cli.Main(os.Args[1:]))`. |
| `internal/cli/` | Subcommand dispatch, dotenv/config loading, logger setup, status.md + archive-status.md writing. |
| `internal/api/` | Wire types for the HTTP API. |
| `internal/config/` | Dotenv loader, `Load()` with defaults and hard caps, `validate.go` (command-scoped startup validation), `warnings.go` (fallback warnings), `proxies.go`. |
| `internal/urls/` | URL list parsing/classification + bounded, deduplicating atomic YouTube imports. |
| `internal/miniflux/` | Miniflux `/v1/feeds` client, YouTube URL extraction and import orchestration. |
| `internal/ytdlp/` | yt-dlp runner, JSON types/parsers, default yt-dlp.conf. |
| `internal/archiver/` | Archive run orchestration, media dir scanning, metadata upserts, archive.txt self-heal, retention pruning, shared media size measurement. |
| `internal/notify/` | Telegram sender + digest/size-warning logic and notify-state transitions. |
| `internal/handler/` | HTTP handlers: health/status, static site serving, media serving, client IP extraction. |
| `internal/sitegen/` | Static website generator (landing/channel/video/Stats templates, navigation, metrics snapshot, thumbnail/avatar WebP conversion, loading metadata, generated icons). |
| `internal/storage/` | Markdown + YAML frontmatter persistence and data/media/per-channel size measurement. |
| `internal/model/` | Domain types stored as markdown frontmatter. |
| `internal/humanize/` | Shared byte-size formatting for Telegram and Stats. |
| `internal/ratelimit/` | Per-client rate limiter (web service). |
| `internal/version/` | Application identity constants (module path, name, version). Bump `Version` on release; keep `Module` in sync with go.mod. After a bump, regenerate the sitegen goldens (the generator meta tag changes on every page). |
| `scripts/` | Host cron job scripts (`archive-update.sh`, `site-rebuild.sh`, `daily-notify.sh`, `miniflux-import.sh`, `lib.sh`) + `crontab.example`. |
| `.env` | **Gitignored.** All sensitive configuration — never commit. |
| `.env.example` | Committed sample of `.env` with placeholders — keep in sync. |
| `Makefile`, `Dockerfile`, `docker-compose.yml` | Build/run tooling — keep updated when names change. |
| `.golangci.yml` | Strict lint config — authoritative, see conventions below. |
| `.github/workflows/` | CI: lint, test, gitleaks, image build, e2e, trivy, GHCR publish; `fuzz.yml` runs mutational fuzzing. |
| `AGENT.md`, `PLAYBOOK.md`, `README.md` | Working agreement, mission/decision log, user docs. |

Data layout inside the data directory (`./data` locally, `/data` in Docker):

```text
urls.txt                     URL list (manual + Miniflux imports), # comments
yt-dlp.conf                  yt-dlp configuration (written on first run, editable)
archive.txt                  yt-dlp download archive (downloaded video IDs)
status.md                    outcome of the last executed command
archive-status.md            outcome + report counters of the last archive run
notify-state.md              notified video IDs + last digest/size-warning timestamps
.cache/                      yt-dlp cache (incl. the EJS challenge solver script)
channels/<channel_id>.md     channel name, description, avatar URL/file and counts
videos/<video_id>.md         one metadata file per archived video (body = description)
media/channels/<id>/<vid>.*  channel media: video, thumbnail, info.json, subtitles
media/channels/<id>/avatar.* channel avatar source image
media/other/<vid>.*          other-section media
site/                        generated static website (incl. robots.txt, icons, thumbs/, avatars/)
corrupt/                     quarantined markdown files that failed to parse
```

## Commands

```bash
make all           # lint + test + secrets-scan + build (definition of done)
make lint          # golangci-lint run ./...
make test          # go test ./... -v
make fuzz          # briefly fuzz the URL classifier and parsers
make secrets-scan  # gitleaks detect (scans git history for leaked secrets)
make build         # bin/detube
make docker-build  # image detube:local
make data-dir      # create ./data for the compose bind mount
make docker-run    # docker compose up --build (website on $PORT)
make archive       # one-shot: docker compose run --rm --no-deps detube archive
make sitegen       # one-shot: docker compose run --rm --no-deps detube sitegen
make pipeline      # one-shot: docker compose run --rm --no-deps detube run
make notify        # one-shot: docker compose run --rm --no-deps detube notify
make import        # flock'd one-shot import via scripts/miniflux-import.sh
```

CLI subcommands (local binary or `docker compose run --rm --no-deps detube <cmd>`):

```bash
./bin/detube serve     # HTTP server + static website + media (default)
./bin/detube archive   # download new videos, prune, size check, update metadata
./bin/detube sitegen   # regenerate the static website
./bin/detube run       # pipeline: archive -> sitegen
./bin/detube notify    # Telegram digest of the newest not-yet-notified videos
./bin/detube import    # add up to 10 new YouTube URLs from Miniflux feeds
./bin/detube help      # usage
```

Host cron (see `scripts/crontab.example`): archive update every 6 hours,
site rebuild daily 04:00, Telegram digest daily 18:00 — independent
schedules, all scripts `flock` per job so overlapping runs never happen.
`miniflux-import.sh` is an optional commented daily 22:00 schedule; each import
adds at most 10 new URLs and leaves downloads to the regular archive job.

## Code conventions

Enforced by `.golangci.yml` (very strict — run `make lint` before finishing):

- `log/slog` for logging, never the `log` package; no global loggers
  (`sloglint no-global: all`); use `InfoContext`/`DebugContext` when a
  context is in scope.
- No package-level variables (`gochecknoglobals`); constants are fine. Use
  `export_test.go` for test-only exports.
- No magic numbers (`mnd`) — use named constants.
- Comments end with a period (`godot`); lines ≤ 120 chars (`golines`).
- Tests live in separate `xxx_test` packages (`testpackage`); fuzz targets
  (`FuzzClassify` in `internal/urls`, `FuzzSplitMarkdown` in
  `internal/storage`, `FuzzParseInfoJSON` in `internal/ytdlp`) run their
  seed corpora with every `go test`; `make fuzz` additionally mutates
  inputs briefly per target. `TestGoldenSite` in `internal/sitegen`
  compares the whole generated site byte-for-byte against
  `internal/sitegen/testdata/golden/`; after an intentional template, CSS
  or fixture change regenerate with
  `GOLDEN_UPDATE=1 go test ./internal/sitegen/ -run TestGoldenSite`.
- Small, simple functions (`funlen` 100/50, `cyclop`, `gocognit` ≤ 20,
  `nestif`).
- Wrap errors with `%w` (`errorlint`, `wrapcheck`); HTTP requests always
  carry a context (`noctx`) and response bodies are closed (`bodyclose`).
- Struct literals must initialize **all** fields (`exhaustruct`) — use
  explicit `nil`/`0`/`false` for unset fields. When adding a field to a
  config/model struct, update **every** literal (grep for `StructName{`).
- Exported types/functions need doc comments; struct fields used in
  (un)marshaling need both `json` and `yaml` tags, json first (`musttag`,
  `tagalign`).
- `govet` runs with `enable-all` and strict shadowing — avoid `if err := ...`
  when `err` already exists in scope; use prefixed names (`serr`, `werr`,
  `rerr`, ...).
- Descriptive variable names (`varnamelen`); `crypto/rand`, not `math/rand`
  (`gosec`).

## Domain rules (non-negotiable)

### Archive semantics

- **One URL file** (`DETUBE_URL_FILE`, default `<data>/urls.txt`) feeds both
  sections: channel URLs are archived as channels, everything else as
  "other". There is deliberately **no HTTP write endpoint** — the file is
  the interface.
- **Top-N window plus opt-in retention**: per archive run and channel, only
  the channel's N newest videos are considered (`DETUBE_MAX_VIDEOS`,
  default 10, hard cap `config.HardCapMaxVideos` = 100; configuration may
  lower, never raise). Already archived videos are skipped via yt-dlp's
  `--download-archive`. Videos older than the current top-N window are out
  of scope by design. **Retention pruning is opt-in**
  (`DETUBE_MAX_KEEP_PER_CHANNEL`, default 0 = off): when a channel holds
  more archived videos than the limit, the oldest are deleted (all media
  files + the metadata file) after each run. Pruned IDs **stay** in
  `archive.txt` on purpose — they must never be re-downloaded, and the
  self-heal must not re-queue them (their metadata file is gone, so it
  cannot). The other section is never pruned.
- **First archive wins**: a video has exactly one section. If a video was
  archived via a channel and its URL is later posted as "other" (or vice
  versa), the download is skipped (download archive hit) and the original
  section is kept.
- **Channel pages and counts only include channel-section videos**; the
  other section never leaks into channel pages.
- **Removing a URL stops updates but keeps the archive** (metadata, media,
  pages). Re-adding resumes updates.
- **Self-heal**: a metadata video whose media file is missing gets its ID
  removed from `archive.txt` before the run, so yt-dlp downloads it again
  (best effort: only works while the video is inside the top-N window or
  its URL is still listed).

### Gentleness toward YouTube

- **JavaScript runtime required**: yt-dlp 2026+ cannot extract YouTube
  without a JS runtime — downloads fail with HTTP 403. The default conf
  enables node (`--js-runtimes node`) in addition to the default deno and
  fetches the EJS challenge solver (`--remote-components ejs:github`,
  cached via `--cache-dir .cache` inside the data directory). The Docker
  image ships pinned deno. A requested runtime that is not installed is
  skipped with a warning, so the conf line is safe on machines without
  node. Verified live on 2026-12-31: without runtime+solver, channel
  downloads fail with 403; with them, downloads succeed.
- Download behavior lives in the user-editable `<data>/yt-dlp.conf`
  (written on first run from `ytdlp.DefaultConf`): `--limit-rate 15M`
  (~120 Mbit/s, cheap-DSL class bandwidth cap), `--sleep-requests 1.5`
  between requests, `--sleep-interval 5`/`--max-sleep-interval 20` before
  each download, `--retries 10` with `--retry-sleep exp=2:20` (exponential
  backoff; HTTP errors including 429 are retried by yt-dlp by default),
  `--ignore-errors` (one broken video never aborts a channel). Do not
  remove these defaults without discussing it first. `TestDefaultConf`
  locks them.
- The minimum duration and livestream filter is **structural** (passed on
  the command line by the runner, from `DETUBE_MIN_DURATION_SECONDS`,
  default 600): `--match-filter "duration > 600 & !is_live"` on downloads
  only, never on flat listings. It is not in the conf file because multiple
  `--match-filter` flags OR together, which would silently weaken it.
- The default format caps video at 1080p h264 + audio at 160 kbit/s aac in
  mp4 (`--merge-output-format mp4`) and applies faststart to merged files
  (`--postprocessor-args "Merger+ffmpeg_o:-movflags +faststart"`) so
  browsers play immediately. ffmpeg is required for merging (present in the
  Docker image, documented for local runs). No re-encoding: picking the
  right source format avoids generation loss and CPU time.
- Sequential processing: URLs are processed one at a time (one yt-dlp
  process at a time), with a configurable pause between entries
  (`DETUBE_CHANNEL_DELAY_SECONDS`, default 10) and a per-run channel cap
  (`DETUBE_MAX_CHANNELS_PER_RUN`, default 10; further channels are deferred
  to the next run and counted in the report as `ChannelsDeferred`). No
  concurrency that could hammer YouTube.

### Miniflux import

- `detube import` reads `GET /v1/feeds` from `MINIFLUX_URL` with
  `MINIFLUX_API_KEY` in the `X-Auth-Token` header. Both settings are hard
  errors when missing; the base URL must be absolute HTTP(S), without query,
  fragment or user information. Use HTTPS on untrusted networks: plain HTTP
  sends the API key in cleartext. The API key must never be logged or placed in
  a request URL, redirects are not followed, and connection-error details
  (URL, hostname, IP and port) are suppressed before they reach logs or
  `status.md`; the original cause remains available through error unwrapping.
- One usable YouTube URL is considered per feed, preferring `site_url` and
  falling back to `feed_url`. YouTube `videos.xml` URLs are converted to
  channel, user or playlist pages; non-YouTube and unusable feeds are skipped.
- **At most 10 new URLs are added per import** (`miniflux.MaxImportURLs`).
  Deduplication against the existing file and the current batch happens before
  the cap. Host/scheme variants, channel handle case, root versus `/videos`,
  common tracking parameters, and watch/youtu.be/shorts forms with the same
  video ID and playlist context are canonicalized for comparison. Playlist IDs
  are retained, playlist-page start times are removed, and playlist pages stay
  distinct from video+playlist URLs because their archive behavior can differ.
  New URLs are written in clean HTTPS form with known trackers removed;
  meaningful playlist IDs and video start times remain. Additional unique URLs
  are reported as deferred and remain eligible for the
  next import; already listed URLs never consume the cap.
- Existing comments, blank lines and invalid lines are preserved. A missing
  URL file is created when the first URL is added; writes are atomic and a
  no-op import does not rewrite the file. Import only edits `DETUBE_URL_FILE`:
  it never invokes yt-dlp, archive or sitegen, and leaves `archive-status.md`
  untouched. Run `archive` or `run` separately to download new entries.
  `make import` and `scripts/miniflux-import.sh` share the cron `flock` lock.
  Independent direct imports must not run concurrently: atomic replacement
  prevents corruption but does not serialize their read-modify-write cycles.
- API, response-decoding and file-write failures fail the import and are
  recorded in `status.md`. Invalid individual feeds are skipped rather than
  aborting the batch.

### Telegram notifications

- `detube notify` sends the newest not-yet-notified videos
  (`DETUBE_TELEGRAM_NEWEST`, default 3) as one HTML message: per video a
  line with title, channel and duration, plus the **bare URL of its static
  video page on a second line** (clients auto-link bare URLs; the URL stays
  visible in plain-text copies). `WEB_BASE_URL` must be reachable from the
  devices reading the digest (LAN IP or domain — not localhost, which is
  only valid on the server itself). Already-notified IDs are recorded in
  `notify-state.md` (capped at 500); days without new uploads send nothing.
  Telegram/state failures fail the notify command (its whole purpose is
  sending) and are recorded in `status.md`.
- The archive size check runs after every `archive`/`run`: total media
  bytes (`archiver.MediaSizeBytes`, backed by the shared
  `storage.MediaSizeBytes`, video/audio files only) above
  `DETUBE_MAX_TOTAL_SIZE_GB` (default 100 GiB) logs a warning and sends a
  Telegram message when credentials are configured — at most once per 24 h
  (`notify-state.md`). Size-check and send failures are logged and **never
  fail the archive run**: observability must not break the work.
- Credentials come from `TELEGRAM_TOKEN`/`TELEGRAM_CHAT_ID` (the keys the
  owner already has in `.env`); both must be set for `notify` (hard error
  in `Config.Validate`), and are optional for `archive`/`run`.

### Error philosophy

- **Per-URL failures never abort the run**: a broken link, deleted video or
  network error is logged (ERROR), counted in the report
  (`FailedURLs`) and the run continues with the remaining URLs. Bad lines
  in the URL file are skipped with a warning (`SkippedLines`).
- **Systemic failures abort**: unreadable URL file, missing yt-dlp binary
  (both also hard errors in `Config.Validate` for archive/run), unwritable
  data directory, metadata write failures.
- After every command, `status.md` records the outcome so failed cron runs
  stay visible after the fact. `archive`/`run` also record the outcome and
  report counters in `archive-status.md`, including validation failures;
  sitegen reads that file for Stats and never overwrites it. Both status
  writes are best effort and never change the exit code.

### Startup config validation

Before dispatching a command, the CLI runs `Config.Validate(command)`
(`internal/config/validate.go`): the settings the command actually uses are
checked and **all** problems are reported together (joined error), failing
the command before any work begins. Unknown commands skip validation so the
usage error takes precedence.

Hard errors (`Validate`), scoped per command:

- `archive`, `run`: `DETUBE_URL_FILE` must exist and be a readable file;
  `DETUBE_YTDLP` must be found via `exec.LookPath`.
- `serve`: `PORT` numeric 1–65535, `TRUSTED_PROXIES` parseable CIDRs,
  `WEB_BASE_URL` an absolute http(s) URL.
- `sitegen`, `run`, `serve`: `WEB_BASE_URL` an absolute http(s) URL
  (OpenGraph tags break silently otherwise).
- `notify`: `TELEGRAM_TOKEN` and `TELEGRAM_CHAT_ID` set, `WEB_BASE_URL` an
  absolute http(s) URL (digest links break silently otherwise; it should be
  reachable from the devices reading the digest).
- `import`: `MINIFLUX_URL` an absolute http(s) base URL without query,
  fragment or user information, and `MINIFLUX_API_KEY` set. `DETUBE_URL_FILE`
  may be missing so the first import can create it, but must not be a
  directory. Import does not require yt-dlp or `WEB_BASE_URL`.

Warnings (`FallbackWarnings`, `internal/config/warnings.go`), logged by the
CLI before dispatch: every key whose getter **silently fell back** to its
default for an invalid non-empty value (e.g. `DETUBE_MAX_VIDEOS=abc`), and
`TRUSTED_PROXIES` problems for commands that do not serve web content.
Empty values never warn: they mean "use the default" by design.

### Data & storage

- All persistent metadata lives in **markdown files with YAML frontmatter**
  in the data directory — see the layout above. Media files (binaries)
  live below `media/`. yt-dlp's source videos/thumbnails are never modified;
  channel avatars are refreshed atomically when their source URL changes.
  Sitegen converts thumbnails into `site/thumbs/` and avatars into
  `site/avatars/`, leaving all source images untouched.
- Writes must be idempotent/merging: re-running an archive updates existing
  files instead of duplicating them (verified by `TestArchiveIdempotent`).
- **Corrupt-file resilience**: a markdown file whose frontmatter does not
  parse is **quarantined** — moved to `corrupt/<original-relative-path>`,
  recorded on the store (`Store.CorruptFiles()`) and reported as
  `*storage.CorruptError`; the CLI logs a WARN per quarantined file after
  every command. List operations skip corrupt files instead of aborting;
  single loads treat a corrupt file like a missing one so the next save
  rebuilds it. Real I/O errors (permissions, disk) still abort.
- The static website (`site/`) is generated from the markdown files plus a
  filesystem metrics snapshot: regenerate it after data changes (`sitegen` or
  the `run` pipeline); it rebuilds from scratch so stale pages disappear.
  Stats measures sizes before the old site is removed. The data-directory sum
  includes any previous site and caches, so it can change between consecutive
  sitegen runs; total/per-channel media sizes use the same video/audio-only
  metric as the size cap. Video files are **not** copied into the site — pages
  link to `/media/` paths served by the Go server.

### Secrets & sensitive data

- **All configuration lives in `.env`** (repo root, gitignored, mode 0600).
  **Never commit `.env`, never log or print its values, never paste secrets
  into docs, code or tests.**
- `.env.example` (committed) documents every variable with defaults — keep
  the two in sync when adding variables; defaults are enforced in
  `internal/config`.
- Current sensitive keys: `TELEGRAM_TOKEN`, `TELEGRAM_CHAT_ID` (bot
  credentials), `MINIFLUX_API_KEY` (API token), `MINIFLUX_URL` (private
  instance address), and `TRUSTED_PROXIES` (real proxy CIDRs). The URL file
  (`data/urls.txt`) reveals the owner's interests — it lives in the
  gitignored data directory, not in the repo. The bot token travels in the
  Telegram API URL — never log request URLs. The Miniflux token travels only
  in `X-Auth-Token`; never log it or forward it through redirects.
- The app loads `.env` at startup (`internal/config.LoadDotEnv`, path
  overridable via `ENV_FILE`); real environment variables win. Docker
  Compose injects it via `env_file`; direct `docker run` uses
  `--env-file .env`. The Dockerfile never sees it (`.dockerignore`) —
  image builds must stay secret-free.
- **gitleaks** guards against accidents: `make secrets-scan` (also a CI step
  and part of `make all`). It scans git history — anything committed is
  scanned, so prevention via `.gitignore` is the real defense.
- Runtime data (metadata, media, the URL file) lives in the gitignored
  `data/` directory, not in the repo.
- Archive tests use a **fake yt-dlp binary** (shell script written to a temp
  dir); no test performs live YouTube downloads. Live archive runs against
  real channels need separate owner authorization.

## Definition of done

- `make all` passes: golangci-lint clean, tests green, gitleaks clean,
  build ok.
- `docker build` works; the image entrypoint/CMD are correct
  (`docker inspect`), one-shot commands run in the container, and the
  container's yt-dlp binary matches the pinned SHA256.
- Local e2e runs against a **scratch copy** of `./data` (never production):
  one-shot `archive`/`sitegen` with a fake or real yt-dlp, then serve on a
  free port and check health, `/`, `/robots.txt` and a `/media/` file
  (including a Range request). Live YouTube downloads need separate owner
  authorization.
- No sensitive values (credentials, real IPs, the owner's URL list) in any
  committed file — they belong in `.env` / `data/` only.
- This AGENT.md is updated when conventions or structure change.

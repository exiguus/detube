# detube

Personal YouTube archiver: download channels and single videos with
[yt-dlp](https://github.com/yt-dlp/yt-dlp), and watch the archive locally on
a generated static website — **without opening youtube.com again** (no ads,
no tracking, no algorithmic feed).

`detube` is a detox from YouTube: you decide what gets archived (a file of
URLs), detube downloads it, and the browser plays it from your own server.

See [AGENT.md](AGENT.md) for the working agreement (conventions, domain
rules) and [PLAYBOOK.md](PLAYBOOK.md) for the mission and decision log.

## How it works

```text
urls.txt (you edit)        archive (cron or manual)          sitegen        serve
channel URLs        →      yt-dlp downloads newest    →      static HTML   HTTP server:
video/playlist URLs →      videos + metadata markdown →      pages + images site at /
                                                                             media at /media/
```

- **Channels**: add a channel URL to `urls.txt`; every archive run downloads
  the channel's newest videos (default window: 10, `DETUBE_MAX_VIDEOS`) and
  refreshes the channel's name, description and avatar from the yt-dlp
  listing. Already archived videos are skipped via yt-dlp's download archive,
  so runs are idempotent and the archive grows over time. Videos shorter than
  10 minutes are skipped (`DETUBE_MIN_DURATION_SECONDS`).
- **Retention**: `DETUBE_MAX_KEEP_PER_CHANNEL` caps how many videos are kept
  per channel (default: off); the oldest are deleted automatically, and their
  IDs stay in the download archive so they are never re-downloaded.
- **Size cap**: `DETUBE_MAX_TOTAL_SIZE_GB` (default 100 GiB) bounds the total
  downloaded media; above the cap a warning is logged and sent via Telegram
  when configured.
- **Other section**: add a single video or playlist URL to the same file;
  it is downloaded into the "other" section (playlists download fully).
- **Miniflux import**: `detube import` reads feed subscriptions through the
  Miniflux API and adds at most 10 previously unlisted YouTube URLs to the same
  URL file. Existing URLs are deduplicated before the cap; remaining new URLs
  are deferred to the next import. It only edits `urls.txt` and never starts
  downloads itself.
- **Website**: the landing page shows up to 6 newest channel videos above all
  channels (avatars, video counts and media sizes). Videos are interleaved
  round-robin in channel-list order, so one channel cannot dominate the
  global newest list; exhausted channels are skipped. The other section follows
  with its last downloaded preview and previous downloads. Each channel gets
  a page with its avatar, newest video with inline preview player, and all
  others listed and linked, followed by the About description at the bottom.
  Video pages start with **Prev/Next**
  navigation within the same channel; labels stay visible while long titles
  are ellipsized so both links share one row. Pages include a skip link,
  labelled landmarks, meaningful image/link names, scoped table headers and
  visible keyboard focus. **Stats** (`/stats/`) shows
  current data-directory and downloaded-media usage, the total size cap and
  per-channel keep limit, the last archive run, archive totals and a
  per-channel media/video table.
- **Playback**: videos are served by the Go server at `/media/` (Range
  requests supported, so seeking works) and play in the browser's HTML5
  player. The default yt-dlp configuration downloads h264/aac in mp4
  (capped at 1080p, audio at 160 kbit/s) and moves the moov atom to the
  front (faststart), so playback starts immediately and every browser can
  play the files.
- **Browser loading**: card and list images use lazy loading and asynchronous
  decoding; the channel-header avatar stays eager. Thumbnails and players
  include intrinsic `width`/`height` when available. Embedded previews use
  `preload="none"` and posters, while main video pages use
  `preload="metadata"`. Optional info.json dimensions are best-effort and are
  omitted when unavailable.
- **Gentle downloads**: everything is strictly sequential, with pauses
  between URL entries (`DETUBE_CHANNEL_DELAY_SECONDS`), a per-run channel
  cap (`DETUBE_MAX_CHANNELS_PER_RUN`), sleeps between requests,
  exponential backoff on errors (including HTTP 429) and a **bandwidth
  cap of ~120 Mbit/s** (`--limit-rate 15M` in `yt-dlp.conf`, cheap-DSL
  class — raise or comment it out for faster links).
- **Telegram**: `detube notify` sends a daily digest of the newest
  not-yet-notified videos (`DETUBE_TELEGRAM_NEWEST`, default 3) — per video
  the title, channel and duration plus the URL of its static page on a
  second line. `WEB_BASE_URL` must be reachable from the devices reading
  the digest (e.g. your domain or LAN IP, not localhost). The archive size
  warning uses the same bot.

## Setup

```bash
cp .env.example .env   # adjust values if needed (defaults work locally)
make build             # local binary in bin/detube
```

Local runs need [yt-dlp](https://github.com/yt-dlp/yt-dlp),
[ffmpeg](https://ffmpeg.org/) (merges the separate video and audio streams
of the default format selection) and a **JavaScript runtime** — yt-dlp
2026+ requires one (deno or node) to solve YouTube's extraction challenges;
without it downloads fail with HTTP 403. The default `yt-dlp.conf` enables
node in addition to the default deno and fetches the EJS challenge solver
on first use (cached in `<data>/.cache`). The Docker image contains ffmpeg
and a pinned deno.

Then add URLs to `data/urls.txt` (created on first archive run together
with a default `data/yt-dlp.conf` you can edit to change download
behavior):

```text
# channels
https://www.youtube.com/@somechannel
https://www.youtube.com/channel/UCxxxxxxxx

# single videos and playlists ("other" section)
https://www.youtube.com/watch?v=xxxxxxxxxxx
https://www.youtube.com/playlist?list=PLxxxxxxxx
```

Lines starting with `#` are comments. Channel URLs are recognized by their
shape (`/@handle`, `/channel/<id>`, `/c/<name>`, `/user/<name>`); everything
else is treated as a single video or playlist. Channel URLs without an
explicit tab are normalized to the channel's `/videos` tab (newest first).

### Miniflux import

Set `MINIFLUX_URL` to the Miniflux base URL (without `/v1`) and
`MINIFLUX_API_KEY` to an API key from **Settings > API Keys** in `.env`, then
run:

```bash
./bin/detube import       # add up to 10 new YouTube URLs
./bin/detube run          # optionally archive them afterwards
```

The importer reads `GET /v1/feeds` with the `X-Auth-Token` header. It prefers
each feed's `site_url`, falls back to `feed_url`, and converts YouTube
`videos.xml` feed URLs to their channel, user or playlist page. Non-YouTube and
unusable feeds are skipped. One usable URL is considered per feed; duplicates
already in `urls.txt` or in the same response do not consume the 10-URL cap.
The file is updated atomically only when something is added, and a missing file
is created. New URLs are normalized to HTTPS and canonical YouTube hosts;
handle case and common tracking parameters are normalized for deduplication.
Watch, youtu.be and shorts URLs with the same video ID and playlist context also
count as duplicates. Playlist IDs are preserved, while playlist-page start times
are removed. Playlist pages and video+playlist URLs remain distinct because
their archive behavior can differ. Import does not invoke yt-dlp; run `archive`
or `run` separately when you want
to download the newly listed URLs.

Use HTTPS for `MINIFLUX_URL` on untrusted networks: plain HTTP sends the API
key in cleartext. `make import` and `scripts/miniflux-import.sh` use the same
`flock` lock as the optional cron job. Do not run independent direct imports
concurrently: atomic replacement prevents corrupt files but does not serialize
two read-modify-write import processes.

## Commands

```bash
./bin/detube serve     # HTTP server: site at /, media at /media/ (default)
./bin/detube archive   # download new videos, prune over-limit channels,
                       # check the total size cap, update metadata
./bin/detube sitegen   # regenerate the static website from the metadata
./bin/detube run       # pipeline: archive -> sitegen
./bin/detube notify    # Telegram digest of the newest not-yet-notified videos
./bin/detube import    # add up to 10 new YouTube URLs from Miniflux feeds
./bin/detube help      # usage
```

After every command, `status.md` in the data directory records the outcome
(command, timestamps, ok/error) so failed cron runs stay visible. `archive`
and `run` also write `archive-status.md` with the last archive report,
including startup validation failures. Sitegen, notify and import leave that
file untouched, so Stats always describes the last archive run; a `run`
pipeline renders the report it just produced.

## Docker

```bash
make data-dir        # create ./data (bind-mounted to /data in the container)
make docker-build    # image detube:local (includes yt-dlp + ffmpeg)
make docker-run      # docker compose up --build — website on $PORT from .env
```

One-shot jobs (what the cron scripts run):

```bash
docker compose run --rm --no-deps detube run      # archive + sitegen
docker compose run --rm --no-deps detube archive  # downloads only
docker compose run --rm --no-deps detube sitegen  # site rebuild only
docker compose run --rm --no-deps detube notify    # Telegram digest
make import                                       # flock'd Miniflux URL import
```

## Host cron

Copy `scripts/crontab.example` into your crontab (`crontab -e`) and adjust
the paths. Three independent jobs are provided:

```text
0 */6 * * *   .../scripts/archive-update.sh   # download new videos + rebuild site
0 4 * * *     .../scripts/site-rebuild.sh     # rebuild site only
0 18 * * *    .../scripts/daily-notify.sh     # Telegram digest of newest videos
```

The scripts use `flock` so overlapping runs never happen. The digest only
contains videos that were not notified before — days without new uploads
send nothing. `scripts/miniflux-import.sh` is an optional, commented cron
example scheduled daily at 22:00: each run imports at most 10 new URLs and
leaves downloading to the regular archive job.

## Configuration

All configuration lives in `.env` (gitignored, never commit). See
`.env.example` for the full reference. The important keys:

| Key | Default | Meaning |
|---|---|---|
| `DETUBE_DATA_DIR` | `./data` | data directory (`/data` in Docker) |
| `DETUBE_URL_FILE` | `<data>/urls.txt` | URL list file |
| `DETUBE_MAX_VIDEOS` | `10` | newest videos per channel per run (hard cap 100) |
| `DETUBE_MIN_DURATION_SECONDS` | `600` | minimum video length; shorter videos are skipped (0 = off) |
| `DETUBE_MAX_KEEP_PER_CHANNEL` | `0` | max videos kept per channel, oldest deleted (0 = off) |
| `DETUBE_MAX_CHANNELS_PER_RUN` | `10` | max channel URLs processed per run (0 = unlimited) |
| `DETUBE_CHANNEL_DELAY_SECONDS` | `10` | pause between URL entries (0 = off) |
| `DETUBE_MAX_TOTAL_SIZE_GB` | `100` | total media size cap in GiB, Telegram warning above (0 = off) |
| `DETUBE_YTDLP` | `yt-dlp` | yt-dlp binary name or path |
| `MINIFLUX_URL` / `MINIFLUX_API_KEY` | — | Miniflux base URL and API token for `import` (max 10 new URLs per run) |
| `TELEGRAM_TOKEN` / `TELEGRAM_CHAT_ID` | — | Telegram bot credentials (digest + size warning) |
| `DETUBE_TELEGRAM_NEWEST` | `3` | newest videos per daily digest |
| `PORT` | `8080` | HTTP port |
| `WEB_BASE_URL` | `http://localhost:8080` | public base URL (OpenGraph tags, digest links — reachable from your devices) |

Download behavior (format, subtitles, rate limits, cookies) is configured in
`<data>/yt-dlp.conf`, which detube writes on first run (modeled after the
sensible defaults of
[rebane2001/sensible-yt-dlp-archive-scripts](https://github.com/rebane2001/sensible-yt-dlp-archive-scripts))
and passes it to yt-dlp via `--config-locations` together with
`--ignore-config`, so no other yt-dlp config files (user or system) are
loaded. Edit it to change anything; the archiver itself always enforces
`--write-info-json`,
`--write-thumbnail`, the download archive file and the output templates.

## Data layout

```text
data/
  urls.txt                     your URL list (channels + videos/playlists)
  yt-dlp.conf                  yt-dlp configuration (edit to tune downloads)
  archive.txt                  yt-dlp download archive (downloaded video IDs)
  status.md                    outcome of the last command
  archive-status.md            outcome + counters of the last archive run
  notify-state.md              already-notified video IDs + last size warning
  .cache/                      yt-dlp cache (incl. the EJS challenge solver)
  channels/<channel_id>.md     channel name, description, avatar and counts
  videos/<video_id>.md         video metadata, body = description
  media/channels/<id>/<vid>.*  channel videos, thumbnails, info.json, subs
  media/channels/<id>/avatar.* channel avatar source image
  media/other/<vid>.*          other-section videos
  site/                        generated static website (thumbs/, avatars/)
  corrupt/                     quarantined unparseable markdown files
```

Stats takes its size snapshot at the start of sitegen, before the old `site/`
is removed. **Data directory** is the logical sum of all file sizes present
then (including any previous site and caches), not allocated disk blocks.
**Downloaded media** and the per-channel sizes count video/audio files only,
using exactly the same metric as `DETUBE_MAX_TOTAL_SIZE_GB`; thumbnails,
subtitles, metadata and avatars are excluded.

Removing a URL from `urls.txt` stops updating it but keeps the archived
videos and pages. Deleting a media file is repaired automatically: the next
archive run re-queues the video (its ID is removed from `archive.txt`) and
downloads it again. Videos pruned by the per-channel keep limit are the
exception: their IDs stay in `archive.txt` on purpose, so they are never
downloaded again.

## HTTP endpoints

- `GET /` — the generated static website (placeholder until the first
  `sitegen` run).
- `GET /stats/` — archive usage, limits, last-run and channel stats.
- `GET /media/...` — the archived media files (video seeking supported).
- `GET /healthz`, `GET /health` — liveness/readiness probes.
- `GET /api/v1/status` — service status, rate limited.

The generated pages carry `noindex, nofollow, noarchive` meta tags and the
site ships a `robots.txt` forbidding all crawlers: the archive is private.

## Test & lint

```bash
make test         # go test ./... -v
make lint         # golangci-lint (strict config in .golangci.yml)
make fuzz         # briefly fuzz the URL classifier and parsers
make secrets-scan # gitleaks: scan git history for leaked secrets
make all          # lint + test + secrets-scan + build
```

The sitegen golden test compares the whole generated site byte-for-byte
against `internal/sitegen/testdata/golden/` — after an intentional template,
CSS or fixture change, regenerate with
`GOLDEN_UPDATE=1 go test ./internal/sitegen/ -run TestGoldenSite`.

The accessibility markup is not a complete WCAG or caption audit. The current
archive has no subtitle files, so caption accessibility still needs manual
review.

Archive runs are tested against a fake yt-dlp binary (no network); live
YouTube downloads are not part of the test suite.

## Roadmap

- **Miniflux entry automation**: new items in a Miniflux feed could trigger an
  archive update automatically. Subscription import is already available via
  `detube import`; automatic entry-triggered runs are deliberately not built
  yet.

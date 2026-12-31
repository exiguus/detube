# PLAYBOOK.md — detube mission and decision log

Running log of the mission and the decisions behind detube. Newest entries
first. The working agreement lives in [AGENT.md](AGENT.md), user docs in
[README.md](README.md).

## Mission

detube is a **personal YouTube archiver with a privacy goal**: archive the
channels and videos their owner cares about, and watch them locally on a
generated static website — without opening youtube.com again. No ads, no
tracking, no recommendations, no account. The owner decides what gets
archived by editing one file; detube downloads it with yt-dlp and serves it
from their own server.

## 2026-12-31 — Miniflux feed import (task round, 6/6)

`detube import` now reads Miniflux `GET /v1/feeds` using the owner-provided
`MINIFLUX_URL` and `MINIFLUX_API_KEY` settings. The API key travels only in
`X-Auth-Token`; redirects are refused and connection-error details (URL,
hostname, IP and port) are suppressed. One usable YouTube URL is considered per feed, preferring
`site_url` and falling back to `feed_url`, with YouTube `videos.xml` endpoints
converted to channel, user or playlist pages.

Each import adds at most **10 new URLs**. Canonical deduplication happens before
the cap and covers host/scheme/handle variants, channel root versus `/videos`,
known tracking parameters, and watch/youtu.be/shorts forms with the same video
ID and playlist context. Playlist IDs are preserved, playlist-page start times
are removed, and playlist pages remain distinct from video+playlist requests.
Deferred URLs remain eligible for the next run. Existing content is preserved,
new URLs are cleaned and written atomically, and no-op imports do not rewrite
the file. Import never invokes yt-dlp, archive or sitegen and
leaves `archive-status.md` untouched.

`make import` and the new `scripts/miniflux-import.sh` share the optional daily
22:00 cron job's `flock` lock. The docs call out cleartext HTTP token risk and the need to
avoid independent concurrent direct imports. Automatic entry-triggered archive
runs remain roadmap work.

Verification passed with `make all`, fake-Miniflux HTTP/CLI tests covering
authentication, redirects, sanitized errors, feed conversion, canonical
deduplication and a 10+2 repeat-import sequence, plus `bash -n` for the wrapper.
An independent read-only review found no regressions; its canonicalization,
playlist-context and error-sanitizing findings were addressed and retested. The
final local Docker image rebuild passed, as did offline entrypoint/CMD, help and
import-validation checks. No live Miniflux or YouTube request was made, and the
real `.env` and data directory were not changed.

## 2026-12-31 — Channel About placement (owner review)

The channel About description now renders at the bottom of the content, after
the complete All videos list. The channel header, latest-video player, list,
and safe markdown rendering are unchanged. `TestChannelAboutFollowsVideoList`
locks the order from Latest video through the final list entry to About and its
body.

Goldens were regenerated and `make all` passes. Both current channel pages and
one served channel page passed the same order inspection, with HTTP 200 for the
served page. Verification used existing Go tooling and curl only; no packages
were installed and no live archive was run.

## 2026-12-31 — Browser loading optimization (task round, 5/6)

Card and list images now use lazy loading and asynchronous decoding, while the
channel-header avatar remains explicitly eager. Generated thumbnails and video
players receive intrinsic `width`/`height` attributes when dimensions are
available; CSS keeps both responsive with `height: auto`. Embedded previews use
`preload="none"` and posters, while main video pages use `preload="metadata"`.

`internal/sitegen/media.go` measures the generated thumbnail and reads optional
sibling info.json dimensions through the shared yt-dlp parser. This avoids a
markdown migration and works on the existing archive immediately. Missing or
invalid optional metadata omits the attributes instead of failing sitegen.
Focused tests cover preload contexts, real thumbnail/video dimensions, posters,
and asynchronous decoding.

Verification passed with `make all`, regenerated goldens, and direct inspection
of the current site: 12 image elements and 16 player elements had the expected
loading behavior and dimensions, with 16 valid posters. Served channel-preview
and main-video checks returned HTTP 200. Verification used existing Go tooling
and curl only; no packages were installed and no live archive was run.

## 2026-12-31 — Accessibility and Prev/Next navigation (owner review)

The generated pages include a skip link, one labelled main landmark, labelled
navigation, meaningful image/link names, an accessible video name, scoped
table headers and visible keyboard focus. Video navigation now starts
immediately inside `<main>`, before the title and player. It uses **Prev/Next**
for the previous and next entries in newest-first channel order. Each link is
limited to 50% of the row, wrapping is disabled, and only the title span
ellipsizes so the direction labels remain visible.

The owner requested no lint/format installation. The temporary npm/Node
tooling was removed; final verification uses the existing Go tooling and
direct current-site inspection only. `make all` passes, the golden site was
regenerated, and all 14 current video pages passed the navigation/CSS
inspection. Health, landing, Stats, stylesheet and a served video page returned
HTTP 200. No live archive was run. These checks are not a complete WCAG or
caption audit; the current archive has no subtitle files.

## 2026-12-31 — Stats, landing order and video navigation (task round, 3/6)

The landing page now shows at most **6 newest channel videos above the
channels**, interleaved round-robin in channel-list order instead of using one
global newest sort. Exhausted channels are skipped, and Other-section videos
stay only in their own section. Channel rows include media size and video
count. The former `/other/` page was
replaced by `/stats/`; the other-section last-downloaded preview and previous
list moved to the landing page. At this stage, video pages linked to their
neighbors in the same newest-first order as the channel page. Other-section
videos never participate in channel navigation or counts.

`archive-status.md` now persists the last archive report separately from
`status.md`, including startup validation failures. Sitegen and notify cannot
erase it, and the `run` pipeline saves the report before generating Stats.
The Stats page leads with current usage and limits, then shows the last run
and per-channel media/video counts. It deliberately shows two size metrics:
the logical data-directory file-size sum and the cap-compatible video/audio
media sum. Both are snapshotted before the old `site/` is removed, so the
reported data size includes any previous build and never depends on the page
currently being written. Per-channel limits remain the existing video keep
limit; no new per-channel GiB cap was added.

Filesystem measurement is shared through `internal/storage`, keeping the
Telegram size cap and website on identical media semantics. Human-readable
byte formatting moved unchanged to `internal/humanize` for both Telegram and
the website. Tests cover report persistence, validation failures, size
metrics, the 6-video cap, round-robin channel mixing and section order, Stats
content, and navigation boundaries; golden fixtures include nonzero media sizes
and an archive report.

Verification passed with `make all`, an isolated real-binary pipeline run
twice (4 new videos, then 0 new with no duplicate archive entries), HTTP
checks for the new pages and 206 media Range responses, and a fresh Docker
build/compose review. The real-data sitegen produced 6 landing cards from 14
videos, alternating between the two channels three times each, with correct
6.5 GiB/100 GiB media statistics. No live archive was run:
the real-data Stats page intentionally reports that no archive run has been
recorded yet. Canonical `/` and `/stats/` links avoid the file server's
`index.html` redirect, and singular/disabled limit labels are covered by
regression tests.

## 2026-12-31 — Channel profiles on the website (task round, 2/6)

A metadata-only live probe verified that flat channel listings include the
channel `description` and a `thumbnails` array. That array mixes wide channel
banners with square avatars, so the parser now selects an avatar explicitly:
the smallest square image at least 256px wide wins, with the uncropped avatar
as fallback; banners are never selected. Channel frontmatter gains
`description`, `avatar_url` and `avatar_file`.

Avatar downloads are bounded (30s timeout, 8 MiB cap), validated from the
actual image bytes rather than trusting the response header, written
atomically, and skipped when the URL and local file are unchanged. Failures
are logged but never fail the archive run. No URL is recorded unless its file
was archived, and an earlier avatar is preserved. Replacement cleanup only
touches files named `avatar.*` in the same channel directory.
Sitegen converts avatars to WebP (max 256px) into `site/avatars/`; landing
rows and channel headers show them, and channel pages safe-render the full
description with linkified URLs. Existing channels gain this information on
their next successful archive run.

Verification covered two isolated archive → sitegen → serve pipelines and a
real yt3.googleusercontent.com fetch: a 900×900 JPEG (57 KiB) became a
256×256 WebP (4.7 KiB). Unchanged avatars were not re-fetched, banners and
uncropped decoys were not requested, raw HTML was omitted from descriptions,
and media Range requests still returned 206.

The broad `data/` gitignore rule also hid `internal/sitegen/testdata/data`,
including the golden test's required inputs. A narrow exception now tracks
those source fixtures (and the new avatar fixture) while runtime `data/`
remains ignored.

Repeated stress runs exposed transient `ETXTBSY` errors when executing
just-written fake yt-dlp scripts under `/tmp`. The archiver test helper now
warms up each script and retries only that execution error; production runner
code is unchanged and 30 consecutive archiver-package runs pass.

## 2026-12-31 — Bandwidth limit default (task round, 1/6)

`--limit-rate 15M` (~120 Mbit/s, cheap-DSL class) is now an active default
in `DefaultConf` — downloads stay gentle on the connection and leave room
for other traffic. It lives in the conf (not the runner) per the
"download behavior is user-editable" convention; raise or comment it out
for faster links. `TestDefaultConf` locks this and all other conf defaults.
Existing `data/yt-dlp.conf` files keep their content — delete the file to
regenerate it with new defaults.

The runner also passes `--ignore-config` before `--config-locations`: probes
showed yt-dlp loads user (`~/.config/yt-dlp/config`), system
(`/etc/yt-dlp.conf`) and cwd config files *in addition* to the files given
via `--config-locations` — this machine has an `/etc/yt-dlp.conf` (all
comments today), and any active line there or in a user config could
silently override the archive's settings or break runs. Verified end to end
with a poisoned `$HOME/.config/yt-dlp/config` (unknown option + foreign
`--limit-rate 99M`): the old invocation failed with "no such option"
(`failed_urls=1`), while the new one ignores the foreign config, still
applies `<data>/yt-dlp.conf` (15M cap measured at 14.7–14.97 MiB/s) and
archives successfully (`videos_new=1`, `failed_urls=0`).

## 2026-12-31 — Gentleness, quality, retention, size cap, Telegram

Second feature round, driven by daily use:

- **Gentle by construction**: downloads stay strictly sequential; a
  configurable pause sits between URL entries (`DETUBE_CHANNEL_DELAY_SECONDS`,
  default 10) and a per-run channel cap defers further channels
  (`DETUBE_MAX_CHANNELS_PER_RUN`, default 10). The conf gains explicit
  sleeps before each download and exponential retry backoff
  (`--retry-sleep exp=2:20`); HTTP 429 is retried by yt-dlp by default.
- **Minimum duration is structural**: `--match-filter "duration > N &
  !is_live"` (default N=600) is passed on the command line for downloads
  only, not in the conf — multiple `--match-filter` flags OR together,
  which would silently weaken the filter, and flat listings carry no
  reliable duration.
- **Size/quality format**: h264+aac in mp4, video capped at 1080p, audio at
  160 kbit/s, faststart on merged files (`Merger+ffmpeg_o:-movflags
  +faststart`) so browsers start playback immediately. No re-encoding with
  ffmpeg: selecting the right source format avoids generation loss and CPU
  time; the conf documents how to lower the cap (720p ≈ half the size).
- **Retention is opt-in**: `DETUBE_MAX_KEEP_PER_CHANNEL` (default 0 = off)
  deletes the oldest videos beyond the limit after each run — media files
  and metadata, while the IDs **stay** in `archive.txt` so they are never
  re-downloaded and the self-heal cannot re-queue them (metadata gone).
  This supersedes the earlier "never deletes" default; the top-N window
  semantics are unchanged.
- **Size cap with warning**: `DETUBE_MAX_TOTAL_SIZE_GB` (default 100 GiB)
  is checked after every archive/run; above it, a warning is logged and
  sent via Telegram at most once per 24 h. Send failures never fail the
  run (observability must not break the work).
- **Telegram digest**: `detube notify` sends the newest not-yet-notified
  videos (default 3) with links to the local pages; sent IDs are remembered
  in `notify-state.md` (cap 500), so quiet days send nothing. Credentials
  reuse the existing `TELEGRAM_TOKEN`/`TELEGRAM_CHAT_ID` keys. Daily cron
  job: `scripts/daily-notify.sh`.
- **JS runtime requirement discovered live**: yt-dlp 2026.12.12 needs a
  JavaScript runtime plus the EJS challenge solver for YouTube — without
  them, downloads fail with HTTP 403 (found during the first live e2e).
  The default conf now enables node (`--js-runtimes node`, skipped silently
  when absent) and fetches the solver (`--remote-components ejs:github`,
  cached in `<data>/.cache`); the Docker image ships pinned deno v2.9.10.
- **Playlist metafiles are not videos** (live e2e catch): yt-dlp writes
  channel-level info.json/thumbnail files into the media dir, which the
  scanner mistook for videos. Fixed with `--no-write-playlist-metafiles`
  on every invocation plus a defensive `_type != video` skip in the
  scanner; the fake yt-dlp in tests now mimics the real behavior so the
  regression is covered.
- **Digest format after owner feedback**: each video gets title + channel +
  duration and the **bare URL of its static page on a second line** (clients
  auto-link bare URLs; hyperlinked titles were invisible in plain-text
  copies and pointed at localhost, which is unreachable from phones).
  `WEB_BASE_URL` is set to the owner's domain. Size warnings render human
  units (B/KiB/MiB/GiB) instead of scientific notation ("1e-07 GiB").

## 2026-12-31 — Project bootstrap: replace the imported boilerplate

The repository started as a copy of a **complete Go application boilerplate**
(CLI dispatch, dotenv config, markdown+frontmatter storage, static site
generator, HTTP server, Docker/compose, host cron scripts, strict lint/CI)
from a different project. Decision: **replace the foreign domain logic
entirely** and rebuild the repo as detube, reusing the infrastructure
patterns (config/dotenv, CLI dispatch, storage core with atomic writes and
corrupt quarantine, static serving, rate limiting, sitegen patterns,
Dockerfile/compose shape, cron script shape, lint/CI setup). The untouched
boilerplate is preserved in git history (commit `3477f5e`).

Removed: the foreign project's domain packages (crawling, matching,
profiles, maps, notifications, text processing + dictionaries), its command
line tools, vendored JavaScript, docs and env keys. Kept as-is: ratelimit,
dotenv loader, trusted-proxies parsing, client-IP extraction.

## 2026-12-31 — Name: detube

Candidate names were collected against the mission ("your own private video
shelf — never open youtube.com again"): offtube, trove, attic, cocoon,
videotheca, detube, matinee, rewind. **detube** won: the detox pun says
what the owner gains, it is short, and it works cleanly as module
(`github.com/exiguus/detube`), binary (`detube`) and env prefix
(`DETUBE_*`). Former name: `yt-dl-arch` (described the mechanism, not the
mission).

## 2026-12-31 — URL submission is file-based only

Decision: **one URL file** (`<data>/urls.txt`) feeds both sections; there is
**no HTTP write endpoint** and no CLI `add` command. Channel URLs and
single video/playlist URLs live in the same file, classified by URL shape
(youtube.com `@handle`/`/channel/`/`/c/`/`/user/` → channel; everything
else → other). Rationale: the file is the interface, editable on the host,
versionable, and trivially scriptable; a write API would add auth and
attack surface to a private tool. Miniflux integration (roadmap) will feed
channel URLs into the same mechanism.

## 2026-12-31 — "Max last videos" means a top-N window, not retention

`DETUBE_MAX_VIDEOS` (default 10, hard cap 100) bounds the **newest videos
considered per channel and archive run** (yt-dlp `--playlist-end N` on the
channel's `/videos` tab, which lists newest first). The archive **grows over
time**; detube never deletes videos. Rationale: matches the reference
script behavior (rebane2001/sensible-yt-dlp-archive-scripts keeps a
download archive and grows), matches "a channel page with all videos", and
avoids destructive pruning. Retention pruning (keep only the newest N) is a
possible future option, not the default.

## 2026-12-31 — yt-dlp invocation and configuration split

Structural arguments are passed on the command line and override the config
file: `--config-locations <data>/yt-dlp.conf`, `--download-archive
<data>/archive.txt`, `--write-info-json`, `--write-thumbnail`, the output
templates (`media/channels/%(channel_id)s/%(id)s.%(ext)s`,
`media/other/%(id)s.%(ext)s`) and `--playlist-end`. Everything else
(format, subtitles, sleep, match filters, cookies) lives in the
user-editable `<data>/yt-dlp.conf`, written on first run from
`ytdlp.DefaultConf` — modeled after the reference repo's yt-dlp.conf
(sleep-requests 1.5, ignore-errors, write-subs, `!is_live`, mp4-preferring
format + merge-output-format mp4). Rationale: the reference workflow ("open
the conf, read it, change what you wish") is preserved, while the arguments
the archiver depends on cannot be accidentally disabled.

Field names for the JSON parsers were verified against real yt-dlp
2026.12.12 output with two metadata-only probes (flat-playlist listing of a
channel `/videos` tab, single-video `--skip-download --dump-single-json`);
no videos were downloaded. Notable findings: a bare channel URL lists the
channel's **tabs**, not videos — channel URLs must be normalized to the
`/videos` tab; the default format selection yields **webm**, so the
mp4-preferring format in the default conf is required for browser
playback; thumbnails are now served as **webp**.

## 2026-12-31 — Archive semantics

- **First archive wins**: a video has exactly one section (channel or
  other); section and download timestamp are preserved on metadata upserts.
  Posting an already archived video URL is a no-op (download archive hit).
- **Channel pages/counts only include channel-section videos**; the other
  section never leaks into channel pages.
- **Self-heal**: metadata videos with missing media files are re-queued by
  removing their IDs from `archive.txt` before the run.
- **Error philosophy**: per-URL failures are logged and counted, the run
  continues; only systemic failures abort. `status.md` records every
  command outcome.
- **Removing a URL stops updates but keeps the archive.**

## 2026-12-31 — Site and serving

- Landing page: all channels with avatars + the 5 newest videos (by upload date).
- Channel page: avatar, safe-rendered description, newest video with inline
  `<video>` preview, all other channel-section videos listed and linked.
- Video page: player + metadata + description (goldmark safe mode).
- Other page: last downloaded video (by download timestamp) as preview +
  all previously downloaded videos listed.
- Videos are **not copied into the site**: the Go server serves `/media/`
  from the data directory (Range requests for seeking; explicit
  Content-Type table because slim images may lack `/etc/mime.types`).
  Thumbnails are converted to WebP (max 640px) into `site/thumbs/` and
  channel avatars to WebP (max 256px) into `site/avatars/`; sources are never
  modified by sitegen.
- All links are site-absolute; the site is served from the server root.
  Every page carries `noindex, nofollow, noarchive`; `robots.txt` forbids
  all crawlers — the archive is private.
- Server deliberately has **no WriteTimeout** (video streaming must not be
  cut off).

## Roadmap (not built yet)

- **Miniflux entry automation**: new items in a Miniflux feed could trigger an
  archive update automatically. Feed-subscription import is implemented via
  `detube import`; automatic entry-triggered runs are deliberately not built
  yet.

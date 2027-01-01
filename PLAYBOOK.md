# PLAYBOOK.md — detube decisions

Short current decisions; older history remains in git. See [AGENT.md](AGENT.md)
for conventions and [README.md](README.md) for usage.

## Mission

Archive explicitly selected YouTube channels and videos, then watch them from
a private static website without ads, tracking, accounts, or recommendations.

## Current decisions

- One editable `urls.txt` is the only submission interface.
- yt-dlp runs sequentially with delays, retries, and a bandwidth cap.
- The download archive makes runs idempotent; playlists continue over runs.
- The channel cap rotates with a duplicate-aware atomic cursor.
- First archive wins; retention is opt-in and pruned IDs stay archived.
- Missing media is healed; partial downloads are never marked playable.
- Metadata uses markdown/YAML and atomic writes; corrupt files are quarantined.
- Sitegen uses an atomic directory swap; media stays outside the generated site.
- Miniflux import is bounded, deduplicated, and simulate-only. Playlists with
  deterministic channel-encoding IDs (UU, UULF, UUSH, UULV, UUMO) resolve
  instantly; others need a verified single-channel yt-dlp lookup. Cached mappings
  in `.cache/miniflux-playlists.json` never expire; delete the file to re-resolve.
- Telegram sends only new digest items; size warnings are best effort.
- Cron wrappers share one lock; direct jobs must not overlap.
- Cron logs redirect plainly to `/var/log/detube-*.log`.
- GHCR publishing uses the reusable build workflow.
- Docs and comments stay concise; non-obvious invariants belong in AGENT.md.

## Verification

`make all` is the required gate: lint, tests, race, scripts, coverage, gitleaks,
and build. Benchmarks and fuzz targets supplement it. Docker e2e uses scratch
data and fake services unless live access is explicitly authorized.

## Roadmap

New Miniflux entries could trigger archive runs automatically. This is not
implemented; `detube import` only updates `urls.txt`.

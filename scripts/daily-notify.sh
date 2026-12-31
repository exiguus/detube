#!/usr/bin/env bash
# Daily notify: send the newest not-yet-notified videos via Telegram
# (detube notify). Runs as a one-shot container; the digest only contains
# videos that were not sent before, so an empty archive sends nothing.
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

detube_lock "daily-notify"
detube_project_root

docker compose run --rm --no-deps detube notify

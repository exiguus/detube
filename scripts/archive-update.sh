#!/usr/bin/env bash
# Archive update: download new videos for all URLs in urls.txt and rebuild
# the static website (detube run = archive -> sitegen).
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

detube_lock "archive-update"
detube_project_root

docker compose run --rm --no-deps detube run

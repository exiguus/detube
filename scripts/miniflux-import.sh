#!/usr/bin/env bash
# Import up to 10 new YouTube URLs from Miniflux feeds into urls.txt. Downloads
# remain the responsibility of the regular archive-update job.
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

detube_lock "miniflux-import"
detube_project_root

docker compose run --rm --no-deps detube import

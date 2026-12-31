#!/usr/bin/env bash
# Site rebuild: regenerate the static website from the existing markdown
# metadata without downloading anything (detube sitegen).
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

detube_lock "site-rebuild"
detube_project_root

docker compose run --rm --no-deps detube sitegen

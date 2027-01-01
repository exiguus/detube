#!/usr/bin/env bash
# Unlocked manual counterpart to the cron wrappers.
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

detube_project_root
detube_compose_run "$@"

# Shared helpers for the detube host cron scripts. Source this file from
# the job scripts; do not execute it directly.
# shellcheck shell=bash

# detube_project_root changes into the compose project directory (the
# parent of the scripts directory) so docker compose finds
# docker-compose.yml and the gitignored .env file. Exits the script when the
# directory does not exist: running compose from the wrong directory would
# target the wrong project.
detube_project_root() {
    cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1
}

# detube_lock takes the named job lock non-blocking and exits 0 when
# another run already holds it, so overlapping cron jobs never run twice.
detube_lock() {
    local job_name="$1"
    exec 9>"/tmp/detube-${job_name}.lock"
    if ! flock -n 9; then
        echo "detube ${job_name}: lock held by another run; skipping" >&2
        exit 0
    fi
}

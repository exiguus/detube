# Shared cron helpers.
# shellcheck shell=bash

# Run Compose from the project root.
detube_project_root() {
    cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1
}

# Take a non-blocking shared lock; skip if held. DETUBE_LOCK_DIR is for tests.
detube_lock() {
    local lock_name="$1"
    local lock_dir="${DETUBE_LOCK_DIR:-/tmp}"
    exec 9>"${lock_dir}/detube-${lock_name}.lock"
    if ! flock -n 9; then
        echo "detube: lock '${lock_name}' held by another run; skipping" >&2
        exit 0
    fi
}

# Log lifecycle and preserve the command exit status.
detube_compose_run() {
    if [[ $# -eq 0 ]]; then
        printf 'detube: no command specified\n' >&2
        return 2
    fi
    local command="$1"
    shift
    local status
    printf 'detube: starting %s\n' "$command"
    if docker compose run --rm --no-deps detube "$command" "$@"; then
        printf 'detube: %s finished successfully\n' "$command"
    else
        status=$?
        printf 'detube: %s failed (exit %d)\n' "$command" "$status" >&2
        return "$status"
    fi
}

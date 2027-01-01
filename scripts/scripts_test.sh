#!/usr/bin/env bash
# Isolated wrapper tests using temporary paths and fake Docker.
# DETUBE_LOCK_DIR and crontab paths are redirected to temporary locations.
set -euo pipefail

scripts_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
wrappers=(archive-update.sh site-rebuild.sh daily-notify.sh miniflux-import.sh)

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

fake_bin="$tmp_dir/bin"
lock_dir="$tmp_dir/locks"
docker_log="$tmp_dir/docker.log"
lock_log="$tmp_dir/docker-lock.log"
mkdir -p "$fake_bin" "$lock_dir"
: > "$docker_log"
: > "$lock_log"

# Record arguments and lock state without running containers.
cat > "$fake_bin/docker" <<'FAKE_DOCKER'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >> "$FAKE_DOCKER_LOG"
if flock -n "$DETUBE_LOCK_DIR/detube-data.lock" -c true 2>/dev/null; then
    printf 'free\n' >> "$FAKE_DOCKER_LOCK_LOG"
else
    printf 'held\n' >> "$FAKE_DOCKER_LOCK_LOG"
fi
exit "${FAKE_DOCKER_EXIT:-0}"
FAKE_DOCKER
chmod +x "$fake_bin/docker"

export FAKE_DOCKER_LOG="$docker_log"
export FAKE_DOCKER_LOCK_LOG="$lock_log"
export DETUBE_LOCK_DIR="$lock_dir"
export PATH="$fake_bin:$PATH"

fail() {
    printf 'FAIL: %s\n' "$*" >&2
    exit 1
}

# check_invocation <script> <expected args> [lock state] [script args...]
check_invocation() {
    local script="$1"
    local expected="$2"
    shift 2
    local expected_lock="held"
    if [[ $# -gt 0 ]]; then
        expected_lock="$1"
        shift
    fi
    local command="${expected##* }"
    local actual
    local lock_state
    local output
    : > "$docker_log"
    : > "$lock_log"
    if ! output=$("$scripts_dir/$script" "$@" 2>&1); then
        fail "$script exited non-zero although the shared lock was free: $output"
    fi
    actual="$(cat "$docker_log")"
    if [[ "$actual" != "docker $expected" ]]; then
        fail "$script: expected 'docker $expected', got '$actual'"
    fi
    lock_state="$(cat "$lock_log")"
    if [[ "$lock_state" != "$expected_lock" ]]; then
        fail "$script: expected lock state $expected_lock, got $lock_state"
    fi
    if [[ "$output" != *"detube: starting ${command}"* ]]; then
        fail "$script did not log command start; output: $output"
    fi
    if [[ "$output" != *"detube: ${command} finished successfully"* ]]; then
        fail "$script did not log command success; output: $output"
    fi
    printf 'ok: %s -> docker %s (lock %s, lifecycle logged)\n' \
        "$script" "$expected" "$lock_state"
}

# Wrappers take the shared lock.
check_invocation archive-update.sh "compose run --rm --no-deps detube run"
check_invocation site-rebuild.sh "compose run --rm --no-deps detube sitegen"
check_invocation daily-notify.sh "compose run --rm --no-deps detube notify"
check_invocation miniflux-import.sh "compose run --rm --no-deps detube import"

# The manual helper stays unlocked.
check_invocation compose-run.sh "compose run --rm --no-deps detube archive" free archive

# Only the shared lock file exists.
shopt -s nullglob dotglob
lock_entries=("$lock_dir"/*)
shopt -u nullglob dotglob
if [[ ${#lock_entries[@]} -ne 1 ]]; then
    fail "expected exactly one lock file in $lock_dir, found ${#lock_entries[@]}: ${lock_entries[*]:-none}"
fi
if [[ "${lock_entries[0]}" != "$lock_dir/detube-data.lock" ]]; then
    fail "unexpected lock file: ${lock_entries[0]} (expected detube-data.lock)"
fi
printf 'ok: all wrappers share the lock %s\n' "${lock_entries[0]}"

# A held lock skips every wrapper without Docker.
exec 8>"$lock_dir/detube-data.lock"
if ! flock -n 8; then
    fail "test setup could not acquire the shared lock"
fi
for script in "${wrappers[@]}"; do
    : > "$docker_log"
    : > "$lock_log"
    if ! output=$("$scripts_dir/$script" 8>&- 2>&1); then
        fail "$script exited non-zero while the shared lock was held"
    fi
    if [[ "$output" != *"held by another run"* ]]; then
        fail "$script did not report the held lock; output: $output"
    fi
    if [[ -s "$docker_log" ]]; then
        docker_calls="$(cat "$docker_log")"
        fail "$script invoked docker while the shared lock was held: $docker_calls"
    fi
    printf 'ok: %s exits 0 without docker while the shared lock is held\n' "$script"
done
flock -u 8
exec 8>&-

# A free lock runs Docker again.
check_invocation archive-update.sh "compose run --rm --no-deps detube run"

# check_failure <script> <command> [script args...]
check_failure() {
    local script="$1"
    local command="$2"
    shift 2
    local output
    local status
    : > "$docker_log"
    : > "$lock_log"
    if output=$(FAKE_DOCKER_EXIT=42 "$scripts_dir/$script" "$@" 2>&1); then
        fail "$script unexpectedly succeeded when docker exited 42"
    else
        status=$?
    fi
    if [[ "$status" -ne 42 ]]; then
        fail "$script returned $status instead of docker's exit status 42"
    fi
    if [[ "$output" != *"detube: ${command} failed (exit 42)"* ]]; then
        fail "$script did not log the failed command; output: $output"
    fi
    if [[ "$output" == *"finished successfully"* ]]; then
        fail "$script logged success after a failure; output: $output"
    fi
    printf 'ok: %s reports failure and preserves exit status 42\n' "$script"
}

# Failure logging and exit statuses propagate.
check_failure archive-update.sh run
check_failure compose-run.sh notify notify

# Crontab paths are rewritten to temp; real /var/log is untouched.
cron_command="$(grep -E '^[0-9]' "$scripts_dir/crontab.example" | head -n 1 | cut -d' ' -f6- | \
    sed -e "s|/opt/detube/scripts/archive-update.sh|$scripts_dir/archive-update.sh|" \
        -e "s|/var/log/detube-|$tmp_dir/detube-|")"
if [[ -z "$cron_command" ]]; then
    fail "could not read the active archive command from crontab.example"
fi
mapfile -t cron_jobs < <(grep -E '^[# ]*[0-9]' "$scripts_dir/crontab.example")
if [[ ${#cron_jobs[@]} -ne 4 ]]; then
    fail "expected four active/commented cron jobs, found ${#cron_jobs[@]}"
fi
for job in "${cron_jobs[@]}"; do
    if [[ "$job" != *'>> /var/log/detube-'* || "$job" == *umask* ||
          "$job" == *install* || "$job" == *DETUBE_LOG_DIR* ]]; then
        fail "cron job is not plain /var/log redirection: $job"
    fi
done
cron_home="$tmp_dir/cron-home"
mkdir -p "$cron_home"
if ! HOME="$cron_home" bash -c "$cron_command"; then
    fail "crontab archive command failed with the fake wrapper"
fi
cron_log="$tmp_dir/detube-archive.log"
cron_output="$(cat "$cron_log")"
if [[ "$cron_output" != *'detube: starting run'* ||
      "$cron_output" != *'detube: run finished successfully'* ]]; then
    fail "crontab log lacks wrapper lifecycle output: $cron_output"
fi
printf 'ok: plain crontab command captures lifecycle output in a /var/log-style log\n'

printf 'PASS: all script tests passed\n'

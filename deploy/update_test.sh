#!/usr/bin/env bash
# Tests update.sh's decisions with stand-ins for docker, cosign, backup.sh and restore.sh. Needs Linux tools
# (flock, GNU realpath and sed). Usage: deploy/update_test.sh
set -euo pipefail
export LC_ALL=C

here=$(cd "$(dirname "$0")" && pwd)
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
failures=0

fail() {
  printf 'FAIL %s: %s\n' "$case_name" "$1" >&2
  failures=$((failures + 1))
}

expect_env() {
  local got
  got=$(grep "^$1=" "$dir/.env" | tail -n 1 | cut -d= -f2-)
  [[ $got == "$2" ]] || fail "$1 is '$got', want '$2'"
}

expect_status() {
  local got
  got=$(cat "$dir/data/updates/status.json" 2>/dev/null || true)
  [[ $got == *"\"state\":\"$1\",\"step\":\"$2\""* ]] || fail "status is '$got', want $1/$2"
}

expect_call() {
  grep -qF -- "$1" "$state/calls" || fail "no call matching '$1'"
}

expect_no_call() {
  if grep -qF -- "$1" "$state/calls"; then fail "unexpected call matching '$1'"; fi
}

# setup NAME: a fresh install running 0.2.0 with 5 migrations.
setup() {
  case_name=$1
  dir="$root/$1/install"
  state="$root/$1/state"
  mkdir -p "$dir/bin" "$dir/data/updates" "$state" "$root/$1/fakes" "$root/$1/backups"
  cp "$here/update.sh" "$dir/"
  touch "$dir/compose.yaml" "$state/calls"
  printf 'DATA_DIR=%s\nBACKUP_DIR=%s\nBACKUP_PASSPHRASE=x\nTRANSITLOOM_VERSION=0.2.0\nTRANSITLOOM_DIGEST=sha256:old\n' \
    "$dir/data" "$root/$1/backups" >"$dir/.env"
  echo 0.2.0 >"$state/running"
  echo 5 >"$state/migrations"
  export STATE=$state FAIL_VERSION="" MIGRATE_ON_FAIL="" COSIGN_EXIT=0
  export PATH="$root/$1/fakes:$base_path"

  cat >"$root/$1/fakes/docker" <<'EOF'
#!/usr/bin/env bash
echo "docker $*" >>"$STATE/calls"
case "$*" in
  "pull -q "*) exit 0 ;;
  "image inspect "*) echo "ghcr.io/transitloom/transitloom@sha256:$(printf 'a%.0s' {1..64})" ;;
  "compose exec -T postgres "*) cat "$STATE/migrations" ;;
  "compose exec -T api transitloom version") cat "$STATE/running" ;;
  "compose up -d --wait --wait-timeout 600 api")
    v=$(grep '^TRANSITLOOM_VERSION=' .env | tail -n 1 | cut -d= -f2)
    if [[ $v == "$FAIL_VERSION" ]]; then
      if [[ -n $MIGRATE_ON_FAIL ]]; then echo 6 >"$STATE/migrations"; fi
      exit 1
    fi
    echo "$v" >"$STATE/running" ;;
  *) echo "unexpected docker call: $*" >&2; exit 1 ;;
esac
EOF
  # Root drops to the app's user with setpriv; the test runs the command as is.
  cat >"$root/$1/fakes/setpriv" <<'EOF'
#!/usr/bin/env bash
while [[ $1 != -- ]]; do shift; done
shift
exec "$@"
EOF
  cat >"$dir/bin/cosign-v3.1.4" <<'EOF'
#!/usr/bin/env bash
echo "cosign $*" >>"$STATE/calls"
exit "$COSIGN_EXIT"
EOF
  cat >"$dir/backup.sh" <<'EOF'
#!/usr/bin/env bash
echo backup >>"$STATE/calls"
dir=$(grep '^BACKUP_DIR=' .env | cut -d= -f2)
touch "$dir/transitloom-20261205-010000.tl.enc"
EOF
  cat >"$dir/restore.sh" <<'EOF'
#!/usr/bin/env bash
echo "restore $1 confirm=$TRANSITLOOM_RESTORE_CONFIRM" >>"$STATE/calls"
grep '^TRANSITLOOM_VERSION=' .env | cut -d= -f2 >"$STATE/running"
echo 5 >"$STATE/migrations"
EOF
  chmod +x "$root/$1/fakes/"* "$dir/"*.sh "$dir/bin/cosign-v3.1.4"
}

request() {
  printf '%s\n' "$1" >"$dir/data/updates/request"
}

run_updater() {
  "$dir/update.sh" run >/dev/null 2>&1 || true
}

base_path=$PATH

setup success
request "0.3.0 0"
run_updater
expect_status done check
expect_env TRANSITLOOM_VERSION 0.3.0
expect_env TRANSITLOOM_DIGEST "sha256:$(printf 'a%.0s' {1..64})"
expect_call backup
expect_call 'release\.yml@refs/tags/v0\.3\.0$ ghcr.io/transitloom/transitloom@sha256:'
[[ ! -e $dir/data/updates/request ]] || fail "the request was not taken"
[[ -e $dir/data/updates/updater ]] || fail "no heartbeat"

setup not_due
request "0.3.0 $(($(date +%s) + 3600))"
run_updater
[[ -e $dir/data/updates/request ]] || fail "a request for later was taken now"
[[ -e $dir/data/updates/updater ]] || fail "no heartbeat"
expect_no_call 'docker pull'

setup bad_signature
COSIGN_EXIT=1
request "0.3.0 0"
run_updater
expect_status failed verify
expect_env TRANSITLOOM_VERSION 0.2.0
expect_env TRANSITLOOM_DIGEST sha256:old
expect_no_call backup

setup fails_before_migrating
FAIL_VERSION=0.3.0
request "0.3.0 0"
run_updater
expect_status rolled_back rollback
expect_env TRANSITLOOM_VERSION 0.2.0
expect_env TRANSITLOOM_DIGEST sha256:old
expect_no_call restore
[[ $(cat "$state/running") == 0.2.0 ]] || fail "0.2.0 is not running again"

setup fails_after_migrating
FAIL_VERSION=0.3.0 MIGRATE_ON_FAIL=1
request "0.3.0 0"
run_updater
expect_status rolled_back restore
expect_env TRANSITLOOM_VERSION 0.2.0
expect_call "restore $root/fails_after_migrating/backups/transitloom-20261205-010000.tl.enc confirm=RESTORE"

setup older_version
request "0.1.0 0"
run_updater
expect_env TRANSITLOOM_VERSION 0.2.0
expect_no_call 'docker pull'

setup bad_request
request "../../etc 0"
run_updater
[[ ! -e $dir/data/updates/request ]] || fail "a bad request was left in place"
expect_no_call 'docker pull'

if ((failures)); then
  printf '%d failure(s)\n' "$failures" >&2
  exit 1
fi
printf 'update.sh: all cases passed\n'

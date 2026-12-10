#!/usr/bin/env bash
# Restores Transitloom from an encrypted backup. On a new server, run it in the directory holding compose.yaml and this script.
# Usage: ./restore.sh transitloom-YYYYMMDD-HHMMSS.tl.enc
# The passphrase comes from BACKUP_PASSPHRASE; otherwise it is asked for on the terminal.
set -euo pipefail
export LC_ALL=C

readonly CONFIRM_WORD='RESTORE'
work=""

die() {
  printf 'ERROR: %s\n' "$1" >&2
  exit 1
}

warn() {
  printf 'WARNING: %s\n' "$1" >&2
}

# When the script is piped in, answers come from /dev/tty; without a terminal nothing can be asked.
has_tty() {
  { : </dev/tty; } 2>/dev/null
}

env_value() {
  local line
  line=$(grep -E "^$1=" "${2:-.env}" | tail -n 1) || true
  line=${line#*=}
  # Dokploy writes the values in .env in double quotes.
  line=${line%\"}
  printf '%s' "${line#\"}"
}

# The plain-text dump and temporary files are removed in every case.
cleanup() {
  if [[ -n $work ]]; then rm -rf -- "$work"; fi
}

decrypt() {
  openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 -pass env:BACKUP_PASSPHRASE -in "$1"
}

# The archive's listing (a file) must hold all three parts: database dump, .env copy and DATA_DIR.
complete_listing() {
  grep -Fxq db.dump "$1" || return 1
  grep -Fxq env "$1" || return 1
  grep -q '^data/' "$1"
}

read_passphrase() {
  if [[ -n $BACKUP_PASSPHRASE ]]; then
    return
  fi
  has_tty || die "BACKUP_PASSPHRASE is not set and there is no terminal to ask for it."
  printf 'Backup passphrase: ' >&2
  IFS= read -rs BACKUP_PASSPHRASE </dev/tty || die "Could not read the passphrase."
  printf '\n' >&2
  [[ -n $BACKUP_PASSPHRASE ]] || die "The passphrase is empty."
}

confirm_restore() {
  if [[ ${TRANSITLOOM_RESTORE_CONFIRM:-} == "$CONFIRM_WORD" ]]; then
    return
  fi
  has_tty || die "No terminal to confirm on. To continue, set TRANSITLOOM_RESTORE_CONFIRM='$CONFIRM_WORD'."
  local answer
  printf 'Type exactly %s to continue: ' "$CONFIRM_WORD" >&2
  IFS= read -r answer </dev/tty || die "Could not read the confirmation."
  [[ $answer == "$CONFIRM_WORD" ]] || die "The confirmation did not match. Nothing was changed."
}

# Data is unpacked into a new directory and then swapped in: if unpacking fails, the old data stays as it was.
replace_data() {
  local target=$1 archive=$2 stamp=$3 new old
  new="$target.restore-new"
  old="$target.previous-$stamp"
  mkdir -p -- "$(dirname -- "$target")"
  rm -rf -- "$new"
  mkdir -- "$new"
  if ! decrypt "$archive" | tar -xpf - --no-same-owner -C "$new" --strip-components=1 data; then
    rm -rf -- "$new"
    die "The data directory could not be unpacked. $target is unchanged, but the database was restored, so try the backup again."
  fi
  if [[ -e $target ]]; then
    mv -- "$target" "$old" || die "Could not move the old data directory: $target"
  fi
  if ! mv -- "$new" "$target"; then
    if [[ -e $old ]]; then mv -- "$old" "$target"; fi
    die "Could not put the new data directory in place: $target"
  fi
  if [[ -e $old ]]; then
    printf 'The old data is in %s; you can delete it once the restore looks right.\n' "$old" >&2
  fi
}

main() {
  [[ $# -eq 1 ]] || die "Usage: ./restore.sh <backup-file.tl.enc>"
  # The file name is resolved before changing to the script's directory: a relative path is relative to the caller.
  local archive stamp
  archive=$(realpath -m -- "$1")
  cd "$(dirname "$0")"
  umask 077
  trap cleanup EXIT

  [[ -f $archive ]] || die "Archive not found: $archive"
  [[ -f compose.yaml ]] || die "No compose.yaml in this directory: $PWD. Download it first."
  docker compose version >/dev/null 2>&1 || die "Docker Compose v2 not found. To install it: apt-get install -y docker.io docker-compose-v2"

  BACKUP_PASSPHRASE=${BACKUP_PASSPHRASE:-}
  export BACKUP_PASSPHRASE
  read_passphrase

  # Nothing changes up to here: the archive is only read and unpacked to a temporary directory.
  work=$(mktemp -d "$PWD/.restore.XXXXXX")
  printf 'Checking the archive...\n' >&2
  local list
  list=$(decrypt "$archive" | tar -tf -) || die "The archive could not be opened. The passphrase may be wrong or the archive damaged."
  printf '%s\n' "$list" >"$work/list"
  complete_listing "$work/list" || die "This is not a Transitloom backup or it is incomplete (db.dump, env and data/ were expected)."
  printf 'Archive read: %s entries, intact.\n' "$(wc -l <"$work/list" | tr -d ' ')" >&2

  decrypt "$archive" | tar -xOf - db.dump >"$work/db.dump" || die "Could not read the database dump from the archive."
  decrypt "$archive" | tar -xOf - env >"$work/env" || die "Could not read the .env from the archive."
  docker run --rm -v "$work:/work:ro" postgres:18-alpine pg_restore --list /work/db.dump >/dev/null \
    || die "pg_restore could not read the database dump. The archive may be damaged."

  local archive_data target local_data
  archive_data=$(env_value DATA_DIR "$work/env")
  [[ $archive_data == /* ]] || die "DATA_DIR in the archive is not an absolute path: '$archive_data'."
  target=$archive_data
  if [[ -f .env ]]; then
    local_data=$(env_value DATA_DIR)
    if [[ -n $local_data && $local_data != "$archive_data" ]]; then
      warn "DATA_DIR in the local .env ($local_data) differs from the archive ($archive_data). The local value is used, as the services mount it."
    fi
    target=${local_data:-$archive_data}
    if [[ $(env_value POSTGRES_PASSWORD) != "$(env_value POSTGRES_PASSWORD "$work/env")" ]]; then
      warn "POSTGRES_PASSWORD in the local .env differs from the archive; the local .env is kept. The database user's password lives in its own volume: if the API cannot connect, compare the two."
    fi
  fi

  stamp=$(date +%Y%m%d-%H%M%S)
  printf '\nThis will CHANGE the following:\n' >&2
  printf '  - The "transitloom" database is deleted and rebuilt from the backup; its current contents are lost.\n' >&2
  local kept="$target.previous-$stamp"
  printf '  - The data directory %s is replaced from the backup. The old one is kept as %s.\n' "$target" "$kept" >&2
  printf '  - All services stop and start again. Published routes do not answer until the engines are rebuilt.\n' >&2
  confirm_restore

  if [[ ! -f .env ]]; then
    cp -- "$work/env" .env
    chmod 600 -- .env
    printf 'The .env from the archive was copied here (mode 600).\n' >&2
  fi

  printf 'Stopping the services...\n' >&2
  docker compose stop >/dev/null || die "The services could not be stopped."
  docker compose up -d --wait postgres >/dev/null || die "PostgreSQL could not be started. Log: docker compose logs postgres"

  printf 'Rebuilding the database...\n' >&2
  docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U transitloom -d postgres \
    -c 'DROP DATABASE IF EXISTS transitloom WITH (FORCE)' \
    -c 'CREATE DATABASE transitloom OWNER transitloom' >/dev/null \
    || die "The database could not be recreated."
  docker compose exec -T postgres pg_restore --no-owner --role=transitloom --exit-on-error -U transitloom -d transitloom \
    <"$work/db.dump" || die "The database could not be restored and may be incomplete; try the backup again."

  printf 'Restoring the data directory...\n' >&2
  replace_data "$target" "$archive" "$stamp"
  # The server runs as this user, not root; see the Dockerfile.
  chown -R 10001:10001 -- "$target"

  printf 'Starting the services...\n' >&2
  docker compose up -d --wait >/dev/null || die "The services could not be started. Log: docker compose logs --tail=100"

  # Engines are not in the backup: each city is rebuilt by publishing, with one line of output per city.
  local report status=0
  report=$(docker compose exec -T api transitloom republish-all 2>&1) || status=$?
  printf '%s\n' "$report"
  if (( status == 0 )); then
    printf 'Publishing finished: every city was published again (exit code 0).\n' >&2
  else
    printf 'Publishing finished, but some cities could not be published (exit code %s).\n' "$status" >&2
    grep -v ': published' <<<"$report" >&2 || true
    exit "$status"
  fi
  printf 'Restore complete.\n' >&2
}

main "$@"

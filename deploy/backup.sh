#!/usr/bin/env bash
# Puts the database, DATA_DIR and .env in one encrypted archive. Runs from the install directory; cron calls it every night.
# Usage: ./backup.sh
set -euo pipefail
export LC_ALL=C

work=""
partial=""

die() {
  printf 'ERROR: %s\n' "$1" >&2
  exit 1
}

warn() {
  printf 'WARNING: %s\n' "$1" >&2
}

# .env is not run as a shell script; only the line needed is read.
env_value() {
  local line
  line=$(grep -E "^$1=" .env | tail -n 1) || true
  line=${line#*=}
  # Dokploy writes the values in .env in double quotes.
  line=${line%\"}
  printf '%s' "${line#\"}"
}

# Half-written files and the plain-text dump are removed in every case.
cleanup() {
  if [[ -n $work ]]; then rm -rf -- "$work"; fi
  if [[ -n $partial ]]; then rm -f -- "$partial"; fi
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

# Only files named exactly like a backup are removed; the newest are kept (name order is time order).
prune() {
  local dir=$1 keep=$2 f base i
  local -a names=()
  for f in "$dir"/transitloom-*.tl.enc; do
    [[ -f $f ]] || continue
    base=${f##*/}
    [[ $base =~ ^transitloom-[0-9]{8}-[0-9]{6}\.tl\.enc$ ]] || continue
    names+=("$base")
  done
  for ((i = 0; i < ${#names[@]} - keep; i++)); do
    rm -f -- "$dir/${names[i]}"
  done
}

main() {
  cd "$(dirname "$0")"
  umask 077
  trap cleanup EXIT

  [[ -f .env ]] || die "No .env in this directory: $PWD. Run this from the install directory."
  [[ -f compose.yaml ]] || die "No compose.yaml in this directory: $PWD."

  local data backup_dir keep remote stamp name file size now
  data=$(env_value DATA_DIR)
  [[ -d $data ]] || die "DATA_DIR not found: '$data'."

  BACKUP_PASSPHRASE=$(env_value BACKUP_PASSPHRASE)
  [[ -n $BACKUP_PASSPHRASE ]] || die "BACKUP_PASSPHRASE is empty. Backups are never unencrypted; set a passphrase in .env."
  export BACKUP_PASSPHRASE

  backup_dir=$(env_value BACKUP_DIR)
  backup_dir=$(realpath -m -- "${backup_dir:-$data/../backups}")
  case "$backup_dir/" in
    "$(realpath -m -- "$data")"/*) die "BACKUP_DIR cannot be inside DATA_DIR: $backup_dir" ;;
  esac

  keep=$(env_value BACKUP_KEEP)
  keep=${keep:-14}
  [[ $keep =~ ^[1-9][0-9]*$ ]] || die "BACKUP_KEEP must be a number of at least 1: '$keep'."

  remote=$(env_value BACKUP_REMOTE)

  mkdir -p -- "$backup_dir"
  chmod 700 -- "$backup_dir"
  work=$(mktemp -d "$backup_dir/.work.XXXXXX")

  # The database goes first: the files it points to are still there after the dump.
  docker compose exec -T postgres pg_dump -Fc -U transitloom -d transitloom >"$work/db.dump" \
    || die "The database could not be dumped. Is the postgres service running? Check: docker compose ps postgres"
  cp -- .env "$work/env"

  stamp=$(date +%Y%m%d-%H%M%S)
  name="transitloom-$stamp.tl.enc"
  partial="$backup_dir/.$name.part"
  # Temporary maps and uploads are left out, and so is what an engine imported, which publishing rebuilds. A
  # release keeps its feed files, which the public feed addresses serve.
  # The data directory belongs to the container, so symlinks in it are stored as links and never followed: root
  # must not copy host files the container points at. Its entries are named data/... in the archive.
  tar -cf - -C "$work" db.dump env -C "$data" --transform='s,^\.,data,S' \
    --exclude='./maps/source.osm.pbf' --exclude='./maps/upload.zip' --exclude='./releases/*/data' \
    --exclude='./releases/*/map.osm.pbf' --exclude='./releases/*/*.log' --exclude='./releases/*/engine.lock' . \
    | openssl enc -aes-256-cbc -pbkdf2 -iter 200000 -pass env:BACKUP_PASSPHRASE -out "$partial" \
    || die "The backup could not be written."

  decrypt "$partial" | tar -tf - >"$work/list" || die "The backup could not be verified; the temporary file was removed."
  complete_listing "$work/list" || die "The backup is incomplete; the temporary file was removed."

  chmod 600 -- "$partial"
  file="$backup_dir/$name"
  mv -- "$partial" "$file"
  partial=""

  prune "$backup_dir" "$keep"

  if [[ -n $remote ]]; then
    if command -v rsync >/dev/null 2>&1; then
      rsync -a -e 'ssh -o BatchMode=yes' "$file" "$remote" \
        || die "The backup could not be copied to the remote server ($remote). The local copy is kept: $file"
    else
      scp -p -o BatchMode=yes "$file" "$remote" \
        || die "The backup could not be copied to the remote server ($remote). The local copy is kept: $file"
    fi
  else
    warn "BACKUP_REMOTE is not set. Backups are only on this server; if it is lost, so are they."
  fi

  now=$(date '+%Y-%m-%d %H:%M:%S')
  printf '%s\n' "$now" >"$backup_dir/last-success"
  # The monitor reads this file's write time to tell when the last backup was. Touched as the container's user, because
  # root must not write through a link the container may have put in its place.
  setpriv --reuid=10001 --regid=10001 --clear-groups -- touch -- "$data/last-backup" \
    || warn "Could not record the backup time in $data/last-backup; the panel may report the backup as missing."
  size=$(du -h -- "$file" | cut -f1)
  printf 'Backup taken: %s (%s)\n' "$name" "$size"
}

main "$@"

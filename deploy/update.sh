#!/usr/bin/env bash
# Moves Transitloom to a newer signed release. Runs as root from the install directory.
#   ./update.sh 0.2.0          update now, from the shell
#   ./update.sh run            what cron runs every minute: carries out the panel's request once it is due
#   ./update.sh latest         print the newest published release
#   ./update.sh verify 0.2.0   download a release, check its signature and print the image it pins
# An update downloads the image and checks that the release workflow of this repository signed it, takes a backup,
# and restarts the server on the new image. If the new version does not come up, the previous one is put back; if
# it had already changed the database, the backup is restored. Progress goes to DATA_DIR/updates/status.json,
# which the panel reads, and to update.log.
set -euo pipefail
export LC_ALL=C

readonly REPOSITORY=transitloom/transitloom
readonly APP_UID=10001
# cosign checks the signatures. Its download is pinned to these checksums.
readonly COSIGN_VERSION=v3.1.4
readonly COSIGN_SHA256_amd64=424e2c97d0b45fd7a6b608a87f090f35633f4c23ece5f092d48bba11aaf4bbfa
readonly COSIGN_SHA256_arm64=ade83b7aac62e131cacfe96d958948b2150cc9efec46a570a2649b8e27dedad2

die() {
  printf 'ERROR: %s\n' "$1" >&2
  exit 1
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

# Values written here are versions and digests, which were checked first and hold no sed specials.
set_env() {
  if grep -q "^$1=" .env; then
    sed -i "s|^$1=.*|$1=$2|" .env
  else
    printf '%s=%s\n' "$1" "$2" >>.env
  fi
}

valid_version() {
  [[ $1 =~ ^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$ ]]
}

# newer A B: A is a later release than B.
newer() {
  local -a a b
  IFS=. read -ra a <<<"$1"
  IFS=. read -ra b <<<"$2"
  local i
  for i in 0 1 2; do
    if ((a[i] != b[i])); then
      ((a[i] > b[i]))
      return
    fi
  done
  return 1
}

image_name() {
  local image
  image=$(env_value TRANSITLOOM_IMAGE)
  printf '%s' "${image:-ghcr.io/$REPOSITORY}"
}

# The server's folder belongs to the container's user, which the panel controls; root only touches it as that user.
as_app() {
  setpriv --reuid="$APP_UID" --regid="$APP_UID" --clear-groups -- "$@"
}

updates_dir() {
  printf '%s/updates' "$(env_value DATA_DIR)"
}

# write_status STATE STEP FROM TO: the panel's view of the run. Written whole and renamed into place.
write_status() {
  local dir json
  dir=$(updates_dir)
  json=$(printf '{"state":"%s","step":"%s","from":"%s","to":"%s","updatedAt":"%s"}' "$1" "$2" "$3" "$4" "$(date -u +%Y-%m-%dT%H:%M:%SZ)")
  printf '%s\n' "$json" | as_app sh -c 'mkdir -p "$1" && cat >"$1/.status.tmp" && mv -f "$1/.status.tmp" "$1/status.json"' sh "$dir" \
    || printf 'WARNING: could not write the status for the panel.\n' >&2
  printf '%s %s: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$1" "$2" >&2
}

latest_release() {
  local tag
  tag=$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/$REPOSITORY/releases/latest" \
    | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"v?([^"]*)".*/\1/') || true
  valid_version "$tag" || die "Could not find the latest release of $REPOSITORY."
  printf '%s\n' "$tag"
}

cosign_path() {
  local arch sum bin tmp
  case $(uname -m) in
    x86_64) arch=amd64 sum=$COSIGN_SHA256_amd64 ;;
    aarch64 | arm64) arch=arm64 sum=$COSIGN_SHA256_arm64 ;;
    *) die "No signature checker for this processor: $(uname -m)." ;;
  esac
  bin="$PWD/bin/cosign-$COSIGN_VERSION"
  if [[ ! -x $bin ]]; then
    mkdir -p bin
    tmp=$(mktemp "$PWD/bin/.cosign.XXXXXX")
    curl -fsSL "https://github.com/sigstore/cosign/releases/download/$COSIGN_VERSION/cosign-linux-$arch" -o "$tmp" \
      || { rm -f "$tmp"; die "Could not download the signature checker."; }
    if [[ $(sha256sum "$tmp" | cut -d' ' -f1) != "$sum" ]]; then
      rm -f "$tmp"
      die "The signature checker's download does not match its checksum."
    fi
    chmod 755 "$tmp"
    mv -f "$tmp" "$bin"
  fi
  printf '%s' "$bin"
}

# pull_release VERSION: downloads the image and prints the digest it was published under.
pull_release() {
  local image ref pinned
  image=$(image_name)
  ref="$image:$1"
  docker pull -q "$ref" >/dev/null || return 1
  pinned=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$ref" | grep -F "$image@sha256:" | head -n 1)
  [[ $pinned =~ @(sha256:[0-9a-f]{64})$ ]] || return 1
  printf '%s\n' "${BASH_REMATCH[1]}"
}

# verify_release VERSION DIGEST: the image must be signed by this repository's release workflow for that very tag.
verify_release() {
  local cosign identity
  cosign=$(cosign_path)
  identity="^https://github\\.com/(?i:${REPOSITORY//./\\.})/\\.github/workflows/release\\.yml@refs/tags/v${1//./\\.}\$"
  "$cosign" verify --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --certificate-identity-regexp "$identity" "$(image_name)@$2" >/dev/null
}

migration_count() {
  docker compose exec -T postgres psql -U transitloom -d transitloom -tAc 'SELECT count(*) FROM public.schema_migrations' | tr -d '[:space:]'
}

running_version() {
  docker compose exec -T api transitloom version 2>/dev/null | tr -d '[:space:]'
}

# The newest backup, which backup.sh has just written; the same folder rule as backup.sh.
newest_backup() {
  local data dir
  data=$(env_value DATA_DIR)
  dir=$(env_value BACKUP_DIR)
  dir=$(realpath -m -- "${dir:-$data/../backups}")
  find "$dir" -maxdepth 1 -name 'transitloom-*.tl.enc' -type f | sort | tail -n 1
}

update() {
  local target=$1 current old_digest digest backup before after
  valid_version "$target" || die "Not a release number: $target"
  exec 9>.update.lock
  flock -n 9 || die "Another update is running."

  current=$(env_value TRANSITLOOM_VERSION)
  valid_version "$current" || current=$(running_version)
  valid_version "$current" || die "The running version is not known. Set TRANSITLOOM_VERSION in .env to it."
  newer "$target" "$current" || die "$target is not newer than the running $current."
  old_digest=$(env_value TRANSITLOOM_DIGEST)

  # Up to the backup nothing changes, so a failure leaves the server as it was.
  write_status running pull "$current" "$target"
  digest=$(pull_release "$target") || { write_status failed pull "$current" "$target"; die "Could not download $target."; }
  write_status running verify "$current" "$target"
  verify_release "$target" "$digest" || { write_status failed verify "$current" "$target"; die "The signature of $target could not be verified. Nothing was changed."; }
  write_status running backup "$current" "$target"
  ./backup.sh || { write_status failed backup "$current" "$target"; die "The backup failed, so the update did not start."; }
  backup=$(newest_backup)
  before=$(migration_count) || { write_status failed backup "$current" "$target"; die "Could not read the database state."; }

  write_status running restart "$current" "$target"
  set_env TRANSITLOOM_VERSION "$target"
  set_env TRANSITLOOM_DIGEST "$digest"
  if docker compose up -d --wait --wait-timeout 600 api; then
    write_status running check "$current" "$target"
    if [[ $(running_version) == "$target" ]]; then
      write_status done check "$current" "$target"
      printf 'Updated from %s to %s.\n' "$current" "$target"
      return 0
    fi
  fi

  # The way back: the old image is still on this server. If the new version changed the database, the backup is
  # restored, because the old version cannot read what it wrote.
  write_status running rollback "$current" "$target"
  set_env TRANSITLOOM_VERSION "$current"
  set_env TRANSITLOOM_DIGEST "$old_digest"
  after=$(migration_count) || after=unknown
  if [[ $after == "$before" ]]; then
    if docker compose up -d --wait --wait-timeout 600 api; then
      write_status rolled_back rollback "$current" "$target"
      die "$target did not start correctly; $current runs again. See: docker compose logs --tail=200 api"
    fi
  else
    write_status running restore "$current" "$target"
    if [[ -n $backup ]] && TRANSITLOOM_RESTORE_CONFIRM=RESTORE BACKUP_PASSPHRASE=$(env_value BACKUP_PASSPHRASE) ./restore.sh "$backup"; then
      write_status rolled_back restore "$current" "$target"
      die "$target did not start correctly; $current and the backup taken before the update were restored."
    fi
  fi
  write_status rollback_failed rollback "$current" "$target"
  die "$target did not start correctly and $current could not be put back on its own. The backup taken before the update is $backup; see \"Backup and restore\" in the README."
}

# Called every minute. Says the updater is alive, and starts the panel's request once its time has come.
run_due() {
  local dir request line version at
  dir=$(updates_dir)
  [[ -d $(dirname "$dir") ]] || exit 0
  as_app mkdir -p "$dir"
  as_app touch "$dir/updater"
  request="$dir/request"
  [[ -f $request && ! -L $request ]] || exit 0
  line=$(as_app head -c 64 "$request") || exit 0
  read -r version at _ <<<"$line" || true
  if ! valid_version "${version:-}" || ! [[ ${at:-} =~ ^[0-9]{1,12}$ ]]; then
    as_app rm -f "$request"
    exit 0
  fi
  ((at <= $(date +%s))) || exit 0
  # The panel can cancel until here; from now on the run's status says what is happening.
  as_app rm -f "$request"
  exec >>update.log 2>&1
  update "$version"
}

main() {
  cd "$(dirname "$0")"
  umask 077
  [[ -f .env && -f compose.yaml ]] || die "Run this from the install directory, which holds .env and compose.yaml."
  case ${1:-} in
    run) run_due ;;
    latest) latest_release ;;
    verify)
      local digest
      valid_version "${2:-}" || die "Usage: ./update.sh verify <version>"
      digest=$(pull_release "$2") || die "Could not download $2."
      verify_release "$2" "$digest" || die "The signature of $2 could not be verified."
      printf '%s\n' "$digest"
      ;;
    '') die "Usage: ./update.sh <version> | run | latest | verify <version>" ;;
    *)
      [[ $(id -u) -eq 0 ]] || die "This needs root: sudo ./update.sh $1"
      update "$1" 2>&1 | tee -a update.log
      exit "${PIPESTATUS[0]}"
      ;;
  esac
}

main "$@"

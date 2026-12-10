#!/usr/bin/env bash
# Installs Transitloom on an Ubuntu server. Running it again updates it.
# Usage: curl -fsSL https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/install.sh | sudo bash
set -euo pipefail
export LC_ALL=C

# This script, compose.yaml and the maintenance scripts come from the repository's deploy folder.
BASE_URL="https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy"

die() {
  printf 'ERROR: %s\n' "$1" >&2
  exit 1
}

warn() {
  printf 'WARNING: %s\n' "$1" >&2
}

# The script is piped in, so answers come from /dev/tty. Without a terminal every question counts as "no".
has_tty() {
  { : </dev/tty; } 2>/dev/null
}

confirm() {
  has_tty || return 1
  local answer
  printf '%s [y/N] ' "$1" >&2
  read -r answer </dev/tty || return 1
  [[ $answer =~ ^(y|Y|yes|Yes|YES)$ ]]
}

check_platform() {
  if [[ $(id -u) -ne 0 ]]; then
    die "This script needs root. Run it like this: curl -fsSL $1/install.sh | sudo bash"
  fi
  [[ $(uname -s) == Linux ]] || die "This script is for Linux only."
  if ! grep -qx 'ID=ubuntu' /etc/os-release 2>/dev/null; then
    warn "This does not look like Ubuntu. The script is written for Ubuntu and may fail elsewhere."
    confirm "Continue anyway?" || die "Installation stopped."
  fi
}

check_resources() {
  local mem_kb free_kb dir=$1
  mem_kb=$(awk '/^MemTotal:/ {print $2}' /proc/meminfo)
  # The kernel keeps part of the RAM, so a 2 GB machine reports a little under 2 GiB.
  if (( mem_kb < 1900000 )); then
    warn "Less than 2 GB of memory. It may not be enough to prepare maps and engines."
    confirm "Continue anyway?" || die "Installation stopped."
  fi
  # The data directory may not exist yet, so the check uses its nearest existing parent.
  while [[ ! -e $dir ]]; do dir=$(dirname "$dir"); done
  free_kb=$(df -Pk "$dir" | awk 'NR == 2 {print $4}')
  if (( free_kb < 10 * 1024 * 1024 )); then
    warn "Less than 10 GB free on $dir. It may not be enough for maps and engine data."
    confirm "Continue anyway?" || die "Installation stopped."
  fi
}

ensure_docker() {
  if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
    return
  fi
  printf 'Docker and Docker Compose v2 were not found.\n' >&2
  confirm "Install docker.io and docker-compose-v2 with apt?" \
    || die "Required packages: docker.io and docker-compose-v2. Install them and run this again: apt-get install -y docker.io docker-compose-v2"
  apt-get update </dev/null
  DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io docker-compose-v2 </dev/null
  docker compose version >/dev/null 2>&1 || die "Docker Compose could not be installed."
}

# The server's IPv4 address on this network; the panel is first opened on it.
server_ipv4() {
  ip route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") {print $(i + 1); exit}}'
}

# Sets SITE_HOST, empty for an install that starts on its IP address. Not run in a subshell, so a refusal here stops the install.
choose_host() {
  SITE_HOST=${TRANSITLOOM_HOST:-}
  if [[ -z $SITE_HOST ]] && has_tty; then
    printf 'Enter your domain, or press Enter to bind one later from the panel: ' >&2
    read -r SITE_HOST </dev/tty || die "Could not read the address."
  fi
  [[ -z $SITE_HOST || $SITE_HOST =~ ^[A-Za-z0-9.-]+$ ]] || die "Invalid address: $SITE_HOST. Use only letters, digits, dots and hyphens."
}

# The server's time zone, or UTC: timetable validity and the nightly refresh follow it.
server_timezone() {
  local zone
  zone=${TRANSITLOOM_TZ:-$(timedatectl show -p Timezone --value 2>/dev/null || true)}
  printf '%s\n' "${zone:-UTC}"
}

# set_env FILE KEY VALUE; values are release numbers and digests, checked before.
set_env() {
  if grep -q "^$2=" "$1"; then
    sed -i "s|^$2=.*|$2=$3|" "$1"
  else
    printf '%s=%s\n' "$2" "$3" >>"$1"
  fi
}

# Rewritten on every run. The line runs as root under cron; % is escaped for cron.
install_cron() {
  local dir=$1 tmp esc
  esc=${dir//%/\\%}
  tmp=$(mktemp)
  printf 'SHELL=/bin/bash\nPATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n30 3 * * * root cd %s && ./backup.sh >>%s/backup.log 2>&1\n' "$esc" "$esc" >"$tmp"
  install -m 644 "$tmp" /etc/cron.d/transitloom-backup
  # Every minute: tells the panel the updater is there and carries out an update asked for in the panel.
  printf 'SHELL=/bin/bash\nPATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n* * * * * root %s/update.sh run\n' "$esc" >"$tmp"
  install -m 644 "$tmp" /etc/cron.d/transitloom-update
  rm -f "$tmp"
}

main() {
  local base="${TRANSITLOOM_BASE_URL:-$BASE_URL}"
  local dir="${TRANSITLOOM_DIR:-/opt/transitloom}"
  local data="${TRANSITLOOM_DATA:-/var/lib/transitloom}"
  local env_file="$dir/.env"
  local version="${TRANSITLOOM_VERSION:-}"
  local first=0 token="" backup_pass=""

  check_platform "$base"
  check_resources "$data"
  ensure_docker

  if [[ -f $env_file ]]; then
    printf 'Keeping the existing %s; updating.\n' "$env_file"
  else
    first=1
    choose_host
  fi

  mkdir -p "$dir" "$data"
  chmod 700 "$dir"
  # The server runs as user 10001 inside its container, and keeps all its files here.
  chown -R 10001:10001 "$data"
  # As the container's user: root must not follow a link the container may have put in its own directory.
  setpriv --reuid=10001 --regid=10001 --clear-groups -- sh -c 'mkdir -p -- "$1/certs" && chmod 700 -- "$1/certs"' sh "$data" \
    || die "Could not prepare $data/certs."
  curl -fsSL "$base/compose.yaml" -o "$dir/compose.yaml.new" || die "Could not download compose.yaml: $base/compose.yaml"
  mv "$dir/compose.yaml.new" "$dir/compose.yaml"
  for script in backup.sh restore.sh update.sh; do
    curl -fsSL "$base/$script" -o "$dir/$script.new" || die "Could not download $script: $base/$script"
    chmod 700 "$dir/$script.new"
    mv "$dir/$script.new" "$dir/$script"
  done

  if (( first )); then
    token=$(openssl rand -hex 24)
    backup_pass=$(openssl rand -hex 24)
    (
      umask 077
      {
        printf 'POSTGRES_PASSWORD=%s\n' "$(openssl rand -hex 24)"
        printf 'DATA_DIR=%s\n' "$data"
        printf 'TZ=%s\n' "$(server_timezone)"
        printf 'TRANSITLOOM_SETUP_TOKEN=%s\n' "$token"
        printf 'TRANSITLOOM_SITE_HOST=%s\n' "$SITE_HOST"
        printf 'TRANSITLOOM_REFRESH_AT=04:00\n'
        printf 'BACKUP_PASSPHRASE=%s\n' "$backup_pass"
        printf 'BACKUP_DIR=%s-backups\n' "$data"
        # Without a domain the panel is reached on this port until one is bound.
        if [[ -z $SITE_HOST ]]; then printf 'PROXY_PORT=%s\n' "${PROXY_PORT:-8081}"; fi
        if [[ -n ${HTTP_PORT:-} ]]; then printf 'HTTP_PORT=%s\n' "$HTTP_PORT"; fi
        if [[ -n ${HTTPS_PORT:-} ]]; then printf 'HTTPS_PORT=%s\n' "$HTTPS_PORT"; fi
      } >"$env_file"
    )
    printf '\nBackup passphrase: %s\n' "$backup_pass"
    printf 'IMPORTANT: Save this passphrase now and keep it off this server. Backups cannot be opened without it.\n'
    printf 'It is shown only here. It is also in %s, where the nightly backup reads it.\n' "$env_file"
  fi

  if [[ -d /etc/cron.d ]]; then
    install_cron "$dir"
  else
    warn "/etc/cron.d was not found, so the nightly backup and the panel's updates are not scheduled. Run $dir/backup.sh every day, and update with $dir/update.sh <version>."
  fi

  cd "$dir"
  # Every install runs a release whose signature update.sh checked, pinned by digest; without a version, the newest.
  if [[ -z $version ]]; then
    version=$(./update.sh latest) || die "Could not find the latest release. Set TRANSITLOOM_VERSION and try again."
  fi
  local current
  current=$(sed -n 's/^TRANSITLOOM_VERSION=//p' "$env_file" | tail -n 1)
  if (( first )) || ! [[ $current =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    local digest
    digest=$(./update.sh verify "$version") || die "Release $version could not be downloaded or its signature could not be verified."
    set_env "$env_file" TRANSITLOOM_VERSION "$version"
    set_env "$env_file" TRANSITLOOM_DIGEST "$digest"
    docker compose up -d --wait </dev/null || die "Installation failed. See the logs: cd $dir && docker compose logs --tail=100"
  elif [[ $current == "$version" ]]; then
    # The same release: only a changed compose.yaml takes effect.
    docker compose up -d --wait </dev/null || die "Restart failed. See the logs: cd $dir && docker compose logs --tail=100"
  else
    # A newer release goes through the updater, which takes a backup and returns to $current if $version fails.
    ./update.sh "$version" </dev/null || exit 1
  fi

  if (( first )); then
    printf '\nTransitloom is installed.\n'
    if [[ -n $SITE_HOST ]]; then
      local url="https://$SITE_HOST"
      if [[ -n ${HTTPS_PORT:-} && $HTTPS_PORT != 443 ]]; then url+=":$HTTPS_PORT"; fi
      printf 'Setup link: %s/setup.html?token=%s\n' "$url" "$token"
      printf 'The certificate is obtained on the first visit; ports 80 and 443 must reach this server.\n'
    else
      printf 'Setup link: http://%s:%s/setup.html?token=%s\n' "$(server_ipv4)" "${PROXY_PORT:-8081}" "$token"
      printf 'WARNING: This link is not encrypted. Open the port only to your own network and bind a domain from the panel afterwards.\n'
    fi
    printf 'Share this link only with the person doing the setup.\n'
  else
    printf 'Transitloom runs release %s.\n' "$version"
  fi
  printf 'Settings and passwords are in %s; keep this file private.\n' "$env_file"
  printf "Backups run every night at 03:30 and go to %s. See \"Backup and restore\" in the README to restore.\n" "$(sed -n 's/^BACKUP_DIR=//p' "$env_file" | tail -n 1)"
}

main "$@"

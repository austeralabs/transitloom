#!/usr/bin/env bash
# Starts everything a contributor needs on this machine: PostgreSQL, the API and the web app, with a demo city.
# Usage: scripts/dev.sh
# Ctrl-C stops the API and the web app. PostgreSQL keeps running; stop it with: docker compose down
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
credentials="$root/.data/dev-credentials.txt"

need() {
  command -v "$1" >/dev/null 2>&1 || { printf 'Missing %s. %s\n' "$1" "$2" >&2; exit 1; }
}
need docker "Install Docker Desktop or Docker Engine, and start it."
need go "Install Go 1.25 or newer: https://go.dev/dl/"
need npm "Install Node.js 22 or newer."
docker info >/dev/null 2>&1 || { printf 'Docker is not running. Start it and try again.\n' >&2; exit 1; }

export TRANSITLOOM_DATABASE_URL=postgres://transitloom:transitloom_dev@127.0.0.1:5433/transitloom
export TRANSITLOOM_DATA_DIR=$root/.data
export TRANSITLOOM_LISTEN=127.0.0.1:5090
export TRANSITLOOM_VALIDATOR_SCRIPT=$root/scripts/gtfs-validator.sh
export TRANSITLOOM_MOTIS_DIR=$root/.data/motis
bin=$root/.data/transitloom
api() { "$bin" "$@"; }

cd "$root"
# MOTIS runs on this machine, as it does inside the server's image. The version matches the Dockerfile.
if [[ ! -x $TRANSITLOOM_MOTIS_DIR/motis ]]; then
  case "$(uname -s)-$(uname -m)" in
    Darwin-arm64) asset=motis-macos-arm64 ;;
    Linux-x86_64) asset=motis-linux-amd64 ;;
    Linux-aarch64 | Linux-arm64) asset=motis-linux-arm64 ;;
    *) printf 'No MOTIS build for %s; publishing will not work here.\n' "$(uname -sm)" >&2; asset= ;;
  esac
  if [[ -n $asset ]]; then
    printf 'Downloading MOTIS...\n'
    mkdir -p "$TRANSITLOOM_MOTIS_DIR"
    curl -fsSL "https://github.com/motis-project/motis/releases/download/v2.11.4/$asset.tar.bz2" | tar -xjf - -C "$TRANSITLOOM_MOTIS_DIR"
  fi
fi
printf 'Starting PostgreSQL...\n'
docker compose up -d --wait
printf 'Building the server...\n'
mkdir -p "$root/.data"
go build -o "$bin" ./cmd/transitloom
api migrate

# feed-report only reads, and fails for a city that does not exist yet.
if ! api feed-report Demo >/dev/null 2>&1; then
  printf 'Creating the demo city...\n'
  key=$(api city-create Demo http://localhost:8080 bus,subway,tram,rail,ferry | tail -n 1)
  password=$(api user-create Demo admin@example.com | tail -n 1)
  (umask 077; printf 'Panel: admin@example.com / %s\nAPI key: %s\n' "$password" "$key" >"$credentials")
  # The web app's proxy sends this key on /v1 requests; an existing file is the contributor's own and is kept.
  if [[ ! -f $root/web/.env.local ]]; then
    printf 'TRANSITLOOM_API_KEY=%s\n' "$key" >"$root/web/.env.local"
  fi
fi

if [[ ! -d $root/web/node_modules ]]; then
  printf 'Installing the web app'"'"'s packages...\n'
  npm --prefix "$root/web" ci
fi

# Stops only what this script started, not the shell or program that called it.
trap 'trap - EXIT; kill $(jobs -p) 2>/dev/null; wait' EXIT INT TERM
"$bin" serve &
npm --prefix "$root/web" run dev -- --host 127.0.0.1 --port 5173 &

printf '\nThe panel: http://127.0.0.1:5173/panel.html\n'
printf 'Sign-in and API key: %s\n' "$credentials"
printf 'To bring in data: TRANSITLOOM_DATABASE_URL=%s TRANSITLOOM_DATA_DIR=%s %s feed-check Demo bus <GTFS zip path or URL>\n\n' "$TRANSITLOOM_DATABASE_URL" "$TRANSITLOOM_DATA_DIR" "$bin"
wait

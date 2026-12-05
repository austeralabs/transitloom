#!/bin/sh
# Runs the official MobilityData GTFS validator. Usage: gtfs-validator.sh <feed.zip> <output-dir> <yyyy-mm-dd>
# The server's image carries the validator and Java. Elsewhere, as in development, its Docker image is used.
set -eu
jar=${GTFS_VALIDATOR_JAR:-/opt/gtfs-validator/gtfs-validator-cli.jar}
if [ -f "$jar" ] && command -v java >/dev/null 2>&1; then
  exec java -jar "$jar" -i "$1" -o "$2" -d "$3" -svu
fi
exec docker run --rm --user "$(id -u):$(id -g)" \
  -v "$(dirname "$1"):/in:ro" -v "$2:/out" \
  ghcr.io/mobilitydata/gtfs-validator:8.0.1 \
  -i "/in/$(basename "$1")" -o /out -d "$3" -svu

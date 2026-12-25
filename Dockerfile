# The Transitloom server, with the web pages, MOTIS and the GTFS validator built in. Build from the repository
# root: docker build -t transitloom .
FROM node:24-alpine AS web
WORKDIR /app
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ .
RUN npm run build
# transitloom.com's pages and the files that belong to them have no place on an installed server.
RUN rm -r dist/site.html dist/reports.html dist/reports dist/tr dist/robots.txt dist/sitemap.xml dist/share.png dist/share-tr.png

FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY ee/ ee/
# The server embeds the built pages from internal/site/dist.
COPY --from=web /app/dist/ internal/site/dist/
# The release workflow passes the version; the panel compares it with the published releases.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/austeralabs/transitloom/internal/updates.Version=${VERSION}" -o /transitloom ./cmd/transitloom

# The routing engine (a static program) and the validator are taken from their official images, for each platform.
FROM ghcr.io/motis-project/motis:2.11.4 AS motis
FROM ghcr.io/mobilitydata/gtfs-validator:8.0.1 AS validator

FROM debian:bookworm-slim
# Java runs the validator; osmium cuts city maps; curl is for the health check.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates openjdk-17-jre-headless osmium-tool curl \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 10001 transitloom \
    && useradd --system --uid 10001 --gid 10001 --home-dir /data transitloom \
    && mkdir -p /data /opt/motis/ui && chown transitloom:transitloom /data
COPY --from=motis /motis /opt/motis/motis
COPY --from=motis /tiles-profiles/ /opt/motis/tiles-profiles/
COPY --from=validator /gtfs-validator-cli.jar /opt/gtfs-validator/gtfs-validator-cli.jar
COPY --from=build /transitloom /usr/local/bin/transitloom
COPY scripts/gtfs-validator.sh /app/scripts/
ENV TRANSITLOOM_DATA_DIR=/data \
    TRANSITLOOM_MOTIS_DIR=/opt/motis \
    TRANSITLOOM_VALIDATOR_SCRIPT=/app/scripts/gtfs-validator.sh \
    TRANSITLOOM_LISTEN=:8080
USER transitloom
WORKDIR /data
EXPOSE 8080 8443 8000
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=6 CMD curl -fsS http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["transitloom"]
CMD ["serve"]

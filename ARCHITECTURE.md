# Architecture

A short map of Transitloom for people about to change it. The README says what it does; this file says where things are and how data moves.

## The parts

| Part | What it is |
|---|---|
| `cmd/transitloom` | One Go binary: the HTTP server, the nightly refresh and the command line (`go run ./cmd/transitloom help`). The image is built from the root `Dockerfile`, which also builds the web app into the binary and adds MOTIS and the GTFS validator. |
| `internal/<module>` | The server's modules. Each owns its tables, in its own PostgreSQL schema. |
| `ee/<module>` | Enterprise modules: users, history and publish approval. |
| `web` | One React and TypeScript app built by Vite into the data panel with its route preview (`panel.html`), the setup wizard (`setup.html`), the docs (`docs.html`), and `index.html`, which leads to the panel. `site.html` is transitloom.com and `reports.html` its data health reports, from which `prerender.mjs` writes one page per report in `web/src/city-reports/content.tsx` and per language, the Turkish ones under `/tr/`; `web/site.Dockerfile` serves them and the docs on their own, and the server image leaves them out. |
| PostgreSQL | All state that is not a file. |
| Files under `DATA_DIR` | Feed files, prepared maps, and the releases built for the routing engine. |
| [MOTIS](https://github.com/motis-project/motis) | The routing engine, one process per active release, run inside the image by `internal/engine`. |
| [MobilityData GTFS validator](https://github.com/MobilityData/gtfs-validator) | Checks every feed. It runs as a Java program inside the image, and in development through `scripts/gtfs-validator.sh`. |

## How data moves

```
source (file, URL or panel) ──► Feeds: download and validate ──► Editing: corrections over the original
                                                                         │
                                          rider apps ◄── public feed addresses ◄── Publishing: build, test, switch the engine
                                                                         │
                                       route preview, API ◄── Routing ◄──┘
```

1. **Feeds** (`internal/feeds`). `feeds.go` downloads a feed and runs the validator. `checks.go` stores each result, and rejected checks are kept as the feed's quality history. `report.go` turns the latest checks into a Markdown report. `alerts.go` stores the feed's alerts.
2. **Editing** (`internal/editing`). People correct a feed in the panel. Corrections are stored apart from the original file and applied over it by `build.go`, so the rest of the feed stays as the agency sent it. `timetable.go` and `triptimes.go` turn trips into "every 15 minutes" and back. `timetable_import.go` and `stop_import.go` read spreadsheets.
3. **Publishing** (`internal/publishing`). `publishing.go` builds a new engine next to the running one from the accepted feeds, their corrections, the map and the live-data addresses. Each candidate feed must supply a public transport leg in a sample trip. `engine.go` checks stop pairs from the active release on both engines before switching the city. A lost transit connection or a comparison error keeps the current release active. Rebuilding the exact active version after a restore skips the comparison with the unavailable engine. Every release is recorded, so a city can roll back. `refresh.go` runs each night, checks every source again, re-applies the panel's corrections and repairs onto new source files, and publishes when something changed. `alerts.go` stores alerts and posts them to the webhook.
4. **Public feed addresses** (`internal/publicfeeds`). `/feeds/<id>/gtfs.zip` serves the file the running engine was built from. `/feeds/<id>/gtfs-rt` serves the agency's live data: its own GTFS-RT passed on with a short cache, service alerts written in the panel, and vehicle positions its devices push with the feed's vehicle key (`internal/realtime`). These are what Google Maps, Moovit and other apps read, so they must stay up.
5. **Routing** (`internal/routing`). `/v1/plan`, `/v1/places` and `/v1/info` answer from the city's engine (`motis.go`). They need an API key, or a signed-in panel session for the route preview. `internal/cities` checks the key and applies the city's request limit.

## The other modules

- **Cities** (`internal/cities`). A city: its API key, transit modes, host name, request limit and map. `modes.go` parses the mode names.
- **Accounts** (`internal/accounts`). Panel users, sign-in with a session cookie, passwords and lockout, roles (`admin` sees the whole city, `editor` only the feeds it is given) and the history of every change. `domain.go` lets a self-hosted install bind its domain from the panel, and `certificate.go` checks an uploaded certificate for it.
- **Setup** (`internal/setup`). The first-run wizard of a self-hosted install. It searches for the city, and prepares the map from the smallest Geofabrik region holding the city, cut to the city's area.
- **License** (`internal/license`). Enterprise licenses are signed tokens checked offline. `Gate` answers 403 until a valid license is installed.
- **Engine** (`internal/engine`). Runs each MOTIS engine as a process of its own under `transitloom engine run`, which restarts it if it crashes. The server starts each active release's engine again when it starts and every minute, from the data the engine imported. Engines listen only on 127.0.0.1 inside the container.
- **Site** (`internal/site`). Serves the web pages, gzip-compresses them, and serves HTTPS with automatic or installed certificates.
- **Health** (`cmd/transitloom/app.go`). `/livez` answers while the process runs, and `/healthz` also checks the database.
- **Platform** (`internal/platform/*`). Shared code: `config` (environment), `db` (pool and migrations), `auth`, `httpx`, `ids`, `gtfs`, `process` and `dbtest`.
- **Enterprise** (`ee/users`, `ee/history`, `ee/approval`). User management, the history views and publish approval between agency editors and city administrators. `cmd/transitloom/app.go` wires them in, and core code never imports them.

## The web app

- `web/src/App.tsx` is the route preview, opened inside the panel.
- `web/src/panel` is the data panel; `adminApi.ts` is its client for `/admin/v1`. `web/src/panel/enterprise` holds the Enterprise screens.
- `web/src/setup` is the wizard, `web/src/docs` the docs, and `web/src/site` the transitloom.com page.
- Every visible text goes through `t()` or `msg()` from `web/src/i18n.ts`. English is the source; Turkish is in `web/src/i18n.tr.ts`, including the Turkish for the server's messages.

## Running it

- **Development:** `scripts/dev.sh` starts PostgreSQL, the server and the web app with a demo city. See CONTRIBUTING.md.
- **One server:** `deploy/install.sh` installs `deploy/compose.yaml` (the server, which also serves HTTPS, and PostgreSQL) on Ubuntu, with nightly encrypted backups (`backup.sh`, `restore.sh`).

## Updates

`internal/updates` lists the newer releases from GitHub every six hours and shows them in the panel. When an administrator asks for an update, the server only writes the wanted version to `DATA_DIR/updates/request`. It has no access to Docker, on purpose. The host's `deploy/update.sh` runs every minute as root (from `/etc/cron.d/transitloom-update`), carries the request out, and is the only part that changes the image or `.env`. It reports in `DATA_DIR/updates/status.json`, which the panel reads, and touches `DATA_DIR/updates/updater` so the panel knows it is there.

Before it switches, the script verifies the image with cosign: it must be signed by this repository's release workflow for exactly that tag. It takes a backup with `backup.sh`, then pins the image by digest in `.env`, so a moved tag cannot change a running install. If the new `api` does not come up, the old version starts again when the migrations did not change. If they did, the backup taken before the update is restored, because the old version cannot read the new schema. Downgrades are refused. `deploy/update_test.sh` runs in CI and covers these paths.

## Conventions

Server code follows the rules in [internal/README.md](internal/README.md). The web app follows the rules in the section above and in CONTRIBUTING.md.

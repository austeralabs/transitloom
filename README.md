# Transitloom

[Türkçe](README.tr.md) · [Tokyo demo](#tokyo-demo) · [Run locally](#run-locally) · [Contribute without coding](#contribute-without-coding) · [Roadmap](ROADMAP.md) · [Discussions](https://github.com/austeralabs/transitloom/discussions)

**No city's buses should be missing from the map.**

Transitloom helps transit agencies check, edit and publish timetables and live updates on their own servers. Staff can start with a GTFS file, a URL or a blank page, preview journeys and share stable feed addresses with Google Maps, Moovit and other rider apps.

## Tokyo demo

**Would you change twice to save six minutes?** From Kinshicho to Monzen-nakacho, Transitloom found a 30-minute trip on bus 東22 and a 24-minute option with two transfers. Both include walking. [Tell us which you’d take and why](https://github.com/austeralabs/transitloom/discussions/21).

<details>
<summary>Watch the 40-second panel tour · GTFS checks, stops and route preview</summary>

![Tokyo panel tour showing Toei checks, the 09:00 bus stop and two itineraries for a departure at 08:58 on 1 January 2027](docs/community/tokyo-en.gif)

</details>

[Open the GIF](docs/community/tokyo-en.gif) · [Repeat the search and check the data](docs/community/tokyo.md#english)

Independent timetable preview for 1 January 2027, 08:58 JST. Based on [Toei Bus](https://ckan.odpt.org/dataset/b_bus_gtfs_jp-toei) and [Toei Rail](https://ckan.odpt.org/dataset/train-toei) from the Bureau of Transportation, Tokyo Metropolitan Government via ODPT ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)). Covers Toei services only.

## Contribute without coding

Which route is hard to look up in your city? [Tell us in Discussions](https://github.com/austeralabs/transitloom/discussions/21). English and Turkish are both welcome.

| If you have | One useful contribution |
| --- | --- |
| 2 minutes | [Share an official timetable](https://github.com/austeralabs/transitloom/issues/new?template=city-source.yml). A public web page or PDF is useful even if you cannot find a GTFS file. |
| 15 minutes | [Review Turkish wording or a guide](https://github.com/austeralabs/transitloom/issues?q=is%3Aissue+is%3Aopen+label%3A%22no+code%22). Comment with the phrase you found and a clearer alternative. |

A GitHub account is enough for either task. Share public links only. Keep keys, private feed addresses and personal information out of posts and screenshots.

### Prefer to code?

[Pick a first code change](https://github.com/austeralabs/transitloom/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22+-label%3A%22no+code%22) and follow the [contribution guide](CONTRIBUTING.md). A small Go test can take about 30 minutes after setup.

## Why Transitloom

Good open tools exist for single steps: GTFS editors change files, the [MobilityData GTFS validator](https://github.com/MobilityData/gtfs-validator) reports problems, and trip planners such as [MOTIS](https://github.com/motis-project/motis) and OpenTripPlanner plan routes from data that is already good. An agency still has to join them up, host the result and keep it running. Transitloom is the whole path in one install:

- **From raw file to public feed.** Upload, link or type in the data; Transitloom checks it with the MobilityData validator, applies corrections over the original file so the rest of the feed stays as the agency sent it, and serves stable `gtfs.zip` and `gtfs-rt` addresses.
- **Checks before publication.** Every publish is checked and tried on sample trips first. Data that fails stays out, the last good version stays live, and a release can be rolled back.
- **It keeps running on its own.** Sources are refreshed every night, GTFS-RT is passed on with caching, and the panel and a webhook warn about expiring data, failing live feeds, disks and backups.
- **Built for the people who run a city's transit.** The panel speaks in lines, stops and timetables rather than GTFS tables, and works in English and Turkish.
- **One command to run it.** A single Ubuntu server with Docker is enough; a setup wizard takes a fresh install to its first published route.

Transitloom does not plan networks or dispatch vehicles, and it does not compete with rider apps: it feeds them.

## Open core, and our promise

Transitloom is open core. Everything in this repository is under the [GNU Affero General Public License, version 3](LICENSE), except `ee/` and `web/src/panel/enterprise/`, which are under the Transitloom Enterprise License (see "License" below). A city can run the AGPL core in production for free, with no time limit: publishing, live data, refresh, editing, the route preview and the API all work without a license.

**The core stays AGPL.** Code under the AGPL will not be relicensed, and features that are in the core today will not be moved behind the Enterprise License. Paid features are only those that larger installs need: more than one panel user, publish approval between them, the change history views, and more than one city on a server.

Read the [contribution guide](CONTRIBUTING.md) and [code of conduct](CODE_OF_CONDUCT.md). The [roadmap](ROADMAP.md) explains how to propose the next change.

## Run locally

Requires Go 1.25 or newer, Node.js 22 and Docker. One command starts PostgreSQL, the server and the web app, and creates a demo city with an admin on the first run:

```bash
scripts/dev.sh
```

The panel is then at http://127.0.0.1:5173/panel.html; the sign-in and the demo city's API key are in `.data/dev-credentials.txt`. [ARCHITECTURE.md](ARCHITECTURE.md) explains how the code is laid out.

On its first run, `scripts/dev.sh` also downloads MOTIS 2.11.4 for your machine (macOS arm64, or Linux amd64 or arm64) into `.data/motis`. The GTFS validator runs with Java when `GTFS_VALIDATOR_JAR` points to its jar, and otherwise through its Docker image. Docker is still needed for PostgreSQL.

To do the same steps by hand, from the repository root:

```bash
docker compose up -d --wait
export TRANSITLOOM_DATABASE_URL=postgres://transitloom:transitloom_dev@127.0.0.1:5433/transitloom
export TRANSITLOOM_DATA_DIR=$PWD/.data
export TRANSITLOOM_LISTEN=127.0.0.1:5090
export TRANSITLOOM_VALIDATOR_SCRIPT=$PWD/scripts/gtfs-validator.sh
export TRANSITLOOM_MOTIS_DIR=$PWD/.data/motis   # scripts/dev.sh downloads MOTIS here
go run ./cmd/transitloom migrate
```

Create a city and its first admin. Each command prints its result once: the API key, and the admin's password.

```bash
go run ./cmd/transitloom city-create "Demo" http://localhost:8080 Bus,Subway,Tram,Rail
go run ./cmd/transitloom user-create "Demo" admin@example.com
# Later, to change the package. Modes: Bus, Subway, Tram, Rail, Ferry, Funicular, AerialLift, Other (monorails)
go run ./cmd/transitloom city-set-modes "Demo" Bus,Subway,Tram,Rail,Funicular
```

Start the server:

```bash
go run ./cmd/transitloom serve
```

`go run ./cmd/transitloom help` lists every command with its arguments.

## Run on a server

Requires a Linux server running Ubuntu, with ports 80 and 443 reaching it. The server is one container, from the `transitloom` image, next to PostgreSQL. It serves the API, the panel, the web pages and HTTPS itself. Port 80 answers the Let's Encrypt challenge and redirects everything else to HTTPS, and certificates come from Let's Encrypt on the first visit. The server gzip-compresses its responses.

Install with one command, as root:

```bash
curl -fsSL https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/install.sh | sudo bash
```

The script checks the server and asks for the domain the city's panel will use. Leave it empty to start on the server's IP address: the link then opens on port 8081 over plain HTTP, so keep that port inside the institution's network and bind a domain from the panel afterwards. If Docker is missing, it asks before installing `docker.io` and `docker-compose-v2` with apt. It keeps everything in `/opt/transitloom`: `compose.yaml`, and `.env`, which holds the generated passwords and is readable by root only. Feeds, maps and releases go to `/var/lib/transitloom`, which is owned by uid 10001: the container runs as a non-root user with that id. At the end it prints the setup wizard's link, with its token.

To install a release, or to run without questions, set `TRANSITLOOM_VERSION` or `TRANSITLOOM_HOST` before the command, for example `curl -fsSL https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/install.sh | sudo TRANSITLOOM_VERSION=0.1.0 TRANSITLOOM_HOST=harita.example.com bash`. Without `TRANSITLOOM_VERSION` it installs the newest release. Running the command again on an installed server keeps `.env`; see "Updates" below.

Until a release is published, this install cannot work. The maintainer publishes one by pushing an annotated tag with its release notes, for example `git tag -a v0.1.0 -m "Notes" && git push origin v0.1.0`. The tag runs `.github/workflows/release.yml`, which builds the image, signs it, publishes it to GitHub Container Registry and creates the GitHub release. The package must be public there.

The settings are in `/opt/transitloom/.env`; `deploy/.env.example` describes each one. The server's own settings use `TRANSITLOOM_` names, which `internal/platform/config/config.go` lists, such as `TRANSITLOOM_SITE_HOST`, `TRANSITLOOM_SETUP_TOKEN`, `TRANSITLOOM_REFRESH_AT`, `TRANSITLOOM_ALERT_WEBHOOK` and `TRANSITLOOM_HEARTBEAT_URL`. The settings on the host keep their names: `POSTGRES_PASSWORD`, `DATA_DIR`, `TZ`, `HTTP_PORT`, `HTTPS_PORT`, `PROXY_PORT`, the `BACKUP_` settings, `TRANSITLOOM_VERSION` and `TRANSITLOOM_IMAGE`. `deploy/compose.yaml` maps `HTTP_PORT` (80 by default) to the server's port 8000, which answers the Let's Encrypt challenge and redirects to HTTPS, `HTTPS_PORT` (443 by default) to 8443, and `PROXY_PORT` (`127.0.0.1:8081` by default) to 8080, which is plain HTTP. Inside the container the data folder is always `/data`. Installers normally do not change these ports.

To install by hand, if you cannot pipe a script:

```bash
cd deploy
cp .env.example .env   # fill in the password and data directory, which must be owned by 10001:10001
docker compose up -d --build   # builds the image from this checkout; without --build, Compose pulls the released one
```

Create the city. Its API key is printed once; API customers send it as `X-Api-Key`.

```bash
docker compose exec api transitloom city-create "Demo" http://unused Bus,Subway,Tram
docker compose exec api transitloom user-create "Demo" admin@example.com
```

Without a license a server holds one city and one panel user, which is the first admin created here; see "License" for what else needs one.

Register the city's host name, such as `harita.example.com`. Its DNS record must already point at this server. The server gets a certificate from Let's Encrypt on the first visit, and only for hosts registered this way. The host serves no public page: `/` leads to the panel's sign-in, and `/v1` on it needs a key or a panel session like anywhere else.

```bash
docker compose exec api transitloom city-set-host "Demo" harita.example.com
```

Files given to `feed-check` and `publish` must be inside `DATA_DIR`. Inside the container that folder is `/data`, so give paths under `/data`:

```bash
docker compose exec api transitloom feed-check "Demo" "Bus" /data/in/bus.zip
docker compose exec api transitloom publish "Demo" /data/in/area.osm.pbf
```

To update, run `git pull` and `docker compose up -d --build`. Back up `DATA_DIR` and the `postgres-data` volume.

Each MOTIS engine is a process of its own inside the container, started by `transitloom engine run`, a small supervisor that restarts it if it crashes. When the server starts, and every minute after that, it starts the engine of each active release again from the data that engine imported, so engines come back after a container restart. Engines listen only on 127.0.0.1 inside the container, and the server does not need the Docker socket. `TRANSITLOOM_MOTIS_DIR` is the folder with the `motis` program and its `tiles-profiles` (`/opt/motis` in the image). The server applies database migrations itself when it starts. Restarting or upgrading the server container briefly interrupts routing until the engines have loaded again, which takes seconds for a small city. The base map still comes from OpenFreeMap, so panel users' browsers need to reach it.

### Setup wizard

The installer prints a link with its token; the same token is in `.env` as `TRANSITLOOM_SETUP_TOKEN`. The wizard asks for the country and city, starts preparing the map in the background, and meanwhile creates the first admin with a password they choose. When the map is ready it closes itself and opens the panel, where agencies are added with **Add agency**.

What the wizard sends, and where:

- The city search sends the typed name and country to OpenStreetMap's Nominatim service.
- The map comes from Geofabrik (`download.geofabrik.de`): the smallest region holding the city, or the address given under "Advanced". The city's area is cut out here, and the file is removed afterwards.

### Bind a domain

On a self-hosted install, an `admin` binds a domain in the panel under **Domain**. Point its DNS record at the server first. A certificate comes from Let's Encrypt, which needs ports 80 and 443 open; the old address stays until the new one answers over HTTPS. A server off the internet uploads its own certificate on the same screen. The feed addresses given to Google and Moovit depend on the domain, and on an IP address there are none. Afterwards close the first-run port, so port 8081 listens on 127.0.0.1 only: `sed -i '/^PROXY_PORT=/d' .env && docker compose up -d`.

### Backup and restore

The installer puts `backup.sh`, `restore.sh` and `update.sh` in `/opt/transitloom` and schedules `backup.sh` every night at 03:30 (`/etc/cron.d/transitloom-backup`, log in `backup.log`). The cron line for `update.sh run` is in `/etc/cron.d/transitloom-update`. Each run writes one encrypted file, `transitloom-YYYYMMDD-HHMMSS.tl.enc`, to `BACKUP_DIR` (`/var/lib/transitloom-backups` after an install), mode 600. It holds a dump of the database, everything in `DATA_DIR` except what each engine imported (`releases/*/data`), the map copy, and the temporary `maps/source.osm.pbf` and `maps/upload.zip`, and a copy of `.env`. A release's published feed files are kept. The newest `BACKUP_KEEP` (14) files are kept, and `last-success` records the time of the last complete run. A backup is checked by reading it back before it is accepted. Run one by hand with `cd /opt/transitloom && ./backup.sh`.

The passphrase is `BACKUP_PASSPHRASE` in `.env`, and the installer shows it once. Keep a copy somewhere other than this server: a backup cannot be opened without it, and a copy in `.env` is lost with the server.

Set `BACKUP_REMOTE` in `.env` to an rsync-over-ssh target such as `yedek@host:/yol/`, and each backup is also copied there. Cron cannot answer a password prompt, so the server needs a key that logs in without one. Without `BACKUP_REMOTE` a backup stays on the same server, and does not survive losing it. A failed copy makes the run exit with an error, and the local file is kept.

To restore on a new server, install Docker first, then fetch the files and run the restore. Do not run the installer there first: the restore brings its own `.env`, so the database and the settings match.

```bash
apt-get install -y docker.io docker-compose-v2
mkdir -p /opt/transitloom && cd /opt/transitloom
curl -fsSLO https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/compose.yaml
curl -fsSLO https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/backup.sh
curl -fsSLO https://raw.githubusercontent.com/austeralabs/transitloom/main/deploy/restore.sh
chmod 700 backup.sh restore.sh
# Copy the backup file here first, for example with scp.
./restore.sh transitloom-20261104-033000.tl.enc
```

`restore.sh` asks for the passphrase, or reads `BACKUP_PASSPHRASE` if it is set. Before anything changes, it decrypts the archive, checks that it is complete and that its database dump is readable, and stops if the passphrase is wrong or the file is damaged. It then lists what will be replaced and asks for `RESTORE` typed on the terminal; without a terminal, set `TRANSITLOOM_RESTORE_CONFIRM='RESTORE'` to go ahead. The database is dropped and loaded again, and `DATA_DIR` is replaced, with its owner set back to 10001:10001; the old directory stays beside it as `DATA_DIR.onceki-<time>`, to delete by hand once the restore is confirmed. If `.env` already exists, it is kept, and a different `POSTGRES_PASSWORD` in the backup is reported.

The backup does not contain the engines, so after the restore the cities' routes are down until they are rebuilt. The restore does this itself with `docker compose exec api transitloom republish-all`, which rebuilds every city's engine from exactly the data it was running, so a city that had been rolled back stays on that data and stays held. It prints one line per city, and exits 2 if any failed.

A backup may run while a publish is in progress, and it is still usable, because of the order in which it reads things. The database is dumped first and the files second. Every feed file and map the dump refers to was written before the dump's record of it was committed, and the application never deletes accepted feed files, so those files are in the archive. What can be missing is a superseded release's folder under `releases/`: it is removed about 35 seconds after the switch, and a publish that started after the dump is not in the dump at all. Those folders are only working space for the engines, which a restore rebuilds, so they do not matter. The dump may also fall between a city's switch to its new engine and the update of its release record; `republish-all` settles that. The one file overwritten in place is a city's map, when the setup wizard prepares it again, so do not run the wizard while a backup is running.

### Updates

Every six hours the server reads the release list of this repository on GitHub and shows newer releases, with their notes, on the panel's **Updates** screen. Only administrators see it. The check sends nothing but the server's version. Set `TRANSITLOOM_UPDATE_CHECK=off` in `.env` to turn it off on a server without internet access.

An administrator chooses **Update now** or **Update tonight at 02:00** (server time). The request can be cancelled until the update starts. The update downloads the new image, checks that this repository's release workflow signed it for that tag, takes a backup, and restarts the server on it. Up to the backup nothing changes, so a failed download or signature check leaves the server as it was. Route planning stops for a few minutes. If the new version does not start, the previous version starts again; if the new version had already changed the database, the backup taken before the update is restored. Downgrades are refused. The panel shows the progress, and the full log is `/opt/transitloom/update.log`.

From the shell, as root, `sudo /opt/transitloom/update.sh 0.2.0` updates now. `./update.sh latest` prints the newest release, and `./update.sh verify 0.2.0` checks a release's signature and prints its image digest.

Panel updates need the cron line that the installer writes to `/etc/cron.d/transitloom-update`. Servers without `/etc/cron.d`, such as those run through Dokploy, get no updates from the panel; update them from the shell.

### Your own certificate or proxy

The server gets certificates from Let's Encrypt by default. An institution that must use its own certificate, or whose CAA record blocks Let's Encrypt, can install its own certificate, or put its own proxy in front.

To install a certificate, copy the certificate chain (leaf first) and its unencrypted private key into `DATA_DIR` (`/var/lib/transitloom` on the host), then run this in `/opt/transitloom`:

```bash
docker compose exec api transitloom cert-install <city> /data/cert.pem /data/key.pem
```

`<city>` is the city's name, as given to `city-create`. Delete the two copies from `DATA_DIR` afterwards. The command runs the same checks as the panel: the key must match the certificate, the certificate must not have expired, it must cover the city's domain, it must not be a wildcard (`*.`) certificate, and the chain must be complete. The certificate and key are written together to `DATA_DIR/certs/site.pem` with mode 600, so they are in the nightly encrypted backups. It takes effect on the next connection, without a restart. To go back to automatic certificates, run `docker compose exec api transitloom cert-remove <city>`; automatic certificates are used again at once.

Nothing renews an installed certificate. The institution renews it and runs `cert-install` again. The panel and the alert webhook warn at 30, 14 and 7 days before expiry, and when it has expired.

To use a proxy, the proxy holds the certificate and forwards plain HTTP to port 8081 on this server (`PROXY_PORT`, `127.0.0.1:8081` by default). The proxy must keep the `Host` header as the registered address and send `X-Forwarded-Proto: https`. Anything that reaches port 8081 directly bypasses TLS, so only the proxy may reach it. After changing `.env`, run `docker compose up -d` to apply it.

## License

Transitloom is open core. Everything in this repository is under the GNU Affero General Public License, version 3 only, except `ee/` and `web/src/panel/enterprise/`, which are under the Transitloom Enterprise License. The root `LICENSE` file says which is which, and each of those folders holds its own `LICENSE`. The Enterprise code may be used in production only with a Transitloom license; developing and testing with it are free.

A self-hosted install runs without a license: publishing GTFS and GTFS-RT, the nightly refresh, the panel's editing and route preview, and the API with keys at the city's own request limit. These need a license, and one license unlocks all of them:

- More than one panel user, and the publish approval workflow between agency editors and city administrators. The command line and the setup wizard create only a city's first admin; everyone after is added on the panel's Users page.
- The panel's history views, for a feed and for accounts. Changes are recorded without a license, so a license shows the earlier ones too.
- More than one city on a server.

Without a license, these features answer 403 Forbidden.

Licenses are signed tokens that are checked offline. Install one with the line Transitloom sent you, or on the panel's License screen:

```bash
docker compose exec api transitloom license-install "<license line>"
```

A license keeps everything open for 14 days after it expires, after which the licensed features close again; users already added keep working, and admins can still change, disable and reset them.

## API

Requests need the header `X-Api-Key`. The panel's route preview sends none: a signed-in panel session stands in for it, for that user's city. A city's host name alone lets nothing through.

`GET /v1/info` returns the city's name, the modes of its package, those the running engine has data for (`availableModes`), its request limit and where its map should open.

`GET /v1/places?q=konak` searches stops, addresses and places, at most 8. Each has a `type` (`stop`, `address` or `place`), `name`, `area`, `modes`, `latitude` and `longitude`. `q` must be 2 to 200 characters. Searches count toward the request limit.

`GET /v1/plan` finds routes:

| Parameter | Required | Example |
|---|---|---|
| `from`, `to` | Yes | `38.4189,27.1287` (latitude,longitude) |
| `time` | No, defaults to now | `2026-11-03T05:00:00Z` |
| `modes` | No, defaults to the whole package | `bus,subway` |

Valid modes: `Bus`, `Subway`, `Tram`, `Rail`, `Ferry`.

The response has `itineraries`, which use transit, and `direct`, which are walking-only options. Times are UTC. An itinerary contains:

```json
{
  "departure": "2026-11-03T05:08:00Z",
  "arrival": "2026-11-03T05:28:00Z",
  "durationSeconds": 1200,
  "transfers": 0,
  "legs": [
    {
      "mode": "subway",
      "departure": "2026-11-03T05:08:00Z",
      "arrival": "2026-11-03T05:28:00Z",
      "durationSeconds": 1200,
      "distanceMeters": null,
      "from": { "name": "Fahrettin Altay", "latitude": 38.3953, "longitude": 27.0698 },
      "to": { "name": "Halkapınar", "latitude": 38.435, "longitude": 27.1686 },
      "line": { "name": "M1", "longName": null, "headsign": "Evka - 3", "agency": "METRO" },
      "intermediateStops": [
        { "name": "Konak", "latitude": 38.4189, "longitude": 27.1287, "arrival": "2026-11-03T05:18:00Z", "departure": "2026-11-03T05:19:00Z" }
      ],
      "geometry": { "polyline": "...", "precision": 6 },
      "realtime": false,
      "scheduledDeparture": "2026-11-03T05:08:00Z",
      "scheduledArrival": "2026-11-03T05:28:00Z",
      "cancelled": false,
      "alerts": []
    }
  ]
}
```

`mode` is `walk`, `bus`, `subway`, `tram`, `rail`, `ferry` or `other`. `line` is null when walking, and a place's `name` is null for the trip's own start and end points. When `realtime` is true, `departure` and `arrival` are live times and the `scheduled` ones are the timetable's; otherwise they are equal. `cancelled` is true for a cancelled trip, and `alerts` lists service alerts on the leg, each with a `title` and `description` that may be null. Changing or removing a field needs a new API version.

| Status | Meaning |
|---|---|
| 400 | Invalid coordinates or unknown mode |
| 401 | Missing or invalid API key |
| 403 | Mode is not in the city's package |
| 429 | Over the city's request limit; see the `Retry-After` header |
| 502 | The routing engine failed or is unreachable |

## Route preview

The panel's **Route preview** screen tries routes on the city's published data, with two typed places or points on the map, on desktop and phone. There is no public rider page. It is the same screen as `web/src/App.tsx`, opened inside the panel, and its `/v1` requests carry the panel's session cookie instead of a key. Requires Node.js and a city that has been published.

```bash
cd web
npm install
cp .env.example .env.local
```

Start the server as above, then:

```bash
npm run dev
```

Open `/panel.html` and sign in. Vite forwards the panel session to `/v1`. For requests without a panel session cookie, Vite can add a demo key from `.env.local` on the server, keeping it out of the browser. On a server, `/v1` goes straight to the server, which adds no key. The base map comes from the free OpenFreeMap service.

Every surface follows the system theme and starts in English until the visitor chooses; both choices are remembered in the browser. Brand decisions are in `web/BRAND.md`. The public documentation is `docs.html`, written in `web/src/docs/content.tsx` in both languages; keep it in step with this file. English is the source text. `web/src/i18n.tr.ts` holds the Turkish, including the Turkish for the server's messages in its `server` table; `npm test` fails if a text or a server message has no translation.

## Data panel

Open `/panel.html` on the web server. **Overview** shows the published agencies, failed checks and pending drafts. An agency can appear under both **Problems** and **Published now** when the last good file is still live. Select a row to review the issue, or select an agency in the menu to open its lines. On a phone use **Data sections** to switch views. **Publications** holds the feed addresses, publishing controls and rollback. Administrators can open **Settings** for users, domain, updates and licensing when available.

A feed opens on its lines, each shown as its stops and when it runs, like "weekdays, 06:00 to 23:00, every 15 minutes", worked out from the trips behind it. Changing a time range only touches the trips that actually change. A new line takes a name, stops picked from a list or the map, an end-to-end duration and its days and times: the trips are generated, in both directions if asked, with the stops in between timed by distance. A ferry can be marked as taking cars, which riders see on their route. A ring line returns to its first stop and runs one way, and its laps are chained by vehicle so that a rider can stay on past the end of a lap. Individual trips can still be opened and corrected, service dates are on their own tab, and stops can carry the number on their sign. A feed whose source never gave a readable file can be started empty and entered by hand.

It signs in with email and password. An `admin` sees every feed of the city and can publish; an `editor` corrects only the feeds it is given, such as one agency's. Adding people, changing what they can reach, resetting passwords and disabling accounts is done on the panel's Users page, which needs a license (see "License"). The page is also how an admin keeps the city from losing its last admin: it cannot disable its own account. Each new password is shown once for handing over, and the user can then change it. The first admin of a city comes from the command line, which creates only that first admin. The command line can also reset passwords and disable accounts:

```bash
go run ./cmd/transitloom user-create "Demo" admin@example.com
go run ./cmd/transitloom user-reset-password otobus@example.com
go run ./cmd/transitloom user-disable otobus@example.com
```

On a server, use `docker compose exec api transitloom` in place of `go run ./cmd/transitloom`, from `/opt/transitloom`.

Five wrong passwords lock an account for 15 minutes. Every change is recorded with who made it, on the feed's history tab or, for accounts, on the Users page; showing them needs a license.

An `admin` adds an agency from the panel with **Add agency**, from a GTFS address (read again by the nightly refresh), an uploaded file, or empty for entry by hand. The address must be public, including any redirect. The data is checked at once and reaches the public addresses at the next publish. A mode outside the city's package is reported at publish.

Corrections are stored apart from the original file and applied over it, so everything else in the feed is kept. People only save and publish: publishing checks whatever changed first, and a feed that fails stays as it was published and is reported, without holding up the others. Editors, who cannot publish, can run the check themselves. The first publish needs a map, which only the command line can give (see "Publish to the routing engine"). After that the panel can publish.

For each agency, its assigned editor (or the administrator on a single-user install) obtains the current timetable and checks the affected lines and trip times. **Calendar → Check calendar coverage** lists missing, expired and soon-to-expire service IDs used by trips. Enter the weekly days, dates and timetable reference for IDs that share one period. This saves a draft against the original IDs and preserves special dates. Update the lines separately if times changed. Check the result before an administrator publishes. If the agency cannot confirm its schedule, leave the gap open. In cities with a release, nightly alerts also flag excluded files whose service has ended or has no known end date.

Published corrections and automatic repairs made in the panel (removing broken trip records, meaning trips with fewer than two known stops or without a known line or calendar and stop times at stops that do not exist, or fixing backward and incomplete stop times) are re-applied automatically when `refresh-all` fetches a newer file from the source; while a feed has unpublished draft edits waiting in the panel, its source refresh waits until an admin publishes or drops them. Dropping a feed's corrections returns it to the source as it is, and earlier corrected builds are never published again.

## Check GTFS feeds

Each check downloads a feed, runs the official [MobilityData validator](https://github.com/MobilityData/gtfs-validator) and records the result. A feed is rejected if it has validation errors, has no service in the next 7 days, or cannot be validated at all. Files the validator could read are kept, so rejected ones can be corrected in the data panel, but only accepted files get published.

Run these from the repository root. The source can be a URL or a local path. The exit code is 0 when accepted and 2 when rejected.

```bash
go run ./cmd/transitloom feed-check "Demo" "Bus" https://example.com/gtfs.zip
```

Print a quality report in Markdown, with the latest result of each feed:

```bash
go run ./cmd/transitloom feed-report "Demo"
```

## Publish to the routing engine

`publish` builds a new MOTIS engine from the eligible feed files and a map of the area in OpenStreetMap format. The command leaves pending panel drafts untouched. To publish those changes, use the panel as an administrator. The first command-line publish records the map to use. The exit code is 0 on success and 2 on failure.

```bash
go run ./cmd/transitloom publish "Demo" /path/to/area.osm.pbf
```

1. A rejected newer file never replaces an accepted one. Feeds with no usable file are left out and listed in the output.
2. For each feed, the new engine must find a sample journey with a usable public transport leg from that feed. Walking alone, a cancelled trip or a journey served entirely by other feeds cannot pass this check (`smoke_test_failed:<feed>`).
3. For an existing publication, the server samples stop pairs from the active release so that a connection removed from the proposed files can still be tested. It asks both engines about each pair at the same time. Losing even one sampled transit connection blocks the switch (`routing_corridors_lost`). A comparison error also blocks it (`routing_comparison_failed`). A journey that takes at least ten minutes longer is reported without blocking the switch.
4. If a check fails, the city stays on the current engine. After a successful switch, the previous engine is removed once requests in flight have had time to finish.

These checks sample journeys. A successful publication does not guarantee coverage of every stop pair or departure. During disaster recovery, `republish-all` rebuilds the exact active data and checks each feed without requiring the previous engine to be available.

The validator and the engines run inside the server image: the MobilityData validator is a Java program, and each MOTIS engine is a process of its own, supervised as described under "Run on a server". `TRANSITLOOM_DATA_DIR` sets the persistent directory for feeds, maps and releases (`/data` in the container).

To go back to the previous release, use the panel or:

```bash
go run ./cmd/transitloom rollback "Demo"
```

This rebuilds the exact earlier data with the same checks as any publish. Scheduled refreshes then stop publishing, as they would bring the bad data straight back, and raise an alert until someone publishes by hand. Rolling back again goes further back.

## Live data

In **Live data**, choose **Show fleet** to see positions from the last five minutes. The fleet summary, list and map use the agency vehicle API when enabled and the GPS bridge otherwise. The list and map refresh every 15 seconds while visible. They exclude vehicles from external GTFS-RT sources. **Position time** is the report timestamp, while **Panel refreshed at** shows when the panel last received data from the server.

A vehicle on the panel's map is not always visible to riders. It depends on the source:

| Vehicle source | Panel (**Show fleet**) | Public GTFS-RT of a published feed |
|---|---|---|
| Agency vehicle API | Shown when enabled, also during an outage: the panel does not switch to GPS. | Never included. |
| GPS bridge | Shown when the agency vehicle API is disabled or not set up. | Every current position is included, even while the panel shows the agency vehicle API. |
| External GTFS-RT address | Not shown. | Passed through, with active panel alerts and GPS positions added. |

To check what riders can see, open `/feeds/<feed id>/gtfs-rt/vehicle-positions`. A 502 answer means the external source is unavailable, not that there are no vehicles.

Search by vehicle ID or filter by line and trip match. Select a vehicle in either view to see its nearby stop and estimated deviation from the timetable. For agency API vehicles, the details also explain the [trip decision](#trip-decisions). The map covers every page of results. Select a numbered cluster to zoom in or **Show all** to reset the view. On smaller screens, switch between **List** and **Map**. If the map cannot load, the list remains available.

The **Live data** tab also manages three sources for passengers. These work independently of the panel's fleet selection.

- **Passenger alerts:** operators can publish immediate service alerts (delays, detours, suspended or modified service) for the whole agency, a line or a stop, with an optional end time. Alerts appear at once on `/v1/plan` legs and as GTFS-RT `Alert` entities on `/feeds/<feed id>/gtfs-rt` without rebuilding the routing engine.
- **Vehicle GPS bridge** lets agencies without a GTFS-RT server push raw positions to `POST /v1/realtime/<feed id>/vehicles`. Authenticate with `X-Vehicle-Key`. An administrator or the feed's editor creates the key on the **Live data** tab. Transitloom shows it once and replaces the old key immediately. The city's API key cannot write positions.
- **External GTFS-RT address:** a feed can also point to an upstream GTFS-RT URL, read by the routing engine at publish time (publish from the panel to apply a URL change to the engine at once). Trip IDs in the upstream feed must match the published GTFS. When an upstream URL is unreachable, the engine falls back to scheduled times until it answers again; treat engine logs as secret if the URL carries an access key.

### Sending GPS positions

Send `id`, `latitude` and `longitude` for each vehicle in the `vehicles` array. Optional fields include `line`, `tripId`, `serviceStatus`, `bearing`, `speedKmh` and `recordedAt`. Use an RFC 3339 measurement time such as `2026-11-25T06:12:00Z`. If omitted, the server uses `timestamp` in the same format or the receipt time. Reports more than five minutes old, more than two minutes ahead of the server, or older than the vehicle’s current position are ignored.

The response counts stored reports in `accepted` and assigned trips in `matchedTrips`. Each current position appears as a GTFS-RT 2.0 `VehiclePosition` for up to five minutes after recording.

- Include the current GTFS `tripId` with every position. **When the route runs more than once on that service day**, include the independently recorded dispatch date `startDate` (YYYYMMDD) and scheduled first departure `startTime` (HH:MM:SS, including times after 24:00:00). Older devices that omit these fields now supply positions only on such routes. Looking up the time from the reported ID would defeat the cross-check.
- Supply `directionId` (0 or 1) to distinguish departures at the same time in opposite directions. Unresolved ties, duplicate trip IDs, frequency templates and schedule relationships other than `SCHEDULED` suppress the assignment. All supplied fields must agree with the active schedule.
- To report progress, send `stopId`, `currentStopSequence` (zero is valid) and `currentStatus` (`STOPPED_AT`, `IN_TRANSIT_TO` or `INCOMING_AT`). A vehicle in transit can be closer to the previous stop. The reported stop must match the nearest visit or, while moving, the next visit. A stopped report must be within 250 metres of that stop.
- Two contradictory observations for the same vehicle at the same instant suppress the trip until a new measurement. When a confirmed ID changes within two minutes, a newer measurement must repeat the new ID. Send `recordedAt` so retries retain their original time.
- Unverified positions carry no trip, stop or delay. A device supplying a consistently wrong ID and matching dispatch information can still misidentify a trip. Omit the ID if the device cannot verify it. Set `serviceStatus` to `outOfService` for off-duty vehicles. Unrecognized values also suppress the trip. An omitted status, `unknown` or `inService` allows the usual checks.

See the [GPS field replay](docs/gps-field-replay.md) for the recorded sample, comparison method and offline test.

### Managing an agency vehicle API

Each feed can have one private vehicle API. Only the city's administrators and editors assigned to the feed can manage it.

1. Open **Live data → Data connections → Agency vehicle API**. Enter the public HTTPS address, choose authentication and enter the key in its own field if required. The default polling interval is 30 seconds.
2. Choose **Test connection** to check the response and trip matches without changing the live fleet. The Transitloom server contacts the agency. Panel refreshes only read the local snapshot.
3. Select **Use this API for fleet tracking** and choose **Save and enable**. Check **Last successful fetch** and **Next attempt** in the fleet overview. If the agency rejects access, correct the settings and save to resume polling.
4. Clear the checkbox and save to return to GPS. **Delete connection** also removes the stored credential. Neither action changes passenger feeds.

For programmatic access, use a signed-in panel session and the following endpoints under `/admin/v1/feeds/{feedID}`.

| Method and path | Behavior |
|---|---|
| `GET /vehicle-source` | Returns `{"configured":false}` or the settings, `hasSecret`, `revision` and an `ETag`. An enabled source includes `sourceStatus`. |
| `POST /vehicle-source/test` | Fetches and matches a draft once. Returns `hasSchedule` and `stats` with total, valid, stale, future, matched, uncertain, unmatched and off-duty counts. It judges a first measurement, so vehicles without a trip ID may stay uncertain. Leaves the configuration, polling schedule and fleet unchanged. |
| `PUT /vehicle-source` | Saves the settings and updates polling immediately. Set `enabled` to false to switch the panel back to GPS while keeping the configuration. |
| `DELETE /vehicle-source` | Send the saved `ETag` as `If-Match` to stop polling and remove the settings and credential. |

For example, test this JSON with the agency's address before sending it to the save endpoint.

```json
{"enabled":true,"url":"https://agency.example/vehicles","authKind":"none","intervalSeconds":30}
```

Include `revision` from the last read when updating or testing an existing configuration. For authenticated sources, provide `secret` on creation or replacement. Omit it to reuse a saved credential for the same URL and authentication method. Responses exclude credentials. History records the action and feed without the URL or credential. A revision conflict returns HTTP 409. Provider failures during a test return HTTP 422 with an `errorCode`, even if the provider rejected the credentials. HTTP 401 indicates a missing or expired panel session.

`GET /vehicles` and `GET /service-alerts` both report `source` as `gps` or `agencyApi`. For `agencyApi`, `sourceStatus` includes the revision, state (`waiting`, `live` or `error`), attempt and success times, next attempt, error code and matching report. Its vehicles carry `matchStatus`, `matchMethod` and, without a trip, `matchReason`. The summary adds `uncertainVehicles`, `unmatchedVehicles` and `offDutyVehicles`. GPS answers omit these fields. The list starts empty and stays on the agency API during an outage. Private positions never enter public GTFS-RT feeds or affect their live indicator.

### Agency API polling

Only `transitloom serve` polls enabled sources. Run a single serving process per installation.

The server reloads enabled sources at startup and checks for changes every 30 seconds. It spreads initial requests over 15 seconds and allows one outstanding request per feed and four in total, including connection tests. Each HTTPS GET has a 10-second deadline. A successful response must be HTTP 200 with `application/json`, at most 5 MiB after decompression and up to 2,000 vehicles. Redirects are rejected.

Successful responses replace the private in-memory list. An explicit `{"vehicles":[]}` clears it. Failed requests preserve the last good positions until five minutes after their measurement times. Polling runs every 15, 30 or 60 seconds. Network and server failures double the interval up to five minutes. For 429 and 503, a [Retry-After](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3) deadline can extend the wait. A 401 or 403 pauses polling until the configuration changes or the server restarts. Restarting clears the list and retry state.

Each vehicle needs a unique `id`, WGS84 `latitude` and `longitude`, and an RFC 3339 measurement time in `recordedAt`. Use the published GTFS route ID or short name for `line` and the assigned GTFS trip ID for `tripId`. Omit either field if unknown. The optional `serviceStatus` describes the vehicle's duty at measurement time.

```json
{
  "vehicles": [
    {"id":"bus-12","latitude":38.4189,"longitude":27.1287,"recordedAt":"2026-12-18T09:12:00+03:00","line":"M1","tripId":"T1","serviceStatus":"inService"},
    {"id":"bus-15","latitude":38.4195,"longitude":27.1293,"recordedAt":"2026-12-18T09:12:00+03:00","serviceStatus":"outOfService"}
  ]
}
```

`serviceStatus` accepts `inService`, `outOfService` and `unknown`. Omission means `unknown`.

### Trip decisions

Every vehicle from the agency API gets one of four statuses. The trip, stop and delay stay empty unless the status is `matched`.

| Status | Meaning |
|---|---|
| `matched` | One trip fits. `matchMethod` says why: `reported` (the agency's trip ID passed the checks), `continuity` (the vehicle still follows a trip the agency reported) or `inferred` (estimated from the timetable). |
| `uncertain` | Several trips fit, or the agency's trip ID, line or status contradicts the timetable or the previous trip. |
| `unmatched` | No trip fits the position and time, or there is no published schedule. |
| `offDuty` | The agency reported `outOfService`, even if it also sent a trip ID. |

A reported trip ID must fit the line, local service day, trip window and distance to a stop. Without one, the server names a trip only if it fits at least two minutes better than any other. It then follows that trip while measurements arrive no more than two minutes apart. A new publication, changed settings or a server restart starts over.

Send `tripId` whenever possible. From positions alone, a bus running a whole headway late looks exactly like the next bus on time, and an off-duty bus on the route looks like one in service. The server estimates the wrong trip in both cases. It marks these as `inferred`, never as confirmed. A plausible but wrong `tripId` cannot be detected either.

The [GPS push endpoint](#sending-gps-positions) requires an explicit trip ID for each assignment.

### Agency API credentials

Use a public HTTPS endpoint on port 443 with no user information, query or fragment. Keep credentials out of the path. The available modes are `none`, `bearer` (`Authorization: Bearer …`) and `apiKey` (`X-API-Key`). A token must contain 1–8,192 printable ASCII characters without spaces. Changing the exact URL or authentication method requires a new credential for authenticated access. Switching to `none` removes the stored credential.

Transitloom uses [AES-256-GCM with a random nonce](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce) to bind each encrypted credential to its feed, URL and authentication method. Set `TRANSITLOOM_VEHICLE_SOURCE_KEY_FILE` to a file containing exactly 32 random binary bytes. The server reads it at startup. Without a usable key, authenticated requests fail closed and operators can still disable or remove a source.

For a first installation on Linux, run the following as root. The existence check protects an existing key. Keep an independent, access-controlled backup of the key outside the installation.

```bash
install -d -m 0700 /etc/transitloom/vehicle-source
(
  set -eu
  umask 077
  key=/etc/transitloom/vehicle-source/vehicle-source.key
  test ! -e "$key"
  openssl rand -out "$key" 32
  chown 10001:10001 "$key"
  chmod 0400 "$key"
)
```

For the server Compose installation, set `TRANSITLOOM_VEHICLE_SOURCE_KEY_FILE=/run/secrets/vehicle-source.key` in `.env`. Add this read-only file mount to `compose.override.yaml` next to `compose.yaml`, then run `docker compose up -d api`. For a native installation, use the host path and give the service account read access.

```yaml
services:
  api:
    volumes:
      - /etc/transitloom/vehicle-source/vehicle-source.key:/run/secrets/vehicle-source.key:ro
```

**Recovery and rotation.** The standard backup includes the database, `.env` and `DATA_DIR`. Store the key and the override separately. Restore the matching key and mount before starting the recovered API. If the key is lost, obtain replacement credentials from each agency. Generating another key alone cannot unlock existing records.

For planned rotation, disable authenticated sources, back up the database and retain its corresponding key separately. Create a fresh key at a new path, update the mount and run `docker compose up -d --force-recreate api`. Save a replacement credential for every affected source, including previously disabled ones. Verify each credential before resuming its original schedule. Revoke superseded tokens and keep previous installation keys only while their backups require them. See the [OWASP guidance on secret rotation and recovery](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html).

## Feed addresses

Each agency in the running release is served on the city's registered host, with no key:

- `GET /feeds/<feed id>/gtfs.zip`: the GTFS file the running engine was built from, with the panel's corrections. It has an `ETag` and answers range requests.
- `GET /feeds/<feed id>/gtfs-rt`: the agency's GTFS-RT v2.0 feed. When an external GTFS-RT URL is set, Transitloom caches upstream responses for 15 seconds (re-checking that the host resolves to a public address) and appends any active panel alerts and GPS positions; when no external URL is set, Transitloom synthesizes the GTFS-RT feed directly from active panel alerts and live vehicles; while neither is active the feed is valid and empty.
- `GET /feeds/<feed id>/gtfs-rt/alerts`, `/vehicle-positions` and `/trip-updates`: the same feed with only that kind of live data, for apps that read each kind from its own address.

On another host, for a feed that is not published, or for an unknown id, all of them answer 404. The panel lists these addresses under **Publications**. Give them to Google Maps, Moovit and other apps. `/feeds/*` is served by the server itself.

## Keep data current

`refresh-all` re-checks sources for published cities. A pending draft stays out of the nightly release even if it passed validation. If a source changes and the corrected file fails validation, the agency keeps its currently published file while its service period remains valid. An agency with no previous release stays offline in either case. Other agencies can still update.

The engine rebuilds when the selected files change or the engine is over 30 days old. A failed build leaves the running engine in place. The exit code is 0 when all cities are fine, 2 otherwise.

```bash
go run ./cmd/transitloom refresh-all
```

Cities must be published once by hand first, which also records the map to use.

To run it every night inside the server, set `TRANSITLOOM_REFRESH_AT` to a local time such as `04:00`. On a server it is set as `TRANSITLOOM_REFRESH_AT` in `.env`. It is off when empty.

Each refresh stores alerts when a source is rejected, published data ends within 14 days, no valid data is left, or publishing fails. City admins see them in the data panel. Set `TRANSITLOOM_ALERT_WEBHOOK` (in `.env` on a server) to also get them on a webhook, which receives a JSON `text` field as Slack and similar tools expect.

## Monitoring

The server checks itself every minute. `/livez` answers while the process runs, and `/healthz` only while the database answers too. It asks each city's engine for its map, which three failed checks in a row report as down, and reads each engine's `/metrics` for a city whose feeds have a live-data address, which ten checks in a row with trips running and no live times report. It also checks the disk that holds `DATA_DIR` (under 10 percent or 5 GB free), and the backup marker `DATA_DIR/last-backup`, which `backup.sh` writes after each complete backup (more than 26 hours old is reported). Each problem alerts once when it starts and once when it ends. Only one server copy runs a check at a time. An installed certificate is checked too, and warns at 30, 14 and 7 days before it expires and when it has expired.

Alerts go to the panel and to `TRANSITLOOM_ALERT_WEBHOOK`; without it, they show only in the panel. Disk, backup and certificate alerts are labelled "Server". The panel's "System status" block shows the same state for the city's admin.

`TRANSITLOOM_HEARTBEAT_URL` is pinged after each check, so an outside service can report when the whole server is gone. Nothing on the server can report that itself, so also point an outside uptime check at `https://<site>/healthz`, which answers 503 when the database does not. A failed backup is noticed within about a day.

## Limits

Each city may make 600 requests per minute by default. To change this:

```bash
go run ./cmd/transitloom city-set-limit "Demo" 1200
```

## Replace an API key

The new key is printed once and the old one stops working immediately.

```bash
go run ./cmd/transitloom city-rotate-key "Demo"
```

## Tests

Run the server's tests from the repository root:

```bash
go test ./...
```

Database tests run when `TRANSITLOOM_TEST_DATABASE_URL` points at a PostgreSQL server. Any database user that may create databases will do. To start one with Docker:

```bash
docker run -d --name transitloom-gotest -e POSTGRES_PASSWORD=test -p 5434:5432 postgres:18-alpine
TRANSITLOOM_TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:5434/postgres go test ./...
```

To run the optional vehicle API pilot, use the same test database. It creates a synthetic timetable and two private agencies, serves vehicle JSON over local HTTPS and checks 0, 1, 500 and 2,000 vehicles per agency. No agency credentials or GPS devices are needed.

```bash
TRANSITLOOM_TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:5434/postgres go test -tags pilot -count=1 -v -run '^TestPilot' ./internal/vehiclepull
```

The load test runs 30 paired pulls per case with the wait between pulls removed. It times local HTTP responses for five concurrent panel readers after each pull. The disconnect test runs on real timers for about 45 seconds. The longer outage and 30-minute freshness tests use a virtual clock. Read the accuracy counts in the verbose output before choosing a feed. `TestPilotFleetComparison` replays the same journeys through the original stateless matcher and the private agency API matcher. `TestPilotFleetSweep` repeats them for other headways and delays. Both matchers can infer incorrect trips for delayed or off-duty buses. To test the public GPS bridge against known assignments, run `go test -tags pilot -run '^TestPilotGPSBridge$' -v ./internal/vehiclepull`. This replay counts incorrect assignments and positions without a trip separately.

The web app's tests, lint and build:

```bash
npm --prefix web test
npm --prefix web run lint
npm --prefix web run build
```

## Repository layout

| Path | Contents |
|---|---|
| `cmd/transitloom` | The server and its command line: `serve`, `migrate`, `help` and the administration commands |
| `internal` | The server's modules, one per folder; [internal/README.md](internal/README.md) has the code conventions |
| `ee` | Enterprise features: users, history and publish approval |
| `web` | The data panel with its route preview, the setup wizard, the docs and the landing page |
| `deploy` | Single-server install, backup and restore scripts, and the Compose file |
| `scripts` | The validator script, and `dev.sh` for development |
| `Dockerfile` | Builds the server image |
| `reports` | Generated data quality reports |

# Contributing to Transitloom

Thank you for helping. Transitloom exists so that no city's buses are missing from the map: every contribution that helps an agency publish correct, current data makes transit easier to use for someone.

## Where help is most useful

- **Your city's data.** Every agency's GTFS has its own quirks. If Transitloom rejects, mangles or cannot edit a real feed, an issue with the feed (or a small sample of it) is valuable, and a fix is more so.
- **More of GTFS and GTFS-RT.** Live data covers service alerts, vehicle positions and trip updates today. GTFS-Fares v2 and GTFS-Flex are open ground.
- **Languages.** The interface is written in English with a Turkish translation. A new language needs a table like `web/src/i18n.tr.ts` and a place in `web/src/i18n.ts`.
- **Documentation**, in the README and in `web/src/docs/content.tsx`, especially from people installing Transitloom for the first time.

For anything larger than a fix, open an issue first, so that we can agree on the approach before you spend time on it.

## Setting up

You need Go 1.25 or newer, Node.js 22 and Docker. Then one command starts PostgreSQL, the server and the web app, and creates a demo city:

```bash
scripts/dev.sh
```

It prints where the panel is and where the sign-in was saved. The first run also downloads MOTIS 2.11.4 into `.data/motis` (macOS arm64, Linux amd64 or arm64). The GTFS validator runs with Java when `GTFS_VALIDATOR_JAR` points to its jar, and through its Docker image otherwise, so Docker is still needed for PostgreSQL. [ARCHITECTURE.md](ARCHITECTURE.md) is a short map of the code and of how data moves through it.

Before sending a change, run the tests. The server's database tests need a PostgreSQL server (see the README's "Tests" section).

```bash
go test ./...
npm --prefix web test && npm --prefix web run lint && npm --prefix web run build
```

## How the code is written

- **Server code** follows [internal/README.md](internal/README.md): one module per folder under `internal/`, the standard library and `github.com/jackc/pgx/v5` only, and tests next to the code. Run `gofmt -l .`, `go vet ./...` and `go build ./...` before you send a change.
- **Web code** is React with TypeScript under `web/src`. Use the helpers and patterns the surrounding code uses, and keep changes small and focused.
- **English is the source language.** Write interface text in English inside `t()` or `msg()`, and add its Turkish to `web/src/i18n.tr.ts`. Messages the server sends to a screen are English sentences; add their Turkish to the `server` table in the same file. The web tests fail when a translation is missing.
- **Tests come with behaviour.** A change in what the server or the panel does comes with a test that shows it.
- **Commit messages** start with a short sentence in the imperative ("Show the stop count in the history"), followed by why, when it is not obvious.

## Releases

A release is a version tag of the form `vX.Y.Z`. Write the release notes in the tag, because the panel shows them to administrators, so the tag must be annotated:

```bash
git tag -a v0.2.0 -m "Release notes" && git push origin v0.2.0
```

Pushing the tag runs `.github/workflows/release.yml`. It builds the image for amd64 and arm64 with that version, pushes it to GitHub Container Registry, signs it with cosign (keyless, for the workflow's identity) and creates the GitHub release from the tag's message. The release is created last, so the panels offer only releases whose image is signed. Servers accept only images signed for their tag by this workflow.

## Core and Enterprise

Two places hold the Enterprise features, under the Transitloom Enterprise License: `ee/` and `web/src/panel/enterprise/`. Everything else is the AGPL core, and it stays that way: core features are not moved into the Enterprise folders.

Pull requests to the Enterprise folders are not accepted from outside contributors. A core change that an Enterprise feature depends on is welcome.

## Licensing your contribution

Contributions to the core are accepted under the AGPL-3.0, the license of the code they change, with no separate agreement to sign. To certify that you have the right to submit your change under that license, sign off each commit with the [Developer Certificate of Origin](https://developercertificate.org/):

```bash
git commit -s
```

This adds a `Signed-off-by:` line with your name and email.

## Security

Do not open a public issue for a security problem. Report it privately through GitHub's "Report a vulnerability" button on the repository's Security tab.

## Conduct

Be kind and assume good intent. Agencies, riders and contributors come from many places and languages; write so that someone reading in their second language can follow you.

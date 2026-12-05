# Server code conventions

The server is one Go binary, `cmd/transitloom`. These rules hold for every package under `internal/` and `ee/`.

## Layout

- `internal/platform/*`: shared plumbing. `config` (environment), `db` (pool and migrations), `dbtest` (a fresh database per test), `httpx` (JSON helpers), `ids` (UUIDv7), `process` (outside tools), `auth` (the signed-in panel user), `gtfs` (CSV inside GTFS zips).
- `internal/<module>`: one module per folder: `cities`, `license`, `accounts`, `feeds`, `realtime`, `routing`, `editing`, `publishing`, `setup`, `health`.
- `ee/<module>`: Enterprise features, under the Enterprise License. Core code never imports `ee/`; `cmd/transitloom` wires them in.

## Rules

- **Dependencies:** the standard library and `github.com/jackc/pgx/v5` only. Do not add a module to `go.mod`.
- **Database:** each module owns one PostgreSQL schema named after it and keeps numbered SQL files in `migrations/` (`001_initial.sql`, ...), embedded and exposed as `func Migrations() db.Migrations`. No other module reads or writes its tables: it calls the module's Go functions. Use pgx directly with hand-written SQL. Columns in `snake_case`. IDs are `uuid` made by `ids.New()`, passed around as strings. Times are `timestamptz`.
- **HTTP:** Go 1.22 patterns on `http.ServeMux` (`mux.Handle("GET /admin/v1/feeds/{feedID}", ...)`). Each module has `func (m *Module) Routes(mux *http.ServeMux)`. Answer errors with `httpx.Error` / `httpx.BadRequest` etc., which write `{"error": "..."}`. Check path IDs with `ids.Valid` and answer 404 when they are not UUIDs.
- **JSON:** the paths, status codes and JSON field names stay exactly as the web app (`web/src`) uses them today; field names are camelCase. When in doubt, read the web code that calls the endpoint.
- **Panel sign-in:** handlers behind sign-in get the user with `auth.UserFrom(r.Context())`. Modules receive the accounts module's `RequireUser` as an `httpx.Middleware`; they never import `accounts`.
- **Between modules:** a module that needs another declares a small interface in its own package with only the methods it calls, and takes it in its constructor. `cmd/transitloom` connects them.
- **Logging:** `log/slog`. Never log API keys, passwords, tokens or full live-data addresses (they often carry keys): log the host only.
- **Text:** user-facing messages are in English; the web app translates them.
- **Comments:** only the why the code cannot show, one line. No comments that repeat the code.
- **Tests:** next to the code (`x_test.go`). Logic gets unit tests. Database code gets tests with `dbtest.New(t, Migrations())`, which skip unless `TRANSITLOOM_TEST_DATABASE_URL` is set. HTTP handlers are tested with `httptest`.
- **Done means:** `gofmt -l .` prints nothing, `go vet ./...` and `go build ./...` pass, and `TRANSITLOOM_TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:5434/postgres go test ./internal/...` passes.

## Behaviour

The web app (`web/src`) is the contract: paths, status codes and JSON shapes stay as it uses them. Features a self-hosted install does not need (signups, trials, uploaded per-city certificates, an observatory, usage billing, a separate main site) are left out on purpose; do not add them back.

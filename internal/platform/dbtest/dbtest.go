// Package dbtest gives a test its own empty database, with the given modules migrated.
//
// Set TRANSITLOOM_TEST_DATABASE_URL to a PostgreSQL server where the user may create databases, for
// example the one scripts/dev.sh starts. Tests that need it are skipped when it is not set.
package dbtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/austeralabs/transitloom/internal/platform/db"
	"github.com/austeralabs/transitloom/internal/platform/ids"
)

const Env = "TRANSITLOOM_TEST_DATABASE_URL"

func New(t testing.TB, sets ...db.Migrations) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv(Env)
	if base == "" {
		t.Skip(Env + " is not set")
	}
	ctx := context.Background()
	admin, err := db.Open(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_" + strings.ReplaceAll(ids.New(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
		admin.Close()
	})
	if err := db.Migrate(ctx, pool, sets...); err != nil {
		t.Fatal(err)
	}
	return pool
}

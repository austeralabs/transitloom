// Package db opens the PostgreSQL pool and applies each module's migrations.
//
// Every module owns one PostgreSQL schema and keeps its migrations as numbered SQL files
// (001_initial.sql, 002_...) in an embedded folder. Migrate applies the ones not yet recorded, each in a
// transaction, in file-name order.
package db

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	return pool, nil
}

// Migrations is one module's set of SQL files.
type Migrations struct {
	Module string
	Files  fs.FS
}

// Migrate applies every module's pending migrations, in the order given.
func Migrate(ctx context.Context, pool *pgxpool.Pool, sets ...Migrations) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.schema_migrations (
		module text NOT NULL, name text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now(),
		PRIMARY KEY (module, name))`); err != nil {
		return err
	}
	for _, set := range sets {
		names, err := fs.Glob(set.Files, "*.sql")
		if err != nil {
			return err
		}
		sort.Strings(names)
		for _, name := range names {
			if err := apply(ctx, pool, set, name); err != nil {
				return fmt.Errorf("migration %s/%s: %w", set.Module, name, err)
			}
		}
	}
	return nil
}

func apply(ctx context.Context, pool *pgxpool.Pool, set Migrations, name string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Two copies starting at once must not both apply the same file.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7311)`); err != nil {
			return err
		}
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.schema_migrations WHERE module = $1 AND name = $2)`,
			set.Module, name).Scan(&done); err != nil || done {
			return err
		}
		sql, err := fs.ReadFile(set.Files, name)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(sql)) != "" {
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO public.schema_migrations (module, name) VALUES ($1, $2)`, set.Module, name)
		return err
	})
}

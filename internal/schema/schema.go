// Package schema holds the database schema as numbered SQL files and applies the ones a
// database hasn't had yet.
package schema

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrateLock is the advisory lock key that keeps two processes from migrating at once.
const migrateLock = 7_301_001

// Migrate applies, in file-name order, every migration the database hasn't had, each in its
// own transaction with its record in schema_migrations. Running it again changes nothing.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	if _, err := db.Exec(ctx, `create table if not exists schema_migrations (
		name       text primary key,
		applied_at timestamptz not null default now())`); err != nil {
		return fmt.Errorf("schema: create schema_migrations: %w", err)
	}
	for _, name := range names {
		if err := apply(ctx, db, name); err != nil {
			return err
		}
	}
	return nil
}

func apply(ctx context.Context, db *pgxpool.Pool, name string) error {
	sql, err := migrations.ReadFile(name)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Held until the transaction ends, so a second process waits, then sees the record.
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", migrateLock); err != nil {
			return fmt.Errorf("schema: lock for %s: %w", name, err)
		}
		var done bool
		if err := tx.QueryRow(ctx,
			"select exists (select 1 from schema_migrations where name = $1)", name).Scan(&done); err != nil {
			return fmt.Errorf("schema: check %s: %w", name, err)
		}
		if done {
			return nil
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("schema: apply %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, "insert into schema_migrations (name) values ($1)", name); err != nil {
			return fmt.Errorf("schema: record %s: %w", name, err)
		}
		return nil
	})
}

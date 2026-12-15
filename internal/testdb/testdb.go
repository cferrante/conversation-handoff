// Package testdb gives each test its own Postgres database, so tests never share rows.
//
// The server is reached through TEST_DATABASE_URL, a connection string for a database the
// test user may connect to with CREATEDB rights. It defaults to "dbname=postgres", which
// connects over the local Unix socket as the operating-system user.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/schema"
)

// Admin returns a pool on the server's admin database, closed when the test ends.
func Admin(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "dbname=postgres"
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("testdb: TEST_DATABASE_URL is not a valid connection string: %v", err)
	}
	t.Cleanup(pool.Close)
	// The pool connects lazily; ping now so an unreachable server is named as such.
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatalf("testdb: can't reach Postgres (is it running? TEST_DATABASE_URL sets where): %v", err)
	}
	return pool
}

// New creates a fresh, empty database and returns a pool on it. The pool is closed and the
// database dropped when the test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	admin := Admin(t)

	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("testdb: make a database name: %v", err)
	}
	name := "test_" + hex.EncodeToString(suffix)
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "create database "+ident); err != nil {
		t.Fatalf("testdb: create database (the test user needs CREATEDB): %v", err)
	}
	// Registered before the pool's Close, so it runs after it: cleanups run last-in, first-out.
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "drop database if exists "+ident+" with (force)"); err != nil {
			t.Errorf("testdb: drop database %s: %v", name, err)
		}
	})

	cfg := admin.Config().Copy()
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("testdb: connect to %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Migrated returns a pool on a fresh database with the schema applied.
func Migrated(t testing.TB) *pgxpool.Pool {
	t.Helper()
	db := New(t)
	if err := schema.Migrate(context.Background(), db); err != nil {
		t.Fatalf("testdb: apply the schema: %v", err)
	}
	return db
}

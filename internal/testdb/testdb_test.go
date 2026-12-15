package testdb_test

import (
	"context"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/testdb"
)

// Each call gives a fresh, empty database, so tests never see each other's rows.
func TestNewGivesEachCallAFreshDatabase(t *testing.T) {
	ctx := context.Background()
	a := testdb.New(t)
	b := testdb.New(t)

	var nameA, nameB string
	if err := a.QueryRow(ctx, "select current_database()").Scan(&nameA); err != nil {
		t.Fatalf("query on the first database: %v", err)
	}
	if err := b.QueryRow(ctx, "select current_database()").Scan(&nameB); err != nil {
		t.Fatalf("query on the second database: %v", err)
	}
	if nameA == nameB {
		t.Fatalf("both calls returned database %q; want two different databases", nameA)
	}

	if _, err := a.Exec(ctx, "create table marker (id int)"); err != nil {
		t.Fatalf("create a table in the first database: %v", err)
	}
	var tables int
	if err := b.QueryRow(ctx,
		"select count(*) from information_schema.tables where table_name = 'marker'").Scan(&tables); err != nil {
		t.Fatalf("look for the table in the second database: %v", err)
	}
	if tables != 0 {
		t.Fatalf("a table made in one test database is visible in another")
	}
}

// A database made for a test is dropped when the test ends, so runs don't leave databases
// behind.
func TestNewDropsTheDatabaseWhenTheTestEnds(t *testing.T) {
	ctx := context.Background()
	var name string
	t.Run("uses a database", func(t *testing.T) {
		db := testdb.New(t)
		if err := db.QueryRow(ctx, "select current_database()").Scan(&name); err != nil {
			t.Fatalf("query: %v", err)
		}
	})

	admin := testdb.Admin(t)
	var exists bool
	if err := admin.QueryRow(ctx,
		"select exists (select 1 from pg_database where datname = $1)", name).Scan(&exists); err != nil {
		t.Fatalf("look for the database: %v", err)
	}
	if exists {
		t.Fatalf("database %q still exists after its test ended", name)
	}
}

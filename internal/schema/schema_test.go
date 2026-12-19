package schema_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/schema"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

func migrated(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.New(t)
	if err := schema.Migrate(context.Background(), db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	return id
}

// conversation inserts a tenant, a brand and a conversation, and returns their ids.
func conversation(t *testing.T, db *pgxpool.Pool) (tenant, brand, conv uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tenant, brand, conv = newID(t), newID(t), newID(t)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"insert into tenants (id, name) values ($1, 'a tenant')", []any{tenant}},
		{"insert into brands (id, tenant_id, name) values ($1, $2, 'a brand')", []any{brand, tenant}},
		{"insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, '+15550100')", []any{conv, tenant, brand}},
	} {
		if _, err := db.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	return tenant, brand, conv
}

func TestMigrateCreatesTheTablesAndCanRunAgain(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	if err := schema.Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	for _, table := range []string{
		"tenants", "brands", "brand_numbers", "conversations", "messages", "jobs",
		"opt_outs", "outbound_messages", "handoffs",
	} {
		var n int
		if err := db.QueryRow(ctx,
			"select count(*) from information_schema.tables where table_schema = 'public' and table_name = $1",
			table).Scan(&n); err != nil {
			t.Fatalf("look for %s: %v", table, err)
		}
		if n != 1 {
			t.Errorf("table %s is missing", table)
		}
	}
}

// A provider retries a webhook with the same message id; the second copy must be refused by
// the database itself, whatever the code above it does.
func TestASecondMessageWithTheSameProviderIDIsRefused(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	tenant, brand, conv := conversation(t, db)
	insert := `insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
	           values ($1, $2, $3, $4, 'SM-1', '+15550199', 'hello')`
	if _, err := db.Exec(ctx, insert, newID(t), tenant, brand, conv); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err := db.Exec(ctx, insert, newID(t), tenant, brand, conv)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("second insert with the same provider id: got %v, want a unique violation (23505)", err)
	}
}

func TestANewBrandHasTheDefaultHandoffWords(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	_, brand, _ := conversation(t, db)
	var words []string
	if err := db.QueryRow(ctx, "select handoff_words from brands where id = $1", brand).Scan(&words); err != nil {
		t.Fatalf("read handoff words: %v", err)
	}
	if len(words) != 2 || words[0] != "agent" || words[1] != "human" {
		t.Fatalf("handoff_words = %v, want [agent human]", words)
	}
}

// The database refuses a badly formed customer number itself, whatever the code above it does.
func TestTheDatabaseRefusesACustomerNumberNotInE164Format(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	tenant, brand, _ := conversation(t, db)
	insert := "insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, $4)"
	for _, number := range []string{"(555) 0100", "15550100", "+05550100", "+1", "+1234567890123456", "+15550101\n", ""} {
		_, err := db.Exec(ctx, insert, newID(t), tenant, brand, number)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("customer number %q: got %v, want a check violation (23514)", number, err)
		}
	}
	if _, err := db.Exec(ctx, insert, newID(t), tenant, brand, "+123456789012345"); err != nil {
		t.Errorf("a 15-digit number: %v", err)
	}
}

// A database from before the check may hold a badly formed number. The upgrade then stops,
// names the check and leaves the database as it was, rather than change a customer's number.
func TestAnUpgradeStopsAtABadlyFormedCustomerNumber(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	tenant, brand, conv := conversation(t, db)
	// Back to the schema before the check.
	for _, sql := range []string{
		"alter table conversations drop constraint if exists customer_number_is_e164",
		"delete from schema_migrations where name like '%/0004_%'",
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, "insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, '(555) 0100')",
		newID(t), tenant, brand); err != nil {
		t.Fatal(err)
	}
	err := schema.Migrate(ctx, db)
	if err == nil || !strings.Contains(err.Error(), "customer_number_is_e164") {
		t.Fatalf("upgrade with a badly formed number: got %v, want an error naming customer_number_is_e164", err)
	}
	if _, err := db.Exec(ctx, "update conversations set customer_number = '+15550101' where id <> $1", conv); err != nil {
		t.Fatal(err)
	}
	if err := schema.Migrate(ctx, db); err != nil {
		t.Fatalf("upgrade once the number is mended: %v", err)
	}
	var kept int
	if err := db.QueryRow(ctx, "select count(*) from conversations").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 2 {
		t.Fatalf("%d conversations after the upgrade; want both", kept)
	}
}

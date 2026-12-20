package schema_test

import (
	"context"
	"errors"
	"os"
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
		"opt_outs", "outbound_messages", "handoffs", "brand_facts",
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

// A database made by the first release, 0.1.0, keeps every row when it is upgraded.
func TestAnUpgradeFromTheFirstReleaseKeepsEveryRow(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%.60s: %v", sql, err)
		}
	}
	exec("create table schema_migrations (name text primary key, applied_at timestamptz not null default now())")
	for _, name := range []string{"0001_initial.sql", "0002_message_to_number.sql", "0003_outbound_sent_at.sql"} {
		sql, err := os.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
		exec("insert into schema_migrations (name) values ($1)", "migrations/"+name)
	}
	tenant, brand, conv := conversation(t, db)
	exec("update conversations set state = 'waiting', version = 2")
	exec("insert into brand_numbers (number, tenant_id, brand_id) values ('55501', $1, $2)", tenant, brand)
	exec("insert into opt_outs (tenant_id, brand_id, customer_number) values ($1, $2, '+15550100')", tenant, brand)
	msg := newID(t)
	exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, 'SM-1', '55501', 'agent')`, msg, tenant, brand, conv)
	exec("insert into jobs (id, tenant_id, brand_id, conversation_id, message_id, attempts) values ($1, $2, $3, $4, $5, 7)", newID(t), tenant, brand, conv, msg)
	exec(`insert into outbound_messages (id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body)
		values ($1, $2, $3, $4, $5, '55501', '+15550100', 'hi')`, newID(t), tenant, brand, conv, msg)

	// Each table's rows as text, without the columns the upgrade adds.
	rows := func() map[string]string {
		t.Helper()
		got := map[string]string{}
		for _, table := range []string{"tenants", "brands", "brand_numbers", "conversations", "messages", "jobs", "opt_outs", "outbound_messages"} {
			var text string
			if err := db.QueryRow(ctx, "select string_agg((to_jsonb(r) - 'failures' - 'held_until' - 'waiting_since')::text, ' ') from "+table+" r").Scan(&text); err != nil {
				t.Fatalf("%s: %v", table, err)
			}
			got[table] = text
		}
		return got
	}
	before := rows()
	if err := schema.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for table, text := range rows() {
		if text != before[table] {
			t.Errorf("%s changed:\n%s\nwas:\n%s", table, text, before[table])
		}
	}
	var failures int
	if err := db.QueryRow(ctx, "select failures from jobs").Scan(&failures); err != nil || failures != 0 {
		t.Errorf("the old job has %d failures (%v); want 0, whatever its attempts", failures, err)
	}
}

// Criterion 19: a database made by the last release, 0.2.0, keeps its handoffs of every reason,
// and the new reason is accepted. One that isn't a reason is still refused.
func TestAnUpgradeFromTheLastReleaseKeepsEveryHandoff(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%.60s: %v", sql, err)
		}
	}
	exec("create table schema_migrations (name text primary key, applied_at timestamptz not null default now())")
	for _, name := range []string{"0001_initial.sql", "0002_message_to_number.sql", "0003_outbound_sent_at.sql",
		"0004_customer_number_is_e164.sql", "0005_handoffs.sql", "0006_job_failures.sql", "0007_waiting_since.sql"} {
		sql, err := os.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
		exec("insert into schema_migrations (name) values ($1)", "migrations/"+name)
	}
	tenant, brand, conv := conversation(t, db)
	exec("update conversations set state = 'waiting', version = 2, waiting_since = now()")
	handOff := func(reason string, errText *string) error {
		t.Helper()
		msg := newID(t)
		exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
			values ($1, $2, $3, $4, $5, '+15550199', 'hello')`, msg, tenant, brand, conv, msg.String())
		_, err := db.Exec(ctx, `insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason, error)
			values ($1, $2, $3, $4, $5, $6, $7)`, newID(t), tenant, brand, conv, msg, reason, errText)
		return err
	}
	failure := "an error"
	for reason, errText := range map[string]*string{"asked": nil, "possible_opt_out": nil, "failed": &failure} {
		if err := handOff(reason, errText); err != nil {
			t.Fatalf("%s: %v", reason, err)
		}
	}
	rows := func() string {
		t.Helper()
		var text string
		if err := db.QueryRow(ctx, `select string_agg(r, ' ' order by r) from (
			select to_jsonb(h)::text r from handoffs h union all select to_jsonb(c)::text from conversations c
			union all select to_jsonb(m)::text from messages m) all_rows`).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	before := rows()
	if err := schema.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if after := rows(); after != before {
		t.Errorf("the rows changed:\n%s\nwere:\n%s", after, before)
	}
	if err := handOff("no_answer", nil); err != nil {
		t.Errorf("no_answer: %v; want it accepted", err)
	}
	if err := handOff("no_answer", &failure); err == nil {
		t.Error("no_answer with an error was accepted; only a failure has one")
	}
	var pg *pgconn.PgError
	if err := handOff("other", nil); !errors.As(err, &pg) || pg.Code != "23514" {
		t.Errorf("a reason that isn't one: got %v, want a check violation (23514)", err)
	}
}

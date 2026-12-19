package handoff_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/handoff"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

// A message hands off at most once: saving it again after the conversation has gone back to
// the AI doesn't take it away a second time, and keeps the first reason.
func TestSavingTheSameMessageAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	db := testdb.Migrated(t)
	tenant, brand, conv, msg := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec("insert into tenants (id, name) values ($1, 't')", tenant)
	exec("insert into brands (id, tenant_id, name) values ($1, $2, 'b')", brand, tenant)
	exec("insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, '+15550100')", conv, tenant, brand)
	exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, 'SM-1', '+15550199', 'agent')`, msg, tenant, brand, conv)

	check := func(when, state string, version int64) {
		t.Helper()
		var s, reason string
		var v int64
		if err := db.QueryRow(ctx, `select c.state, c.version, h.reason from conversations c
			join handoffs h on h.conversation_id = c.id where h.message_id = $1`, msg).Scan(&s, &v, &reason); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if s != state || v != version || reason != "asked" {
			t.Errorf("%s: state %q, version %d, reason %q; want %s, %d, asked", when, s, v, reason, state, version)
		}
	}
	if err := handoff.Save(ctx, db, msg, handoff.Asked); err != nil {
		t.Fatal(err)
	}
	check("saved once", "waiting", 2)
	exec("update conversations set state = 'ai', version = version + 1")
	if err := handoff.Save(ctx, db, msg, handoff.PossibleOptOut); err != nil {
		t.Fatal(err)
	}
	check("saved again", "ai", 3)
}

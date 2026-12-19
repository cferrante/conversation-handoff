package pgqueue_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/queue/pgqueue"
	"github.com/cferrante/conversation-handoff/internal/queue/queuetest"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

func TestContract(t *testing.T) {
	queuetest.Run(t, func(t *testing.T) queuetest.Harness {
		db := testdb.Migrated(t)
		ctx := context.Background()
		tenant, brand := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		if _, err := db.Exec(ctx, "insert into tenants (id, name) values ($1, 't')", tenant); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "insert into brands (id, tenant_id, name) values ($1, $2, 'b')", brand, tenant); err != nil {
			t.Fatal(err)
		}
		customers := 0
		enqueue := func(t *testing.T, key uuid.UUID) uuid.UUID {
			t.Helper()
			msg, job := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			customers++
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{`insert into conversations (id, tenant_id, brand_id, customer_number)
				  values ($1, $2, $3, $4) on conflict do nothing`, []any{key, tenant, brand, fmt.Sprintf("+1555%07d", customers)}},
				{`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
				  values ($1, $2, $3, $4, $5, '+15550199', 'hello')`, []any{msg, tenant, brand, key, msg.String()}},
				{`insert into jobs (id, tenant_id, brand_id, conversation_id, message_id)
				  values ($1, $2, $3, $4, $5)`, []any{job, tenant, brand, key, msg}},
			} {
				if _, err := db.Exec(ctx, q.sql, q.args...); err != nil {
					t.Fatalf("enqueue: %v", err)
				}
			}
			return job
		}
		return queuetest.Harness{Queue: &pgqueue.Queue{DB: db}, Enqueue: enqueue}
	})
}

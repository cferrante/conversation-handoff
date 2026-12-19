// Package handoff moves a conversation to a person and keeps the reason.
package handoff

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Reason is why a message sends its conversation to a person.
type Reason string

const (
	Asked          Reason = "asked"            // the customer used one of the brand's handoff words
	PossibleOptOut Reason = "possible_opt_out" // it may be an opt-out written in a sentence
)

// DB is a connection pool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// saveSQL is one statement, so the row and the move are saved together or not at all. A
// message that already has a row adds nothing and moves nothing. Only state ai moves to
// waiting: in any other state a person already has, or is getting, the conversation.
const saveSQL = `
with saved as (
    insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason)
    select $1, tenant_id, brand_id, conversation_id, id, $3 from messages where id = $2
    on conflict (message_id) do nothing
    returning conversation_id)
update conversations c set state = 'waiting', version = c.version + 1
from saved where c.id = saved.conversation_id and c.state = 'ai'`

// Save records that message sends its conversation to a person, and moves the conversation
// to waiting if the AI still has it. Saving the same message again changes nothing.
func Save(ctx context.Context, db DB, message uuid.UUID, reason Reason) error {
	if _, err := db.Exec(ctx, saveSQL, uuid.Must(uuid.NewV7()), message, string(reason)); err != nil {
		return fmt.Errorf("handoff: save %s for message %v: %w", reason, message, err)
	}
	return nil
}

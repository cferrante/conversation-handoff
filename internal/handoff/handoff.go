// Package handoff moves a conversation to a person and keeps the reason.
package handoff

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Reason is why a message sends its conversation to a person.
type Reason string

const (
	Asked          Reason = "asked"            // the customer used one of the brand's handoff words
	PossibleOptOut Reason = "possible_opt_out" // it may be an opt-out written in a sentence
	Failed         Reason = "failed"           // handling it failed too many times
	NoAnswer       Reason = "no_answer"        // the AI has no answer for it in the brand's facts
)

// MaxError is how many characters of a failure's error are kept.
const MaxError = 500

// DB is a connection pool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// saveSQL is one statement, so the row and the move are saved together or not at all. A
// message that already has a row adds nothing and moves nothing. Nor does a failed one whose
// reply the provider confirmed: the customer has the answer, whatever went wrong after it. Nor
// does one the AI had no answer for, once the customer has opted out: that can happen while the
// AI works, and no one should be asked to write to them.
// Only state ai moves to waiting: in any other state a person already has, or is getting, the
// conversation.
const saveSQL = `
with saved as (
    insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason, error)
    select $1, m.tenant_id, m.brand_id, m.conversation_id, m.id, $3, $4 from messages m
    where m.id = $2
      and ($3 <> 'failed' or not exists (
          select 1 from outbound_messages o where o.reply_to = m.id and o.sent_at is not null))
      and ($3 <> 'no_answer' or not exists (
          select 1 from opt_outs x join conversations v on v.brand_id = x.brand_id and v.customer_number = x.customer_number
          where v.id = m.conversation_id))
    on conflict (message_id) do nothing
    returning conversation_id)
update conversations c set state = 'waiting', version = c.version + 1, waiting_since = now()
from saved where c.id = saved.conversation_id and c.state = 'ai'`

// Save records that message sends its conversation to a person, and moves the conversation
// to waiting if the AI still has it. Saving the same message again changes nothing.
func Save(ctx context.Context, db DB, message uuid.UUID, reason Reason) error {
	return save(ctx, db, message, reason, nil)
}

// SaveFailed is Save for a message that failed too many times, with the last error. The
// error is made storable first: a handoff refused because of its error would fail every time.
func SaveFailed(ctx context.Context, db DB, message uuid.UUID, errText string) error {
	text := storable(errText)
	return save(ctx, db, message, Failed, &text)
}

func save(ctx context.Context, db DB, message uuid.UUID, reason Reason, errText *string) error {
	if _, err := db.Exec(ctx, saveSQL, uuid.Must(uuid.NewV7()), message, string(reason), errText); err != nil {
		return fmt.Errorf("handoff: save %s for message %v: %w", reason, message, err)
	}
	return nil
}

// storable is the first MaxError characters of text, with a zero byte or bytes that aren't
// valid text, which Postgres refuses, replaced.
func storable(text string) string {
	text = strings.ReplaceAll(strings.ToValidUTF8(text, "\uFFFD"), "\x00", "\uFFFD")
	if r := []rune(text); len(r) > MaxError {
		text = string(r[:MaxError])
	}
	return text
}

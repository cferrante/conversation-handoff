package handoff_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/handoff"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

// message stores one message in a new conversation the AI has.
func message(t *testing.T) (db *pgxpool.Pool, exec func(sql string, args ...any), msg uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	db = testdb.Migrated(t)
	tenant, brand, conv := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	msg = uuid.Must(uuid.NewV7())
	exec = func(sql string, args ...any) {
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

	return db, exec, msg
}

// A message hands off at most once: saving it again after the conversation has gone back to
// the AI doesn't take it away a second time, and keeps the first reason.
func TestSavingTheSameMessageAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	db, exec, msg := message(t)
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

func saved(t *testing.T, db *pgxpool.Pool, msg uuid.UUID) (rows int, reason, errText, state string) {
	t.Helper()
	if err := db.QueryRow(context.Background(), `select count(h.id), coalesce(min(h.reason), ''), coalesce(min(h.error), ''), min(c.state)
		from messages m join conversations c on c.id = m.conversation_id left join handoffs h on h.message_id = m.id
		where m.id = $1`, msg).Scan(&rows, &reason, &errText, &state); err != nil {
		t.Fatal(err)
	}
	return rows, reason, errText, state
}

// The error may hold whatever another system answered, bytes Postgres refuses included. A
// handoff that couldn't be saved because of them would fail every time.
func TestAFailureIsSavedWhateverItsErrorHolds(t *testing.T) {
	db, _, msg := message(t)
	text := "answered 500: \x00\xff\xfe é" + strings.Repeat("ü", 600)
	if err := handoff.SaveFailed(context.Background(), db, msg, text); err != nil {
		t.Fatal(err)
	}
	rows, reason, got, state := saved(t, db, msg)
	if rows != 1 || reason != "failed" || state != "waiting" {
		t.Fatalf("%d rows, reason %q, state %q; want 1, failed, waiting", rows, reason, state)
	}
	if n := utf8.RuneCountInString(got); n != 500 {
		t.Errorf("the saved error has %d characters; want the first 500", n)
	}
	if !strings.HasPrefix(got, "answered 500: \uFFFD\uFFFD éüü") {
		t.Errorf("the saved error starts %.40q; want it readable, with the bad bytes replaced", got)
	}
}

// A reply the provider confirmed reached the customer, so its message didn't fail, even if the
// worker stopped before the job was marked done. An unconfirmed one may not have.
func TestAMessageWithAConfirmedReplyIsNotAFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		sentAt string
		rows   int
		state  string
	}{"confirmed": {"now()", 0, "ai"}, "not confirmed": {"null", 1, "waiting"}} {
		t.Run(name, func(t *testing.T) {
			db, exec, msg := message(t)
			exec(`insert into outbound_messages (id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body, sent_at)
				select $1, tenant_id, brand_id, conversation_id, id, to_number, '+15550100', 'a reply', `+tc.sentAt+` from messages where id = $2`,
				uuid.Must(uuid.NewV7()), msg)
			if err := handoff.SaveFailed(context.Background(), db, msg, "an error"); err != nil {
				t.Fatal(err)
			}
			if rows, _, _, state := saved(t, db, msg); rows != tc.rows || state != tc.state {
				t.Errorf("%d handoffs, state %q; want %d, %s", rows, state, tc.rows, tc.state)
			}
		})
	}
}

// A message can fail for the last time after another has already sent the conversation to a
// person. Its reason is kept too; the state and its version stay.
func TestAFailureInAWaitingConversationKeepsItsReason(t *testing.T) {
	db, exec, msg := message(t)
	exec("update conversations set state = 'waiting', version = 2")
	if err := handoff.SaveFailed(context.Background(), db, msg, "an error"); err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := db.QueryRow(context.Background(), "select version from conversations").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if rows, reason, _, state := saved(t, db, msg); rows != 1 || reason != "failed" || state != "waiting" || version != 2 {
		t.Errorf("%d rows, reason %q, state %q version %d; want 1, failed, waiting, 2", rows, reason, state, version)
	}
}

// Criterion 10, the saving part: the AI handing a message off saves its reason and the move.
func TestNoAnswerSendsTheConversationToAPerson(t *testing.T) {
	db, _, msg := message(t)
	if err := handoff.Save(context.Background(), db, msg, handoff.NoAnswer); err != nil {
		t.Errorf("Save: %v", err)
	}
	if rows, reason, _, state := saved(t, db, msg); rows != 1 || reason != "no_answer" || state != "waiting" {
		t.Errorf("%d rows, reason %q, state %q; want 1, no_answer, waiting", rows, reason, state)
	}
}

// Criterion 15: the customer texts STOP while the AI works on a question, and then the AI hands
// the question off. No one should be asked to write to them. Only an opt-out of this brand by
// this number counts, and the other reasons are kept as before.
func TestNoAnswerAfterAnOptOutSavesNothing(t *testing.T) {
	const optOut = "insert into opt_outs (tenant_id, brand_id, customer_number) select tenant_id, "
	for name, tc := range map[string]struct {
		optOut string
		reason handoff.Reason
		rows   int
		state  string
	}{
		"opted out":                      {optOut + "id, '+15550100' from brands where name = 'b'", handoff.NoAnswer, 0, "ai"},
		"another number opted out":       {optOut + "id, '+15550101' from brands where name = 'b'", handoff.NoAnswer, 1, "waiting"},
		"opted out of another brand":     {optOut + "id, '+15550100' from brands where name = 'other'", handoff.NoAnswer, 1, "waiting"},
		"opted out, but asked for human": {optOut + "id, '+15550100' from brands where name = 'b'", handoff.Asked, 1, "waiting"},
	} {
		t.Run(name, func(t *testing.T) {
			db, exec, msg := message(t)
			exec("insert into brands (id, tenant_id, name) select $1, id, 'other' from tenants", uuid.Must(uuid.NewV7()))
			exec(tc.optOut)
			if err := handoff.Save(context.Background(), db, msg, tc.reason); err != nil {
				t.Errorf("Save: %v", err)
			}
			if rows, _, _, state := saved(t, db, msg); rows != tc.rows || state != tc.state {
				t.Errorf("%d handoffs, state %q; want %d, %s", rows, state, tc.rows, tc.state)
			}
		})
	}
}

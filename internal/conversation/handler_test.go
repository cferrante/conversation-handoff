package conversation_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/queue"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

const (
	customer    = "+15550100"
	firstNumber = "+15550199"
	otherNumber = "+15550198"
)

// fakeAI counts calls and answers with a fixed reply.
type fakeAI struct{ calls int }

func (f *fakeAI) Reply(context.Context, ai.Request) (string, error) {
	f.calls++
	return "an AI reply", nil
}

// fakeSender records what it is asked to send.
type fakeSender struct {
	mu   sync.Mutex
	sent []conversation.Reply
}

func (f *fakeSender) Send(_ context.Context, r conversation.Reply) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, r)
	return nil
}

type fixture struct {
	t                   *testing.T
	db                  *pgxpool.Pool
	tenant, brand, conv uuid.UUID
	ai                  *fakeAI
	sender              *fakeSender
	handler             *conversation.Handler
}

// newFixture makes a brand with the given handoff words (nil for the default), sending from
// two numbers, and one conversation with a customer.
func newFixture(t *testing.T, handoffWords []string) *fixture {
	t.Helper()
	f := &fixture{t: t, db: testdb.Migrated(t), tenant: uuid.Must(uuid.NewV7()), brand: uuid.Must(uuid.NewV7()),
		conv: uuid.Must(uuid.NewV7()), ai: &fakeAI{}, sender: &fakeSender{}}
	f.exec("insert into tenants (id, name) values ($1, 't')", f.tenant)
	if handoffWords == nil {
		f.exec("insert into brands (id, tenant_id, name) values ($1, $2, 'b')", f.brand, f.tenant)
	} else {
		f.exec("insert into brands (id, tenant_id, name, handoff_words) values ($1, $2, 'b', $3)", f.brand, f.tenant, handoffWords)
	}
	for _, n := range []string{firstNumber, otherNumber} {
		f.exec("insert into brand_numbers (number, tenant_id, brand_id) values ($1, $2, $3)", n, f.tenant, f.brand)
	}
	f.exec("insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, $4)",
		f.conv, f.tenant, f.brand, customer)
	f.handler = &conversation.Handler{DB: f.db, AI: f.ai, Sender: f.sender}
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// receive stores a message the customer sent to number and handles its job.
func (f *fixture) receive(number, text string) uuid.UUID {
	f.t.Helper()
	msg := uuid.Must(uuid.NewV7())
	f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, $6, $7)`, msg, f.tenant, f.brand, f.conv, msg.String(), number, text)
	job := queue.Job{ID: uuid.Must(uuid.NewV7()), ConversationID: f.conv, MessageID: msg, Attempt: 1}
	if err := f.handler.Handle(context.Background(), job); err != nil {
		f.t.Fatalf("Handle(%q): %v", text, err)
	}
	return msg
}

func (f *fixture) state() (string, int64) {
	f.t.Helper()
	var s string
	var v int64
	if err := f.db.QueryRow(context.Background(), "select state, version from conversations where id = $1", f.conv).Scan(&s, &v); err != nil {
		f.t.Fatal(err)
	}
	return s, v
}

// A question while the AI has the conversation gets one AI reply, from the number the
// customer texted, carrying the state version the decision was made on.
func TestAQuestionGetsOneAIReplyFromTheNumberTexted(t *testing.T) {
	f := newFixture(t, nil)
	msg := f.receive(otherNumber, "what are your hours?")
	if f.ai.calls != 1 || len(f.sender.sent) != 1 {
		t.Fatalf("AI calls %d, replies %d; want 1 each", f.ai.calls, len(f.sender.sent))
	}
	r := f.sender.sent[0]
	want := conversation.Reply{ConversationID: f.conv, ReplyTo: msg, From: otherNumber, To: customer, Body: "an AI reply", Version: 1}
	if r != want {
		t.Fatalf("reply = %+v, want %+v", r, want)
	}
}

// Criterion 5, recording: STOP records an opt-out for the brand and that customer number,
// and the AI is not asked.
func TestStopRecordsAnOptOutAndAsksNoOne(t *testing.T) {
	f := newFixture(t, nil)
	f.receive(firstNumber, "STOP")
	var n int
	if err := f.db.QueryRow(context.Background(),
		"select count(*) from opt_outs where brand_id = $1 and customer_number = $2", f.brand, customer).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d opt-outs recorded for the brand and number; want 1", n)
	}
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Fatalf("AI calls %d, replies %d after STOP; want 0", f.ai.calls, len(f.sender.sent))
	}
	f.receive(otherNumber, "what are your hours?")
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Fatalf("an opted-out customer got AI calls %d, replies %d; want 0", f.ai.calls, len(f.sender.sent))
	}
}

// Criterion 6, state change: a handoff word moves the conversation to waiting and raises
// its version; the AI is not asked then or for any later message.
func TestAHandoffWordMovesToWaitingAndSilencesTheAI(t *testing.T) {
	f := newFixture(t, nil)
	f.receive(firstNumber, "can I talk to an agent?")
	if s, v := f.state(); s != "waiting" || v != 2 {
		t.Fatalf("state %q version %d after a handoff word; want waiting, 2", s, v)
	}
	f.receive(firstNumber, "hello? anyone there?")
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Fatalf("AI calls %d, replies %d after the handoff; want 0", f.ai.calls, len(f.sender.sent))
	}
	if s, v := f.state(); s != "waiting" || v != 2 {
		t.Fatalf("state %q version %d after a later message; want waiting, 2", s, v)
	}
}

func TestEachBrandsOwnHandoffWordsDecide(t *testing.T) {
	f := newFixture(t, []string{"representative"})
	f.receive(firstNumber, "agent")
	if s, _ := f.state(); s != "ai" || f.ai.calls != 1 {
		t.Fatalf("after 'agent': state %q, AI calls %d; want ai, 1", s, f.ai.calls)
	}
	f.receive(firstNumber, "representative please")
	if s, _ := f.state(); s != "waiting" {
		t.Fatalf("after 'representative': state %q; want waiting", s)
	}
}

// A job handled again after its reply was recorded, such as a retry after the provider
// failed, or a second run after a lease ran out, doesn't ask the AI again: the recorded reply
// goes to the sender, which sends it only if the provider hasn't confirmed it.
func TestARecordedReplyIsPassedOnWithoutAskingTheAIAgain(t *testing.T) {
	f := newFixture(t, nil)
	msg := f.receive(firstNumber, "what are your hours?")
	f.exec(`insert into outbound_messages (id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body)
		values ($1, $2, $3, $4, $5, $6, $7, 'the recorded reply')`,
		uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg, firstNumber, customer)

	job := queue.Job{ID: uuid.Must(uuid.NewV7()), ConversationID: f.conv, MessageID: msg, Attempt: 2}
	if err := f.handler.Handle(context.Background(), job); err != nil {
		t.Fatalf("Handle again: %v", err)
	}
	if f.ai.calls != 1 {
		t.Errorf("AI asked %d times; want once, before the reply was recorded", f.ai.calls)
	}
	if n := len(f.sender.sent); n != 2 || f.sender.sent[1].Body != "the recorded reply" {
		t.Fatalf("sender got %+v; want the recorded reply passed on again", f.sender.sent)
	}
}

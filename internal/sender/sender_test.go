package sender_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/sender"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

const (
	customer    = "+15550100"
	firstNumber = "+15550199"
	otherNumber = "+15550198"
	brand2Num   = "+15550197"
)

type fixture struct {
	t                     *testing.T
	db                    *pgxpool.Pool
	tenant, brand, brand2 uuid.UUID
	conv, conv2           uuid.UUID
	fake                  *fakeprovider.Server
	client                provider.Client
}

// newFixture makes a tenant with two brands: the first sends from two numbers, the second
// from one. The same customer has a conversation with each brand.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, db: testdb.Migrated(t), tenant: uuid.Must(uuid.NewV7()), brand: uuid.Must(uuid.NewV7()),
		brand2: uuid.Must(uuid.NewV7()), conv: uuid.Must(uuid.NewV7()), conv2: uuid.Must(uuid.NewV7()), fake: fakeprovider.New()}
	srv := httptest.NewServer(f.fake)
	t.Cleanup(srv.Close)
	f.client = &provider.HTTPClient{BaseURL: srv.URL}
	f.exec("insert into tenants (id, name) values ($1, 't')", f.tenant)
	for _, b := range []uuid.UUID{f.brand, f.brand2} {
		f.exec("insert into brands (id, tenant_id, name) values ($1, $2, 'b')", b, f.tenant)
	}
	f.exec("insert into brand_numbers (number, tenant_id, brand_id) values ($1, $2, $3), ($4, $2, $3), ($5, $2, $6)",
		firstNumber, f.tenant, f.brand, otherNumber, brand2Num, f.brand2)
	f.exec("insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, $4), ($5, $2, $6, $4)",
		f.conv, f.tenant, f.brand, customer, f.conv2, f.brand2)
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// reply stores an inbound message in conv, sent to number, and returns the reply the
// handler would decide on, at version 1.
func (f *fixture) reply(conv uuid.UUID, number string) conversation.Reply {
	f.t.Helper()
	b := f.brand
	if conv == f.conv2 {
		b = f.brand2
	}
	msg := uuid.Must(uuid.NewV7())
	f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, $6, 'hi')`, msg, f.tenant, b, conv, msg.String(), number)
	f.exec("insert into jobs (id, tenant_id, brand_id, conversation_id, message_id) values ($1, $2, $3, $4, $5)",
		uuid.Must(uuid.NewV7()), f.tenant, b, conv, msg)
	return conversation.Reply{ConversationID: conv, ReplyTo: msg, From: number, To: customer, Body: "an AI reply", Version: 1}
}

func (f *fixture) outbound() int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(context.Background(), "select count(*) from outbound_messages").Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) sender(c provider.Client) *sender.Sender {
	if c == nil {
		c = f.client
	}
	return &sender.Sender{DB: f.db, Provider: c}
}

func TestAReplyIsSentOnceAndRecorded(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, otherNumber)
	if err := f.sender(nil).Send(context.Background(), r); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := provider.Message{Key: r.ReplyTo.String(), From: otherNumber, To: customer, Body: "an AI reply"}
	if got := f.fake.Sent(); len(got) != 1 || got[0] != want {
		t.Fatalf("provider got %+v; want exactly %+v", got, want)
	}
	var confirmed bool
	if err := f.db.QueryRow(context.Background(),
		"select sent_at is not null from outbound_messages where reply_to = $1", r.ReplyTo).Scan(&confirmed); err != nil {
		t.Fatalf("read the outbound row: %v", err)
	}
	if !confirmed {
		t.Error("the outbound row doesn't record the provider's confirmation")
	}
}

// Criterion 5: after STOP to one of a brand's numbers, nothing goes to that customer from
// any of the brand's numbers, including a reply already decided; another brand still can.
func TestNothingIsSentToAnOptedOutNumberFromAnyOfTheBrandsNumbers(t *testing.T) {
	f := newFixture(t)
	inFlight := []conversation.Reply{f.reply(f.conv, firstNumber), f.reply(f.conv, otherNumber)}
	f.exec("insert into opt_outs (tenant_id, brand_id, customer_number) values ($1, $2, $3)", f.tenant, f.brand, customer)
	s := f.sender(nil)
	for _, r := range inFlight {
		if err := s.Send(context.Background(), r); err != nil {
			t.Fatalf("Send: %v", err)
		}
	}
	if got := f.fake.Sent(); len(got) != 0 {
		t.Fatalf("sent %+v to an opted-out customer; want nothing", got)
	}
	if n := f.outbound(); n != 0 {
		t.Fatalf("%d outbound rows for dropped replies; want 0", n)
	}
	if err := s.Send(context.Background(), f.reply(f.conv2, brand2Num)); err != nil {
		t.Fatalf("Send for the second brand: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 1 || got[0].From != brand2Num {
		t.Fatalf("the second brand's reply: provider got %+v; want one from %s", got, brand2Num)
	}
}

// Criterion 6: a reply decided while the AI had the conversation, arriving after the
// handoff, is dropped.
func TestAReplyInFlightDuringAHandoffIsDropped(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	f.exec("update conversations set state = 'waiting', version = version + 1 where id = $1", f.conv)
	if err := f.sender(nil).Send(context.Background(), r); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 0 {
		t.Fatalf("sent %+v after the handoff; want nothing", got)
	}
}

// Back in state ai but at a later version: the reply was decided on an older state and is
// dropped too.
func TestAReplyDecidedOnAnOlderVersionIsDropped(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	f.exec("update conversations set version = version + 2 where id = $1", f.conv)
	if err := f.sender(nil).Send(context.Background(), r); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 0 {
		t.Fatalf("sent %+v at a stale version; want nothing", got)
	}
}

// Criterion 2, the reply part: a redelivered job sends nothing new.
func TestARedeliveredReplyIsNotSentAgain(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	s := f.sender(nil)
	for i := 0; i < 3; i++ {
		if err := s.Send(context.Background(), r); err != nil {
			t.Fatalf("Send %d: %v", i+1, err)
		}
	}
	if got := f.fake.Sent(); len(got) != 1 {
		t.Fatalf("provider got %d messages; want 1", len(got))
	}
	if n := f.outbound(); n != 1 {
		t.Fatalf("%d outbound rows; want 1", n)
	}
}

// failOnce stands in for a crash between recording the send and the provider's answer.
type failOnce struct {
	next   provider.Client
	failed bool
	calls  int
}

func (c *failOnce) Send(ctx context.Context, m provider.Message) error {
	c.calls++
	if !c.failed {
		c.failed = true
		return errors.New("provider unreachable")
	}
	return c.next.Send(ctx, m)
}

// The send was recorded but the provider call failed: the job is retried, and the retry
// sends the recorded message, once.
func TestAFailedProviderCallIsRetriedAndSentOnce(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	flaky := &failOnce{next: f.client}
	s := f.sender(flaky)
	if err := s.Send(context.Background(), r); err == nil {
		t.Fatal("Send hid the provider's failure, so the job would be marked done")
	}
	if err := s.Send(context.Background(), r); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 1 || got[0].Key != r.ReplyTo.String() {
		t.Fatalf("provider got %+v; want the reply once", got)
	}
	if n := f.outbound(); n != 1 {
		t.Fatalf("%d outbound rows; want 1", n)
	}
}

// Once the provider has confirmed, a redelivery doesn't call it at all.
func TestAConfirmedSendDoesNotCallTheProviderAgain(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	counting := &failOnce{next: f.client, failed: true}
	s := f.sender(counting)
	for i := 0; i < 2; i++ {
		if err := s.Send(context.Background(), r); err != nil {
			t.Fatalf("Send %d: %v", i+1, err)
		}
	}
	if counting.calls != 1 {
		t.Fatalf("provider called %d times; want 1", counting.calls)
	}
}

// A second guard: a change of state that forgot to raise the version still stops the reply.
func TestAReplyIsDroppedWheneverTheStateIsNotAI(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	f.exec("update conversations set state = 'waiting' where id = $1", f.conv)
	if err := f.sender(nil).Send(context.Background(), r); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 0 {
		t.Fatalf("sent %+v in state waiting; want nothing", got)
	}
}

// whileSaving runs Send while a save of the same conversation is under way: save does what the
// webhook's transaction does, and commits only once Send is seen waiting for the conversation.
func (f *fixture) whileSaving(r conversation.Reply, save func(exec func(sql string, args ...any))) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := f.db.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	exec := func(sql string, args ...any) {
		f.t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			f.t.Fatalf("%.60s: %v", sql, err)
		}
	}
	exec("update conversations set customer_number = customer_number where id = $1", r.ConversationID) // the webhook's lock
	save(exec)
	sent := make(chan error, 1)
	go func() { sent <- f.sender(nil).Send(ctx, r) }()
	for waiting := false; !waiting; time.Sleep(5 * time.Millisecond) {
		if err := f.db.QueryRow(ctx, `select exists (select 1 from pg_stat_activity
			where datname = current_database() and wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			f.t.Fatalf("Send never waited for the save: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		f.t.Fatal(err)
	}
	if err := <-sent; err != nil {
		f.t.Fatalf("Send: %v", err)
	}
}

// A STOP being saved at the moment a reply is checked: the webhook answers "OK" when its save
// commits, and from then on nothing may be sent.
func TestAnOptOutSavedWhileTheReplyIsCheckedStopsIt(t *testing.T) {
	f := newFixture(t)
	f.whileSaving(f.reply(f.conv, firstNumber), func(exec func(string, ...any)) {
		exec("insert into opt_outs (tenant_id, brand_id, customer_number) values ($1, $2, $3)", f.tenant, f.brand, customer)
	})
	if got := f.fake.Sent(); len(got) != 0 {
		t.Errorf("sent %+v after the opt-out was saved; want nothing", got)
	}
}

// Criterion 23, the sender's part: a message saved after the AI was asked may change what the
// customer wants, so the reply is dropped and the newer message's turn answers both.
func TestAReplyIsDroppedOnceANewerMessageIsSaved(t *testing.T) {
	t.Run("before the check", func(t *testing.T) {
		f := newFixture(t)
		r := f.reply(f.conv, firstNumber)
		newer := f.reply(f.conv, firstNumber)
		for _, r := range []conversation.Reply{r, newer} {
			if err := f.sender(nil).Send(context.Background(), r); err != nil {
				t.Fatalf("Send: %v", err)
			}
		}
		if got := f.fake.Sent(); len(got) != 1 || got[0].Key != newer.ReplyTo.String() || f.outbound() != 1 {
			t.Errorf("sent %+v, %d recorded; want only the reply to the newer message", got, f.outbound())
		}
	})
	t.Run("during the check", func(t *testing.T) {
		f := newFixture(t)
		f.whileSaving(f.reply(f.conv, firstNumber), func(exec func(string, ...any)) {
			msg := uuid.Must(uuid.NewV7())
			exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
				values ($1, $2, $3, $4, 'SM-newer', $5, 'sorry, I meant exchange')`, msg, f.tenant, f.brand, f.conv, firstNumber)
			exec("insert into jobs (id, tenant_id, brand_id, conversation_id, message_id) values ($1, $2, $3, $4, $5)",
				uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg)
		})
		if got := f.fake.Sent(); len(got) != 0 {
			t.Errorf("sent %+v after a newer message was saved; want nothing", got)
		}
	})
	t.Run("in another conversation", func(t *testing.T) {
		f := newFixture(t)
		r := f.reply(f.conv, firstNumber)
		f.reply(f.conv2, brand2Num)
		if err := f.sender(nil).Send(context.Background(), r); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if got := f.fake.Sent(); len(got) != 1 {
			t.Errorf("sent %+v; want the reply, the newer message isn't this customer's", got)
		}
	})
}

// Criterion 25, the sender's part: once a reply is recorded the provider may have it, so it is
// sent as it was, whatever has arrived since.
func TestARecordedReplyIsSentThoughANewerMessageWaits(t *testing.T) {
	f := newFixture(t)
	r := f.reply(f.conv, firstNumber)
	s := f.sender(&failOnce{next: f.client})
	if err := s.Send(context.Background(), r); err == nil {
		t.Fatal("Send hid the provider's failure")
	}
	f.reply(f.conv, firstNumber)
	if err := s.Send(context.Background(), r); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := f.fake.Sent(); len(got) != 1 || got[0].Key != r.ReplyTo.String() {
		t.Errorf("sent %+v; want the recorded reply once", got)
	}
}

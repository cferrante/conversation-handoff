package conversation_test

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/facts"
	"github.com/cferrante/conversation-handoff/internal/queue"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

const (
	customer    = "+15550100"
	firstNumber = "+15550199"
	otherNumber = "+15550198"
)

// fakeAI counts calls, keeps the last request, and gives answer, or a fixed reply if it is empty.
type fakeAI struct {
	calls  int
	asked  ai.Request
	answer ai.Answer
}

func (f *fakeAI) Reply(_ context.Context, req ai.Request) (ai.Answer, error) {
	f.calls++
	f.asked = req
	if reflect.DeepEqual(f.answer, ai.Answer{}) {
		return ai.Answer{Reply: "an AI reply"}, nil
	}
	return f.answer, nil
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
	msg := f.store(number, text)
	if err := f.handle(msg); err != nil {
		f.t.Fatalf("Handle(%q): %v", text, err)
	}
	return msg
}

// store saves a message the customer sent to number, without handling it.
func (f *fixture) store(number, text string) uuid.UUID {
	f.t.Helper()
	msg := uuid.Must(uuid.NewV7())
	f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, $6, $7)`, msg, f.tenant, f.brand, f.conv, msg.String(), number, text)
	f.exec("insert into jobs (id, tenant_id, brand_id, conversation_id, message_id) values ($1, $2, $3, $4, $5)",
		uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg)
	return msg
}

// handle runs a stored message's job, which is done if that succeeds; calling it again is a
// redelivered job.
func (f *fixture) handle(msg uuid.UUID) error {
	err := f.handler.Handle(context.Background(),
		queue.Job{ID: uuid.Must(uuid.NewV7()), ConversationID: f.conv, MessageID: msg, Attempt: 1})
	if err == nil {
		f.exec("update jobs set status = 'done' where message_id = $1", msg)
	}
	return err
}

// record saves a reply to msg as the sender does before it calls the provider.
func (f *fixture) record(msg uuid.UUID, body string) {
	f.t.Helper()
	f.exec(`insert into outbound_messages (id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`, uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg, firstNumber, customer, body)
}

// reason is why msg sent its conversation to a person; empty when it didn't.
func (f *fixture) reason(msg uuid.UUID) string {
	f.t.Helper()
	var r string
	if err := f.db.QueryRow(context.Background(),
		"select coalesce((select reason from handoffs where message_id = $1 and conversation_id = $2 and brand_id = $3 and tenant_id = $4), '')",
		msg, f.conv, f.brand, f.tenant).Scan(&r); err != nil {
		f.t.Fatal(err)
	}
	return r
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
	want := conversation.Reply{ConversationID: f.conv, ReplyTo: msg, From: otherNumber, To: customer, Body: "an AI reply\nHelpful bot. Need a human? Text AGENT.", Version: 1}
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

// The reason is kept with the message that gave it. A second request while the conversation
// already waits is kept too, and changes neither the state nor its version.
func TestEachRequestForAPersonSavesItsReason(t *testing.T) {
	f := newFixture(t, nil)
	question := f.receive(firstNumber, "what are your hours?")
	first := f.receive(firstNumber, "agent")
	second := f.receive(firstNumber, "human please")
	if r := f.reason(question); r != "" {
		t.Errorf("an ordinary question has the reason %q; want none", r)
	}
	for _, msg := range []uuid.UUID{first, second} {
		if r := f.reason(msg); r != "asked" {
			t.Errorf("a request for a person has the reason %q; want asked", r)
		}
	}
	if s, v := f.state(); s != "waiting" || v != 2 {
		t.Errorf("state %q version %d after two requests; want waiting, 2", s, v)
	}
}

// The reason and the move to waiting are saved together or not at all.
func TestAHandoffIsSavedWholeOrNotAtAll(t *testing.T) {
	for _, table := range []string{"handoffs", "conversations"} {
		t.Run("when "+table+" can't be written", func(t *testing.T) {
			f := newFixture(t, nil)
			f.exec(`create function refuse() returns trigger language plpgsql as
				$$ begin raise exception 'refused by the test'; end $$`)
			f.exec("create trigger refuse before insert or update on " + table + " for each row execute function refuse()")
			msg := f.store(firstNumber, "agent")
			if err := f.handle(msg); err == nil {
				t.Error("Handle reported no error, so the job would be marked done")
			}
			if s, v := f.state(); s != "ai" || v != 1 {
				t.Errorf("state %q version %d; want ai, 1", s, v)
			}
			if r := f.reason(msg); r != "" {
				t.Errorf("reason %q saved without the move", r)
			}
		})
	}
}

// A job can run again after its conversation has gone back to the AI. The message already
// had its handoff, so it neither takes the conversation away a second time nor gets an answer.
func TestAMessageThatHandedOffIsLeftAloneAfterwards(t *testing.T) {
	f := newFixture(t, nil)
	msg := f.receive(firstNumber, "agent")
	f.exec("update conversations set state = 'ai', version = version + 1 where id = $1", f.conv)
	if err := f.handle(msg); err != nil {
		t.Fatal(err)
	}
	if s, v := f.state(); s != "ai" || v != 3 {
		t.Errorf("state %q version %d after the old job ran again; want ai, 3", s, v)
	}
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Errorf("AI calls %d, replies %d for a message that handed off; want 0", f.ai.calls, len(f.sender.sent))
	}
	f.receive(firstNumber, "what are your hours?")
	if f.ai.calls != 1 {
		t.Errorf("AI calls %d for a new question once the AI has the conversation; want 1", f.ai.calls)
	}
}

// A question that went to a person because it kept failing reads like any other question, so
// only its row keeps the AI from answering it once the conversation is back.
func TestAQuestionThatFailedIsNotAnsweredLater(t *testing.T) {
	f := newFixture(t, nil)
	msg := f.store(firstNumber, "what are your hours?")
	f.exec(`insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason, error)
		values ($1, $2, $3, $4, $5, 'failed', 'an error')`, uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg)
	if err := f.handle(msg); err != nil {
		t.Fatal(err)
	}
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Errorf("AI calls %d, replies %d for a message a person has; want 0", f.ai.calls, len(f.sender.sent))
	}
}

// A message saved before possible opt-outs were held has no row when its job runs, so the
// worker holds it then.
func TestAPossibleOptOutWithoutARowIsHeldByTheWorker(t *testing.T) {
	f := newFixture(t, nil)
	msg := f.receive(firstNumber, "please stop texting me")
	if r := f.reason(msg); r != "possible_opt_out" {
		t.Errorf("reason %q; want possible_opt_out", r)
	}
	if s, _ := f.state(); s != "waiting" || f.ai.calls != 0 {
		t.Errorf("state %q, AI calls %d; want waiting, 0", s, f.ai.calls)
	}
}

func (f *fixture) fact(brand uuid.UUID, name, body string) {
	f.t.Helper()
	f.exec("insert into brand_facts (id, tenant_id, brand_id, name, body) values ($1, $2, $3, $4, $5)",
		uuid.Must(uuid.NewV7()), f.tenant, brand, name, body)
}

// The AI is given the message, the length its reply may have, and the brand's facts and no
// other brand's.
func TestTheAIIsGivenTheMessageAndTheBrandsFacts(t *testing.T) {
	f := newFixture(t, nil)
	other := uuid.Must(uuid.NewV7())
	f.exec("insert into brands (id, tenant_id, name) values ($1, $2, 'other')", other, f.tenant)
	f.fact(f.brand, "hours", "9 to 6.")
	f.fact(other, "hours", "Always open.")
	f.receive(firstNumber, "what are your hours?")
	want := ai.Request{Facts: []facts.Fact{{Name: "hours", Body: "9 to 6."}}, MaxReply: 320, Messages: []string{"what are your hours?"}}
	if !reflect.DeepEqual(f.ai.asked, want) {
		t.Errorf("the AI was given %+v; want %+v", f.ai.asked, want)
	}
}

// Criterion 9, the notice: the code ends each answer by saying that no person wrote it, and how
// to reach one, with the first of the brand's handoff words. A reply that says so itself is
// sent as it is.
func TestEachAnswerEndsWithTheAutomatedNotice(t *testing.T) {
	for name, tc := range map[string]struct {
		words         []string
		saysAutomated bool
		want          string
	}{
		"the default words":  {nil, false, "We open at 9.\nHelpful bot. Need a human? Text AGENT."},
		"its own word":       {[]string{"team", "staff"}, false, "We open at 9.\nHelpful bot. Need a human? Text TEAM."},
		"no words":           {[]string{}, false, "We open at 9.\nHelpful bot."},
		"it says so already": {nil, true, "We open at 9."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, tc.words)
			f.ai.answer = ai.Answer{Reply: "We open at 9.", SaysAutomated: tc.saysAutomated}
			f.receive(firstNumber, "when do you open?")
			if len(f.sender.sent) != 1 || f.sender.sent[0].Body != tc.want {
				t.Errorf("sent %+v; want one reply, %q", f.sender.sent, tc.want)
			}
		})
	}
}

// Criterion 10: when the AI hands a message off, nothing is sent, a reply it wrote beside it
// included, and the conversation waits for a person with the reason. The job is done, and
// running it again asks no one.
func TestTheAIHandingOffSendsNothingAndKeepsTheReason(t *testing.T) {
	for name, answer := range map[string]ai.Answer{
		"with no reply":          {Handoff: true},
		"with a reply beside it": {Handoff: true, Reply: "Sorry, I can't help with that."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.ai.answer = answer
			msg := f.receive(firstNumber, "do you sell gift cards?")
			if len(f.sender.sent) != 0 {
				t.Errorf("sent %+v; want nothing", f.sender.sent)
			}
			if s, v := f.state(); s != "waiting" || v != 2 || f.reason(msg) != "no_answer" {
				t.Errorf("state %q version %d, reason %q; want waiting, 2, no_answer", s, v, f.reason(msg))
			}
			if err := f.handle(msg); err != nil || f.ai.calls != 1 {
				t.Errorf("run again: error %v, AI calls %d; want none, 1", err, f.ai.calls)
			}
		})
	}
}

// Criterion 17: too many facts are never sent in part. The try fails with an error that names
// the limit, and the AI isn't asked.
func TestTooManyFactsFailTheTryWithoutAskingTheAI(t *testing.T) {
	f := newFixture(t, nil)
	f.fact(f.brand, "history", strings.Repeat("x", 2000))
	err := f.handle(f.store(firstNumber, "what are your hours?"))
	if err == nil || !strings.Contains(err.Error(), "2000") || f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Errorf("error %v, AI calls %d, replies %d; want an error that names 2000, 0, 0", err, f.ai.calls, len(f.sender.sent))
	}
}

// Criterion 22: a message is left for a newer one, whose turn asks the AI once, with every
// unanswered message in the order it was saved.
func TestUnansweredMessagesAreAnsweredTogetherOnTheNewestsTurn(t *testing.T) {
	f := newFixture(t, nil)
	texts := []string{"can I return this?", "sorry, I meant exchange", "it's a coat"}
	var msgs []uuid.UUID
	for _, text := range texts {
		msgs = append(msgs, f.store(firstNumber, text))
	}
	for _, msg := range msgs[:2] {
		if err := f.handle(msg); err != nil {
			t.Fatal(err)
		}
	}
	if f.ai.calls != 0 || len(f.sender.sent) != 0 {
		t.Errorf("before the newest's turn: AI calls %d, replies %d; want 0", f.ai.calls, len(f.sender.sent))
	}
	if err := f.handle(msgs[2]); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.ai.asked.Messages, texts) {
		t.Errorf("the AI was given %q; want %q", f.ai.asked.Messages, texts)
	}
	if len(f.sender.sent) != 1 || f.sender.sent[0].ReplyTo != msgs[2] {
		t.Errorf("sent %+v; want one reply, to the newest", f.sender.sent)
	}
}

// Criterion 24: a message that got a reply, or went to a person, isn't given to the AI again,
// and nor is anything before it.
func TestAnsweredMessagesAreNotGivenToTheAIAgain(t *testing.T) {
	for name, settle := range map[string]func(f *fixture, msg uuid.UUID){
		"a reply": func(f *fixture, msg uuid.UUID) { f.record(msg, "9 to 6.") },
		"a handoff": func(f *fixture, msg uuid.UUID) {
			f.exec(`insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason)
				values ($1, $2, $3, $4, $5, 'no_answer')`, uuid.Must(uuid.NewV7()), f.tenant, f.brand, f.conv, msg)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.store(firstNumber, "hi")
			settled := f.store(firstNumber, "what are your hours?")
			settle(f, settled)
			f.exec("update jobs set status = 'done'")
			f.receive(firstNumber, "and parking?")
			if want := []string{"and parking?"}; !reflect.DeepEqual(f.ai.asked.Messages, want) {
				t.Errorf("the AI was given %q; want %q", f.ai.asked.Messages, want)
			}
		})
	}
}

// Criterion 25, the handler's part: a reply already recorded may have reached the provider, so a
// newer message doesn't take it back.
func TestARecordedReplyIsPassedOnThoughANewerMessageWaits(t *testing.T) {
	f := newFixture(t, nil)
	first, second := f.store(firstNumber, "what are your hours?"), f.store(firstNumber, "and parking?")
	f.record(first, "9 to 6.")
	for _, msg := range []uuid.UUID{first, second} {
		if err := f.handle(msg); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.sender.sent) != 2 || f.sender.sent[0].Body != "9 to 6." || f.sender.sent[0].ReplyTo != first {
		t.Errorf("sent %+v; want the recorded reply first, then one to the newer message", f.sender.sent)
	}
	if want := []string{"and parking?"}; f.ai.calls != 1 || !reflect.DeepEqual(f.ai.asked.Messages, want) {
		t.Errorf("AI calls %d, given %q; want 1, %q", f.ai.calls, f.ai.asked.Messages, want)
	}
}

// The word rules run on each message's own turn, so a request for a person isn't left for the
// message after it.
func TestARequestForAPersonIsNotLeftForANewerMessage(t *testing.T) {
	f := newFixture(t, nil)
	asked := f.store(firstNumber, "agent")
	f.store(firstNumber, "hello?")
	if err := f.handle(asked); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.state(); s != "waiting" || f.reason(asked) != "asked" {
		t.Errorf("state %q, reason %q; want waiting, asked", s, f.reason(asked))
	}
}

// Another customer's newer message has nothing to do with this one.
func TestAnotherConversationsMessagesAreLeftOut(t *testing.T) {
	f := newFixture(t, nil)
	mine, conv := f.store(firstNumber, "what are your hours?"), f.conv
	f.conv = uuid.Must(uuid.NewV7())
	f.exec("insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, '+15550101')", f.conv, f.tenant, f.brand)
	theirs := f.store(firstNumber, "do you sell coats?")
	if err := f.handle(theirs); err != nil {
		t.Fatal(err)
	}
	if want := []string{"do you sell coats?"}; !reflect.DeepEqual(f.ai.asked.Messages, want) {
		t.Errorf("the AI was given %q; want %q", f.ai.asked.Messages, want)
	}
	f.store(firstNumber, "hello?") // newer, and still waiting, in their conversation
	f.conv = conv
	if err := f.handle(mine); err != nil {
		t.Fatal(err)
	}
	if want := []string{"what are your hours?"}; f.ai.calls != 2 || !reflect.DeepEqual(f.ai.asked.Messages, want) {
		t.Errorf("AI calls %d, given %q; want 2, %q", f.ai.calls, f.ai.asked.Messages, want)
	}
}

package webhook_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/testdb"
	"github.com/cferrante/conversation-handoff/internal/webhook"
)

const brandNumber = "+15550199"

var secret = []byte("the-secret")

// setup returns a migrated database holding one tenant and one brand that sends from
// brandNumber, and the webhook as the API serves it: signature check, then save.
func setup(t *testing.T) (*pgxpool.Pool, http.Handler) {
	t.Helper()
	ctx := context.Background()
	db := testdb.Migrated(t)
	tenant, brand := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"insert into tenants (id, name) values ($1, 'a tenant')", []any{tenant}},
		{"insert into brands (id, tenant_id, name) values ($1, $2, 'a brand')", []any{brand, tenant}},
		{"insert into brand_numbers (number, tenant_id, brand_id) values ($1, $2, $3)", []any{brandNumber, tenant, brand}},
	} {
		if _, err := db.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	return db, webhook.RequireSignature(secret, &webhook.Receiver{DB: db})
}

func inbound(id, text string) string {
	return fmt.Sprintf(`{"provider_message_id":%q,"from":"+15550100","to":%q,"body":%q}`, id, brandNumber, text)
}

func count(t *testing.T, db *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), "select count(*) from "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func signedPost(t *testing.T, h http.Handler, body string) int {
	t.Helper()
	return post(t, h, body, webhook.Sign(secret, []byte(body))).Code
}

func TestASignedMessageIsSavedWithItsJob(t *testing.T) {
	db, h := setup(t)
	if code := signedPost(t, h, inbound("SM-1", "hello")); code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if m, j, c := count(t, db, "messages"), count(t, db, "jobs"), count(t, db, "conversations"); m != 1 || j != 1 || c != 1 {
		t.Fatalf("messages %d, jobs %d, conversations %d; want 1 each", m, j, c)
	}
	var sameMessage bool
	if err := db.QueryRow(context.Background(),
		`select j.message_id = m.id and j.conversation_id = m.conversation_id from jobs j, messages m`).Scan(&sameMessage); err != nil {
		t.Fatal(err)
	}
	if !sameMessage {
		t.Error("the job doesn't point at the saved message and its conversation")
	}
	// A reply goes out from the number the customer texted, so it is saved with the message.
	var to string
	if err := db.QueryRow(context.Background(), "select to_number from messages").Scan(&to); err != nil {
		t.Fatalf("read the number texted: %v", err)
	}
	if to != brandNumber {
		t.Errorf("to_number = %q, want %q", to, brandNumber)
	}
}

// Criterion 1, against the database: a refused request leaves no rows.
func TestABadSignatureSavesNothing(t *testing.T) {
	db, h := setup(t)
	if code := post(t, h, inbound("SM-1", "hello"), "sha256=abcd").Code; code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", code)
	}
	if m, j := count(t, db, "messages"), count(t, db, "jobs"); m != 0 || j != 0 {
		t.Fatalf("messages %d, jobs %d after a refused request; want 0", m, j)
	}
}

// Criterion 2, storage part: a retried webhook is answered 200 and stored once.
func TestARepeatedMessageIsStoredOnce(t *testing.T) {
	db, h := setup(t)
	for i := 0; i < 2; i++ {
		if code := signedPost(t, h, inbound("SM-1", "hello")); code != http.StatusOK {
			t.Fatalf("post %d: status = %d, want 200", i+1, code)
		}
	}
	if m, j := count(t, db, "messages"), count(t, db, "jobs"); m != 1 || j != 1 {
		t.Fatalf("messages %d, jobs %d; want 1 each", m, j)
	}
}

func TestCopiesArrivingAtOnceAreStoredOnce(t *testing.T) {
	db, h := setup(t)
	const copies = 8
	codes := make(chan int, copies)
	var wg sync.WaitGroup
	for i := 0; i < copies; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- signedPost(t, h, inbound("SM-1", "hello"))
		}()
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusOK {
			t.Errorf("a copy got status %d, want 200", code)
		}
	}
	if m, j := count(t, db, "messages"), count(t, db, "jobs"); m != 1 || j != 1 {
		t.Fatalf("messages %d, jobs %d; want 1 each", m, j)
	}
}

// Criterion 3: "OK" only after the commit. A deferred trigger makes the commit itself fail;
// the webhook must answer 5xx and leave neither the message nor its job.
func TestAFailedCommitAnswers5xxAndSavesNothing(t *testing.T) {
	db, h := setup(t)
	ctx := context.Background()
	for _, sql := range []string{
		`create function fail_at_commit() returns trigger language plpgsql as
		 $$ begin raise exception 'commit refused by the test'; end $$`,
		`create constraint trigger fail_at_commit after insert on jobs
		 deferrable initially deferred for each row execute function fail_at_commit()`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatalf("set up the failing commit: %v", err)
		}
	}
	code := signedPost(t, h, inbound("SM-1", "hello"))
	if code < 500 {
		t.Errorf("status = %d after a failed commit, want 5xx", code)
	}
	if m, j := count(t, db, "messages"), count(t, db, "jobs"); m != 0 || j != 0 {
		t.Fatalf("messages %d, jobs %d after a failed commit; want 0", m, j)
	}
}

func TestMalformedOrUnroutableMessagesAreRefused(t *testing.T) {
	db, h := setup(t)
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"not JSON":       {`hello`, http.StatusBadRequest},
		"no provider id": {`{"from":"+15550100","to":"+15550199","body":"hi"}`, http.StatusBadRequest},
		"no sender":      {`{"provider_message_id":"SM-2","to":"+15550199","body":"hi"}`, http.StatusBadRequest},
		// A zero byte in an id isn't replaced: two ids could become the same one.
		"a zero byte in the provider id":    {`{"provider_message_id":"SM-4\u0000","from":"+15550100","to":"+15550199","body":"hi"}`, http.StatusBadRequest},
		"a zero byte in the brand's number": {`{"provider_message_id":"SM-5","from":"+15550100","to":"+15550199\u0000","body":"hi"}`, http.StatusBadRequest},
		"to an unknown number":              {`{"provider_message_id":"SM-3","from":"+15550100","to":"+15550000","body":"hi"}`, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			if code := signedPost(t, h, tc.body); code != tc.want {
				t.Errorf("status = %d, want %d", code, tc.want)
			}
		})
	}
	if m := count(t, db, "messages"); m != 0 {
		t.Fatalf("messages %d after refused requests; want 0", m)
	}
}

// Opt-outs and replies are matched by the customer's number, so one number must always be
// written one way. A brand may send from a short code, which isn't in that format.
func TestACustomerNumberMustBeInE164Format(t *testing.T) {
	db, h := setup(t)
	if _, err := db.Exec(context.Background(), `insert into brand_numbers (number, tenant_id, brand_id)
		select '55501', tenant_id, brand_id from brand_numbers`); err != nil {
		t.Fatal(err)
	}
	from := func(id, number string) string {
		return fmt.Sprintf(`{"provider_message_id":%q,"from":%q,"to":"55501","body":"hi"}`, id, number)
	}
	for i, number := range []string{
		"(555) 0100", "15550100", "+05550100", "+1", "+1234567890123456", "+1555 0100", "+15550100\n", "55501",
	} {
		body := from(fmt.Sprintf("SM-bad-%d", i), number)
		w := post(t, h, body, webhook.Sign(secret, []byte(body)))
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "E.164") {
			t.Errorf("from %q: %d %q; want 422 naming the E.164 format", number, w.Code, w.Body.String())
		}
	}
	for _, table := range []string{"conversations", "messages", "jobs"} {
		if n := count(t, db, table); n != 0 {
			t.Errorf("%s: %d after refused numbers; want 0", table, n)
		}
	}
	for i, number := range []string{"+15550100", "+12", "+123456789012345"} {
		if code := signedPost(t, h, from(fmt.Sprintf("SM-ok-%d", i), number)); code != http.StatusOK {
			t.Errorf("from %q to a short code: %d; want 200", number, code)
		}
	}
}

// Postgres can't store a zero byte in text. A message holding one is saved with the byte
// replaced: refused with a 5xx, it would be sent again and again and never saved.
func TestAMessageWithAZeroByteIsSaved(t *testing.T) {
	db, h := setup(t)
	body := fmt.Sprintf(`{"provider_message_id":"SM-1","from":"+15550100","to":%q,"body":"a\u0000b"}`, brandNumber)
	if code := signedPost(t, h, body); code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	var text string
	if err := db.QueryRow(context.Background(), "select body from messages").Scan(&text); err != nil {
		t.Fatal(err)
	}
	if text != "a\uFFFDb" {
		t.Fatalf("saved %q, want %q", text, "a\uFFFDb")
	}
	if n := count(t, db, "jobs"); n != 1 {
		t.Fatalf("jobs: %d, want 1", n)
	}
}

// Two saves for one conversation commit in the order their jobs are numbered, so the queue
// never sees a later message's job while an earlier one is still uncommitted. A deferred
// trigger holds the first save at its commit for half a second; a second save of the same
// conversation, posted meanwhile, must not commit before it.
func TestASaveWaitsForAnEarlierUncommittedSaveOfTheSameConversation(t *testing.T) {
	ctx := context.Background()
	db, h := setup(t)
	if code := signedPost(t, h, inbound("SM-0", "hello")); code != http.StatusOK {
		t.Fatalf("first message: %d", code)
	}
	for _, sql := range []string{
		`create function slow_commit() returns trigger language plpgsql as
		 $$ begin if new.body = 'slow' then perform pg_sleep(0.5); end if; return null; end $$`,
		`create constraint trigger slow_commit after insert on messages
		 deferrable initially deferred for each row execute function slow_commit()`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatalf("set up the slow commit: %v", err)
		}
	}

	finished := make(chan string, 2)
	var wg sync.WaitGroup
	for i, m := range []struct{ id, text string }{{"SM-1", "slow"}, {"SM-2", "agent"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 100 * time.Millisecond) // SM-1 first, SM-2 while it commits
			if code := signedPost(t, h, inbound(m.id, m.text)); code != http.StatusOK {
				t.Errorf("%s: %d", m.id, code)
			}
			finished <- m.id
		}()
	}
	wg.Wait()
	if a, b := <-finished, <-finished; a != "SM-1" || b != "SM-2" {
		t.Fatalf("saves committed %s then %s; want SM-1, whose job is numbered first, then SM-2", a, b)
	}
}

// An opt-out takes effect when it is received, so it is recorded before the provider hears
// "OK", ahead of any job; an ordinary message records none.
func TestAnOptOutIsRecordedBeforeTheWebhookAnswers(t *testing.T) {
	db, h := setup(t)
	if code := signedPost(t, h, inbound("SM-1", "What are your hours?")); code != http.StatusOK {
		t.Fatalf("question: %d", code)
	}
	if n := count(t, db, "opt_outs"); n != 0 {
		t.Fatalf("%d opt-outs after an ordinary message; want 0", n)
	}
	if code := signedPost(t, h, inbound("SM-2", " Stop. ")); code != http.StatusOK {
		t.Fatalf("stop: %d", code)
	}
	var customer string
	if err := db.QueryRow(context.Background(), `select o.customer_number from opt_outs o
		join brand_numbers b on b.brand_id = o.brand_id and b.tenant_id = o.tenant_id
		where b.number = $1`, brandNumber).Scan(&customer); err != nil {
		t.Fatalf("no opt-out recorded for the brand when the webhook answered: %v", err)
	}
	if customer != "+15550100" {
		t.Fatalf("opt-out recorded for %q; want +15550100", customer)
	}
}

// A message that may be an opt-out is held for a person before the provider hears "OK", so
// the reply to a question queued ahead of it is dropped too. It isn't recorded as an opt-out.
func TestAPossibleOptOutIsHeldBeforeTheWebhookAnswers(t *testing.T) {
	db, h := setup(t)
	state := func() (s string, v int64) {
		t.Helper()
		if err := db.QueryRow(context.Background(), "select state, version from conversations").Scan(&s, &v); err != nil {
			t.Fatal(err)
		}
		return s, v
	}
	if code := signedPost(t, h, inbound("SM-1", "Are you open this weekend?")); code != http.StatusOK {
		t.Fatalf("question: %d", code)
	}
	if s, v := state(); s != "ai" || v != 1 || count(t, db, "handoffs") != 0 {
		t.Fatalf("an ordinary question: state %q version %d, %d handoffs; want ai, 1, none", s, v, count(t, db, "handoffs"))
	}
	for i, text := range []string{"please stop texting me", "stop this and get me an agent", "OPTOUT"} {
		id := fmt.Sprintf("SM-hold-%d", i)
		for range 2 { // the provider retries the webhook
			if code := signedPost(t, h, inbound(id, text)); code != http.StatusOK {
				t.Fatalf("%q: %d", text, code)
			}
		}
		var reason string
		if err := db.QueryRow(context.Background(), `select coalesce((select h.reason from handoffs h
			join messages m on m.id = h.message_id where m.provider_message_id = $1), '')`, id).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if reason != "possible_opt_out" {
			t.Errorf("%q has the reason %q when the webhook answered; want possible_opt_out", text, reason)
		}
		// The second finds the conversation waiting: its reason is kept, the state stays.
		if s, v := state(); s != "waiting" || v != 2 {
			t.Errorf("after %q: state %q version %d; want waiting, 2", text, s, v)
		}
	}
	if n := count(t, db, "opt_outs"); n != 0 {
		t.Errorf("%d opt-outs recorded; want 0, a person decides", n)
	}
	if n := count(t, db, "jobs"); n != 4 {
		t.Errorf("%d jobs; want one for each of the 4 messages", n)
	}
}

// If the handoff can't be saved, neither is the message: the provider is told to retry.
func TestAMessageIsNotSavedWithoutItsHandoff(t *testing.T) {
	db, h := setup(t)
	for _, sql := range []string{
		`create function refuse() returns trigger language plpgsql as $$ begin raise exception 'refused by the test'; end $$`,
		"create trigger refuse before insert on handoffs for each row execute function refuse()",
	} {
		if _, err := db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if code := signedPost(t, h, inbound("SM-1", "please stop texting me")); code < 500 {
		t.Errorf("status = %d, want 5xx", code)
	}
	if m, j := count(t, db, "messages"), count(t, db, "jobs"); m != 0 || j != 0 {
		t.Errorf("messages %d, jobs %d; want 0", m, j)
	}
}

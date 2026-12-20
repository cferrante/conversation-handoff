package app_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/queue"
	"github.com/cferrante/conversation-handoff/internal/sender"
	"github.com/cferrante/conversation-handoff/internal/testdb"
	"github.com/cferrante/conversation-handoff/internal/waiting"
	"github.com/cferrante/conversation-handoff/internal/webhook"
	"github.com/cferrante/conversation-handoff/internal/worker"
)

const (
	customer    = "+15550100"
	brandNumber = "+15550199"
)

// The story a customer lives through, end to end over HTTP: the provider posts a question
// twice (a retried webhook), then a request for a person, then another message. Exactly one
// AI reply goes out, to the question, and nothing after the request for a person.
func TestADuplicateAQuestionThenAgentGetExactlyOneAIReply(t *testing.T) {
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

	secret := []byte("a-test-secret")
	fake := fakeprovider.New()
	provider := httptest.NewServer(fake)
	defer provider.Close()
	api := httptest.NewServer(app.API(db, secret))
	defer api.Close()

	workers := []*worker.Worker{app.Worker(db, provider.URL, ai.Stub{}), app.Worker(db, provider.URL, ai.Stub{})}
	for _, m := range []webhook.Inbound{
		{ProviderMessageID: "SM-1", From: customer, To: brandNumber, Body: "What are your hours?"},
		{ProviderMessageID: "SM-1", From: customer, To: brandNumber, Body: "What are your hours?"},
		{ProviderMessageID: "SM-2", From: customer, To: brandNumber, Body: "agent"},
		{ProviderMessageID: "SM-3", From: customer, To: brandNumber, Body: "hello? is anyone there?"},
	} {
		if err := fakeprovider.Deliver(ctx, api.URL+"/webhook", secret, m); err != nil {
			t.Fatalf("deliver %s: %v", m.ProviderMessageID, err)
		}
		drain(t, db, workers)
	}

	sent := fake.Sent()
	if len(sent) != 1 {
		t.Fatalf("the provider sent %d messages: %+v; want exactly one AI reply", len(sent), sent)
	}
	if s := sent[0]; s.Body != ai.StubReply || s.To != customer || s.From != brandNumber {
		t.Fatalf("sent %+v; want the AI reply from %s to %s", s, brandNumber, customer)
	}
	var state string
	if err := db.QueryRow(ctx, "select state from conversations").Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "waiting" {
		t.Fatalf("conversation state %q; want waiting after 'agent'", state)
	}
	var messages int
	if err := db.QueryRow(ctx, "select count(*) from messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 3 {
		t.Fatalf("%d messages stored; want 3 (the duplicate dropped)", messages)
	}
}

// A STOP stops the replies already queued ahead of it: the customer asks a question and
// then texts STOP before any worker runs. Nothing is sent.
func TestAStopStopsTheReplyToAQuestionQueuedAheadOfIt(t *testing.T) {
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
	secret := []byte("a-test-secret")
	fake := fakeprovider.New()
	provider := httptest.NewServer(fake)
	defer provider.Close()
	api := httptest.NewServer(app.API(db, secret))
	defer api.Close()
	for _, m := range []webhook.Inbound{
		{ProviderMessageID: "SM-1", From: customer, To: brandNumber, Body: "What are your hours?"},
		{ProviderMessageID: "SM-2", From: customer, To: brandNumber, Body: "STOP"},
	} {
		if err := fakeprovider.Deliver(ctx, api.URL+"/webhook", secret, m); err != nil {
			t.Fatalf("deliver %s: %v", m.ProviderMessageID, err)
		}
	}
	drain(t, db, []*worker.Worker{app.Worker(db, provider.URL, ai.Stub{})})
	if sent := fake.Sent(); len(sent) != 0 {
		t.Fatalf("sent %d message(s) to a customer who had texted STOP: %+v", len(sent), sent)
	}
}

// system is the API and a fake provider over a fresh database with one brand.
func system(t *testing.T) (db *pgxpool.Pool, fake *fakeprovider.Server, providerURL string, deliver func(id, from, text string)) {
	t.Helper()
	ctx := context.Background()
	db = testdb.Migrated(t)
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
	secret := []byte("a-test-secret")
	fake = fakeprovider.New()
	provider := httptest.NewServer(fake)
	t.Cleanup(provider.Close)
	api := httptest.NewServer(app.API(db, secret))
	t.Cleanup(api.Close)
	return db, fake, provider.URL, func(id, from, text string) {
		t.Helper()
		m := webhook.Inbound{ProviderMessageID: id, From: from, To: brandNumber, Body: text}
		if err := fakeprovider.Deliver(ctx, api.URL+"/webhook", secret, m); err != nil {
			t.Errorf("deliver %s: %v", id, err)
		}
	}
}

// A possible opt-out stops the reply to a question queued ahead of it, and stays held even if
// a person gives the conversation back to the AI before its job runs. A customer whose words
// only look like one still gets an answer.
func TestAPossibleOptOutIsNeverAnsweredByTheAI(t *testing.T) {
	db, fake, providerURL, deliver := system(t)
	const other = "+15550101"
	deliver("SM-1", customer, "What are your hours?")
	deliver("SM-2", customer, "please stop texting me")
	deliver("SM-3", other, "Are you open this weekend?")
	drain(t, db, []*worker.Worker{app.Worker(db, providerURL, ai.Stub{})})
	if sent := fake.Sent(); len(sent) != 1 || sent[0].To != other {
		t.Fatalf("sent %+v; want one reply, to the weekend question", sent)
	}

	const third = "+15550102"
	deliver("SM-4", third, "stop it now")
	if _, err := db.Exec(context.Background(), "update conversations set state = 'ai', version = version + 1 where customer_number = $1", third); err != nil {
		t.Fatal(err)
	}
	drain(t, db, []*worker.Worker{app.Worker(db, providerURL, ai.Stub{})})
	if sent := fake.Sent(); len(sent) != 1 {
		t.Fatalf("sent %+v; want nothing more, the held message is a person's to answer", sent)
	}
}

// The webhook saves possible opt-outs while workers save requests for a person in the same
// conversations. Neither may fail or block the other, and every reason is kept.
func TestHandoffsFromTheWebhookAndAWorkerAtOnce(t *testing.T) {
	db, _, providerURL, deliver := system(t)
	const conversations, rounds = 4, 10
	var posting sync.WaitGroup
	for c := range conversations {
		posting.Add(1)
		go func() {
			defer posting.Done()
			from := fmt.Sprintf("+1555020%d", c)
			for r := range rounds {
				deliver(fmt.Sprintf("SM-%d-%d-agent", c, r), from, "agent")
				deliver(fmt.Sprintf("SM-%d-%d-stop", c, r), from, "please stop this")
			}
		}()
	}
	var posted atomic.Bool
	go func() { posting.Wait(); posted.Store(true) }()
	drainAfter(t, db, []*worker.Worker{app.Worker(db, providerURL, ai.Stub{}), app.Worker(db, providerURL, ai.Stub{})}, posted.Load)
	posting.Wait()
	for _, reason := range []string{"asked", "possible_opt_out"} {
		var n int
		if err := db.QueryRow(context.Background(), "select count(*) from handoffs where reason = $1", reason).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != conversations*rounds {
			t.Errorf("%d handoffs with the reason %s; want %d", n, reason, conversations*rounds)
		}
	}
	var moved int
	if err := db.QueryRow(context.Background(), "select count(*) from conversations where state = 'waiting' and version = 2").Scan(&moved); err != nil {
		t.Fatal(err)
	}
	if moved != conversations {
		t.Errorf("%d conversations moved to waiting exactly once; want %d", moved, conversations)
	}
}

// captureLogs sends the program's log to a buffer until the test ends.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	b := &lockedBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return b
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A provider can repeat the customer's text in its answer. The log says that a send failed
// and how, but never holds that answer.
func TestAFailedSendLogsNoCustomerText(t *testing.T) {
	db, _, _, deliver := system(t)
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "can't answer the text: my card is 4111q", http.StatusBadGateway)
	}))
	defer failing.Close()
	logs := captureLogs(t)
	deliver("SM-1", customer, "my card is 4111q")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil && !strings.Contains(logs.String(), "502") {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	app.RunWorker(ctx, app.Worker(db, failing.URL, ai.Stub{}))
	if got := logs.String(); !strings.Contains(got, "502") {
		t.Errorf("the log doesn't say the provider answered 502:\n%s", got)
	}
	if got := logs.String(); strings.Contains(got, "4111q") || strings.Contains(got, "can't answer") {
		t.Errorf("the log holds the provider's answer:\n%s", got)
	}
}

// quickly keeps a worker's tries and drops its waits.
func quickly(w *worker.Worker) *worker.Worker {
	waits := make([]time.Duration, len(w.RetryWaits))
	for i := range waits {
		waits[i] = time.Millisecond
	}
	w.RetryWaits = waits
	return w
}

// runUntilDone runs w, whose tries may fail, until no job is pending or ten seconds pass.
func runUntilDone(t *testing.T, db *pgxpool.Pool, w *worker.Worker) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		defer cancel()
		for ctx.Err() == nil {
			var n int
			if err := db.QueryRow(ctx, "select count(*) from jobs where status = 'pending'").Scan(&n); err == nil && n == 0 {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	app.RunWorker(ctx, w)
	var n int
	if err := db.QueryRow(context.Background(), "select count(*) from jobs where status = 'pending'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d jobs still pending after ten seconds", n)
	}
}

// A try that failed is logged even when the worker is stopped just after it: the stop isn't why it
// failed.
func TestAFailedTryIsLoggedThoughTheWorkerStopsJustAfter(t *testing.T) {
	db, _, providerURL, deliver := system(t)
	deliver("SM-1", customer, "What are your hours?")
	logs := captureLogs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w := app.Worker(db, providerURL, ai.Stub{})
	w.RetryWaits = nil // one try only, so it fails and is given up at once
	w.Handle = func(context.Context, queue.Job) error { return errors.New("the provider is down") }
	giveUp := w.GiveUp
	w.GiveUp = func(ctx context.Context, job queue.Job, cause error) error {
		defer cancel() // the worker is stopped as the try's failure is being recorded
		return giveUp(ctx, job, cause)
	}
	app.RunWorker(ctx, w)
	if got := logs.String(); !strings.Contains(got, `msg="worker: try failed"`) || !strings.Contains(got, "try=1") {
		t.Errorf("the log lacks the failed try:\n%s", got)
	}
}

func failedHandoffs(t *testing.T, db *pgxpool.Pool) (rows int, errText, state string) {
	t.Helper()
	if err := db.QueryRow(context.Background(), `select count(h.id), coalesce(min(h.error), ''), min(c.state) from conversations c
		left join handoffs h on h.conversation_id = c.id and h.reason = 'failed'`).Scan(&rows, &errText, &state); err != nil {
		t.Fatal(err)
	}
	return rows, errText, state
}

type brokenAI struct{ calls atomic.Int32 }

func (b *brokenAI) Reply(context.Context, ai.Request) (ai.Answer, error) {
	b.calls.Add(1)
	return ai.Answer{}, errors.New("the model is down")
}

// The waits are set values; five tries follow from there being four of them.
func TestTheWaitsBetweenTries(t *testing.T) {
	want := []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 2*time.Minute + 15*time.Second}
	if !slices.Equal(app.RetryWaits, want) {
		t.Errorf("RetryWaits = %v, want %v", app.RetryWaits, want)
	}
}

// A message that fails every time goes to a person after five tries, with the error, and a
// message sent afterwards isn't blocked. When two wait, the newer is tried, for both. The
// provider's answer, which can repeat the customer's text, is saved but never logged.
func TestAMessageThatAlwaysFailsGoesToAPerson(t *testing.T) {
	t.Run("the provider", func(t *testing.T) {
		db, _, _, deliver := system(t)
		var calls atomic.Int32
		broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("can't send \x00\xff my card is 4111q " + strings.Repeat("x", 600)))
		}))
		defer broken.Close()
		logs := captureLogs(t)
		for i, text := range []string{"my card is 4111q", "hello?"} {
			deliver(fmt.Sprintf("SM-%d", i+1), customer, text)
			runUntilDone(t, db, quickly(app.Worker(db, broken.URL, ai.Stub{})))
		}
		rows, text, state := failedHandoffs(t, db)
		if calls.Load() != 5 || rows != 1 || state != "waiting" {
			t.Errorf("the provider was asked %d times, %d failed handoffs, state %q; want 5, 1, waiting", calls.Load(), rows, state)
		}
		if !strings.Contains(text, "502") || !strings.Contains(text, "my card is 4111q") || utf8.RuneCountInString(text) != 500 {
			t.Errorf("the saved error is %d characters, %.80q; want 500, with the status and the answer", utf8.RuneCountInString(text), text)
		}
		got := logs.String()
		if strings.Contains(got, "4111q") || strings.Contains(got, "xxxx") {
			t.Errorf("the log holds the provider's answer:\n%s", got)
		}
		for _, want := range []string{"try=1", "try=5", "502", "message="} {
			if !strings.Contains(got, want) {
				t.Errorf("the log lacks %q:\n%s", want, got)
			}
		}
	})
	t.Run("the AI", func(t *testing.T) {
		db, fake, providerURL, deliver := system(t)
		deliver("SM-1", customer, "What are your hours?")
		w, model := quickly(app.Worker(db, providerURL, ai.Stub{})), &brokenAI{}
		w.Handle = (&conversation.Handler{DB: db, AI: model}).Handle
		runUntilDone(t, db, w)
		rows, text, state := failedHandoffs(t, db)
		if model.calls.Load() != 5 || rows != 1 || state != "waiting" || !strings.Contains(text, "the model is down") {
			t.Errorf("the AI was asked %d times, %d failed handoffs, state %q, error %q; want 5, 1, waiting, its error",
				model.calls.Load(), rows, state, text)
		}
		if n := len(fake.Sent()); n != 0 {
			t.Errorf("%d replies sent; want 0", n)
		}
	})
	t.Run("the AI, with two messages waiting", func(t *testing.T) {
		db, _, providerURL, deliver := system(t)
		deliver("SM-1", customer, "What are your hours?")
		deliver("SM-2", customer, "hello?")
		w, model := quickly(app.Worker(db, providerURL, ai.Stub{})), &brokenAI{}
		w.Handle = (&conversation.Handler{DB: db, AI: model}).Handle
		runUntilDone(t, db, w)
		var of string
		if err := db.QueryRow(context.Background(), `select string_agg(m.provider_message_id, ' ') from handoffs h
			join messages m on m.id = h.message_id`).Scan(&of); err != nil {
			t.Fatal(err)
		}
		if model.calls.Load() != 5 || of != "SM-2" {
			t.Errorf("the AI was asked %d times, the handoff is for %s; want 5, SM-2 only", model.calls.Load(), of)
		}
	})
}

// A provider that comes back before the tries run out costs the customer nothing but time.
func TestAMessageThatFailsTwiceIsAnsweredOnce(t *testing.T) {
	db, fake, _, deliver := system(t)
	var calls atomic.Int32
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	defer flaky.Close()
	deliver("SM-1", customer, "What are your hours?")
	runUntilDone(t, db, quickly(app.Worker(db, flaky.URL, ai.Stub{})))
	rows, _, state := failedHandoffs(t, db)
	if len(fake.Sent()) != 1 || calls.Load() != 3 || rows != 0 || state != "ai" {
		t.Errorf("%d replies in %d calls, %d failed handoffs, state %q; want 1 in 3, 0, ai", len(fake.Sent()), calls.Load(), rows, state)
	}
}

// drain runs the workers until no job is pending, or fails after ten seconds.
func drain(t *testing.T, db *pgxpool.Pool, workers []*worker.Worker) {
	t.Helper()
	drainAfter(t, db, workers, func() bool { return true })
}

// drainAfter is drain for messages still arriving: it also waits until posted is true.
func drainAfter(t *testing.T, db *pgxpool.Pool, workers []*worker.Worker, posted func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				worked, err := w.RunOnce(ctx)
				if err != nil && ctx.Err() == nil {
					t.Errorf("RunOnce: %v", err)
					return
				}
				if !worked {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}()
	}
	pending := func() int {
		var n int
		if err := db.QueryRow(context.Background(), "select count(*) from jobs where status = 'pending'").Scan(&n); err != nil {
			t.Errorf("count pending jobs: %v", err)
		}
		return n
	}
	for ctx.Err() == nil && (!posted() || pending() > 0) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	if n := pending(); n != 0 {
		t.Fatalf("%d jobs still pending after ten seconds", n)
	}
}

// busyAI answers every request, and runs during while it works on the first.
type busyAI struct {
	during func()
	asked  [][]string
}

func (b *busyAI) Reply(_ context.Context, req ai.Request) (ai.Answer, error) {
	b.asked = append(b.asked, req.Messages)
	if len(b.asked) == 1 {
		b.during()
	}
	return ai.Answer{Reply: fmt.Sprintf("reply %d", len(b.asked)), SaysAutomated: true}, nil
}

// Criteria 15 and 23: what the customer sends while the AI works on a question decides what
// becomes of its reply.
func TestAMessageSentWhileTheAIWorks(t *testing.T) {
	const question = "Can I return this?"
	for text, want := range map[string]struct {
		sent  []string
		asked [][]string
		state string
	}{
		"sorry, I meant exchange": {[]string{"reply 2"}, [][]string{{question}, {question, "sorry, I meant exchange"}}, "ai"},
		"agent":                   {nil, [][]string{{question}}, "waiting"},
		"STOP":                    {nil, [][]string{{question}}, "ai"},
	} {
		t.Run(text, func(t *testing.T) {
			db, fake, providerURL, deliver := system(t)
			model := &busyAI{during: func() { deliver("SM-2", customer, text) }}
			w := app.Worker(db, providerURL, ai.Stub{})
			w.Handle = (&conversation.Handler{DB: db, AI: model, Sender: &sender.Sender{DB: db, Provider: &provider.HTTPClient{BaseURL: providerURL}}}).Handle
			deliver("SM-1", customer, question)
			drain(t, db, []*worker.Worker{w})
			var sent []string
			for _, m := range fake.Sent() {
				sent = append(sent, m.Body)
			}
			var state string
			if err := db.QueryRow(context.Background(), "select state from conversations").Scan(&state); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(sent, want.sent) || !reflect.DeepEqual(model.asked, want.asked) || state != want.state {
				t.Errorf("sent %q, the AI was given %q, state %q; want %q, %q, %q", sent, model.asked, state, want.sent, want.asked, want.state)
			}
		})
	}
}

// A question and a request for a person that both wait for a worker: the person gets the
// conversation, and the question isn't answered first.
func TestARequestForAPersonStopsTheReplyToAQuestionQueuedAheadOfIt(t *testing.T) {
	db, fake, providerURL, deliver := system(t)
	deliver("SM-1", customer, "What are your hours?")
	deliver("SM-2", customer, "agent")
	drain(t, db, []*worker.Worker{app.Worker(db, providerURL, ai.Stub{})})
	if sent := fake.Sent(); len(sent) != 0 {
		t.Errorf("sent %+v; want nothing", sent)
	}
}

// Criterion 27, through the webhook and a worker: STOP before the conversation went to a person,
// or at any time after.
func TestTheWaitingListSaysWhoOptedOut(t *testing.T) {
	for name, texts := range map[string][]string{"STOP, then a person": {"STOP", "agent"}, "a person, then STOP": {"agent", "STOP"}} {
		t.Run(name, func(t *testing.T) {
			db, _, providerURL, deliver := system(t)
			for i, text := range texts {
				deliver(fmt.Sprintf("SM-%d", i+1), customer, text)
				drain(t, db, []*worker.Worker{app.Worker(db, providerURL, ai.Stub{})})
			}
			var list strings.Builder
			if err := waiting.Print(context.Background(), db, &list); err != nil {
				t.Fatal(err)
			}
			if got := list.String(); !strings.Contains(got, customer) || !strings.Contains(got, "opted out: don't text them") {
				t.Errorf("want %s listed, and marked as opted out; got:\n%s", customer, got)
			}
		})
	}
}

package app_test

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/testdb"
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

	for _, m := range []webhook.Inbound{
		{ProviderMessageID: "SM-1", From: customer, To: brandNumber, Body: "What are your hours?"},
		{ProviderMessageID: "SM-1", From: customer, To: brandNumber, Body: "What are your hours?"},
		{ProviderMessageID: "SM-2", From: customer, To: brandNumber, Body: "agent"},
		{ProviderMessageID: "SM-3", From: customer, To: brandNumber, Body: "hello? is anyone there?"},
	} {
		if err := fakeprovider.Deliver(ctx, api.URL+"/webhook", secret, m); err != nil {
			t.Fatalf("deliver %s: %v", m.ProviderMessageID, err)
		}
	}

	workers := []*worker.Worker{app.Worker(db, provider.URL), app.Worker(db, provider.URL)}
	drain(t, db, workers)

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
	drain(t, db, []*worker.Worker{app.Worker(db, provider.URL)})
	if sent := fake.Sent(); len(sent) != 0 {
		t.Fatalf("sent %d message(s) to a customer who had texted STOP: %+v", len(sent), sent)
	}
}

// drain runs the workers until no job is pending, or fails after ten seconds.
func drain(t *testing.T, db *pgxpool.Pool, workers []*worker.Worker) {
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
	for ctx.Err() == nil && pending() > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	if n := pending(); n != 0 {
		t.Fatalf("%d jobs still pending after ten seconds", n)
	}
}

// Package sample plays a short conversation against the running services and prints what
// happened at each step, so the guarantees can be seen, not just claimed.
package sample

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/schema"
	"github.com/cferrante/conversation-handoff/internal/webhook"
)

// The sample brand, made once per database with fixed ids.
var (
	tenantID = uuid.MustParse("01a27c00-0000-7000-8000-000000000001")
	brandID  = uuid.MustParse("01a27c00-0000-7000-8000-000000000002")
)

const (
	brandName   = "Sample Brand"
	brandNumber = "+15550199"
	wait        = 15 * time.Second
)

// Run is one play of the sample conversation.
type Run struct {
	DB          *pgxpool.Pool
	APIURL      string
	ProviderURL string
	Secret      []byte
	Out         io.Writer
}

// Play adds the sample brand if it is missing, then plays the conversation with a new
// customer number, so it can be played any number of times. It returns an error if any
// guarantee doesn't hold.
func (r *Run) Play(ctx context.Context) error {
	if err := schema.Migrate(ctx, r.DB); err != nil {
		return err
	}
	if err := r.seed(ctx); err != nil {
		return err
	}
	customer, err := randomNumber()
	if err != nil {
		return err
	}
	run := uuid.Must(uuid.NewV7()).String()
	msg := func(n int, text string) webhook.Inbound {
		return webhook.Inbound{ProviderMessageID: fmt.Sprintf("SM-%s-%d", run, n), From: customer, To: brandNumber, Body: text}
	}

	fmt.Fprintf(r.Out, "Sample conversation: a customer at %s texts %s at %s\n\n", customer, brandName, brandNumber)

	question := msg(1, "What are your hours?")
	if err := r.deliverAndWait(ctx, question); err != nil {
		return err
	}
	r.step("customer", question.Body, "saved, and its job queued")

	if err := r.deliver(ctx, question); err != nil {
		return err
	}
	if n, err := r.count(ctx, "select count(*) from messages where provider_message_id = $1", question.ProviderMessageID); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("the repeated message was stored %d times; want once", n)
	}
	r.step("customer", question.Body+"   (the provider retries the webhook)", "dropped: this message is already saved")

	sent, err := r.waitForSent(ctx, customer, 1)
	if err != nil {
		return err
	}
	r.step("brand", sent[0].Body, "the AI's reply, sent once")

	agent := msg(2, "agent")
	if err := r.deliverAndWait(ctx, agent); err != nil {
		return err
	}
	var state string
	if err := r.DB.QueryRow(ctx, "select state from conversations where brand_id = $1 and customer_number = $2",
		brandID, customer).Scan(&state); err != nil {
		return err
	}
	if state != "waiting" {
		return fmt.Errorf("after %q the conversation is %q; want waiting", agent.Body, state)
	}
	r.step("customer", agent.Body, "handed to a person: the conversation is now waiting")

	later := msg(3, "hello? is anyone there?")
	if err := r.deliverAndWait(ctx, later); err != nil {
		return err
	}
	r.step("customer", later.Body, "saved; the AI stays quiet while the conversation waits for a person")

	// Each job sends its reply before it is done, so once the last job is done, anything it
	// would have sent has been sent.
	all, err := r.sentTo(ctx, customer)
	if err != nil {
		return err
	}
	if len(all) != 1 {
		return fmt.Errorf("the provider sent %d messages to the customer; want 1", len(all))
	}
	fmt.Fprintln(r.Out, "\nThe provider sent 1 message in all, and nothing after \"agent\".")
	return nil
}

func (r *Run) step(who, text, what string) {
	arrow := "->"
	if who == "brand" {
		arrow = "<-"
	}
	fmt.Fprintf(r.Out, "  %-8s %s %s\n             %s\n", who, arrow, text, what)
}

func (r *Run) seed(ctx context.Context) error {
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"insert into tenants (id, name) values ($1, 'Sample Tenant') on conflict do nothing", []any{tenantID}},
		{"insert into brands (id, tenant_id, name) values ($1, $2, $3) on conflict do nothing", []any{brandID, tenantID, brandName}},
		{"insert into brand_numbers (number, tenant_id, brand_id) values ($1, $2, $3) on conflict do nothing", []any{brandNumber, tenantID, brandID}},
	} {
		if _, err := r.DB.Exec(ctx, q.sql, q.args...); err != nil {
			return fmt.Errorf("sample: add the sample brand: %w", err)
		}
	}
	return nil
}

func (r *Run) deliver(ctx context.Context, m webhook.Inbound) error {
	return fakeprovider.Deliver(ctx, r.APIURL+"/webhook", r.Secret, m)
}

// deliverAndWait posts m and waits until the worker has finished its job.
func (r *Run) deliverAndWait(ctx context.Context, m webhook.Inbound) error {
	if err := r.deliver(ctx, m); err != nil {
		return err
	}
	return r.poll(ctx, fmt.Sprintf("the job for %q to finish (is the worker running?)", m.Body), func() (bool, error) {
		n, err := r.count(ctx, `select count(*) from jobs j join messages m on m.id = j.message_id
			where m.provider_message_id = $1 and j.status = 'done'`, m.ProviderMessageID)
		return n == 1, err
	})
}

func (r *Run) waitForSent(ctx context.Context, to string, n int) ([]provider.Message, error) {
	var sent []provider.Message
	err := r.poll(ctx, "the AI's reply to reach the provider", func() (bool, error) {
		var err error
		sent, err = r.sentTo(ctx, to)
		return len(sent) >= n, err
	})
	return sent, err
}

func (r *Run) sentTo(ctx context.Context, to string) ([]provider.Message, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.ProviderURL+"/messages", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sample: ask the provider what it sent: %w", err)
	}
	defer resp.Body.Close()
	var all []provider.Message
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		return nil, err
	}
	var mine []provider.Message
	for _, m := range all {
		if m.To == to {
			mine = append(mine, m)
		}
	}
	return mine, nil
}

func (r *Run) count(ctx context.Context, sql string, args ...any) (int, error) {
	var n int
	err := r.DB.QueryRow(ctx, sql, args...).Scan(&n)
	return n, err
}

func (r *Run) poll(ctx context.Context, what string, done func() (bool, error)) error {
	deadline := time.Now().Add(wait)
	for {
		ok, err := done()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sample: waited %v for %s", wait, what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// randomNumber is a 555-01xx-style test number, new for each run.
func randomNumber() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(10_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("+1555%07d", n.Int64()), nil
}

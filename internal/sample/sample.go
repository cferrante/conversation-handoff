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
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/facts"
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
)

const (
	firstQuestion = "What are your hours?"
	// uncovered is a question that brandFacts doesn't answer.
	uncovered = "Do you sell gift cards?"
)

// brandFacts are what the sample brand has said about itself.
var brandFacts = []facts.Fact{
	{Name: "hours", Body: "Open Monday to Friday 9 am to 6 pm, and Saturday 10 am to 4 pm. Closed on Sunday."},
	{Name: "returns", Body: "Returns are accepted within 30 days with the receipt. Refunds go to the original card."},
	{Name: "delivery", Body: "Delivery costs $5 and takes 2 to 4 working days. Free for orders over $50."},
	{Name: "address", Body: "The store is at 12 Example Street. Free parking behind the building."},
}

// Run is one play of the sample conversation.
type Run struct {
	DB          *pgxpool.Pool
	APIURL      string
	ProviderURL string
	Secret      []byte
	Model       string // the model the worker asks, empty for the stub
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
	second := customer
	for second == customer {
		if second, err = randomNumber(); err != nil {
			return err
		}
	}

	fmt.Fprintf(r.Out, "Sample conversation: a customer at %s texts %s at %s\n\n", customer, brandName, brandNumber)

	question := msg(1, firstQuestion)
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

	reply, err := r.outcome(ctx, question)
	if err != nil {
		return err
	}
	replies := 0
	switch {
	case reply != "":
		replies++
		r.step("brand", reply, r.who()+", sent once")
	default:
		r.note(r.noAnswer())
	}

	agent := msg(2, "agent")
	if err := r.deliverAndWait(ctx, agent); err != nil {
		return err
	}
	if err := r.wantWaiting(ctx, agent, "asked"); err != nil {
		return err
	}
	r.step("customer", agent.Body, "handed to a person: the conversation is now waiting")

	later := msg(3, "hello? is anyone there?")
	if err := r.deliverAndWait(ctx, later); err != nil {
		return err
	}
	r.step("customer", later.Body, "saved; the AI stays quiet while the conversation waits for a person")

	fmt.Fprintf(r.Out, "\nA second customer, at %s\n\n", second)
	stop := msg(4, "please stop texting me")
	stop.From = second
	if err := r.deliverAndWait(ctx, stop); err != nil {
		return err
	}
	if err := r.wantWaiting(ctx, stop, "possible_opt_out"); err != nil {
		return err
	}
	r.step("customer", stop.Body, "held for a person: it may be an opt-out, so the AI doesn't answer")

	third := ""
	if r.Model != "" {
		if third, err = r.askUncovered(ctx, msg(5, uncovered), customer, second); err != nil {
			return err
		}
	}

	// Each job sends its reply before it is done, so once the last job is done, anything it
	// would have sent has been sent.
	total := 0
	for _, c := range []struct {
		number string
		want   int
	}{{customer, replies}, {second, 0}} {
		all, err := r.sentTo(ctx, c.number)
		if err != nil {
			return err
		}
		if len(all) != c.want {
			return fmt.Errorf("the provider sent %d messages to %s; want %d", len(all), c.number, c.want)
		}
		total += len(all)
	}
	if third != "" {
		total++
	}
	messages := "messages"
	if total == 1 {
		messages = "message"
	}
	fmt.Fprintf(r.Out, "\nThe provider sent %d %s in all: nothing after \"agent\", and nothing to the second customer.\n", total, messages)
	fmt.Fprintln(r.Out, "To see who waits for a person, and why: make waiting")
	return nil
}

// askUncovered plays a third customer, whose question the brand's facts don't cover, and returns
// the reply if there was one. A model should hand it off; one that answers made the answer up,
// and the output says so.
func (r *Run) askUncovered(ctx context.Context, m webhook.Inbound, taken ...string) (reply string, err error) {
	for m.From = taken[0]; slices.Contains(taken, m.From); {
		if m.From, err = randomNumber(); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(r.Out, "\nA third customer, at %s\n\n", m.From)
	if err := r.deliverAndWait(ctx, m); err != nil {
		return "", err
	}
	r.step("customer", m.Body, "saved; the brand's facts don't say")
	if reply, err = r.outcome(ctx, m); err != nil {
		return "", err
	}
	if reply == "" {
		r.note(r.noAnswer())
		return "", nil
	}
	r.step("brand", reply, "the model "+r.Model+" answered, though the brand's facts don't say: it should have handed off")
	return reply, nil
}

// outcome is the reply the provider sent to m, whose job is done, or "" if the AI handed m to a
// person. Anything else is an error.
func (r *Run) outcome(ctx context.Context, m webhook.Inbound) (string, error) {
	sent, err := r.sentTo(ctx, m.From)
	if err != nil {
		return "", err
	}
	if len(sent) == 1 {
		return sent[0].Body, nil
	}
	if len(sent) > 1 {
		return "", fmt.Errorf("the provider sent %d replies to %q; want one", len(sent), m.Body)
	}
	return "", r.wantWaiting(ctx, m, "no_answer")
}

// who names what wrote a reply, so a stub's is never taken for a model's.
func (r *Run) who() string {
	if r.Model == "" {
		return "a stub's reply"
	}
	return "the reply of the model " + r.Model
}

func (r *Run) noAnswer() string {
	return "handed to a person: the model " + r.Model + " had no answer in the brand's facts"
}

// wantWaiting checks that m sent its conversation to a person, for the given reason.
func (r *Run) wantWaiting(ctx context.Context, m webhook.Inbound, reason string) error {
	var state, got string
	if err := r.DB.QueryRow(ctx, `select c.state, coalesce(h.reason, 'none') from messages m
		join conversations c on c.id = m.conversation_id left join handoffs h on h.message_id = m.id
		where m.provider_message_id = $1`, m.ProviderMessageID).Scan(&state, &got); err != nil {
		return err
	}
	if state != "waiting" || got != reason {
		return fmt.Errorf("after %q the conversation is %q with the reason %q; want waiting, %s", m.Body, state, got, reason)
	}
	return nil
}

func (r *Run) step(who, text, what string) {
	arrow := "->"
	if who == "brand" {
		arrow = "<-"
	}
	text = strings.ReplaceAll(text, "\n", "\n              ")
	fmt.Fprintf(r.Out, "  %-8s %s %s\n", who, arrow, text)
	r.note(what)
}

func (r *Run) note(what string) { fmt.Fprintf(r.Out, "             %s\n", what) }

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
	for _, f := range brandFacts {
		if _, err := r.DB.Exec(ctx, `insert into brand_facts (id, tenant_id, brand_id, name, body)
			values ($1, $2, $3, $4, $5) on conflict do nothing`, uuid.Must(uuid.NewV7()), tenantID, brandID, f.Name, f.Body); err != nil {
			return fmt.Errorf("sample: add the sample brand's facts: %w", err)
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

// patience is how long a step may take. With a model, it is longer than one call to it.
func (r *Run) patience() time.Duration {
	if r.Model == "" {
		return 15 * time.Second
	}
	return 15*time.Second + app.ModelLimit
}

func (r *Run) poll(ctx context.Context, what string, done func() (bool, error)) error {
	wait := r.patience()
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

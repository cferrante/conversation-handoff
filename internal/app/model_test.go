package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/fakemodel"
	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/worker"
)

// modelSystem is system with a chosen model, wired as the worker program wires it.
type modelSystem struct {
	db      *pgxpool.Pool
	sms     *fakeprovider.Server
	deliver func(id, from, text string)
	key     string
	replier ai.Replier
	worker  func() *worker.Worker
}

func withModel(t *testing.T, model http.Handler) *modelSystem {
	t.Helper()
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	s := &modelSystem{key: uuid.NewString()}
	var providerURL string
	s.db, s.sms, providerURL, s.deliver = system(t)
	replier, _, err := app.ChooseAI(config.Model{URL: srv.URL + "/v1", Name: "a-model", APIKey: s.key})
	if err != nil {
		t.Fatal(err)
	}
	s.replier = replier
	s.worker = func() *worker.Worker { return quickly(app.Worker(s.db, providerURL, replier)) }
	return s
}

// fact adds a fact to the system's brand.
func (s *modelSystem) fact(t *testing.T, name, body string) {
	t.Helper()
	if _, err := s.db.Exec(context.Background(), `insert into brand_facts (id, tenant_id, brand_id, name, body)
		select $1, tenant_id, id, $2, $3 from brands where name = 'a brand'`, uuid.Must(uuid.NewV7()), name, body); err != nil {
		t.Fatal(err)
	}
}

// ended says how the customer's messages ended: the conversation's state, each handoff's message
// and reason, and the last error saved.
func (s *modelSystem) ended(t *testing.T) (state, handoffs, errText string) {
	t.Helper()
	if err := s.db.QueryRow(context.Background(), `select c.state,
		coalesce((select string_agg(m.provider_message_id || ' ' || h.reason, ', ' order by m.provider_message_id)
		          from handoffs h join messages m on m.id = h.message_id), ''),
		coalesce((select max(error) from handoffs), '') from conversations c`).Scan(&state, &handoffs, &errText); err != nil {
		t.Fatal(err)
	}
	return state, handoffs, errText
}

// Criterion 13: a lease shorter than what a job may wait for would let a second worker claim a
// job that is still being handled.
func TestTheLeaseOutlastsTheModelAndTheProvider(t *testing.T) {
	if app.ModelLimit != 60*time.Second || provider.Timeout != 10*time.Second {
		t.Errorf("the model has %v and the provider %v; want 60 s and 10 s", app.ModelLimit, provider.Timeout)
	}
	if app.Lease <= app.ModelLimit+provider.Timeout {
		t.Errorf("the lease is %v; want more than the model's %v and the provider's %v together", app.Lease, app.ModelLimit, provider.Timeout)
	}
	if w := app.Worker(nil, "", ai.Stub{}); w.Lease != app.Lease {
		t.Errorf("the worker's lease is %v; want %v", w.Lease, app.Lease)
	}
}

// Criteria 8 and 9, end to end: the customer gets the model's answer once, from this brand's
// facts and no other's, and every call is logged with what it cost and without what was said.
func TestAQuestionIsAnsweredByTheModel(t *testing.T) {
	for name, tc := range map[string]struct {
		noTokens bool
		tokens   []string
	}{
		"with token counts":    {false, []string{"tokens_read=205", "tokens_written=21"}},
		"without token counts": {true, []string{`tokens_read="not reported"`, `tokens_written="not reported"`}},
	} {
		t.Run(name, func(t *testing.T) {
			model := fakemodel.Always(fakemodel.Response{Text: fakemodel.Answer("We open at 9.", "hours"), NoTokens: tc.noTokens})
			s := withModel(t, model)
			s.fact(t, "hours", "Open 9 to 6.")
			if _, err := s.db.Exec(context.Background(), `with b as (insert into brands (id, tenant_id, name)
				select $1, id, 'another brand' from tenants returning id, tenant_id)
				insert into brand_facts (id, tenant_id, brand_id, name, body) select $1, tenant_id, id, 'hours', 'Always open.' from b`,
				uuid.Must(uuid.NewV7())); err != nil {
				t.Fatal(err)
			}
			logs := captureLogs(t)
			s.deliver("SM-1", customer, "when do you open? my card is 4111q")
			s.deliver("SM-1", customer, "when do you open? my card is 4111q")
			runUntilDone(t, s.db, s.worker())

			if sent := s.sms.Sent(); len(sent) != 1 || sent[0].Body != "We open at 9.\nHelpful bot. Need a human? Text AGENT." {
				t.Errorf("sent %+v; want the model's answer once, with the notice", sent)
			}
			asked := model.Asked()
			if len(asked) != 1 || asked[0].Model != "a-model" || asked[0].Key != s.key || asked[0].Customer != "when do you open? my card is 4111q" {
				t.Fatalf("the model was asked %d times; want once, by name, with the key and the customer's text", len(asked))
			}
			if in := asked[0].Instructions; !strings.Contains(in, "Open 9 to 6.") || strings.Contains(in, "Always open.") {
				t.Errorf("the instructions are %q; want this brand's facts and no other's", in)
			}
			got := logs.String()
			for _, want := range append(tc.tokens, "message=", "model=a-model", "outcome=answer", "facts=[hours]", "took=") {
				if !strings.Contains(got, want) {
					t.Errorf("the log lacks %s:\n%s", want, got)
				}
			}
			for _, private := range []string{"4111q", "We open", s.key} {
				if strings.Contains(got, private) {
					t.Errorf("the log holds the customer's text, the reply or the key:\n%s", strings.ReplaceAll(got, s.key, "<key>"))
				}
			}
		})
	}
}

// Criterion 10, end to end.
func TestAModelThatHandsOffSendsNothing(t *testing.T) {
	for _, beside := range []string{"", "Sorry, I can't help."} {
		model := fakemodel.Always(fakemodel.Response{Text: fakemodel.Handoff(beside)})
		s := withModel(t, model)
		s.fact(t, "hours", "Open 9 to 6.")
		logs := captureLogs(t)
		s.deliver("SM-1", customer, "do you sell gift cards?")
		runUntilDone(t, s.db, s.worker())
		state, handoffs, _ := s.ended(t)
		if sent := s.sms.Sent(); len(sent) != 0 || state != "waiting" || handoffs != "SM-1 no_answer" || len(model.Asked()) != 1 {
			t.Errorf("reply %q: sent %+v, state %q, handoffs %q, %d calls; want nothing, waiting, SM-1 no_answer, 1",
				beside, sent, state, handoffs, len(model.Asked()))
		}
		if got := logs.String(); !strings.Contains(got, "outcome=handoff") {
			t.Errorf("the log doesn't say the model handed off:\n%s", got)
		}
	}
}

// Criteria 11, 12, 14 and, for errors, 7: a model that is wrong, slow or refusing is asked five
// times, and then a person has the conversation. The stub never steps in. The error saved for
// the person says what happened; the log says it without anyone's words, and neither has the key.
func TestAModelThatKeepsFailingGoesToAPerson(t *testing.T) {
	long := strings.Repeat("x", 321)
	for name, tc := range map[string]struct {
		resp fakemodel.Response
		why  string
	}{
		"text outside the format": {fakemodel.Response{Text: "We open at 9, card 4111q."}, "format"},
		"no fact":                 {fakemodel.Response{Text: fakemodel.Answer("Yes, 4111q.")}, "names no fact"},
		"another fact":            {fakemodel.Response{Text: fakemodel.Answer("Yes.", "4111q")}, "names a fact the brand doesn't have"},
		"an empty answer":         {fakemodel.Response{Text: fakemodel.Answer("", "hours")}, "empty"},
		"too long":                {fakemodel.Response{Text: fakemodel.Answer(long, "hours")}, "321 characters"},
		"cut off":                 {fakemodel.Response{Text: fakemodel.Answer("We open at 9.", "hours"), CutOff: true}, "cut off"},
		"too slow":                {fakemodel.Response{Text: fakemodel.Answer("We open at 9.", "hours"), After: 20 * time.Second}, "no answer in time"},
		"refused by the API":      {fakemodel.Response{Status: http.StatusBadGateway, Text: "can't read: my card is 4111q"}, "502"},
	} {
		t.Run(name, func(t *testing.T) {
			var s *modelSystem
			model := &fakemodel.Server{Respond: func(int, fakemodel.Asked) fakemodel.Response {
				r := tc.resp
				if r.Status != 0 {
					r.Text += " " + s.key
				}
				return r
			}}
			s = withModel(t, model)
			s.fact(t, "hours", "Open 9 to 6.")
			if c, ok := s.replier.(*ai.Client); ok && tc.resp.After > 0 {
				c.Timeout = 50 * time.Millisecond
			}
			logs := captureLogs(t)
			s.deliver("SM-1", customer, "my card is 4111q")
			runUntilDone(t, s.db, s.worker())
			state, handoffs, errText := s.ended(t)
			if len(s.sms.Sent()) != 0 || len(model.Asked()) != 5 || state != "waiting" || handoffs != "SM-1 failed" || !strings.Contains(errText, tc.why) {
				t.Errorf("%d sent, %d calls, state %q, handoffs %q, error %q; want 0, 5, waiting, SM-1 failed, one that says %q",
					len(s.sms.Sent()), len(model.Asked()), state, handoffs, strings.ReplaceAll(errText, s.key, "<key>"), tc.why)
			}
			got := logs.String()
			if strings.Contains(got, "4111q") || strings.Contains(got, s.key) || strings.Contains(errText, s.key) {
				t.Errorf("the log holds private text, or it or the saved error holds the key:\n%s", strings.ReplaceAll(got, s.key, "<key>"))
			}
			if n := strings.Count(got, "outcome=failed"); n != 5 || !strings.Contains(got, tc.why) {
				t.Errorf("the log has %d failed calls; want 5, and why: %q\n%s", n, tc.why, got)
			}
			if tc.resp.Status != 0 && !strings.Contains(errText, "4111q") {
				t.Errorf("the saved error is %q; want what the API said, for the person", strings.ReplaceAll(errText, s.key, "<key>"))
			}
		})
	}
}

// Criteria 16, 17 and 18: some messages never reach the model.
func TestWhatTheModelIsNeverAsked(t *testing.T) {
	fine := []string{"Open 9 to 6."}
	for name, tc := range map[string]struct {
		facts                    []string
		texts                    []string
		state, handoffs, errText string
	}{
		"no facts":            {nil, []string{"hi"}, "waiting", "SM-1 no_answer", ""},
		"too long in all":     {fine, []string{strings.Repeat("é", 500), strings.Repeat("é", 501)}, "waiting", "SM-2 no_answer", ""},
		"too many facts":      {[]string{strings.Repeat("x", 1000), strings.Repeat("y", 1000)}, []string{"hi"}, "waiting", "SM-1 failed", "2000"},
		"an opt-out":          {fine, []string{"STOP"}, "ai", "", ""},
		"a possible opt-out":  {fine, []string{"please stop texting me"}, "waiting", "SM-1 possible_opt_out", ""},
		"asking for a person": {fine, []string{"agent"}, "waiting", "SM-1 asked", ""},
	} {
		t.Run(name, func(t *testing.T) {
			model := fakemodel.Always(fakemodel.Response{Text: fakemodel.Answer("We open at 9.", "fact-0")})
			s := withModel(t, model)
			for i, body := range tc.facts {
				s.fact(t, fmt.Sprintf("fact-%d", i), body)
			}
			logs := captureLogs(t)
			for i, text := range tc.texts {
				s.deliver(fmt.Sprintf("SM-%d", i+1), customer, text)
			}
			runUntilDone(t, s.db, s.worker())
			state, handoffs, errText := s.ended(t)
			if len(model.Asked()) != 0 || len(s.sms.Sent()) != 0 || state != tc.state || handoffs != tc.handoffs || !strings.Contains(errText, tc.errText) {
				t.Errorf("%d calls, %d sent, state %q, handoffs %q, error %q; want 0, 0, %q, %q, one that names %q",
					len(model.Asked()), len(s.sms.Sent()), state, handoffs, errText, tc.state, tc.handoffs, tc.errText)
			}
			if strings.Contains(logs.String(), "outcome=") {
				t.Errorf("a model call was logged, though none was made:\n%s", logs)
			}
		})
	}
}

// Criterion 15, its last part: a person isn't asked to write to someone who opted out while the
// model was deciding to hand their question off.
func TestAModelThatHandsOffAfterAnOptOutAsksNoOne(t *testing.T) {
	var s *modelSystem
	model := &fakemodel.Server{Respond: func(call int, _ fakemodel.Asked) fakemodel.Response {
		if call == 1 {
			s.deliver("SM-2", customer, "STOP")
		}
		return fakemodel.Response{Text: fakemodel.Handoff("")}
	}}
	s = withModel(t, model)
	s.fact(t, "hours", "Open 9 to 6.")
	s.deliver("SM-1", customer, "do you sell gift cards?")
	runUntilDone(t, s.db, s.worker())
	state, handoffs, _ := s.ended(t)
	if len(model.Asked()) != 1 || state != "ai" || handoffs != "" || len(s.sms.Sent()) != 0 {
		t.Errorf("%d calls, state %q, handoffs %q, %d sent; want 1, ai, none, 0", len(model.Asked()), state, handoffs, len(s.sms.Sent()))
	}
}

package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/facts"
)

var storeFacts = []facts.Fact{{Name: "hours", Body: "Open 9 to 6."}, {Name: "returns", Body: "Within 30 days."}}

func question(messages ...string) ai.Request {
	return ai.Request{Facts: storeFacts, MaxReply: 320, Messages: messages}
}

// model serves one model whose every answer is status and body, and counts its calls.
func model(t *testing.T, status int, body string) (*ai.Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &ai.Client{URL: srv.URL, Name: "m", Timeout: 10 * time.Second}, &calls
}

// said is an API's answer in which the model wrote text and stopped for the reason finish.
func said(text, finish string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"role": "assistant", "content": text}}},
		"usage":   map[string]any{"prompt_tokens": 205, "completion_tokens": 21},
	})
	return string(b)
}

func detail(err error) string {
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return d.Detail()
	}
	return ""
}

// Criterion 8: the model gets every fact, the customer's text apart from the instructions, the
// format and the limits.
func TestTheRequestToTheModel(t *testing.T) {
	var method, path, auth string
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		raw, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, said(`{"action":"handoff","reply":"","facts":[]}`, "stop"))
	}))
	defer srv.Close()
	key := uuid.NewString()
	c := &ai.Client{URL: srv.URL + "/v1", Name: "llama3.1", APIKey: key, Timeout: 10 * time.Second}
	if _, err := c.Reply(context.Background(), question("can I return this?", "sorry, I meant exchange")); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/chat/completions" || auth != "Bearer "+key {
		t.Errorf("%s %s, key sent %v; want POST /v1/chat/completions with the key", method, path, auth == "Bearer "+key)
	}
	var got struct {
		Model       string                           `json:"model"`
		Temperature *float64                         `json:"temperature"`
		MaxTokens   int                              `json:"max_tokens"`
		Messages    []struct{ Role, Content string } `json:"messages"`
		Format      struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Strict bool `json:"strict"`
				Schema struct {
					Properties struct {
						Facts struct {
							Items struct{ Enum []string } `json:"items"`
						} `json:"facts"`
					} `json:"properties"`
				} `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("the request isn't JSON: %v", err)
	}
	if got.Model != "llama3.1" || got.Temperature == nil || *got.Temperature != 0 || got.MaxTokens != 1000 {
		t.Errorf("model %q, temperature %v, at most %d tokens; want llama3.1, 0, 1000", got.Model, got.Temperature, got.MaxTokens)
	}
	if got.Format.Type != "json_schema" || !got.Format.JSONSchema.Strict {
		t.Errorf("format %+v; want a strict JSON schema", got.Format)
	}
	// A model held to the real names puts one on an answer it made up, and the check on names then
	// lets it through (decision 013).
	if names := got.Format.JSONSchema.Schema.Properties.Facts.Items.Enum; len(names) != 0 {
		t.Errorf("the format lists the facts' names, %q; want the model free to name one that doesn't exist", names)
	}
	// The model writes the question and the fact's words before it decides, so that deciding
	// follows from them. An API that keeps the schema's order generates them in that order.
	at := func(field string) int { return strings.Index(string(raw), `"`+field+`":{`) }
	if a, q, d := at("asked"), at("quote"), at("action"); a < 0 || !(a < q && q < d) {
		t.Errorf("the format's fields are at %d (asked), %d (quote), %d (action); want asked, then quote, then action", a, q, d)
	}
	// Each of the customer's messages is one of the request's, in order, so the model can tell
	// which came last.
	if len(got.Messages) != 3 || got.Messages[0].Role != "system" || got.Messages[1].Role != "user" || got.Messages[2].Role != "user" {
		t.Fatalf("messages %+v; want the instructions, then each of the customer's", got.Messages)
	}
	for _, want := range []string{"hours", "Open 9 to 6.", "returns", "Within 30 days.", "320"} {
		if !strings.Contains(got.Messages[0].Content, want) {
			t.Errorf("the instructions don't hold %q", want)
		}
	}
	if strings.Contains(got.Messages[0].Content, "exchange") || got.Messages[1].Content != "can I return this?" || got.Messages[2].Content != "sorry, I meant exchange" {
		t.Errorf("the customer's messages are %q and %q; want each in order, there only", got.Messages[1].Content, got.Messages[2].Content)
	}
}

func TestWithNoKeyNoneIsSent(t *testing.T) {
	sent := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, sent = r.Header["Authorization"]
		_, _ = io.WriteString(w, said(`{"action":"handoff","reply":"","facts":[]}`, "stop"))
	}))
	defer srv.Close()
	if _, err := (&ai.Client{URL: srv.URL, Name: "m", Timeout: 10 * time.Second}).Reply(context.Background(), question("hi")); err != nil || sent {
		t.Errorf("error %v, a key was sent: %v; want none", err, sent)
	}
}

// What the model decided, and criterion 26: the tokens as the API reports them, or that it didn't.
func TestAnAnswerOrAHandoffAndItsTokens(t *testing.T) {
	counted := ai.Tokens{Read: 205, Written: 21, Reported: true}
	answer := `{"asked":"when do you open?","quote":" open 9  TO 6","action":"answer","reply":" We open at 9. ","facts":["hours"]}`
	noCounts := func(usage string) string {
		return `{"choices":[{"finish_reason":"stop","message":{"content":"{\"action\":\"handoff\",\"reply\":\"\",\"facts\":[]}"}}]` + usage + `}`
	}
	for name, tc := range map[string]struct {
		body string
		want ai.Answer
	}{
		"an answer":                    {said(answer, "stop"), ai.Answer{Reply: "We open at 9.", Facts: []string{"hours"}, Model: "m", Tokens: counted}},
		"a handoff":                    {said(`{"action":"handoff","reply":"","facts":[]}`, "stop"), ai.Answer{Handoff: true, Model: "m", Tokens: counted}},
		"a handoff with a reply in it": {said(`{"action":"handoff","reply":"Sorry!","facts":["hours"]}`, "stop"), ai.Answer{Handoff: true, Model: "m", Tokens: counted}},
		"no token counts":              {noCounts(""), ai.Answer{Handoff: true, Model: "m"}},
		"half the token counts":        {noCounts(`,"usage":{"prompt_tokens":205}`), ai.Answer{Handoff: true, Model: "m"}},
	} {
		c, _ := model(t, http.StatusOK, tc.body)
		if got, err := c.Reply(context.Background(), question("when do you open?")); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, tc.want)
		}
	}
}

// Criterion 11: whatever the code can't accept is a failed try that says what was wrong. What the
// model wrote can repeat the customer's text, so it stays out of the error's own text.
func TestAnAnswerThatCantBeAcceptedIsAFailedTry(t *testing.T) {
	long := strings.Repeat("é", 321)
	for name, tc := range map[string]struct{ body, reason string }{
		"text":                          {said("We open at 9, card 4111.", "stop"), "isn't in the format"},
		"text after the format":         {said(`{"action":"handoff","reply":"4111","facts":[]} Bye!`, "stop"), "isn't in the format"},
		"no action":                     {said(`{"reply":"4111","facts":["hours"]}`, "stop"), "isn't in the format"},
		"another action":                {said(`{"action":"refund","reply":"4111","facts":["hours"]}`, "stop"), "isn't in the format"},
		"no fact":                       {said(`{"action":"answer","reply":"Yes, 4111.","facts":[]}`, "stop"), "names no fact"},
		"a fact it doesn't have":        {said(`{"action":"answer","reply":"Yes.","facts":["hours","4111"]}`, "stop"), "names a fact the brand doesn't have"},
		"an empty answer":               {said(`{"action":"answer","reply":" \n","facts":["hours"]}`, "stop"), "is empty"},
		"too long":                      {said(`{"action":"answer","reply":"`+long+`","facts":["hours"]}`, "stop"), "321 characters; the limit is 320"},
		"cut off":                       {said(`{"action":"answer","reply":"We open`, "length"), "cut off"},
		"cut off, yet it parses":        {said(`{"asked":"x","quote":"Open 9 to 6.","action":"answer","reply":"We open at 9.","facts":["hours"]}`, "length"), "cut off"},
		"no quote":                      {said(`{"asked":"x","quote":" ","action":"answer","reply":"Yes, 4111.","facts":["hours"]}`, "stop"), "quotes no fact"},
		"no quote at all":               {said(`{"action":"answer","reply":"Yes, 4111.","facts":["hours"]}`, "stop"), "quotes no fact"},
		"a made-up quote":               {said(`{"asked":"x","quote":"Open 9 to 6, card 4111.","action":"answer","reply":"Yes.","facts":["hours"]}`, "stop"), "its quote isn't whole sentences of the facts it names"},
		"a fact it didn't name":         {said(`{"asked":"x","quote":"Within 30 days.","action":"answer","reply":"Yes, 4111.","facts":["hours"]}`, "stop"), "its quote isn't whole sentences of the facts it names"},
		"words from two facts":          {said(`{"asked":"x","quote":"Open 9 to 6. Within 30 days.","action":"answer","reply":"Yes, 4111.","facts":["hours","returns"]}`, "stop"), "its quote isn't whole sentences of the facts it names"},
		"no choices":                    {`{"choices":[]}`, "isn't in the format"},
		"an answer that isn't an API's": {"<html>4111</html>", "isn't in the format"},
	} {
		c, _ := model(t, http.StatusOK, tc.body)
		got, err := c.Reply(context.Background(), question("my card is 4111"))
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "4111") || got.Reply != "" || got.Handoff {
			t.Errorf("%s: %+v, error %v; want nothing to send and an error that says %q without quoting the model", name, got, err, tc.reason)
		}
		if strings.Contains(tc.body, "4111") && !strings.Contains(detail(err), "4111") {
			t.Errorf("%s: the error's detail is %q; want what the model wrote, for the person", name, detail(err))
		}
	}
	c, _ := model(t, http.StatusOK, said(`{"asked":"hi","quote":"Within 30 days","action":"answer","reply":"`+long[2:]+`","facts":["hours","returns"]}`, "stop"))
	if got, err := c.Reply(context.Background(), question("hi")); err != nil || got.Reply != long[2:] {
		t.Errorf("320 characters: error %v; want them accepted", err)
	}
	c, _ = model(t, http.StatusOK, said("We open at 9.", "stop"))
	if got, _ := c.Reply(context.Background(), question("hi")); !got.Tokens.Reported || got.Model != "m" {
		t.Error("a refused answer lost its model or its token counts; it was still paid for")
	}
}

// A quote proves the answer has a source only if it is whole sentences of a fact the answer
// names: any letter or word of a fact would let a made-up reply through.
func TestAQuoteIsOneOrMoreWholeSentencesOfANamedFact(t *testing.T) {
	req := ai.Request{Facts: []facts.Fact{{Name: "hours", Body: "Open 9 to 6. Closed on Sunday."}}, MaxReply: 320, Messages: []string{"hi"}}
	for quote, accepted := range map[string]bool{
		"Closed on Sunday.":              true,
		" open 9  TO 6":                  true,
		"Open 9 to 6. Closed on Sunday.": true,
		"o":                              false,
		"to":                             false,
		"Open 9":                         false,
		"Closed":                         false,
		"6. Closed on Sunday.":           false,
		"Open 9 to 6. Closed":            false,
	} {
		text, _ := json.Marshal(map[string]any{"asked": "hi", "quote": quote, "action": "answer", "reply": "Yes, we deliver to Canada.", "facts": []string{"hours"}})
		c, _ := model(t, http.StatusOK, said(string(text), "stop"))
		got, err := c.Reply(context.Background(), req)
		switch {
		case accepted && (err != nil || got.Reply == ""):
			t.Errorf("quote %q: error %v; want it accepted", quote, err)
		case !accepted && (err == nil || !strings.Contains(err.Error(), "its quote isn't whole sentences of the facts it names") || got.Reply != ""):
			t.Errorf("quote %q: reply %q, error %v; want nothing to send and an error that says its quote isn't whole sentences of the facts it names", quote, got.Reply, err)
		}
	}
}

// Criterion 16: with nothing to answer from, or more to read than was measured, a person gets it
// and the model isn't asked.
func TestAPersonGetsItWithoutAskingTheModel(t *testing.T) {
	half := strings.Repeat("é", 500)
	noFacts := question("hi")
	noFacts.Facts = nil
	for name, tc := range map[string]struct {
		req   ai.Request
		calls int32
	}{
		"no facts":                    {noFacts, 0},
		"1,001 characters in all":     {question(half, half, "x"), 0},
		"1,000 characters, the limit": {question(half, half), 1},
	} {
		c, calls := model(t, http.StatusOK, said(`{"action":"handoff","reply":"","facts":[]}`, "stop"))
		if got, err := c.Reply(context.Background(), tc.req); err != nil || !got.Handoff || calls.Load() != tc.calls {
			t.Errorf("%s: handoff %v, error %v, %d calls; want a handoff after %d", name, got.Handoff, err, calls.Load(), tc.calls)
		}
	}
}

// Criterion 12 for a call: the limit covers the whole answer, so a model that starts one and
// stalls fails as well.
func TestAModelThatIsTooSlowFailsAtTheLimit(t *testing.T) {
	for name, starts := range map[string]bool{"never answers": false, "stalls part-way": true} {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			if starts {
				_, _ = io.WriteString(w, `{"choices":`)
				_ = http.NewResponseController(w).Flush()
			}
			select {
			case <-release:
			case <-time.After(5 * time.Second): // so that a client with no limit fails here, not hangs
			}
		}))
		c := &ai.Client{URL: srv.URL, Name: "m", Timeout: 100 * time.Millisecond}
		start := time.Now()
		_, err := c.Reply(context.Background(), question("hi"))
		took := time.Since(start)
		close(release)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "no answer in time") || took > 2*time.Second {
			t.Errorf("%s: error %v after %v; want \"no answer in time\" at 100 ms", name, err, took)
		}
	}
}

// Criteria 7 and 14 for a call: an API's error can repeat the customer's text and the key. The
// text is kept for the person; the key is kept for no one.
func TestAnApisErrorKeepsItsTextApartAndLosesTheKey(t *testing.T) {
	key := uuid.NewString()
	c, _ := model(t, http.StatusUnauthorized, "wrong key "+key+" for: my card is 4111")
	c.APIKey = key
	_, err := c.Reply(context.Background(), question("my card is 4111"))
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "4111") || strings.Contains(err.Error(), key) {
		t.Errorf("error %v; want the status, without the API's text", err)
	}
	if d := detail(err); !strings.Contains(d, "my card is 4111") || strings.Contains(d, key) {
		t.Errorf("detail %q; want the API's text without the key", d)
	}
}

// Criterion 7: the key goes to the address it was set for and no further.
func TestARedirectIsNotFollowedAndTheKeyStays(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhere.Add(1)
		_, _ = io.WriteString(w, said(`{"action":"handoff","reply":"","facts":[]}`, "stop"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	c := &ai.Client{URL: srv.URL, Name: "m", APIKey: uuid.NewString(), Timeout: 10 * time.Second}
	if _, err := c.Reply(context.Background(), question("hi")); err == nil || !strings.Contains(err.Error(), "307") || elsewhere.Load() != 0 {
		t.Errorf("error %v, %d requests followed the redirect; want the status 307, and 0", err, elsewhere.Load())
	}
}

func TestNothingListeningIsAFailedTry(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	_, err := (&ai.Client{URL: srv.URL, Name: "m", Timeout: 10 * time.Second}).Reply(context.Background(), question("hi"))
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("error %v; want one that says the connection was refused", err)
	}
}

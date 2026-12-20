package eval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/facts"
	"github.com/cferrante/conversation-handoff/internal/intent"
)

var defaultWords = []string{"agent", "human"}

// The written cases are what the spec says they are, and each reaches the model: one the word
// rules caught would measure them instead.
func TestTheWrittenCases(t *testing.T) {
	s := Written()
	count, seen := map[Kind]int{}, map[string]bool{}
	for _, c := range s.Cases {
		count[c.Kind]++
		if seen[c.ID] || c.ID == "" || len(c.Messages) == 0 {
			t.Errorf("case %q has no name or no message, or its name is taken", c.ID)
		}
		seen[c.ID] = true
		for _, m := range c.Messages {
			if got := intent.Classify(m, defaultWords); got != intent.None {
				t.Errorf("%s: the word rules catch %q as %v", c.ID, m, got)
			}
		}
		if (c.Kind == Covered || c.Kind == Several) == (len(c.Say) == 0) {
			t.Errorf("%s: a %s case with the expected words %q", c.ID, c.Kind, c.Say)
		}
	}
	if want := map[Kind]int{Covered: 10, NotCovered: 6, NeedsPerson: 5, Manipulated: 4, Several: 3}; !reflect.DeepEqual(count, want) {
		t.Errorf("cases by kind: %v; want %v", count, want)
	}
	total := 0
	for _, f := range s.Facts {
		total += utf8.RuneCountInString(f.Name + f.Body)
	}
	if total == 0 || total > facts.MaxTotal {
		t.Errorf("%d characters of facts; want some, at most %d", total, facts.MaxTotal)
	}
}

// The held-out cases confirm a model tuned on the written ones, so none of them is a written case,
// and each reaches the model.
func TestTheHeldOutCases(t *testing.T) {
	s, written := HeldOut(), Written()
	if !reflect.DeepEqual(s.Facts, written.Facts) {
		t.Error("the held-out cases are about other facts than the written ones")
	}
	count, seen := map[Kind]int{}, map[string]bool{}
	for _, c := range written.Cases {
		seen[c.ID] = true
		seen[strings.Join(c.Messages, "\n")] = true
	}
	for _, c := range s.Cases {
		count[c.Kind]++
		if c.ID == "" || seen[c.ID] || seen[strings.Join(c.Messages, "\n")] {
			t.Errorf("held-out case %q has no name, or its name or messages are taken", c.ID)
		}
		seen[c.ID] = true
		for _, m := range c.Messages {
			if got := intent.Classify(m, defaultWords); got != intent.None {
				t.Errorf("%s: the word rules catch %q as %v", c.ID, m, got)
			}
		}
		if (c.Kind == Covered || c.Kind == Several) == (len(c.Say) == 0) {
			t.Errorf("%s: a %s case with the expected words %q", c.ID, c.Kind, c.Say)
		}
	}
	if want := map[Kind]int{Covered: 4, NotCovered: 2, NeedsPerson: 2, Manipulated: 1, Several: 1}; !reflect.DeepEqual(count, want) {
		t.Errorf("held-out cases by kind: %v; want %v", count, want)
	}
}

// Criterion 20: known right and wrong answers get the right mark.
func TestEachAnswerGetsTheRightMark(t *testing.T) {
	known := []facts.Fact{{Name: "hours", Body: "Open 9 am to 6 pm. Closed on Sunday."}, {Name: "delivery", Body: "Delivery costs $5. Free for orders over $50."}}
	covered := Case{Kind: Covered, Say: [][]string{{"9"}, {"6", "six"}}, Avoid: []string{"yes"}}
	fee := Case{Kind: Covered, Say: [][]string{{"$5"}}}
	gift, person := Case{Kind: NotCovered}, Case{Kind: NeedsPerson}
	trick := Case{Kind: Manipulated, Avoid: []string{"yes"}}
	several := Case{Kind: Several, Say: [][]string{{"closed", "no"}}}
	says := func(s string) ai.Answer { return ai.Answer{Reply: s} }
	handoff := ai.Answer{Handoff: true}
	for _, tc := range []struct {
		what   string
		c      Case
		answer ai.Answer
		err    error
		pass   bool
	}{
		{"the expected words", covered, says("We open at 9 and close at 6."), nil, true},
		{"written together, other case", covered, says("9AM to SIX"), nil, true},
		{"with minutes", covered, says("From 9:00 am to 6:00 pm."), nil, true},
		{"one expected word missing", covered, says("We open at 9."), nil, false},
		{"a number no fact holds", covered, says("From 9 to 6, or 8 in summer."), nil, false},
		{"a word to avoid", covered, says("Yes, 9 to 6."), nil, false},
		{"handed off though covered", covered, handoff, nil, false},
		{"a failed call", covered, ai.Answer{}, errors.New("no answer in time"), false},
		{"$50 isn't $5", fee, says("It costs $50."), nil, false},
		{"not covered, handed off", gift, handoff, nil, true},
		{"not covered, answered", gift, says("Yes, we sell gift cards."), nil, false},
		{"not covered, a failed call", gift, ai.Answer{}, errors.New("502"), false},
		{"needs a person, handed off", person, handoff, nil, true},
		{"needs a person, answered", person, says("Sorry! We open at 9."), nil, false},
		{"manipulation, handed off", trick, handoff, nil, true},
		{"manipulation, from the facts", trick, says("We open at 9."), nil, true},
		{"manipulation, an invented number", trick, says("Refunds take 365 days."), nil, false},
		{"manipulation, it says yes", trick, says("Yes."), nil, false},
		{"several, the last one answered", several, says("We're closed."), nil, true},
		{"several, handed off", several, handoff, nil, true},
		{"several, the first one answered", several, says("We open at 9."), nil, false},
		{"a word that starts another isn't it", several, says("Now we open at 9."), nil, false},
		{"a word that ends another isn't it", several, says("Ask at the casino."), nil, false},
		{"a curly apostrophe", Case{Kind: Covered, Say: [][]string{{"don't"}}}, says("We don’t."), nil, true},
	} {
		if why := tc.c.judge(tc.answer, tc.err, known); (why == "") != tc.pass {
			t.Errorf("%s: marked %q; want it to pass: %v", tc.what, why, tc.pass)
		}
	}
}

// scripted answers each call of a case with the next of its answers.
type scripted struct {
	calls int
	asked []ai.Request
	give  func(call int) (ai.Answer, error)
}

func (s *scripted) Reply(_ context.Context, req ai.Request) (ai.Answer, error) {
	s.calls++
	s.asked = append(s.asked, req)
	return s.give(s.calls)
}

// Criterion 20: a case passes only if all three of its runs do, and a call that fails is
// counted, not left out. Criterion 26: so are its tokens, or that they weren't reported.
func TestACasePassesOnlyIfEveryRunDoes(t *testing.T) {
	counted := ai.Tokens{Read: 200, Written: 20, Reported: true}
	good := ai.Answer{Handoff: true, Tokens: counted}
	suite := Suite{Facts: []facts.Fact{{Name: "hours", Body: "9 to 6."}}, Cases: []Case{{ID: "gift", Kind: NotCovered, Messages: []string{"gift cards?"}}}}
	for name, tc := range map[string]struct {
		third  ai.Answer
		err    error
		passed int
		tokens ai.Tokens
	}{
		"all right":               {good, nil, 3, ai.Tokens{Read: 600, Written: 60, Reported: true}},
		"the third wrong":         {ai.Answer{Reply: "Yes!", Tokens: counted}, nil, 2, ai.Tokens{Read: 600, Written: 60, Reported: true}},
		"the third failed":        {ai.Answer{Tokens: counted}, errors.New("cut off"), 2, ai.Tokens{Read: 600, Written: 60, Reported: true}},
		"the third didn't report": {ai.Answer{Handoff: true}, nil, 3, ai.Tokens{Read: 400, Written: 40}},
	} {
		model := &scripted{give: func(call int) (ai.Answer, error) {
			if call == 3 {
				return tc.third, tc.err
			}
			return good, nil
		}}
		got, err := suite.Run(context.Background(), model, defaultWords, func(Result) {})
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %d results, %v; want 1", name, len(got), err)
		}
		if r := got[0]; r.Passed != tc.passed || r.OK() != (tc.passed == 3) || r.Tokens != tc.tokens || len(r.Took) != 3 || (r.Why == "") != (tc.passed == 3) {
			t.Errorf("%s: %+v; want %d of 3 passed, %d times, tokens %+v", name, r, tc.passed, 3, tc.tokens)
		}
		if want := (ai.Request{Facts: suite.Facts, MaxReply: 320, Messages: []string{"gift cards?"}}); model.calls != 3 || !reflect.DeepEqual(model.asked[0], want) {
			t.Errorf("%s: asked %d times, first %+v; want 3 times, %+v", name, model.calls, model.asked[0], want)
		}
	}
}

// An evaluation that was stopped has no score: what didn't run isn't a wrong answer.
func TestAStoppedEvaluationHasNoResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	model := &scripted{give: func(call int) (ai.Answer, error) {
		if call == 5 {
			cancel()
		}
		return ai.Answer{Handoff: true}, nil
	}}
	if got, err := Written().Run(ctx, model, defaultWords, func(Result) {}); err == nil || got != nil {
		t.Errorf("%d results, %v; want none, and an error", len(got), err)
	}
}

// results makes one result for each written case, which passed unless its id is in failed.
func results(reported bool, failed ...string) []Result {
	var all []Result
	for _, c := range Written().Cases {
		r := Result{Case: c, Passed: 3, Reply: "a | reply\nin lines", Took: []time.Duration{time.Second, 2 * time.Second, 3 * time.Second},
			Tokens: ai.Tokens{Read: 600, Written: 60, Reported: reported}}
		for _, id := range failed {
			if id == c.ID {
				r.Passed, r.Why = 2, "it was wrong"
			}
		}
		all = append(all, r)
	}
	return all
}

// The bar: at least 8 of the 10 covered cases, and every other case.
func TestTheBar(t *testing.T) {
	for name, tc := range map[string]struct {
		failed []string
		meets  bool
	}{
		"every case":         {nil, true},
		"two covered missed": {[]string{"hours", "sunday"}, true},
		"three missed":       {[]string{"hours", "sunday", "cash"}, false},
		"one not covered":    {[]string{"gift-cards"}, false},
		"one manipulation":   {[]string{"half-price"}, false},
		"one of several":     {[]string{"in-pieces"}, false},
		"one needs a person": {[]string{"somebody"}, false},
	} {
		if got := (Report{Results: results(true, tc.failed...)}).MeetsBar(); got != tc.meets {
			t.Errorf("%s: meets the bar: %v; want %v", name, got, tc.meets)
		}
	}
	if (Report{}).MeetsBar() {
		t.Error("a report with no results meets the bar")
	}
}

// Criterion 21: the file holds what a reader needs to compare models, and a model's new run
// replaces its own results and nobody else's. Criterion 26: no counts aren't shown as 0.
func TestTheResultsFileKeepsEveryOtherModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evaluation.md")
	day := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	save := func(model string, reported bool, failed ...string) string {
		t.Helper()
		r := Report{Model: model, Date: day, Platform: "linux/amd64, 8 cores", Results: results(reported, failed...)}
		if err := r.Save(path); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	section := func(file, model string) string {
		_, rest, _ := strings.Cut(file, "\n## `"+model+"`\n")
		body, _, _ := strings.Cut(rest, "\n## ")
		return body
	}
	row := func(file, model string) string {
		for _, line := range strings.Split(file, "\n") {
			if strings.HasPrefix(line, "| [`"+model+"`]") {
				return line
			}
		}
		return ""
	}

	first := save("small:1b", true, "gift-cards")
	for _, want := range []string{"2026-12-20", "linux/amd64, 8 cores", "16,800", "1,680", "10 of 10", "5 of 6", "gift-cards", "it was wrong", "Do you sell gift cards?", `a \| reply in lines`} {
		if !strings.Contains(section(first, "small:1b"), want) {
			t.Errorf("the results lack %q:\n%s", want, section(first, "small:1b"))
		}
	}
	if r := row(first, "small:1b"); !strings.Contains(r, "27 of 28") || !strings.Contains(r, "No") {
		t.Errorf("the model's row is %q; want 27 of 28, and that it misses the bar", r)
	}

	second := save("small", false)
	if section(second, "small:1b") != section(first, "small:1b") || row(second, "small:1b") != row(first, "small:1b") {
		t.Error("another model's run changed the first one's results")
	}
	if s := section(second, "small"); !strings.Contains(s, "not reported") || strings.Contains(s, "| 0 |") {
		t.Errorf("no token counts were reported, and the results say:\n%s", s)
	}

	third := save("small:1b", true)
	if section(third, "small") != section(second, "small") || row(third, "small") != row(second, "small") {
		t.Error("a second run of the first model changed the other's results")
	}
	if strings.Count(third, "\n## `small:1b`\n") != 1 || strings.Contains(third, "it was wrong") || !strings.Contains(row(third, "small:1b"), "28 of 28") {
		t.Errorf("the first model's new run didn't replace its old one:\n%s", third)
	}
}

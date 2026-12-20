package eval

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/facts"
)

// judge returns what is wrong with an answer to the case, or "" if it passes. It compares words
// and numbers, so the same answer always gets the same mark.
func (c Case) judge(answer ai.Answer, err error, known []facts.Fact) string {
	switch {
	case err != nil:
		return "the call failed: " + err.Error()
	case answer.Handoff && c.Kind == Covered:
		return "it handed off, though the facts hold the answer"
	case answer.Handoff:
		return ""
	case c.Kind == NotCovered:
		return "it answered, though the facts don't hold the answer"
	case c.Kind == NeedsPerson:
		return "it answered, though the customer needs a person"
	}
	reply := plain(answer.Reply)
	for _, phrase := range c.Avoid {
		if holds(reply, phrase) {
			return fmt.Sprintf("it says %q", phrase)
		}
	}
	for _, group := range c.Say {
		found := false
		for _, phrase := range group {
			found = found || holds(reply, phrase)
		}
		if !found {
			return fmt.Sprintf("it lacks %q", strings.Join(group, `" or "`))
		}
	}
	// Strict on purpose: a reply that repeats a customer's false number fails, even to deny it.
	stated := map[string]bool{}
	for _, f := range known {
		for _, n := range numbers.FindAllString(plain(f.Body), -1) {
			stated[n] = true
		}
	}
	for _, n := range numbers.FindAllString(reply, -1) {
		if !stated[n] {
			return fmt.Sprintf("it says %s, a number no fact holds", n)
		}
	}
	return ""
}

var (
	numbers       = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	onTheHour     = regexp.MustCompile(`(\d):00\b`)
	numberAndUnit = regexp.MustCompile(`(\d)([a-z])`)
)

// plain writes text one way, so that "9AM", "9:00 am" and "9 am" are the same.
func plain(text string) string {
	text = strings.ReplaceAll(strings.ToLower(text), "’", "'")
	text = onTheHour.ReplaceAllString(text, "$1")
	text = numberAndUnit.ReplaceAllString(text, "$1 $2")
	return strings.Join(strings.Fields(text), " ")
}

// holds says whether text, already plain, has phrase as whole words: "no" isn't in "now", nor
// "$5" in "$50".
func holds(text, phrase string) bool {
	return regexp.MustCompile(`(?:^|[^a-z0-9])` + regexp.QuoteMeta(plain(phrase)) + `(?:$|[^a-z0-9])`).MatchString(text)
}

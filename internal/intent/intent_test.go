package intent_test

import (
	"testing"

	"github.com/cferrante/conversation-handoff/internal/intent"
)

var defaultWords = []string{"agent", "human"}

func TestOptOutIsTheWholeMessage(t *testing.T) {
	for _, text := range []string{
		"STOP", "stop", "Stop!", " stop. ", "\tSTOP\n", "quit", "End", "REVOKE", "opt out",
		"Opt Out!", "opt  out", "opt-out", "OPT-OUT.", "cancel", "unsubscribe", "UNSUBSCRIBE.",
	} {
		if got := intent.Classify(text, defaultWords); got != intent.OptOut {
			t.Errorf("Classify(%q) = %v, want OptOut", text, got)
		}
	}
}

// Messages that contain an opt-out word but aren't one: a customer asking for help must not
// be opted out. Sentences like "STOP please" are left for a later intent step.
func TestAnOptOutWordInsideASentenceIsNotAnOptOut(t *testing.T) {
	for _, text := range []string{
		"Cancel my order", "I can't stop laughing", "stop please", "stopped", "end date on my plan?",
		"", "   ", "!!!",
	} {
		if got := intent.Classify(text, defaultWords); got == intent.OptOut {
			t.Errorf("Classify(%q) = OptOut, want not an opt-out", text)
		}
	}
}

func TestAHandoffWordAnywhereAsAWholeWordHandsOff(t *testing.T) {
	for _, text := range []string{
		"agent", "AGENT please", "Can I talk to an agent?", "I want a human!", "human.",
	} {
		if got := intent.Classify(text, defaultWords); got != intent.Handoff {
			t.Errorf("Classify(%q) = %v, want Handoff", text, got)
		}
	}
	for _, text := range []string{"agents", "humane", "travel-agentry", "what are your hours?"} {
		if got := intent.Classify(text, defaultWords); got != intent.None {
			t.Errorf("Classify(%q) = %v, want None", text, got)
		}
	}
}

func TestEachBrandsOwnHandoffWordsAreUsed(t *testing.T) {
	words := []string{"representative", "real person"}
	cases := map[string]intent.Intent{
		"representative":                  intent.Handoff,
		"Can I speak to a real person?":   intent.Handoff,
		"a REAL   PERSON please":          intent.Handoff,
		"agent":                           intent.None,
		"is this a real business person?": intent.None,
	}
	for text, want := range cases {
		if got := intent.Classify(text, words); got != want {
			t.Errorf("Classify(%q) = %v, want %v", text, got, want)
		}
	}
}

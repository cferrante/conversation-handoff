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

// A sentence that holds an opt-out word may be an opt-out or a request for help; the words
// can't tell which, so it is neither opted out nor answered by the AI. That holds even when
// it also asks for a person.
func TestAnOptOutWordInsideASentenceIsAPossibleOptOut(t *testing.T) {
	for _, text := range []string{
		"please stop texting me", "stop please", "Cancel my order", "I can't stop laughing",
		"end date on my plan?", "I want to opt out of this", "opt-out now", "STOP STOP",
		"stop this and get me an agent", "agent, cancel it",
	} {
		if got := intent.Classify(text, defaultWords); got != intent.PossibleOptOut {
			t.Errorf("Classify(%q) = %v, want PossibleOptOut", text, got)
		}
	}
}

// Run together, "opt out" and "stop all" are no longer whole opt-out words. They are near
// certain to be opt-outs, but aren't among the seven, so a person decides.
func TestAnOptOutRunTogetherIsAPossibleOptOut(t *testing.T) {
	for _, text := range []string{"OPTOUT", "StopAll", "stopall!", "please optout", "optout, agent"} {
		if got := intent.Classify(text, defaultWords); got != intent.PossibleOptOut {
			t.Errorf("Classify(%q) = %v, want PossibleOptOut", text, got)
		}
	}
}

func TestPartOfAnOptOutWordIsAnOrdinaryMessage(t *testing.T) {
	for _, text := range []string{
		"Are you open this weekend?", "I stopped by", "nonstop flights?", "cancellation policy?", "any optouts?",
		"can I opt for a window seat and walk out?", "", "   ", "!!!",
	} {
		if got := intent.Classify(text, defaultWords); got != intent.None {
			t.Errorf("Classify(%q) = %v, want None", text, got)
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

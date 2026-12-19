// Package intent labels each inbound message before any reply is written, so a request to
// stop or to reach a person is honoured before the AI can answer it.
package intent

import (
	"strings"
	"unicode"
)

// Intent is what a message asks for.
type Intent int

const (
	None           Intent = iota // an ordinary message
	OptOut                       // stop all messages from this brand
	PossibleOptOut               // holds an opt-out word, so it may be one; a person decides
	Handoff                      // talk to a person
)

func (i Intent) String() string {
	switch i {
	case OptOut:
		return "OptOut"
	case PossibleOptOut:
		return "PossibleOptOut"
	case Handoff:
		return "Handoff"
	}
	return "None"
}

// optOutWords are the seven words in the FCC's September 2026 order on revoking consent.
// They are fixed here, not stored per brand, so no brand can drop one.
var optOutWords = map[string]bool{
	"stop": true, "quit": true, "end": true, "revoke": true, "opt out": true, "cancel": true,
	"unsubscribe": true,
}

// runTogether are opt-outs written without their space. They aren't among the seven words, so
// they opt no one out by themselves: a person decides.
var runTogether = []string{"optout", "stopall"}

// Classify labels text. It is an opt-out when the whole message, ignoring case, spaces and
// punctuation, is one of the opt-out words ("opt-out" and "Opt Out!" both count): "Cancel my order" may be a
// request for help. A message that holds an opt-out word among others, or one run together
// ("optout"), is a possible opt-out, whatever else it asks for: an AI reply to someone who
// asked to stop is the worse mistake.
// Otherwise it is a handoff when one of the brand's handoff words or phrases appears in it as
// whole words.
func Classify(text string, handoffWords []string) Intent {
	words := split(text)
	if len(words) == 0 {
		return None
	}
	if optOutWords[strings.Join(words, " ")] {
		return OptOut
	}
	for phrase := range optOutWords {
		if contains(words, split(phrase)) {
			return PossibleOptOut
		}
	}
	for _, word := range runTogether {
		if contains(words, []string{word}) {
			return PossibleOptOut
		}
	}
	for _, phrase := range handoffWords {
		if p := split(phrase); len(p) > 0 && contains(words, p) {
			return Handoff
		}
	}
	return None
}

// split lowercases text and cuts it into words of letters and digits; everything else
// separates words.
func split(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func contains(words, phrase []string) bool {
	for i := 0; i+len(phrase) <= len(words); i++ {
		match := true
		for j := range phrase {
			if words[i+j] != phrase[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

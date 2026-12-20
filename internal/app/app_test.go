package app_test

import (
	"strings"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
)

// With no model chosen the stub answers, and says that it is one.
func TestWithNoModelTheStubAnswersAndSaysSo(t *testing.T) {
	replier, what, err := app.ChooseAI(config.Model{})
	if _, stub := replier.(ai.Stub); err != nil || !stub || !strings.Contains(what, "a stub, not a model") {
		t.Errorf("ChooseAI = %T, %q, %v; want the stub, described as one", replier, what, err)
	}
}

// The stub never stands in for a chosen model (decision 012).
func TestAChosenModelIsNeverReplacedByTheStub(t *testing.T) {
	replier, _, err := app.ChooseAI(config.Model{URL: "http://127.0.0.1:11434/v1", Name: "llama3.1"})
	if _, stub := replier.(ai.Stub); stub || err == nil {
		t.Errorf("ChooseAI = %T, %v; want an error, since no model can be used yet", replier, err)
	}
}

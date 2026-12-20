package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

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

// The stub never stands in for a chosen model (decision 012). What is said at start names the
// model and its address, and not the key.
func TestAChosenModelAnswersAndIsNamed(t *testing.T) {
	m := config.Model{URL: "http://127.0.0.1:11434/v1", Name: "llama3.1", APIKey: uuid.NewString()}
	replier, what, err := app.ChooseAI(m)
	c, ok := replier.(*ai.Client)
	if err != nil || !ok || c.URL != m.URL || c.Name != m.Name || c.APIKey != m.APIKey || c.Timeout != app.ModelLimit {
		t.Errorf("ChooseAI = %T, %v; want a client for the chosen model with the time limit %v", replier, err, app.ModelLimit)
	}
	if !strings.Contains(what, m.Name) || !strings.Contains(what, m.URL) || strings.Contains(what, m.APIKey) {
		t.Errorf("it is described as %q; want its name and address, without the key", strings.ReplaceAll(what, m.APIKey, "<key>"))
	}
}

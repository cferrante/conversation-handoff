package sample

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/apierror"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/conversation"
)

// Limits are how long the check waits for the model's first answer, which may include loading it,
// and for its second, which is what a customer would wait.
type Limits struct{ Load, Answer time.Duration }

// DefaultLimits allow 5 minutes to load, measured at 43 to 48 s for an 8.2 GB model, then the
// customer's limit.
var DefaultLimits = Limits{Load: 5 * time.Minute, Answer: app.ModelLimit}

// CheckModel asks the chosen model the sample's first question twice, so a model that can't be
// used is found before any service starts, and one that can is loaded by the time it is needed.
// The first answer may include loading the model; the second is timed as a customer's question
// is. The error says what to do. With no model chosen there is nothing to check.
func CheckModel(ctx context.Context, m config.Model) error {
	return CheckModelWithin(ctx, m, DefaultLimits)
}

// CheckModelWithin is CheckModel with other limits.
func CheckModelWithin(ctx context.Context, m config.Model, l Limits) error {
	if !m.IsSet() {
		return nil
	}
	ask := func(limit time.Duration) error {
		c := &ai.Client{URL: m.URL, Name: m.Name, APIKey: m.APIKey, Timeout: limit}
		_, err := c.Reply(ctx, ai.Request{Facts: brandFacts, MaxReply: conversation.MaxReply, Messages: []string{firstQuestion}})
		return err
	}
	if err := ask(l.Load); err != nil {
		return explain(m, err, fmt.Sprintf("didn't load and answer within %v; check that it fits in the memory free (ollama ps shows what is loaded)", l.Load))
	}
	if err := ask(l.Answer); err != nil {
		return explain(m, err, fmt.Sprintf("took longer than %v to answer once loaded, which is all a customer's question gets; choose a smaller or faster one", l.Answer))
	}
	return nil
}

// explain says what to do about err, a failed question to m; tooSlow is what to say if it timed
// out.
func explain(m config.Model, err error, tooSlow string) error {
	var answered *apierror.AnswerError
	var unanswered *apierror.NoAnswerError
	var timeout interface{ Timeout() bool }
	switch {
	case errors.As(err, &answered) && answered.Status == http.StatusNotFound:
		return fmt.Errorf("the model %s isn't at %s. With Ollama, download it: ollama pull %s. If it is there, check MODEL_URL, which usually ends in /v1", m.Name, m.URL, m.Name)
	case errors.As(err, &answered) && (answered.Status == http.StatusUnauthorized || answered.Status == http.StatusForbidden):
		return fmt.Errorf("%s refused the key, or the lack of one (%d); check MODEL_API_KEY", m.URL, answered.Status)
	case errors.As(err, &timeout) && timeout.Timeout():
		return fmt.Errorf("the model %s %s", m.Name, tooSlow)
	case errors.As(err, &unanswered):
		return fmt.Errorf("nothing answers at %s (%w). Start the model's server, with Ollama: ollama serve", m.URL, err)
	case errors.As(err, &answered):
		return fmt.Errorf("the model %s failed: %w", m.Name, err)
	}
	return fmt.Errorf("the model %s can't be used for the sample: %w. Try another model", m.Name, err)
}

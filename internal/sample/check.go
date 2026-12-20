package sample

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/apierror"
	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/conversation"
)

// CheckModel asks the chosen model the sample's first question, so a model that can't be used is
// found before any service starts, and one that can is loaded by the time it is needed. The
// error says what to do. With no model chosen there is nothing to check.
func CheckModel(ctx context.Context, m config.Model) error {
	if !m.IsSet() {
		return nil
	}
	replier, _, err := app.ChooseAI(m)
	if err != nil {
		return err
	}
	_, err = replier.Reply(ctx, ai.Request{Facts: brandFacts, MaxReply: conversation.MaxReply, Messages: []string{firstQuestion}})
	var answered *apierror.AnswerError
	var unanswered *apierror.NoAnswerError
	var timeout interface{ Timeout() bool }
	switch {
	case err == nil:
		return nil
	case errors.As(err, &answered) && answered.Status == http.StatusNotFound:
		return fmt.Errorf("the model %s isn't at %s. With Ollama, download it: ollama pull %s. If it is there, check MODEL_URL, which usually ends in /v1", m.Name, m.URL, m.Name)
	case errors.As(err, &answered) && (answered.Status == http.StatusUnauthorized || answered.Status == http.StatusForbidden):
		return fmt.Errorf("%s refused the key, or the lack of one (%d); check MODEL_API_KEY", m.URL, answered.Status)
	case errors.As(err, &timeout) && timeout.Timeout():
		return fmt.Errorf("the model %s didn't answer within %v, which is all a customer's question gets; choose a smaller or faster one", m.Name, app.ModelLimit)
	case errors.As(err, &unanswered):
		return fmt.Errorf("nothing answers at %s (%w). Start the model's server, with Ollama: ollama serve", m.URL, err)
	case errors.As(err, &answered):
		return fmt.Errorf("the model %s failed: %w", m.Name, err)
	}
	return fmt.Errorf("the model %s can't be used for the sample: %w. Try another model", m.Name, err)
}

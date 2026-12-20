// Package provider sends text messages through the SMS provider.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/cferrante/conversation-handoff/internal/apierror"
)

// Message is one outbound text. Key is the idempotency key: the provider sends a message
// with a key it has already seen no more than once.
type Message struct {
	Key  string `json:"-"`
	From string `json:"from"`
	To   string `json:"to"`
	Body string `json:"body"`
}

// Client sends messages.
type Client interface {
	Send(ctx context.Context, m Message) error
}

// maxAnswer is how many bytes of a refusal are read: more than the 500 characters a handoff
// keeps, at up to four bytes each.
const maxAnswer = 4096

// op names a send in its errors.
const op = "provider: send"

// Timeout is how long the provider has to answer a send.
const Timeout = 10 * time.Second

// IdempotencyHeader carries the message's key.
const IdempotencyHeader = "Idempotency-Key"

// HTTPClient sends through the provider's HTTP API: POST {BaseURL}/messages.
type HTTPClient struct {
	BaseURL string
	HTTP    *http.Client // nil means a client with the time limit Timeout
}

func (c *HTTPClient) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(IdempotencyHeader, m.Key)
	hc := http.Client{Timeout: Timeout}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	// A redirect isn't followed: that would fetch another page instead of sending the message,
	// and take its 200 for the provider's confirmation.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return apierror.NoAnswer(op, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		return &apierror.AnswerError{Op: op, Status: resp.StatusCode, Answer: string(bytes.TrimSpace(msg))}
	}
	return nil
}

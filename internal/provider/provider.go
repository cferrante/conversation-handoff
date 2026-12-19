// Package provider sends text messages through the SMS provider.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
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

// AnswerError is an answer other than 2xx. Its text, which is what a log gets, holds only the
// status code: the answer itself can repeat the customer's message, so it is kept apart, for
// the person who takes the conversation over.
type AnswerError struct {
	Status int
	Answer string
}

func (e *AnswerError) Error() string {
	return fmt.Sprintf("provider: send: answered %d %s", e.Status, http.StatusText(e.Status))
}

// Detail is what the provider answered. It must not be logged.
func (e *AnswerError) Detail() string { return e.Answer }

// IdempotencyHeader carries the message's key.
const IdempotencyHeader = "Idempotency-Key"

// HTTPClient sends through the provider's HTTP API: POST {BaseURL}/messages.
type HTTPClient struct {
	BaseURL string
	HTTP    *http.Client // nil means a client with a 10-second timeout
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
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("provider: send: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &AnswerError{Status: resp.StatusCode, Answer: string(bytes.TrimSpace(msg))}
	}
	return nil
}

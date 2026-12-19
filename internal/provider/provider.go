// Package provider sends text messages through the SMS provider.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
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

// NoAnswerError is a send that got no answer, or one that isn't readable HTTP. Go's own error
// can quote what the provider sent, so, as in AnswerError, only its Detail holds it.
type NoAnswerError struct {
	reason string
	err    error
}

func (e *NoAnswerError) Error() string { return "provider: send: " + e.reason }
func (e *NoAnswerError) Unwrap() error { return e.err }

// Detail is the whole error. It must not be logged.
func (e *NoAnswerError) Detail() string { return e.err.Error() }

func noAnswer(err error) error {
	var timeout interface{ Timeout() bool }
	var network *net.OpError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return &NoAnswerError{"no answer in time", err}
	case errors.As(err, &network): // refused, reset, unreachable: it quotes only an address
		return &NoAnswerError{network.Error(), err}
	}
	return &NoAnswerError{"the answer couldn't be read", err}
}

// maxAnswer is how many bytes of a refusal are read: more than the 500 characters a handoff
// keeps, at up to four bytes each.
const maxAnswer = 4096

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
	hc := http.Client{Timeout: 10 * time.Second}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	// A redirect isn't followed: that would fetch another page instead of sending the message,
	// and take its 200 for the provider's confirmation.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return noAnswer(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		return &AnswerError{Status: resp.StatusCode, Answer: string(bytes.TrimSpace(msg))}
	}
	return nil
}

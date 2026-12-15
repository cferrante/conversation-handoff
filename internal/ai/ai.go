// Package ai writes the AI's replies. The model sits behind an interface, so a hosted model
// replaces the stub without changing its callers.
package ai

import "context"

// Request is what the AI is asked to answer.
type Request struct {
	Text string // the customer's message
}

// Replier writes a reply to one customer message.
type Replier interface {
	Reply(ctx context.Context, req Request) (string, error)
}

// Stub answers every message with the same reply: no model, no cost, and a result tests can
// predict.
type Stub struct{}

// StubReply is the text the stub always returns.
const StubReply = "Thanks for your message. This is the automated assistant; a person can help if you reply AGENT."

func (Stub) Reply(context.Context, Request) (string, error) { return StubReply, nil }

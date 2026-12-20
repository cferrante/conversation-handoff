// Package ai answers customers' messages from a brand's facts. The model sits behind an
// interface, so a real one replaces the stub without changing its callers.
package ai

import (
	"context"

	"github.com/cferrante/conversation-handoff/internal/facts"
)

// Request is everything the AI is given. It holds no id and no phone number, so nothing that
// says who the customer is reaches a model, apart from what they wrote.
type Request struct {
	Facts       []facts.Fact // the brand's facts, all the AI may answer from
	HandoffWord string       // what the customer can text to reach a person; empty if the brand has none
	Messages    []string     // the customer's messages to answer, the oldest first
}

// Answer is what the AI decided: a reply to send, or that a person should have the conversation.
type Answer struct {
	Reply   string
	Handoff bool // a person should answer; Reply is then not for the customer
}

// Replier answers one request.
type Replier interface {
	Reply(ctx context.Context, req Request) (Answer, error)
}

// Stub answers every message with the same reply: no model, no cost, and a result tests can
// predict.
type Stub struct{}

// StubReply is the text the stub always returns.
const StubReply = "Thanks for your message. This is the automated assistant; a person can help if you reply AGENT."

func (Stub) Reply(context.Context, Request) (Answer, error) { return Answer{Reply: StubReply}, nil }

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
	Facts    []facts.Fact // the brand's facts, all the AI may answer from
	MaxReply int          // the most characters a reply may have
	Messages []string     // the customer's messages to answer, the oldest first
}

// Answer is what the AI decided: a reply to send, or that a person should have the conversation.
type Answer struct {
	Reply         string
	Handoff       bool     // a person should answer; Reply is then not for the customer
	SaysAutomated bool     // the reply itself says that no person wrote it
	Facts         []string // the names of the facts a model's reply is drawn from

	// Model and Tokens are set even when the call fails: it was still made, and maybe paid for.
	Model  string // the model that was asked, empty if none was
	Tokens Tokens
}

// Tokens is what a call to a model read and wrote, as its API counted them.
type Tokens struct {
	Read, Written int
	Reported      bool // false if the API gave no counts, which isn't the same as 0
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

func (Stub) Reply(context.Context, Request) (Answer, error) {
	return Answer{Reply: StubReply, SaysAutomated: true}, nil
}

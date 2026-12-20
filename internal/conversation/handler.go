// Package conversation decides what happens to each inbound message.
package conversation

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/facts"
	"github.com/cferrante/conversation-handoff/internal/handoff"
	"github.com/cferrante/conversation-handoff/internal/intent"
	"github.com/cferrante/conversation-handoff/internal/queue"
)

// Reply is a message to send to the customer.
type Reply struct {
	ConversationID uuid.UUID
	ReplyTo        uuid.UUID // the inbound message; one reply per inbound message
	From, To       string
	Body           string
	Version        int64 // the conversation's version when the reply was decided
}

// Sender sends replies.
type Sender interface {
	Send(ctx context.Context, r Reply) error
}

// Handler handles one inbound message, with its conversation locked by the worker. The
// intent check runs first, so a request to stop or to reach a person is honoured before the
// AI can answer it. Only one party may reply in each state: the AI only in state ai.
type Handler struct {
	DB     *pgxpool.Pool
	AI     ai.Replier
	Sender Sender
}

func (h *Handler) Handle(ctx context.Context, job queue.Job) error {
	var (
		body, to, customer, state string
		version                   int64
		brand                     uuid.UUID
		words                     []string
		optedOut                  bool
		recorded                  *string
		handedOff                 bool
	)
	err := h.DB.QueryRow(ctx, `
		select m.body, m.to_number, c.customer_number, c.state, c.version, c.brand_id, b.handoff_words,
		       exists (select 1 from opt_outs o where o.brand_id = c.brand_id and o.customer_number = c.customer_number),
		       (select r.body from outbound_messages r where r.reply_to = m.id),
		       exists (select 1 from handoffs h where h.message_id = m.id)
		from messages m
		join conversations c on c.id = m.conversation_id
		join brands b on b.id = c.brand_id
		where m.id = $1`, job.MessageID).Scan(&body, &to, &customer, &state, &version, &brand, &words, &optedOut, &recorded, &handedOff)
	if err != nil {
		return fmt.Errorf("conversation: read message %v: %w", job.MessageID, err)
	}

	// This message already sent the conversation to a person, so there is nothing left to do,
	// even if the conversation has gone back to the AI since.
	if handedOff {
		return nil
	}

	switch intent.Classify(body, words) {
	case intent.OptOut:
		// Covers every number the brand sends from, for this customer number.
		_, err := h.DB.Exec(ctx, `insert into opt_outs (tenant_id, brand_id, customer_number)
			select tenant_id, brand_id, customer_number from conversations where id = $1
			on conflict do nothing`, job.ConversationID)
		return err
	case intent.PossibleOptOut:
		// The webhook holds these when it saves them, so this is only for a message saved
		// before it did.
		return handoff.Save(ctx, h.DB, job.MessageID, handoff.PossibleOptOut)
	case intent.Handoff:
		return handoff.Save(ctx, h.DB, job.MessageID, handoff.Asked)
	}

	if state != "ai" || optedOut {
		return nil
	}
	// A reply already recorded for this message is passed on as it is: the job is running
	// again, after a failed send or a lease that ran out, and the AI isn't asked twice. The
	// sender sends it only if the provider hasn't confirmed it.
	var text string
	if recorded != nil {
		text = *recorded
	} else {
		answer, err := h.ask(ctx, brand, words, body)
		if err != nil {
			return err
		}
		if answer.Handoff {
			return handoff.Save(ctx, h.DB, job.MessageID, handoff.NoAnswer)
		}
		text = answer.Reply
	}
	return h.Sender.Send(ctx, Reply{
		ConversationID: job.ConversationID, ReplyTo: job.MessageID,
		From: to, To: customer, Body: text, Version: version,
	})
}

// ask gives the AI the message with everything it may answer from: the brand's own facts.
func (h *Handler) ask(ctx context.Context, brand uuid.UUID, handoffWords []string, body string) (ai.Answer, error) {
	known, err := facts.ForBrand(ctx, h.DB, brand)
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: %w", err)
	}
	req := ai.Request{Facts: known, Messages: []string{body}}
	if len(handoffWords) > 0 {
		req.HandoffWord = handoffWords[0]
	}
	answer, err := h.AI.Reply(ctx, req)
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: AI reply: %w", err)
	}
	return answer, nil
}

// GiveUp hands a message that failed too many times to a person, with the last failure. What
// another system answered is added here and nowhere else, since it can repeat the customer's
// text and must stay out of the logs.
func (h *Handler) GiveUp(ctx context.Context, job queue.Job, cause error) error {
	text := cause.Error()
	var answered interface{ Detail() string }
	if errors.As(cause, &answered) {
		text += ": " + answered.Detail()
	}
	return handoff.SaveFailed(ctx, h.DB, job.MessageID, text)
}

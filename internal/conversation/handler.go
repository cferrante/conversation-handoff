// Package conversation decides what happens to each inbound message.
package conversation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
		handedOff, newer          bool
	)
	err := h.DB.QueryRow(ctx, `
		select m.body, m.to_number, c.customer_number, c.state, c.version, c.brand_id, b.handoff_words,
		       exists (select 1 from opt_outs o where o.brand_id = c.brand_id and o.customer_number = c.customer_number),
		       (select r.body from outbound_messages r where r.reply_to = m.id),
		       exists (select 1 from handoffs h where h.message_id = m.id),
		       exists (select 1 from jobs j join jobs n on n.conversation_id = j.conversation_id and n.seq > j.seq
		               where j.message_id = m.id and n.status = 'pending')
		from messages m
		join conversations c on c.id = m.conversation_id
		join brands b on b.id = c.brand_id
		where m.id = $1`, job.MessageID).Scan(&body, &to, &customer, &state, &version, &brand, &words, &optedOut, &recorded, &handedOff, &newer)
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
	} else if newer {
		// The customer has written again, and may have changed what they want. The newest message's
		// turn answers them all (decision 014).
		return nil
	} else {
		answer, err := h.ask(ctx, job.MessageID, brand)
		if err != nil {
			return err
		}
		if answer.Handoff {
			return handoff.Save(ctx, h.DB, job.MessageID, handoff.NoAnswer)
		}
		text = answer.Reply
		if !answer.SaysAutomated {
			text += "\n" + notice(words)
		}
	}
	return h.Sender.Send(ctx, Reply{
		ConversationID: job.ConversationID, ReplyTo: job.MessageID,
		From: to, To: customer, Body: text, Version: version,
	})
}

// MaxReply is how many characters an AI's reply may have, the notice aside. It and the notice
// suit text messages, and are here so that no model client depends on how a reply travels.
const MaxReply = 320

// notice says that no person wrote the reply, and how to reach one if the brand has a word for it.
func notice(handoffWords []string) string {
	if len(handoffWords) == 0 {
		return "Helpful bot."
	}
	return "Helpful bot. Need a human? Text " + strings.ToUpper(handoffWords[0]) + "."
}

// unansweredSQL gives the customer's messages up to and including message $1, without those
// that were dealt with: the last one that got a reply or went to a person, and all before it.
const unansweredSQL = `
select m.body from jobs mine
join jobs j on j.conversation_id = mine.conversation_id and j.seq <= mine.seq
join messages m on m.id = j.message_id
where mine.message_id = $1 and j.seq > coalesce((
    select max(d.seq) from jobs d
    where d.conversation_id = mine.conversation_id and d.seq < mine.seq
      and (exists (select 1 from outbound_messages o where o.reply_to = d.message_id)
        or exists (select 1 from handoffs h where h.message_id = d.message_id))), 0)
order by j.seq`

// ask gives the AI every unanswered message up to this one, with everything it may answer
// from: the brand's own facts.
func (h *Handler) ask(ctx context.Context, message, brand uuid.UUID) (ai.Answer, error) {
	rows, err := h.DB.Query(ctx, unansweredSQL, message)
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: read unanswered messages: %w", err)
	}
	unanswered, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: read unanswered messages: %w", err)
	}
	known, err := facts.ForBrand(ctx, h.DB, brand)
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: %w", err)
	}
	req := ai.Request{Facts: known, MaxReply: MaxReply, Messages: unanswered}
	start := time.Now()
	answer, err := h.AI.Reply(ctx, req)
	if answer.Model != "" {
		logCall(message, answer, err, time.Since(start))
	}
	if err != nil {
		return ai.Answer{}, fmt.Errorf("conversation: AI reply: %w", err)
	}
	return answer, nil
}

// logCall logs one call to a model: what it cost and how it ended, never what was said. The
// reason for a failure is in the log line of the try.
func logCall(message uuid.UUID, a ai.Answer, err error, took time.Duration) {
	outcome := "answer"
	switch {
	case err != nil:
		outcome = "failed"
	case a.Handoff:
		outcome = "handoff"
	}
	var read, written any = "not reported", "not reported"
	if a.Tokens.Reported {
		read, written = a.Tokens.Read, a.Tokens.Written
	}
	slog.Info("conversation: asked the model", "message", message, "model", a.Model, "outcome", outcome,
		"took", took.Round(time.Millisecond), "tokens_read", read, "tokens_written", written, "facts", a.Facts)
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

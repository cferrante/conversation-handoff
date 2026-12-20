// Package sender is the only way a reply leaves the system.
package sender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/provider"
)

// Sender sends a reply only if, just before sending, the conversation is still in state ai
// at the version the reply was decided on, the customer hasn't opted out of the brand, and no
// newer message of theirs waits: that one's turn answers both (decision 014). A reply already
// recorded isn't held back for a newer message, since the provider may have it.
// Each reply is recorded before the provider is called, keyed by the inbound message it
// answers, so a redelivered job never sends a second reply.
type Sender struct {
	DB       *pgxpool.Pool
	Provider provider.Client
}

var _ conversation.Sender = (*Sender)(nil)

var errDropped = errors.New("reply dropped")

func (s *Sender) Send(ctx context.Context, r conversation.Reply) error {
	var sent bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// The conversation row is locked until this transaction ends, so a handoff or an
		// opt-out can't land between the check and the record.
		var state string
		var version int64
		var tenant, brand uuid.UUID
		var optedOut, newer bool
		err := tx.QueryRow(ctx, `
			select state, version, tenant_id, brand_id
			from conversations where id = $1 for update`, r.ConversationID).Scan(&state, &version, &tenant, &brand)
		if err != nil {
			return fmt.Errorf("sender: read conversation: %w", err)
		}
		// Asked in its own statement, once the row is locked. A statement sees other tables as they
		// were when it began, so one that also waited for the lock would miss an opt-out or a
		// message saved during the wait.
		err = tx.QueryRow(ctx, `
			select exists (select 1 from opt_outs o join conversations c
			           on o.brand_id = c.brand_id and o.customer_number = c.customer_number where c.id = $1),
			       not exists (select 1 from outbound_messages where reply_to = $2)
			       and exists (select 1 from jobs j join jobs n on n.conversation_id = j.conversation_id and n.seq > j.seq
			           where j.message_id = $2 and n.status = 'pending')`, r.ConversationID, r.ReplyTo).Scan(&optedOut, &newer)
		if err != nil {
			return fmt.Errorf("sender: read opt-outs and newer messages: %w", err)
		}
		switch {
		case optedOut:
			slog.Info("sender: reply dropped, customer opted out", "conversation", r.ConversationID, "reply_to", r.ReplyTo)
			return errDropped
		case state != "ai" || version != r.Version:
			slog.Info("sender: reply dropped, conversation moved on", "conversation", r.ConversationID,
				"reply_to", r.ReplyTo, "state", state, "version", version, "decided_at_version", r.Version)
			return errDropped
		case newer:
			slog.Info("sender: reply dropped, a newer message waits", "conversation", r.ConversationID, "reply_to", r.ReplyTo)
			return errDropped
		}
		if _, err := tx.Exec(ctx, `insert into outbound_messages
			(id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body)
			values ($1, $2, $3, $4, $5, $6, $7, $8) on conflict (reply_to) do nothing`,
			uuid.Must(uuid.NewV7()), tenant, brand, r.ConversationID, r.ReplyTo, r.From, r.To, r.Body); err != nil {
			return fmt.Errorf("sender: record reply: %w", err)
		}
		return tx.QueryRow(ctx, "select sent_at is not null from outbound_messages where reply_to = $1", r.ReplyTo).Scan(&sent)
	})
	if errors.Is(err, errDropped) {
		return nil
	}
	if err != nil || sent {
		return err
	}

	// The recorded text is sent, so a retry sends exactly what was first decided.
	var m provider.Message
	if err := s.DB.QueryRow(ctx, "select from_number, to_number, body from outbound_messages where reply_to = $1",
		r.ReplyTo).Scan(&m.From, &m.To, &m.Body); err != nil {
		return fmt.Errorf("sender: read recorded reply: %w", err)
	}
	m.Key = r.ReplyTo.String()
	if err := s.Provider.Send(ctx, m); err != nil {
		// Returned, so the job isn't marked done and the send is tried again.
		return err
	}
	_, err = s.DB.Exec(ctx, "update outbound_messages set sent_at = now() where reply_to = $1", r.ReplyTo)
	return err
}

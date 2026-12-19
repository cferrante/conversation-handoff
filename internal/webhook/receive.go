package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/handoff"
	"github.com/cferrante/conversation-handoff/internal/intent"
)

// Inbound is the message the provider posts.
type Inbound struct {
	ProviderMessageID string `json:"provider_message_id"`
	From              string `json:"from"`
	To                string `json:"to"`
	Body              string `json:"body"`
}

// Receiver saves each inbound message and its job in one transaction, and answers 200 only
// after that transaction commits: save first, answer second, so a message the provider was
// told is received can't be lost. A message whose provider id is already stored is answered
// 200 and saved nothing, so a retried webhook is harmless.
type Receiver struct {
	DB *pgxpool.Pool
}

// e164 is the format a customer's number must have; the database checks the same. A brand's
// number isn't checked, since it may be a short code.
var e164 = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

var errUnknownNumber = errors.New("no brand sends from this number")

func (rc *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in Inbound
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "body is not a JSON message", http.StatusBadRequest)
		return
	}
	if in.ProviderMessageID == "" || in.From == "" || in.To == "" {
		http.Error(w, "provider_message_id, from and to are required", http.StatusBadRequest)
		return
	}
	// Postgres can't store a zero byte in text, so saving one fails however often it is
	// retried. In the message it is replaced; in an id or a number that could make two values
	// the same, so it is refused.
	if strings.Contains(in.ProviderMessageID+in.To, "\x00") {
		http.Error(w, "provider_message_id and to can't hold a zero byte", http.StatusBadRequest)
		return
	}
	in.Body = strings.ReplaceAll(in.Body, "\x00", "\uFFFD")
	if !e164.MatchString(in.From) {
		slog.Warn("webhook: refused, the sender's number isn't in E.164 format", "provider_message_id", in.ProviderMessageID)
		http.Error(w, "from is not a phone number in E.164 format, such as +15550100", http.StatusUnprocessableEntity)
		return
	}

	err := pgx.BeginFunc(r.Context(), rc.DB, func(tx pgx.Tx) error { return save(r.Context(), tx, in) })
	switch {
	case errors.Is(err, errUnknownNumber):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case err != nil:
		// The provider retries on 5xx, so nothing is lost: it will post this message again.
		slog.Error("webhook: save failed", "provider_message_id", in.ProviderMessageID, "err", err)
		http.Error(w, "message not saved; retry", http.StatusServiceUnavailable)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func save(ctx context.Context, tx pgx.Tx, in Inbound) error {
	var tenant, brand uuid.UUID
	err := tx.QueryRow(ctx, "select tenant_id, brand_id from brand_numbers where number = $1", in.To).Scan(&tenant, &brand)
	if errors.Is(err, pgx.ErrNoRows) {
		return errUnknownNumber
	}
	if err != nil {
		return err
	}

	// One conversation per brand and customer: made on the first message, found after. The
	// no-op update locks its row until this save commits, so a second save of the same
	// conversation waits: its job is numbered after this one's and commits after it, and the
	// queue never sees a later job while an earlier one is uncommitted.
	var conv uuid.UUID
	if err := tx.QueryRow(ctx, `insert into conversations (id, tenant_id, brand_id, customer_number)
		values ($1, $2, $3, $4)
		on conflict (brand_id, customer_number) do update set customer_number = excluded.customer_number
		returning id`,
		uuid.Must(uuid.NewV7()), tenant, brand, in.From).Scan(&conv); err != nil {
		return err
	}

	// A repeated provider id inserts nothing, and then no job is added either.
	msg := uuid.Must(uuid.NewV7())
	tag, err := tx.Exec(ctx, `insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, $6, $7) on conflict (provider_message_id) do nothing`,
		msg, tenant, brand, conv, in.ProviderMessageID, in.To, in.Body)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	// An opt-out takes effect when it is received: recorded here, before the "OK", the
	// sender's last check sees it for every reply not yet sent, including replies to
	// messages queued ahead of it (decision 005). A possible opt-out is held for a person
	// here for the same reason (decision 008). A request for a person stays in order with the
	// other messages, in the worker, so the brand's handoff words aren't needed here.
	switch intent.Classify(in.Body, nil) {
	case intent.OptOut:
		if _, err := tx.Exec(ctx, `insert into opt_outs (tenant_id, brand_id, customer_number)
			values ($1, $2, $3) on conflict do nothing`, tenant, brand, in.From); err != nil {
			return err
		}
	case intent.PossibleOptOut:
		if err := handoff.Save(ctx, tx, msg, handoff.PossibleOptOut); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `insert into jobs (id, tenant_id, brand_id, conversation_id, message_id)
		values ($1, $2, $3, $4, $5)`, uuid.Must(uuid.NewV7()), tenant, brand, conv, msg)
	return err
}

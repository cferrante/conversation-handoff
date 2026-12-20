// Package waiting lists the conversations that wait for a person, with every reason.
package waiting

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// reasons are the words shown for each reason kept in handoffs.
var reasons = map[string]string{
	"asked":            "asked for a person",
	"possible_opt_out": "may be an opt-out",
	"failed":           "kept failing",
	"no_answer":        "the AI had no answer for it",
}

// listSQL gives one row per reason, and one without a reason for a conversation that has none.
// waiting_since is empty for one that was waiting before times were kept. unconfirmed is a reply
// that was recorded, so the provider may have been asked to send it, and never confirmed.
// opted_out is read as the list is made, so it doesn't matter when the customer opted out.
const listSQL = `
select c.id, c.customer_number, b.name, c.waiting_since, h.reason, h.created_at, m.body, h.error,
       exists (select 1 from outbound_messages o where o.reply_to = h.message_id and o.sent_at is null) as unconfirmed,
       exists (select 1 from opt_outs x where x.brand_id = c.brand_id and x.customer_number = c.customer_number) as opted_out
from conversations c
join brands b on b.id = c.brand_id
left join handoffs h on h.conversation_id = c.id
left join messages m on m.id = h.message_id
where c.state = 'waiting'
order by c.waiting_since nulls first, c.id, h.created_at, h.id`

// minute is how a time is shown.
const minute = "2006-01-02 15:04"

type row struct {
	Conversation    uuid.UUID
	Customer, Brand string
	Since           *time.Time
	Reason          *string
	At              *time.Time
	Message, Error  *string
	Unconfirmed     bool
	OptedOut        bool
}

// Print writes every conversation in state waiting to out, the longest wait first. It only
// reads. A customer's text and an error are quoted, with control characters escaped, so they
// can't change the terminal or pass for another entry.
func Print(ctx context.Context, db *pgxpool.Pool, out io.Writer) error {
	found, err := db.Query(ctx, listSQL)
	if err != nil {
		return explain(err)
	}
	rows, err := pgx.CollectRows(found, pgx.RowToStructByPos[row])
	if err != nil {
		return explain(err)
	}

	var list strings.Builder
	var last uuid.UUID
	n := 0
	for _, r := range rows {
		if r.Conversation != last {
			n++
			last = r.Conversation
			since := "since before times were kept"
			if r.Since != nil {
				since = "since " + r.Since.Local().Format(minute)
			}
			fmt.Fprintf(&list, "%d. %s, %s, waiting %s\n", n, r.Customer, r.Brand, since)
			if r.OptedOut {
				list.WriteString("   opted out: don't text them\n")
			}
		}
		if r.Reason == nil {
			list.WriteString("   no reason was recorded\n")
			continue
		}
		at := r.At.Local().Format(minute)
		fmt.Fprintf(&list, "   %s  %s: %q\n", at, reasons[*r.Reason], *r.Message)
		indent := strings.Repeat(" ", len(at)+5)
		if r.Error != nil {
			fmt.Fprintf(&list, "%serror: %q\n", indent, *r.Error)
		}
		if r.Unconfirmed {
			fmt.Fprintf(&list, "%sa reply was tried but never confirmed, so the customer may have received it\n", indent)
		}
	}

	switch n {
	case 0:
		_, err = fmt.Fprintln(out, "No conversation waits for a person.")
	case 1:
		_, err = fmt.Fprintf(out, "1 conversation waits for a person.\n\n%s", list.String())
	default:
		_, err = fmt.Fprintf(out, "%d conversations wait for a person, the longest wait first.\n\n%s", n, list.String())
	}
	return err
}

// explain adds the fix to the two errors a database that isn't ready gives: it doesn't exist,
// or it lacks a table because it hasn't been upgraded.
func explain(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "3D000":
			return fmt.Errorf("the database doesn't exist yet; make run creates it: %w", err)
		case "42P01":
			return fmt.Errorf("the database isn't at this version; make run, or starting the API, upgrades it: %w", err)
		}
	}
	return err
}

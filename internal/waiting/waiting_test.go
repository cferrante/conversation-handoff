package waiting_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/handoff"
	"github.com/cferrante/conversation-handoff/internal/testdb"
	"github.com/cferrante/conversation-handoff/internal/waiting"
)

type fixture struct {
	t             *testing.T
	db            *pgxpool.Pool
	tenant, brand uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, db: testdb.Migrated(t), tenant: uuid.Must(uuid.NewV7()), brand: uuid.Must(uuid.NewV7())}
	f.exec("insert into tenants (id, name) values ($1, 't')", f.tenant)
	f.exec("insert into brands (id, tenant_id, name) values ($1, $2, 'Sample Brand')", f.brand, f.tenant)
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fixture) conversation(number, state string) uuid.UUID {
	f.t.Helper()
	id := uuid.Must(uuid.NewV7())
	f.exec("insert into conversations (id, tenant_id, brand_id, customer_number, state) values ($1, $2, $3, $4, $5)",
		id, f.tenant, f.brand, number, state)
	return id
}

// handoff stores a message that sent conv to a person at the given time; errText is empty
// unless it failed.
func (f *fixture) handoff(conv uuid.UUID, reason, text, errText string, at time.Time) uuid.UUID {
	f.t.Helper()
	msg := uuid.Must(uuid.NewV7())
	f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, '+15550199', $6)`, msg, f.tenant, f.brand, conv, msg.String(), text)
	f.exec(`insert into handoffs (id, tenant_id, brand_id, conversation_id, message_id, reason, error, created_at)
		values ($1, $2, $3, $4, $5, $6, nullif($7, ''), $8)`,
		uuid.Must(uuid.NewV7()), f.tenant, f.brand, conv, msg, reason, errText, at)
	f.exec("update conversations set waiting_since = least(waiting_since, $2) where id = $1", conv, at)
	return msg
}

func (f *fixture) print() string {
	f.t.Helper()
	var out strings.Builder
	if err := waiting.Print(context.Background(), f.db, &out); err != nil {
		f.t.Fatal(err)
	}
	return out.String()
}

// Everyone who waits is listed, the longest wait first, with every reason in the order it
// came. A conversation from before reasons were kept comes first and says so; one that is back
// with the AI isn't listed.
func TestEveryWaitingConversationIsListedWithItsReasons(t *testing.T) {
	f := newFixture(t)
	nine := time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)
	later := f.conversation("+15550103", "waiting")
	f.handoff(later, "possible_opt_out", "please stop texting me", "", nine.Add(time.Hour))
	first := f.conversation("+15550102", "waiting")
	f.handoff(first, "failed", "my order?", "provider: send: answered 502 Bad Gateway: busy", nine.Add(2*time.Hour))
	f.handoff(first, "asked", "agent", "", nine)
	f.handoff(first, "no_answer", "do you sell gift cards?", "", nine.Add(time.Hour))
	f.conversation("+15550101", "waiting")
	back := f.conversation("+15550104", "ai")
	f.handoff(back, "asked", "human", "", nine)
	f.conversation("+15550105", "ai")

	want := `3 conversations wait for a person, the longest wait first.

1. +15550101, Sample Brand, waiting since before times were kept
   no reason was recorded
2. +15550102, Sample Brand, waiting since 2026-12-19 09:00
   2026-12-19 09:00  asked for a person: "agent"
   2026-12-19 10:00  the AI had no answer for it: "do you sell gift cards?"
   2026-12-19 11:00  kept failing: "my order?"
                     error: "provider: send: answered 502 Bad Gateway: busy"
3. +15550103, Sample Brand, waiting since 2026-12-19 10:00
   2026-12-19 10:00  may be an opt-out: "please stop texting me"
`
	if got := f.print(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A reply the provider never confirmed may still have been delivered, so the list says that
// and no more. One never tried gets no such line.
func TestAnUnconfirmedReplyMayHaveReachedTheCustomer(t *testing.T) {
	f := newFixture(t)
	conv := f.conversation("+15550101", "waiting")
	const line = "a reply was tried but never confirmed, so the customer may have received it"
	msg := f.handoff(conv, "failed", "my order?", "provider: send: timed out", time.Now())
	if got := f.print(); strings.Contains(got, line) {
		t.Errorf("no reply was tried, but the list says:\n%s", got)
	}
	f.exec(`insert into outbound_messages (id, tenant_id, brand_id, conversation_id, reply_to, from_number, to_number, body)
		values ($1, $2, $3, $4, $5, '+15550199', '+15550101', 'a reply')`, uuid.Must(uuid.NewV7()), f.tenant, f.brand, conv, msg)
	if got := f.print(); !strings.Contains(got, line) {
		t.Errorf("the list doesn't say the reply may have arrived:\n%s", got)
	}
}

// A customer's text, and an error that may repeat it, are printed on one line with control
// characters escaped, so they can't move the cursor, clear the screen or fake another entry.
func TestControlCharactersAreShownEscaped(t *testing.T) {
	f := newFixture(t)
	f.handoff(f.conversation("+15550101", "waiting"), "failed", "hi\x1b[2J\n9. +15550999 é", "bad\r\x1b]0;x\x07", time.Now())
	got := f.print()
	if strings.ContainsAny(got, "\x1b\r\x07") || strings.Contains(got, "\n9. ") {
		t.Errorf("control characters printed as they are: %q", got)
	}
	for _, want := range []string{`"hi\x1b[2J\n9. +15550999 é"`, `"bad\r\x1b]0;x\a"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the list lacks %s:\n%s", want, got)
		}
	}
}

func TestOneAndNone(t *testing.T) {
	f := newFixture(t)
	if got, want := f.print(), "No conversation waits for a person.\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	f.handoff(f.conversation("+15550101", "waiting"), "asked", "agent", "", time.Now())
	if got, want := f.print(), "1 conversation waits for a person.\n"; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want it to start %q", got, want)
	}
}

// A database that is missing, or not upgraded yet, gets the command that mends it.
func TestADatabaseThatIsNotReadyNamesTheFix(t *testing.T) {
	empty := testdb.New(t)
	cfg := empty.Config().Copy()
	cfg.ConnConfig.Database = "no_such_database"
	missing, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Close()
	for name, db := range map[string]*pgxpool.Pool{"not upgraded": empty, "missing": missing} {
		var out strings.Builder
		err := waiting.Print(context.Background(), db, &out)
		if err == nil || !strings.Contains(err.Error(), "make run") || out.Len() != 0 {
			t.Errorf("%s: error %v, output %q; want an error naming make run and no list", name, err, out.String())
		}
	}
}

// A customer who was waiting before reasons were kept is likely to write again. The reason
// they then give doesn't make their wait a new one.
func TestAnOldWaitIsNotHiddenByALaterReason(t *testing.T) {
	f := newFixture(t)
	old := f.conversation("+15550101", "waiting")
	recent := f.conversation("+15550102", "ai")
	for _, conv := range []uuid.UUID{recent, old} { // the old one writes last
		msg := uuid.Must(uuid.NewV7())
		f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
			values ($1, $2, $3, $4, $5, '+15550199', 'agent')`, msg, f.tenant, f.brand, conv, msg.String())
		if err := handoff.Save(context.Background(), f.db, msg, handoff.Asked); err != nil {
			t.Fatal(err)
		}
	}
	got := f.print()
	first, second, _ := strings.Cut(got, "\n2. ")
	if !strings.Contains(first, "1. +15550101") || !strings.Contains(first, "before") || !strings.Contains(first, "asked for a person") {
		t.Errorf("the old wait isn't first, with its unknown start and its later reason:\n%s", got)
	}
	if !strings.HasPrefix(second, "+15550102") || strings.Contains(second, "before") {
		t.Errorf("the recent wait isn't second, with its own start:\n%s", got)
	}
}

const optedOut = "opted out: don't text them"

func (f *fixture) optOut(brand uuid.UUID, number string) {
	f.t.Helper()
	f.exec("insert into opt_outs (tenant_id, brand_id, customer_number) values ($1, $2, $3)", f.tenant, brand, number)
}

// Criterion 27: whoever picks up a conversation is told that the customer has opted out. It
// stays listed, since they may still have a problem to look into. Another customer's opt-out,
// or this one's from another brand, isn't theirs.
func TestACustomerWhoOptedOutIsListedAndMarked(t *testing.T) {
	f := newFixture(t)
	nine := time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)
	f.handoff(f.conversation("+15550101", "waiting"), "asked", "agent", "", nine)
	f.handoff(f.conversation("+15550102", "waiting"), "asked", "agent", "", nine.Add(time.Hour))
	other := uuid.Must(uuid.NewV7())
	f.exec("insert into brands (id, tenant_id, name) values ($1, $2, 'Other Brand')", other, f.tenant)
	f.optOut(f.brand, "+15550101")
	f.optOut(other, "+15550102")
	want := `2 conversations wait for a person, the longest wait first.

1. +15550101, Sample Brand, waiting since 2026-12-19 09:00
   opted out: don't text them
   2026-12-19 09:00  asked for a person: "agent"
2. +15550102, Sample Brand, waiting since 2026-12-19 10:00
   2026-12-19 10:00  asked for a person: "agent"
`
	if got := f.print(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Criterion 27, in the same moment: the AI's handoff is being saved while the webhook saves the
// customer's STOP. The handoff can't see the opt-out yet and is kept, so the list has to say it.
func TestAnOptOutSavedDuringAHandoffIsMarked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := newFixture(t)
	conv, msg := f.conversation("+15550101", "ai"), uuid.Must(uuid.NewV7())
	f.exec(`insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, 'SM-1', '+15550199', 'do you sell gift cards?')`, msg, f.tenant, f.brand, conv)
	tx, err := f.db.Begin(ctx) // the webhook's save: it holds the conversation, then records the opt-out
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, "update conversations set state = state where id = $1", conv); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "insert into opt_outs (tenant_id, brand_id, customer_number) values ($1, $2, '+15550101')", f.tenant, f.brand); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() { saved <- handoff.Save(ctx, f.db, msg, handoff.NoAnswer) }()
	for waits := 0; waits == 0; time.Sleep(5 * time.Millisecond) {
		if err := f.db.QueryRow(ctx, `select count(*) from pg_stat_activity
			where datname = current_database() and wait_event_type = 'Lock'`).Scan(&waits); err != nil {
			t.Fatalf("the handoff was never seen waiting for the conversation: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if got := f.print(); !strings.Contains(got, "+15550101") || !strings.Contains(got, optedOut) {
		t.Errorf("the list doesn't say the customer opted out:\n%s", got)
	}
}

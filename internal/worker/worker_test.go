package worker_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/queue"
	"github.com/cferrante/conversation-handoff/internal/queue/pgqueue"
	"github.com/cferrante/conversation-handoff/internal/testdb"
	"github.com/cferrante/conversation-handoff/internal/worker"
)

// fixture is a migrated database with one tenant and brand, and a way to queue a message
// for a conversation.
type fixture struct {
	db            *pgxpool.Pool
	tenant, brand uuid.UUID
	mu            sync.Mutex
	conversations map[uuid.UUID]bool
	messageOrder  map[uuid.UUID][]uuid.UUID // per conversation, in the order queued
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		db:            testdb.Migrated(t),
		tenant:        uuid.Must(uuid.NewV7()),
		brand:         uuid.Must(uuid.NewV7()),
		conversations: map[uuid.UUID]bool{},
		messageOrder:  map[uuid.UUID][]uuid.UUID{},
	}
	f.exec(t, "insert into tenants (id, name) values ($1, 't')", f.tenant)
	f.exec(t, "insert into brands (id, tenant_id, name) values ($1, $2, 'b')", f.brand, f.tenant)
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fixture) queueMessage(t *testing.T, conv uuid.UUID) {
	t.Helper()
	if !f.conversations[conv] {
		f.exec(t, "insert into conversations (id, tenant_id, brand_id, customer_number) values ($1, $2, $3, $4)",
			conv, f.tenant, f.brand, fmt.Sprintf("+1555%07d", len(f.conversations)))
		f.conversations[conv] = true
	}
	msg := uuid.Must(uuid.NewV7())
	f.exec(t, `insert into messages (id, tenant_id, brand_id, conversation_id, provider_message_id, to_number, body)
		values ($1, $2, $3, $4, $5, '+15550199', 'hi')`, msg, f.tenant, f.brand, conv, msg.String())
	f.exec(t, `insert into jobs (id, tenant_id, brand_id, conversation_id, message_id) values ($1, $2, $3, $4, $5)`,
		uuid.Must(uuid.NewV7()), f.tenant, f.brand, conv, msg)
	f.messageOrder[conv] = append(f.messageOrder[conv], msg)
}

func (f *fixture) pending(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(context.Background(), "select count(*) from jobs where status = 'pending'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// tracker is a handler that records, per conversation, the order messages were handled in
// and how many handlers ran for it at once.
type tracker struct {
	mu      sync.Mutex
	order   map[uuid.UUID][]uuid.UUID
	running map[uuid.UUID]*atomic.Int32
	overlap atomic.Bool
	delay   func(job queue.Job) time.Duration
}

func newTracker() *tracker {
	return &tracker{order: map[uuid.UUID][]uuid.UUID{}, running: map[uuid.UUID]*atomic.Int32{}}
}

func (tr *tracker) handle(ctx context.Context, job queue.Job) error {
	tr.mu.Lock()
	r, ok := tr.running[job.ConversationID]
	if !ok {
		r = &atomic.Int32{}
		tr.running[job.ConversationID] = r
	}
	tr.mu.Unlock()
	if r.Add(1) > 1 {
		tr.overlap.Store(true)
	}
	defer r.Add(-1)
	d := 2 * time.Millisecond
	if tr.delay != nil {
		d = tr.delay(job)
	}
	time.Sleep(d)
	tr.mu.Lock()
	tr.order[job.ConversationID] = append(tr.order[job.ConversationID], job.MessageID)
	tr.mu.Unlock()
	return nil
}

// drain runs workers until no job is pending or the deadline passes.
func drain(t *testing.T, f *fixture, workers []*worker.Worker, within time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				worked, err := w.RunOnce(ctx)
				if err != nil && ctx.Err() == nil {
					t.Errorf("RunOnce: %v", err)
					return
				}
				if !worked {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}()
	}
	for ctx.Err() == nil && f.pending(t) > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	wg.Wait()
	if n := f.pending(t); n != 0 {
		t.Fatalf("%d jobs still pending after %v", n, within)
	}
}

func newWorker(f *fixture, tr *tracker, lease time.Duration) *worker.Worker {
	return &worker.Worker{DB: f.db, Queue: &pgqueue.Queue{DB: f.db}, Handle: tr.handle, Lease: lease}
}

// firstHandlings drops repeats: delivery is at least once, so a message may be handled again,
// but its first handling must come in order.
func firstHandlings(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func assertInOrderAndAlone(t *testing.T, f *fixture, tr *tracker) {
	t.Helper()
	if tr.overlap.Load() {
		t.Error("two handlers ran for one conversation at the same time")
	}
	for conv, want := range f.messageOrder {
		got := firstHandlings(tr.order[conv])
		if len(got) != len(want) {
			t.Errorf("conversation %v: %d messages handled, want %d", conv, len(got), len(want))
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("conversation %v: message %d handled out of order", conv, i)
				break
			}
		}
	}
}

// Criterion 4: two workers keep each conversation's messages in arrival order, one at a time.
func TestTwoWorkersKeepEachConversationInOrder(t *testing.T) {
	f := newFixture(t)
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for i := 0; i < 10; i++ {
		f.queueMessage(t, a)
		f.queueMessage(t, b)
	}
	tr := newTracker()
	drain(t, f, []*worker.Worker{newWorker(f, tr, time.Minute), newWorker(f, tr, time.Minute)}, 20*time.Second)
	assertInOrderAndAlone(t, f, tr)
}

// The lock's own job: a handler slower than its lease. The lease runs out, the second worker
// claims the same job, and must find the conversation locked and hand the job back rather
// than run it alongside the first.
func TestAnExpiredLeaseDoesNotLetASecondWorkerIn(t *testing.T) {
	f := newFixture(t)
	conv := uuid.Must(uuid.NewV7())
	f.queueMessage(t, conv)
	f.queueMessage(t, conv)
	tr := newTracker()
	var slowOnce sync.Once
	tr.delay = func(queue.Job) time.Duration {
		d := 2 * time.Millisecond
		slowOnce.Do(func() { d = 400 * time.Millisecond })
		return d
	}
	drain(t, f, []*worker.Worker{newWorker(f, tr, 50*time.Millisecond), newWorker(f, tr, 50*time.Millisecond)}, 20*time.Second)
	assertInOrderAndAlone(t, f, tr)
}

// A handler that fails must still free the conversation, or it stays locked for as long as
// the worker's connection lives.
func TestAFailedHandlerFreesTheConversation(t *testing.T) {
	f := newFixture(t)
	conv := uuid.Must(uuid.NewV7())
	f.queueMessage(t, conv)
	w := &worker.Worker{DB: f.db, Queue: &pgqueue.Queue{DB: f.db}, Lease: time.Minute,
		Handle: func(context.Context, queue.Job) error { return errors.New("handler failed") }}
	ctx := context.Background()
	if _, err := w.RunOnce(ctx); err == nil {
		t.Fatal("RunOnce hid the handler's error")
	}
	// A connection of its own: the pool could hand back the worker's connection, and a
	// session can always take a lock it already holds.
	other, err := pgx.ConnectConfig(ctx, f.db.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	var free bool
	if err := other.QueryRow(ctx, "select pg_try_advisory_lock($1)", worker.LockKey(conv)).Scan(&free); err != nil {
		t.Fatal(err)
	}
	if !free {
		t.Fatal("the conversation is still locked after its handler failed")
	}
	if n := f.pending(t); n != 1 {
		t.Fatalf("%d jobs pending; want the failed job left for a retry", n)
	}
}

// A job whose lease ran out while its handler still runs doesn't hold up other
// conversations: a worker that finds its conversation locked releases it for a while, and
// claims other jobs meanwhile.
func TestASlowConversationDoesNotHoldUpTheOthers(t *testing.T) {
	f := newFixture(t)
	slow, quick := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	f.queueMessage(t, slow)
	f.queueMessage(t, quick)
	var quickJob struct{ id, msg uuid.UUID }
	if err := f.db.QueryRow(context.Background(), "delete from jobs where conversation_id = $1 returning id, message_id",
		quick).Scan(&quickJob.id, &quickJob.msg); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	slowDone := make(chan struct{})
	var quickAt atomic.Int64
	var slowRuns atomic.Int32
	handle := func(ctx context.Context, j queue.Job) error {
		if j.ConversationID == slow {
			if slowRuns.Add(1) == 1 {
				time.Sleep(1500 * time.Millisecond) // far past its 100ms lease
				close(slowDone)
			}
			return nil
		}
		quickAt.Store(int64(time.Since(start)))
		return nil
	}
	q := &pgqueue.Queue{DB: f.db}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for range 2 {
		w := &worker.Worker{DB: f.db, Queue: q, Handle: handle, Lease: 100 * time.Millisecond, ReleaseDelay: time.Second}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if worked, _ := w.RunOnce(ctx); !worked {
					time.Sleep(5 * time.Millisecond)
				}
			}
		}()
	}
	time.Sleep(300 * time.Millisecond) // the slow job's lease has run out
	f.exec(t, `insert into jobs (id, tenant_id, brand_id, conversation_id, message_id) values ($1, $2, $3, $4, $5)`,
		quickJob.id, f.tenant, f.brand, quick, quickJob.msg)
	<-slowDone
	handledAt := time.Duration(quickAt.Load())
	cancel()
	wg.Wait()

	if handledAt == 0 {
		t.Fatal("the other conversation's job wasn't handled while the slow one ran")
	}
	var attempts int
	if err := f.db.QueryRow(context.Background(), "select attempts from jobs where conversation_id = $1", slow).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts > 5 {
		t.Errorf("the slow job was claimed %d times in about 1.5s; want a few, not a loop", attempts)
	}
	t.Logf("other conversation handled at %v; slow job claimed %d times", handledAt, attempts)
}

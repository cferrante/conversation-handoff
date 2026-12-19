package worker_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

// quickWaits is five tries, as in production, without the waits.
var quickWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}

func newWorker(f *fixture, tr *tracker, lease time.Duration) *worker.Worker {
	return &worker.Worker{DB: f.db, Queue: &pgqueue.Queue{DB: f.db}, Handle: tr.handle, Lease: lease,
		RetryWaits: quickWaits, GiveUp: func(context.Context, queue.Job, error) error { return nil }}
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
	w := &worker.Worker{DB: f.db, Queue: &pgqueue.Queue{DB: f.db}, Lease: time.Minute, RetryWaits: quickWaits,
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
		w := &worker.Worker{DB: f.db, Queue: q, Handle: handle, Lease: 100 * time.Millisecond, ReleaseDelay: time.Second, RetryWaits: quickWaits}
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

// failing is a worker whose handler and handoff can be made to fail, and what it did.
type failing struct {
	*worker.Worker
	f         *fixture
	handleErr error
	giveUpErr error
	tries     []time.Time
	causes    []error
}

func newFailing(f *fixture) *failing {
	w := &failing{f: f, handleErr: errors.New("it always fails")}
	w.Worker = &worker.Worker{DB: f.db, Queue: &pgqueue.Queue{DB: f.db}, Lease: time.Minute, RetryWaits: quickWaits,
		Handle: func(context.Context, queue.Job) error {
			w.tries = append(w.tries, time.Now())
			return w.handleErr
		},
		GiveUp: func(_ context.Context, _ queue.Job, cause error) error {
			w.causes = append(w.causes, cause)
			return w.giveUpErr
		}}
	return w
}

// runFor runs the worker, ignoring errors, until done or the time is up.
func (w *failing) runFor(t *testing.T, d time.Duration, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(d); time.Now().Before(deadline) && !done(); {
		if worked, _ := w.RunOnce(context.Background()); !worked {
			time.Sleep(time.Millisecond)
		}
	}
}

func (f *fixture) failures(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(context.Background(), "select failures from jobs order by seq limit 1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A message that always fails is tried once and then once after each wait. Then it is given
// up with the last error, its job is done, and the conversation's next message is handled.
func TestAMessageThatAlwaysFailsIsGivenUpAfterItsWaits(t *testing.T) {
	f := newFixture(t)
	conv := uuid.Must(uuid.NewV7())
	f.queueMessage(t, conv)
	w := newFailing(f)
	w.RetryWaits = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond, 80 * time.Millisecond}
	w.runFor(t, 5*time.Second, func() bool { return f.pending(t) == 0 || len(w.tries) > 5 })
	if len(w.tries) != 5 || len(w.causes) != 1 {
		t.Fatalf("tried %d times and given up %d times; want 5 and 1", len(w.tries), len(w.causes))
	}
	if !errors.Is(w.causes[0], w.handleErr) {
		t.Errorf("given up because of %v; want the last try's error", w.causes[0])
	}
	for i, want := range w.RetryWaits {
		if gap := w.tries[i+1].Sub(w.tries[i]); gap < want {
			t.Errorf("try %d came %v after the one before; want at least %v", i+2, gap, want)
		}
	}
	if n := f.pending(t); n != 0 {
		t.Fatalf("%d jobs pending after giving up; want 0", n)
	}
	f.queueMessage(t, conv)
	w.handleErr = nil
	w.runFor(t, 5*time.Second, func() bool { return f.pending(t) == 0 })
	if len(w.tries) != 6 || f.pending(t) != 0 {
		t.Errorf("the next message wasn't handled: %d tries, %d jobs pending", len(w.tries), f.pending(t))
	}
}

// While a failed message waits for its next try, other conversations' messages are handled.
func TestAWaitingMessageDoesNotHoldUpOtherConversations(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	w.RetryWaits = []time.Duration{time.Minute}
	w.runFor(t, 5*time.Second, func() bool { return len(w.tries) == 1 })
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w.handleErr = nil
	w.runFor(t, 2*time.Second, func() bool { return f.pending(t) == 1 })
	if len(w.tries) != 2 || f.pending(t) != 1 || f.failures(t) != 1 {
		t.Errorf("%d tries, %d jobs pending, %d failures of the first; want 2, 1 and 1", len(w.tries), f.pending(t), f.failures(t))
	}
}

// A message that crashes its worker never reaches the code that counts failures. After the
// fifth lease runs out, the next claim gives it up without handling it again.
func TestAMessageThatCrashesTheWorkerIsGivenUpUnhandled(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	for range 5 { // a worker that claims the job and is never heard of again
		if _, ok, err := w.Queue.Claim(context.Background(), time.Millisecond); err != nil || !ok {
			t.Fatalf("claim: %v %v", ok, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.runFor(t, time.Second, func() bool { return f.pending(t) == 0 || len(w.tries) > 0 })
	if len(w.tries) != 0 || len(w.causes) != 1 || f.pending(t) != 0 {
		t.Fatalf("handled %d times, given up %d times, %d pending; want 0, 1, 0", len(w.tries), len(w.causes), f.pending(t))
	}
	if got := w.causes[0].Error(); !strings.Contains(got, "result was never saved") {
		t.Errorf("cause %q; want it to claim only that the last try's result was never saved", got)
	}
}

// Giving up can fail too. The job is then kept, and only the handoff is tried again.
func TestAHandoffThatCannotBeSavedIsTriedAgainAlone(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	w.giveUpErr = errors.New("can't save the handoff")
	w.RetryWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, 50 * time.Millisecond}
	start := time.Now()
	w.runFor(t, 5*time.Second, func() bool { return len(w.causes) == 3 })
	if len(w.tries) != 5 || len(w.causes) != 3 || f.pending(t) != 1 {
		t.Fatalf("handled %d times, given up %d times, %d pending; want 5, 3, 1", len(w.tries), len(w.causes), f.pending(t))
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Errorf("gave up three times in %v; want the longest wait before each", d)
	}
	w.giveUpErr = nil
	w.runFor(t, 5*time.Second, func() bool { return f.pending(t) == 0 })
	if len(w.tries) != 5 || f.pending(t) != 0 {
		t.Errorf("handled %d times, %d pending once the handoff could be saved; want 5 and 0", len(w.tries), f.pending(t))
	}
}

// Stopping a worker on purpose isn't the message's failure: the job is handed back at once.
func TestAnOrdinaryStopIsNotAFailure(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	w.ReleaseDelay = time.Minute // for a locked conversation; a stop hands the job back at once
	var started, finished int
	for range 6 {
		ctx, stop := context.WithCancel(context.Background())
		w.Handle = func(ctx context.Context, _ queue.Job) error {
			started++
			stop()
			<-ctx.Done()
			return ctx.Err()
		}
		_, _ = w.RunOnce(ctx)
		stop()
	}
	if started != 6 || len(w.causes) != 0 || f.failures(t) != 0 {
		t.Fatalf("after 6 stops: started %d times, given up %d times, %d failures; want 6, 0, 0", started, len(w.causes), f.failures(t))
	}
	// A message finished just as the worker stops is finished.
	ctx, stop := context.WithCancel(context.Background())
	w.Handle = func(context.Context, queue.Job) error { finished++; stop(); return nil }
	_, _ = w.RunOnce(ctx)
	if finished != 1 || f.pending(t) != 0 {
		t.Errorf("finished %d times, %d pending; want 1 and 0", finished, f.pending(t))
	}
}

// A worker that can't get a connection never tried the message, so the job is handed back
// with no failure, instead of staying leased and counting as a crash.
func TestAJobThatCouldNotBeTriedIsNotAFailure(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	closed, err := pgxpool.NewWithConfig(context.Background(), f.db.Config())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	w.DB = closed
	for range 6 {
		if worked, err := w.RunOnce(context.Background()); !worked || err == nil {
			t.Fatalf("worked %v, error %v; want a claimed job and an error", worked, err)
		}
	}
	if len(w.tries) != 0 || f.failures(t) != 0 {
		t.Errorf("%d tries, %d failures; want 0 and 0", len(w.tries), f.failures(t))
	}
}

// claimThenStop commits a claim just as its worker is stopped, so the worker may never see it.
type claimThenStop struct {
	queue.Queue
	stop func()
}

func (q claimThenStop) Claim(ctx context.Context, lease time.Duration) (queue.Job, bool, error) {
	job, ok, err := q.Queue.Claim(context.WithoutCancel(ctx), lease)
	q.stop()
	if ctx.Err() != nil {
		return queue.Job{}, false, ctx.Err()
	}
	return job, ok, err
}

func TestAStopDuringTheClaimIsNotAFailure(t *testing.T) {
	f := newFixture(t)
	f.queueMessage(t, uuid.Must(uuid.NewV7()))
	w := newFailing(f)
	q := w.Queue
	for range 6 {
		ctx, stop := context.WithCancel(context.Background())
		w.Queue = claimThenStop{q, stop}
		_, _ = w.RunOnce(ctx)
		stop()
	}
	job, ok, err := q.Claim(context.Background(), time.Minute)
	if err != nil || !ok || job.Failures != 0 || len(w.tries) != 0 {
		t.Errorf("after 6 stops during a claim: claimable %v (%v), %d failures, %d tries; want true, 0, 0", ok, err, job.Failures, len(w.tries))
	}
}

// Finding the conversation locked is not a failure, however often it happens.
func TestALockedConversationIsNotAFailure(t *testing.T) {
	f := newFixture(t)
	conv := uuid.Must(uuid.NewV7())
	f.queueMessage(t, conv)
	ctx := context.Background()
	other, err := pgx.ConnectConfig(ctx, f.db.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	if _, err := other.Exec(ctx, "select pg_advisory_lock($1)", worker.LockKey(conv)); err != nil {
		t.Fatal(err)
	}
	w := newFailing(f)
	for range 6 {
		if worked, err := w.RunOnce(ctx); !worked || err != nil {
			t.Fatalf("worked %v, error %v; want the job claimed and handed back", worked, err)
		}
	}
	if len(w.tries) != 0 || len(w.causes) != 0 || f.failures(t) != 0 {
		t.Errorf("%d tries, given up %d times, %d failures; want 0", len(w.tries), len(w.causes), f.failures(t))
	}
}

// Package worker takes jobs from the queue and handles each with its conversation locked.
package worker

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/queue"
)

// Worker handles one job at a time, holding its conversation's advisory lock while it does.
//
// The queue already hands out a conversation's jobs in order. The lock covers the case the
// queue can't: a handler slower than its lease. When the lease runs out, another worker can
// claim the same job; it then finds the conversation locked and hands the job back, rather
// than handle it alongside the first worker (decision 003).
type Worker struct {
	DB     *pgxpool.Pool
	Queue  queue.Queue
	Handle func(ctx context.Context, job queue.Job) error
	Lease  time.Duration
	// ReleaseDelay is how long a job whose conversation another worker holds is kept back
	// before it can be claimed again, so other conversations' jobs are claimed meanwhile.
	ReleaseDelay time.Duration
	// RetryWaits is how long a failed job waits before each further try, so it also sets the
	// limit: one try, then one more after each wait.
	RetryWaits []time.Duration
	// GiveUp hands a message to a person once its tries are used up; cause is the last
	// failure. The job is done only when it returns nil.
	GiveUp func(ctx context.Context, job queue.Job, cause error) error
}

// LockKey is the 64-bit advisory lock key for a conversation's 128-bit id. Two
// conversations that share a key only wait for each other; they never run together.
func LockKey(conversation uuid.UUID) int64 {
	h := fnv.New64a()
	h.Write(conversation[:])
	return int64(binary.BigEndian.Uint64(h.Sum(nil)))
}

// reportTimeout limits a claim, and saving what became of a job: both outlive a stop.
const reportTimeout = 5 * time.Second

// TryError is one failed try of a message.
type TryError struct {
	Job, Message uuid.UUID
	Try, Of      int
	Err          error
}

func (e *TryError) Error() string {
	return fmt.Sprintf("worker: try %d of %d: %v", e.Try, e.Of, e.Err)
}

func (e *TryError) Unwrap() error { return e.Err }

// errNoResult is the cause given for a message whose last try left no error behind. It claims
// no more than is known.
var errNoResult = errors.New("the last try's result was never saved: the worker stopped, took too long or couldn't reach the database")

// RunOnce claims one job and handles it. worked is false when no job was ready. A job whose
// conversation is locked by another worker is handed back. A job whose handler fails is tried
// again after the next wait; once its tries are used up, the message is given up, so it can't
// block its conversation. A job claimed with its tries already used up, because the worker
// crashed on the last one or giving up failed, is given up without being handled.
func (w *Worker) RunOnce(ctx context.Context) (worked bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// The claim outlives a stop: cancelled half-way it could be saved without this worker
	// knowing, and the job would stay leased and count as a crash.
	claimCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reportTimeout)
	job, ok, err := w.Queue.Claim(claimCtx, w.Lease)
	cancel()
	if err != nil || !ok {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return true, errors.Join(err, w.handBack(ctx, job))
	}

	// A session advisory lock belongs to one connection, so the lock, the work and the unlock
	// all use this one connection.
	conn, err := w.DB.Acquire(ctx)
	if err != nil {
		return true, errors.Join(err, w.handBack(ctx, job))
	}
	defer conn.Release()

	key := LockKey(job.ConversationID)
	var locked bool
	if err := conn.QueryRow(ctx, "select pg_try_advisory_lock($1)", key).Scan(&locked); err != nil {
		return true, errors.Join(err, w.handBack(ctx, job))
	}
	if !locked {
		return true, w.handBack(ctx, job)
	}
	defer func() {
		if uerr := unlock(conn, key); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()

	tries := len(w.RetryWaits) + 1
	if job.Failures >= tries {
		return true, w.giveUp(ctx, job, errNoResult)
	}
	err = w.Handle(ctx, job)
	if err == nil {
		return true, w.report(ctx, job, func(ctx context.Context) error { return w.Queue.Done(ctx, job) })
	}
	if ctx.Err() != nil { // the worker is being stopped, which isn't the message's failure
		return true, errors.Join(err, w.handBack(ctx, job))
	}
	failed := &TryError{Job: job.ID, Message: job.MessageID, Try: job.Failures + 1, Of: tries, Err: err}
	if failed.Try >= tries {
		return true, errors.Join(failed, w.giveUp(ctx, job, err))
	}
	return true, errors.Join(failed, w.fail(ctx, job, w.RetryWaits[failed.Try-1]))
}

// giveUp hands the message to a person, then finishes its job. If the message can't be handed
// over, its job is kept, and the next claim tries that again and nothing else.
func (w *Worker) giveUp(ctx context.Context, job queue.Job, cause error) error {
	if err := w.report(ctx, job, func(ctx context.Context) error { return w.GiveUp(ctx, job, cause) }); err != nil {
		var longest time.Duration
		if n := len(w.RetryWaits); n > 0 {
			longest = w.RetryWaits[n-1]
		}
		return errors.Join(fmt.Errorf("worker: give up message %v: %w", job.MessageID, err), w.fail(ctx, job, longest))
	}
	slog.Warn("worker: message given up", "job", job.ID, "message", job.MessageID, "conversation", job.ConversationID)
	return w.report(ctx, job, func(ctx context.Context) error { return w.Queue.Done(ctx, job) })
}

func (w *Worker) fail(ctx context.Context, job queue.Job, after time.Duration) error {
	return w.report(ctx, job, func(ctx context.Context) error { return w.Queue.Fail(ctx, job, after) })
}

// handBack releases a job that wasn't tried: after ReleaseDelay, or at once when this worker
// is being stopped, so another can take it.
func (w *Worker) handBack(ctx context.Context, job queue.Job) error {
	after := w.ReleaseDelay
	if ctx.Err() != nil {
		after = 0
	}
	return w.report(ctx, job, func(ctx context.Context) error { return w.Queue.Release(ctx, job, after) })
}

// report saves what became of a job. It has its own time limit and outlives ctx, so a worker
// that is stopped still says how its last job ended. A lost lease isn't an error: the job was
// claimed again and will be handled again, which is harmless, since delivery is at least once
// and a reply or a handoff is saved once per message.
func (w *Worker) report(ctx context.Context, job queue.Job, save func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reportTimeout)
	defer cancel()
	err := save(ctx)
	if errors.Is(err, queue.ErrLeaseLost) {
		slog.Warn("worker: lease ran out before the job finished", "job", job.ID, "attempt", job.Attempt)
		return nil
	}
	return err
}

// unlock frees the conversation. It uses a fresh context, so a cancelled job still unlocks.
// If the unlock can't be confirmed, the connection is closed, which frees every lock it held,
// rather than go back to the pool still holding one.
func unlock(conn *pgxpool.Conn, key int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var freed bool
	err := conn.QueryRow(ctx, "select pg_advisory_unlock($1)", key).Scan(&freed)
	if err == nil && freed {
		return nil
	}
	_ = conn.Conn().Close(ctx)
	if err == nil {
		err = errors.New("lock was not held")
	}
	return fmt.Errorf("worker: unlock: %w", err)
}

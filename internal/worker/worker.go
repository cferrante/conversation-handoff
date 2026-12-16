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
}

// LockKey is the 64-bit advisory lock key for a conversation's 128-bit id. Two
// conversations that share a key only wait for each other; they never run together.
func LockKey(conversation uuid.UUID) int64 {
	h := fnv.New64a()
	h.Write(conversation[:])
	return int64(binary.BigEndian.Uint64(h.Sum(nil)))
}

// RunOnce claims one job and handles it. worked is false when no job was ready. A job whose
// conversation is locked by another worker is handed back at once. A job whose handler fails
// is left for its lease to run out, then tried again.
func (w *Worker) RunOnce(ctx context.Context) (worked bool, err error) {
	job, ok, err := w.Queue.Claim(ctx, w.Lease)
	if err != nil || !ok {
		return false, err
	}

	// A session advisory lock belongs to one connection, so the lock, the work and the unlock
	// all use this one connection.
	conn, err := w.DB.Acquire(ctx)
	if err != nil {
		return true, err
	}
	defer conn.Release()

	key := LockKey(job.ConversationID)
	var locked bool
	if err := conn.QueryRow(ctx, "select pg_try_advisory_lock($1)", key).Scan(&locked); err != nil {
		return true, err
	}
	if !locked {
		if err := w.Queue.Release(ctx, job, w.ReleaseDelay); err != nil && !errors.Is(err, queue.ErrLeaseLost) {
			return true, err
		}
		return true, nil
	}
	defer func() {
		if uerr := unlock(conn, key); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()

	if err := w.Handle(ctx, job); err != nil {
		return true, fmt.Errorf("worker: job %v: %w", job.ID, err)
	}
	err = w.Queue.Done(ctx, job)
	if errors.Is(err, queue.ErrLeaseLost) {
		// The handler outran its lease and the job was claimed again; it will be handled
		// again. Delivery is at least once, and the reply keyed by the message id makes the
		// repeat harmless.
		slog.Warn("worker: lease ran out before the job finished", "job", job.ID, "attempt", job.Attempt)
		return true, nil
	}
	return true, err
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

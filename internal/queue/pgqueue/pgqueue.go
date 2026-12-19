// Package pgqueue is the queue as a Postgres table: the jobs table the webhook writes to in
// each message's transaction.
package pgqueue

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/queue"
)

// Queue reads the jobs table.
type Queue struct {
	DB *pgxpool.Pool
}

var _ queue.Queue = (*Queue)(nil)

// claimSQL leases the oldest ready job whose conversation has no earlier unfinished job.
// SKIP LOCKED lets concurrent claims pass over a row another claim is taking. The "no
// earlier unfinished job" test keeps a conversation in order: SKIP LOCKED alone would let a
// second worker take a conversation's next job while its first is still being handled. A lease
// still on the job here ran out, so the try it was for is counted as failed.
const claimSQL = `
with next as (
    select j.id
    from jobs j
    where j.status = 'pending'
      and (j.lease_until is null or j.lease_until < now())
      and (j.held_until is null or j.held_until <= now())
      and not exists (
          select 1 from jobs e
          where e.conversation_id = j.conversation_id
            and e.status = 'pending'
            and e.seq < j.seq)
    order by j.seq
    limit 1
    for update skip locked)
update jobs
set lease_until = now() + $1::interval, held_until = null, attempts = attempts + 1,
    failures = failures + case when lease_until is null then 0 else 1 end
from next
where jobs.id = next.id
returning jobs.id, jobs.conversation_id, jobs.message_id, jobs.attempts, jobs.failures`

func (q *Queue) Claim(ctx context.Context, lease time.Duration) (queue.Job, bool, error) {
	var j queue.Job
	err := q.DB.QueryRow(ctx, claimSQL, lease).Scan(&j.ID, &j.ConversationID, &j.MessageID, &j.Attempt, &j.Failures)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, nil
	}
	if err != nil {
		return queue.Job{}, false, err
	}
	return j, true, nil
}

// Done, Release and Fail act only if the job still carries this claim's attempt, so a worker
// whose lease ran out can't change a job another worker now holds.
func (q *Queue) Done(ctx context.Context, job queue.Job) error {
	return q.ifHeld(ctx, job, "update jobs set status = 'done', lease_until = null where id = $1 and attempts = $2 and status = 'pending'")
}

// Release and Fail end the lease and hold the job back until the delay has passed. The hold is
// kept apart from the lease, so a lease still there at the next claim is one that ran out.
func (q *Queue) Release(ctx context.Context, job queue.Job, after time.Duration) error {
	return q.ifHeld(ctx, job, `update jobs set lease_until = null, held_until = now() + $3::interval
		where id = $1 and attempts = $2 and status = 'pending'`, after)
}

func (q *Queue) Fail(ctx context.Context, job queue.Job, after time.Duration) error {
	return q.ifHeld(ctx, job, `update jobs set lease_until = null, held_until = now() + $3::interval, failures = failures + 1
		where id = $1 and attempts = $2 and status = 'pending'`, after)
}

// ifHeld runs sql, whose first two arguments are the job's id and attempt.
func (q *Queue) ifHeld(ctx context.Context, job queue.Job, sql string, args ...any) error {
	tag, err := q.DB.Exec(ctx, sql, append([]any{job.ID, job.Attempt}, args...)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return queue.ErrLeaseLost
	}
	return nil
}

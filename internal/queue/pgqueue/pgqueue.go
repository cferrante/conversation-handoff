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
// second worker take a conversation's next job while its first is still being handled.
const claimSQL = `
with next as (
    select j.id
    from jobs j
    where j.status = 'pending'
      and (j.lease_until is null or j.lease_until < now())
      and not exists (
          select 1 from jobs e
          where e.conversation_id = j.conversation_id
            and e.status = 'pending'
            and e.seq < j.seq)
    order by j.seq
    limit 1
    for update skip locked)
update jobs
set lease_until = now() + $1::interval, attempts = attempts + 1
from next
where jobs.id = next.id
returning jobs.id, jobs.conversation_id, jobs.message_id, jobs.attempts`

func (q *Queue) Claim(ctx context.Context, lease time.Duration) (queue.Job, bool, error) {
	var j queue.Job
	err := q.DB.QueryRow(ctx, claimSQL, lease).Scan(&j.ID, &j.ConversationID, &j.MessageID, &j.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, nil
	}
	if err != nil {
		return queue.Job{}, false, err
	}
	return j, true, nil
}

// Done and Release act only if the job still carries this claim's attempt, so a worker
// whose lease ran out can't change a job another worker now holds.
func (q *Queue) Done(ctx context.Context, job queue.Job) error {
	return q.ifHeld(ctx, job, "update jobs set status = 'done', lease_until = null where id = $1 and attempts = $2 and status = 'pending'")
}

// Release keeps the job back by setting its lease to end after the delay; with none, the
// lease is cleared and the job can be claimed at once.
func (q *Queue) Release(ctx context.Context, job queue.Job, after time.Duration) error {
	tag, err := q.DB.Exec(ctx, `update jobs
		set lease_until = case when $3::interval > interval '0' then now() + $3::interval end
		where id = $1 and attempts = $2 and status = 'pending'`, job.ID, job.Attempt, after)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return queue.ErrLeaseLost
	}
	return nil
}

func (q *Queue) ifHeld(ctx context.Context, job queue.Job, sql string) error {
	tag, err := q.DB.Exec(ctx, sql, job.ID, job.Attempt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return queue.ErrLeaseLost
	}
	return nil
}

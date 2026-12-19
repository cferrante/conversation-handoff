// Package queue defines the job queue the worker reads. It promises only what a log-based
// broker also gives: jobs with one key (a conversation) are handed out in order, one at a
// time, and each job is delivered at least once. Jobs are written in the same transaction
// as the message they belong to (the outbox), not through this interface.
package queue

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Job is one inbound message waiting to be handled.
type Job struct {
	ID             uuid.UUID
	ConversationID uuid.UUID // the key: jobs with one key are handed out in order
	MessageID      uuid.UUID
	Attempt        int // rises on every claim; a claim's token for Done, Release and Fail
	Failures       int // tries that failed before this claim; hand-backs don't count
}

// ErrLeaseLost is returned by Done, Release and Fail when the job's lease expired and the job was
// claimed again, so the caller no longer holds it.
var ErrLeaseLost = errors.New("queue: lease lost; the job was claimed again")

// Queue hands out jobs.
type Queue interface {
	// Claim leases the next job whose key has no earlier unfinished job. ok is false when
	// no job is ready. Until the lease ends, no other Claim returns the job. A lease that
	// ended before Done, Release or Fail is a failed try, counted by the claim that finds it:
	// the worker stopped or was too slow, and the queue can't tell which.
	Claim(ctx context.Context, lease time.Duration) (job Job, ok bool, err error)
	// Done marks a claimed job finished.
	Done(ctx context.Context, job Job) error
	// Release hands a claimed job back unfinished. It can't be claimed again until after has
	// passed; with no delay, it can be claimed again at once. It doesn't count as a failure.
	Release(ctx context.Context, job Job, after time.Duration) error
	// Fail is Release for a try that failed: it also adds one to the job's failures. The queue
	// only counts; how many failures are too many is the caller's to decide.
	Fail(ctx context.Context, job Job, after time.Duration) error
}

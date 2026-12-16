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
	Attempt        int // rises on every claim; a claim's token for Done and Release
}

// ErrLeaseLost is returned by Done and Release when the job's lease expired and the job was
// claimed again, so the caller no longer holds it.
var ErrLeaseLost = errors.New("queue: lease lost; the job was claimed again")

// Queue hands out jobs.
type Queue interface {
	// Claim leases the next job whose key has no earlier unfinished job. ok is false when
	// no job is ready. Until the lease ends, no other Claim returns the job.
	Claim(ctx context.Context, lease time.Duration) (job Job, ok bool, err error)
	// Done marks a claimed job finished.
	Done(ctx context.Context, job Job) error
	// Release hands a claimed job back unfinished. It can't be claimed again until after has
	// passed; with no delay, it can be claimed again at once.
	Release(ctx context.Context, job Job, after time.Duration) error
}

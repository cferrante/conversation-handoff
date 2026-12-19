// Package queuetest is the contract every queue version must pass before it takes traffic.
package queuetest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/queue"
)

// Harness is one queue version under test: an empty queue, and a way to add a job for a key,
// returning the job's id.
type Harness struct {
	Queue   queue.Queue
	Enqueue func(t *testing.T, key uuid.UUID) uuid.UUID
}

const long = time.Minute

// Run runs the contract against fresh harnesses made by newHarness.
func Run(t *testing.T, newHarness func(t *testing.T) Harness) {
	ctx := context.Background()
	key := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }

	claim := func(t *testing.T, q queue.Queue, lease time.Duration) (queue.Job, bool) {
		t.Helper()
		j, ok, err := q.Claim(ctx, lease)
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		return j, ok
	}
	mustClaim := func(t *testing.T, q queue.Queue, lease time.Duration, want uuid.UUID) queue.Job {
		t.Helper()
		j, ok := claim(t, q, lease)
		if !ok {
			t.Fatalf("Claim found no job; want %v", want)
		}
		if j.ID != want {
			t.Fatalf("Claim returned job %v; want %v", j.ID, want)
		}
		return j
	}
	mustBeEmpty := func(t *testing.T, q queue.Queue, why string) {
		t.Helper()
		if j, ok := claim(t, q, long); ok {
			t.Fatalf("Claim returned job %v; want none, because %s", j.ID, why)
		}
	}

	t.Run("an empty queue gives nothing", func(t *testing.T) {
		h := newHarness(t)
		mustBeEmpty(t, h.Queue, "the queue is empty")
	})

	t.Run("a claimed job is invisible to other claims", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		mustClaim(t, h.Queue, long, id)
		mustBeEmpty(t, h.Queue, "its only job is leased")
	})

	t.Run("an expired lease frees the job", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		first := mustClaim(t, h.Queue, time.Millisecond, id)
		time.Sleep(20 * time.Millisecond)
		again := mustClaim(t, h.Queue, long, id)
		if again.Attempt <= first.Attempt {
			t.Fatalf("second claim's attempt %d isn't above the first's %d", again.Attempt, first.Attempt)
		}
	})

	t.Run("a finished job is never handed out again", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		j := mustClaim(t, h.Queue, time.Millisecond, id)
		if err := h.Queue.Done(ctx, j); err != nil {
			t.Fatalf("Done: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
		mustBeEmpty(t, h.Queue, "its only job is done, even though its lease has run out")
	})

	t.Run("a job released with no delay can be claimed again at once", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		j := mustClaim(t, h.Queue, long, id)
		if err := h.Queue.Release(ctx, j, 0); err != nil {
			t.Fatalf("Release: %v", err)
		}
		mustClaim(t, h.Queue, long, id)
	})

	t.Run("a job released with a delay comes back only after it", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		j := mustClaim(t, h.Queue, long, id)
		if err := h.Queue.Release(ctx, j, 300*time.Millisecond); err != nil {
			t.Fatalf("Release: %v", err)
		}
		mustBeEmpty(t, h.Queue, "its only job was released for 300ms")
		time.Sleep(400 * time.Millisecond)
		mustClaim(t, h.Queue, long, id)
	})

	t.Run("a key's later job waits until its earlier job is done", func(t *testing.T) {
		h := newHarness(t)
		k := key()
		first, second := h.Enqueue(t, k), h.Enqueue(t, k)
		j := mustClaim(t, h.Queue, long, first)
		mustBeEmpty(t, h.Queue, "the key's earlier job is still unfinished")
		if err := h.Queue.Done(ctx, j); err != nil {
			t.Fatalf("Done: %v", err)
		}
		mustClaim(t, h.Queue, long, second)
	})

	t.Run("other keys are not held up", func(t *testing.T) {
		h := newHarness(t)
		a, b := h.Enqueue(t, key()), h.Enqueue(t, key())
		mustClaim(t, h.Queue, long, a)
		mustClaim(t, h.Queue, long, b)
	})

	t.Run("a stale claim can't finish or release the job", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		stale := mustClaim(t, h.Queue, time.Millisecond, id)
		time.Sleep(20 * time.Millisecond)
		current := mustClaim(t, h.Queue, long, id)
		if err := h.Queue.Done(ctx, stale); !errors.Is(err, queue.ErrLeaseLost) {
			t.Fatalf("Done with the stale claim: got %v, want ErrLeaseLost", err)
		}
		if err := h.Queue.Release(ctx, stale, 0); !errors.Is(err, queue.ErrLeaseLost) {
			t.Fatalf("Release with the stale claim: got %v, want ErrLeaseLost", err)
		}
		if err := h.Queue.Fail(ctx, stale, 0); !errors.Is(err, queue.ErrLeaseLost) {
			t.Fatalf("Fail with the stale claim: got %v, want ErrLeaseLost", err)
		}
		if err := h.Queue.Done(ctx, current); err != nil {
			t.Fatalf("Done with the current claim: %v", err)
		}
	})

	wantFailures := func(t *testing.T, j queue.Job, want int, why string) {
		t.Helper()
		if j.Failures != want {
			t.Fatalf("the claimed job has %d failures; want %d: %s", j.Failures, want, why)
		}
	}

	t.Run("a job handed back any number of times has no failures", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		for i := range 8 {
			j := mustClaim(t, h.Queue, long, id)
			wantFailures(t, j, 0, "it was only handed back")
			after := time.Duration(i%2) * 10 * time.Millisecond // with and without a delay
			if err := h.Queue.Release(ctx, j, after); err != nil {
				t.Fatalf("Release: %v", err)
			}
			time.Sleep(3 * after)
		}
		wantFailures(t, mustClaim(t, h.Queue, long, id), 0, "a delay that ended is not a lease that ran out")
	})

	t.Run("a failed job comes back after its delay, one failure up", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		other := h.Enqueue(t, key())
		j := mustClaim(t, h.Queue, long, id)
		if err := h.Queue.Fail(ctx, j, 300*time.Millisecond); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		mustClaim(t, h.Queue, long, other) // another key's job isn't held up
		mustBeEmpty(t, h.Queue, "the failed job is held back for 300ms")
		time.Sleep(400 * time.Millisecond)
		j = mustClaim(t, h.Queue, long, id)
		wantFailures(t, j, 1, "it failed once")
		if err := h.Queue.Fail(ctx, j, 0); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		wantFailures(t, mustClaim(t, h.Queue, long, id), 2, "it failed twice, the second time with no delay")
	})

	t.Run("a key's later job waits while its earlier job is held after a failure", func(t *testing.T) {
		h := newHarness(t)
		k := key()
		first := h.Enqueue(t, k)
		h.Enqueue(t, k)
		if err := h.Queue.Fail(ctx, mustClaim(t, h.Queue, long, first), time.Minute); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		mustBeEmpty(t, h.Queue, "the key's earlier job is held, not finished")
	})

	t.Run("a lease that runs out counts as one failure, even if the late worker reports it", func(t *testing.T) {
		h := newHarness(t)
		id := h.Enqueue(t, key())
		late := mustClaim(t, h.Queue, time.Millisecond, id)
		wantFailures(t, late, 0, "nothing has failed yet")
		time.Sleep(20 * time.Millisecond)
		second := mustClaim(t, h.Queue, long, id)
		wantFailures(t, second, 1, "the first lease ran out")
		if err := h.Queue.Fail(ctx, late, 0); !errors.Is(err, queue.ErrLeaseLost) {
			t.Fatalf("Fail from the late worker: got %v, want ErrLeaseLost", err)
		}
		if err := h.Queue.Release(ctx, second, 0); err != nil {
			t.Fatalf("Release: %v", err)
		}
		wantFailures(t, mustClaim(t, h.Queue, long, id), 1, "one try failed, and its claim was then handed back")
	})

	t.Run("concurrent claims hand each job out once", func(t *testing.T) {
		h := newHarness(t)
		const jobs, claimers = 24, 4
		want := map[uuid.UUID]bool{}
		for i := 0; i < jobs; i++ {
			want[h.Enqueue(t, key())] = true
		}
		var mu sync.Mutex
		got := map[uuid.UUID]int{}
		var wg sync.WaitGroup
		for c := 0; c < claimers; c++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Bounded, so a queue that hands jobs out again fails here instead of
				// looping forever.
				for i := 0; i < jobs; i++ {
					j, ok, err := h.Queue.Claim(ctx, long)
					if err != nil {
						t.Errorf("Claim: %v", err)
						return
					}
					if !ok {
						return
					}
					mu.Lock()
					got[j.ID]++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if len(got) != jobs {
			t.Errorf("%d distinct jobs claimed; want %d", len(got), jobs)
		}
		for id, n := range got {
			if !want[id] || n != 1 {
				t.Errorf("job %v claimed %d times (known: %v); want once", id, n, want[id])
			}
		}
	})
}

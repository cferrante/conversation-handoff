// Package app wires the parts into the programs that run: the API and the worker.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/queue/pgqueue"
	"github.com/cferrante/conversation-handoff/internal/sender"
	"github.com/cferrante/conversation-handoff/internal/webhook"
	"github.com/cferrante/conversation-handoff/internal/worker"
)

// Lease is how long a worker holds a job before another worker may claim it.
const Lease = 30 * time.Second

// ReleaseDelay keeps back a job whose conversation another worker still holds, so other
// conversations' jobs are claimed meanwhile. One second is a starting value, short against
// the lease; the two are tuned together once real handler times exist (decision 006).
const ReleaseDelay = time.Second

// API serves POST /webhook: the signature check, then the save.
func API(db *pgxpool.Pool, secret []byte) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /webhook", webhook.RequireSignature(secret, &webhook.Receiver{DB: db}))
	return mux
}

// Worker handles jobs: the intent rules, then the stub AI, then the sender, which sends
// through the provider at providerURL.
func Worker(db *pgxpool.Pool, providerURL string) *worker.Worker {
	h := &conversation.Handler{
		DB:     db,
		AI:     ai.Stub{},
		Sender: &sender.Sender{DB: db, Provider: &provider.HTTPClient{BaseURL: providerURL}},
	}
	return &worker.Worker{DB: db, Queue: &pgqueue.Queue{DB: db}, Handle: h.Handle, Lease: Lease, ReleaseDelay: ReleaseDelay}
}

// Serve listens on 127.0.0.1:port until ctx ends, then shuts down within five seconds.
func Serve(ctx context.Context, port int, h http.Handler) error {
	srv := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", port), Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

// RunWorker handles jobs until ctx ends, pausing briefly whenever none is ready. A failed job
// is logged and left for its lease to run out, then tried again.
func RunWorker(ctx context.Context, w *worker.Worker) {
	for ctx.Err() == nil {
		worked, err := w.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("worker: job failed; it will be tried again", "err", err)
		}
		if !worked {
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

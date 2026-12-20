// Package app wires the parts into the programs that run: the API and the worker.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/queue/pgqueue"
	"github.com/cferrante/conversation-handoff/internal/sender"
	"github.com/cferrante/conversation-handoff/internal/webhook"
	"github.com/cferrante/conversation-handoff/internal/worker"
)

// ModelLimit is how long a model has for one answer.
const ModelLimit = 60 * time.Second

// Lease is how long a worker holds a job before another worker may claim it. It is written as the
// longest waits of one try, with 20 s for the rest, so it can't fall behind them.
const Lease = ModelLimit + provider.Timeout + 20*time.Second

// ReleaseDelay keeps back a job whose conversation another worker still holds, so other
// conversations' jobs are claimed meanwhile. One second is a starting value, short against
// the lease; the two are tuned together once real handler times exist (decision 006).
const ReleaseDelay = time.Second

// RetryWaits are the waits between a failed message's tries: five tries in all, then a person
// has it, about 3 to 4 minutes after it came, or under 9 if each try waits for a model that
// never answers. They are starting values, to be tuned once there are real failures to look at
// (decision 009).
var RetryWaits = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 135 * time.Second}

// API serves POST /webhook: the signature check, then the save.
func API(db *pgxpool.Pool, secret []byte) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /webhook", webhook.RequireSignature(secret, &webhook.Receiver{DB: db}))
	return mux
}

// ChooseAI returns what answers customers, and how to say so in a sentence. The stub answers only
// when no model was chosen: it never stands in for one (decision 012).
func ChooseAI(m config.Model) (ai.Replier, string, error) {
	if m.IsSet() {
		return &ai.Client{URL: m.URL, Name: m.Name, APIKey: m.APIKey, Timeout: ModelLimit},
			fmt.Sprintf("the model %s at %s", m.Name, m.URL), nil
	}
	return ai.Stub{}, "a stub, not a model: every message gets the same reply (MODEL_URL and MODEL_NAME choose a model)", nil
}

// Worker handles jobs: the intent rules, then the AI, then the sender, which sends through the
// provider at providerURL.
func Worker(db *pgxpool.Pool, providerURL string, replier ai.Replier) *worker.Worker {
	h := &conversation.Handler{
		DB:     db,
		AI:     replier,
		Sender: &sender.Sender{DB: db, Provider: &provider.HTTPClient{BaseURL: providerURL}},
	}
	return &worker.Worker{DB: db, Queue: &pgqueue.Queue{DB: db}, Handle: h.Handle, Lease: Lease, ReleaseDelay: ReleaseDelay,
		RetryWaits: RetryWaits, GiveUp: h.GiveUp}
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

// RunWorker handles jobs until ctx ends, pausing briefly whenever none is ready. Each failed
// try is logged with its message and its number.
func RunWorker(ctx context.Context, w *worker.Worker) {
	for ctx.Err() == nil {
		worked, err := w.RunOnce(ctx)
		// A failed try is logged even if the worker was stopped meanwhile: the stop isn't why it
		// failed. Any other error is skipped once stopping, which may have caused it.
		var try *worker.TryError
		switch {
		case errors.As(err, &try):
			slog.Error("worker: try failed", "job", try.Job, "message", try.Message, "try", try.Try, "of", try.Of, "err", err)
		case err != nil && ctx.Err() == nil:
			slog.Error("worker: run failed", "err", err)
		}
		if !worked {
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

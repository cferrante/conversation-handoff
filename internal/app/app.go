// Package app wires the parts into the programs that run: the API and the worker.
package app

import (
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
	return &worker.Worker{DB: db, Queue: &pgqueue.Queue{DB: db}, Handle: h.Handle, Lease: Lease}
}

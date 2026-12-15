// Package fakeprovider is a local stand-in for the SMS provider: it accepts sends, sends a
// message with a key it has seen no more than once, and lists what it sent. Real SMS needs
// carrier registration, so the system is built and tested against this first.
package fakeprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/cferrante/conversation-handoff/internal/provider"
	"github.com/cferrante/conversation-handoff/internal/webhook"
)

// Server is the fake provider's HTTP API: POST /messages sends, GET /messages lists.
type Server struct {
	mu   sync.Mutex
	sent []provider.Message
	keys map[string]bool
}

func New() *Server { return &Server{keys: map[string]bool{}} }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/messages" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.accept(w, r)
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.Sent())
	default:
		http.Error(w, "use GET or POST", http.StatusMethodNotAllowed)
	}
}

func (s *Server) accept(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(provider.IdempotencyHeader)
	if key == "" {
		http.Error(w, provider.IdempotencyHeader+" is required", http.StatusBadRequest)
		return
	}
	var m provider.Message
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&m); err != nil {
		http.Error(w, "body is not a JSON message", http.StatusBadRequest)
		return
	}
	m.Key = key
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.keys[key] {
		s.keys[key] = true
		s.sent = append(s.sent, m)
	}
	w.WriteHeader(http.StatusAccepted)
}

// Sent lists what was sent, in order, each key once.
func (s *Server) Sent() []provider.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]provider.Message(nil), s.sent...)
}

// Deliver posts an inbound message to the webhook at url, signed with secret, as the
// provider does when a customer texts a brand. Any answer but 200 is an error.
func (s *Server) Deliver(ctx context.Context, url string, secret []byte, m webhook.Inbound) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(webhook.SignatureHeader, webhook.Sign(secret, body))
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("fakeprovider: deliver: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fakeprovider: deliver %s: webhook answered %s", m.ProviderMessageID, resp.Status)
	}
	return nil
}

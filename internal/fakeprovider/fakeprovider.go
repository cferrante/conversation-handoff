// Package fakeprovider is a local stand-in for the SMS provider: it accepts sends, sends a
// message with a key it has seen no more than once, and lists what it sent. Real SMS needs
// carrier registration, so the system is built and tested against this first.
package fakeprovider

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/cferrante/conversation-handoff/internal/provider"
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

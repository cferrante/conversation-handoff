package provider_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/provider"
)

// The sender records a send as confirmed only when Send returns nil, so any answer but 2xx
// must come back as an error, or a failed send would never be retried. The provider's reason
// can repeat the customer's text, so it is kept out of the error's own text, which gets logged.
func TestAnAnswerOtherThan2xxIsAnError(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "the provider's reason", code)
		}))
		m := provider.Message{Key: "reply-to-SM-1", From: "+15550199", To: "+15550100", Body: "hi"}
		err := (&provider.HTTPClient{BaseURL: srv.URL}).Send(context.Background(), m)
		srv.Close()
		if err == nil {
			t.Errorf("answer %d: Send returned nil; want an error", code)
			continue
		}
		var answer *provider.AnswerError
		if !errors.As(err, &answer) || answer.Status != code || answer.Detail() != "the provider's reason" {
			t.Errorf("answer %d: error %#v doesn't carry the status and the provider's reason", code, err)
		}
		if text := err.Error(); !strings.Contains(text, strconv.Itoa(code)) || strings.Contains(text, "reason") {
			t.Errorf("answer %d: error text %q; want the status and not the provider's reason", code, text)
		}
	}
}

// The provider drops a repeated send by its idempotency key, so the key must go out in its
// header, with the message as JSON at POST /messages.
func TestASendCarriesItsKeyAndMessage(t *testing.T) {
	var got struct {
		method, path, idempotency, body string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.idempotency, got.body = r.Method, r.URL.Path, r.Header.Get(provider.IdempotencyHeader), string(b)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	m := provider.Message{Key: "reply-to-SM-1", From: "+15550199", To: "+15550100", Body: "hi"}
	if err := (&provider.HTTPClient{BaseURL: srv.URL}).Send(context.Background(), m); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := `{"from":"+15550199","to":"+15550100","body":"hi"}`
	if got.method != http.MethodPost || got.path != "/messages" || got.idempotency != m.Key || got.body != want {
		t.Fatalf("got %s %s with idempotency %q and body %s; want POST /messages with %q and %s",
			got.method, got.path, got.idempotency, got.body, m.Key, want)
	}
}

package webhook_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/webhook"
)

const body = `{"provider_message_id":"SM-1","from":"+15550100","to":"+15550199","body":"hello"}`

// recorder stands in for the handler that saves the message: it notes whether it was
// reached and what body it got.
type recorder struct {
	called bool
	body   string
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.called = true
	b, _ := io.ReadAll(req.Body)
	r.body = string(b)
	w.WriteHeader(http.StatusOK)
}

func post(t *testing.T, h http.Handler, body, signature string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	if signature != "" {
		req.Header.Set(webhook.SignatureHeader, signature)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Criterion 1: a request whose signature is missing or doesn't match its body is refused
// with 401 and never reaches the handler that saves it.
func TestUnsignedOrMissignedRequestsAreRefused(t *testing.T) {
	secret := []byte("the-secret")
	for name, sig := range map[string]string{
		"missing":             "",
		"wrong secret":        webhook.Sign([]byte("another-secret"), []byte(body)),
		"signed another body": webhook.Sign(secret, []byte(`{"body":"something else"}`)),
		"no sha256= prefix":   strings.TrimPrefix(webhook.Sign(secret, []byte(body)), "sha256="),
		"not hex":             "sha256=zz",
		"truncated":           "sha256=abcd",
	} {
		t.Run(name, func(t *testing.T) {
			next := &recorder{}
			rec := post(t, webhook.RequireSignature(secret, next), body, sig)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
			if next.called {
				t.Error("the request reached the handler that saves messages")
			}
		})
	}
}

func TestACorrectlySignedRequestPassesWithItsBody(t *testing.T) {
	secret := []byte("the-secret")
	next := &recorder{}
	rec := post(t, webhook.RequireSignature(secret, next), body, webhook.Sign(secret, []byte(body)))
	if rec.Code != http.StatusOK || !next.called {
		t.Fatalf("status = %d, reached handler = %v; want 200 and reached", rec.Code, next.called)
	}
	if next.body != body {
		t.Errorf("the handler got body %q, want the request's body", next.body)
	}
}

// With no secret set, everything is refused: an empty key would let anyone sign.
func TestNoSecretRefusesEverything(t *testing.T) {
	next := &recorder{}
	rec := post(t, webhook.RequireSignature(nil, next), body, webhook.Sign(nil, []byte(body)))
	if rec.Code != http.StatusUnauthorized || next.called {
		t.Fatalf("status = %d, reached handler = %v; want 401 and not reached", rec.Code, next.called)
	}
}

func TestAnOversizedBodyIsRefused(t *testing.T) {
	secret := []byte("the-secret")
	big := strings.Repeat("x", webhook.MaxBody+1)
	next := &recorder{}
	rec := post(t, webhook.RequireSignature(secret, next), big, webhook.Sign(secret, []byte(big)))
	if rec.Code != http.StatusRequestEntityTooLarge || next.called {
		t.Fatalf("status = %d, reached handler = %v; want 413 and not reached", rec.Code, next.called)
	}
}

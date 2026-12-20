package provider_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/cferrante/conversation-handoff/internal/apierror"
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
		var answer *apierror.AnswerError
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

// A redirect is not an acceptance. Followed, it would turn the send into a GET of another page,
// whose 200 would be taken as the provider's confirmation.
func TestARedirectIsNotAConfirmedSend(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("POST /messages", http.RedirectHandler("/login", http.StatusFound))
	var followed atomic.Bool
	mux.HandleFunc("/login", func(http.ResponseWriter, *http.Request) { followed.Store(true) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	err := (&provider.HTTPClient{BaseURL: srv.URL}).Send(context.Background(), provider.Message{Key: "k"})
	var answer *apierror.AnswerError
	if !errors.As(err, &answer) || answer.Status != http.StatusFound || followed.Load() {
		t.Errorf("a redirected send: error %v, followed %v; want an error with the status 302, not followed", err, followed.Load())
	}
}

// Go's own errors quote what the provider sent: a Location it can't parse, or an answer that
// isn't HTTP. The quote is kept for the handoff and stays out of the error's text.
func TestAnUnreadableAnswerIsNotQuotedInTheError(t *testing.T) {
	for name, raw := range map[string]string{
		"a bad Location": "HTTP/1.1 302 Found\r\nLocation: http://[my card is 4111\r\nContent-Length: 0\r\n\r\n",
		"a Location":     "HTTP/1.1 302 Found\r\nLocation: http://127.0.0.1:1/?text=4111\r\nContent-Length: 0\r\n\r\n",
		"not HTTP":       "my card is 4111\r\n\r\n",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.WriteString(conn, raw)
			_ = conn.Close()
		}))
		err := (&provider.HTTPClient{BaseURL: srv.URL}).Send(context.Background(), provider.Message{Key: "k"})
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "4111") {
			t.Errorf("%s: error %v; want one that doesn't quote the answer", name, err)
		}
	}
}

// The handoff keeps 500 characters, and a character can take four bytes.
func TestEnoughOfALongAnswerIsRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, strings.Repeat("\U0001F600", 600), http.StatusBadGateway)
	}))
	defer srv.Close()
	err := (&provider.HTTPClient{BaseURL: srv.URL}).Send(context.Background(), provider.Message{Key: "k"})
	var answer *apierror.AnswerError
	if !errors.As(err, &answer) {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(answer.Answer); n < 500 {
		t.Errorf("%d characters of the answer were read; want at least 500", n)
	}
}

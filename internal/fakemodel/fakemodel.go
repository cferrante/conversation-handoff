// Package fakemodel is a local stand-in for a model's API, of the OpenAI chat shape. It gives the
// answers it is told to, so what the system does with a model is tested without one.
package fakemodel

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Asked is one request, as the model would see it.
type Asked struct {
	Key          string // the API key, empty if none was sent
	Model        string
	Instructions string // the system message, which holds the facts
	Customer     string // the customer's messages, one to a line
}

// Response is what the fake does with a request.
type Response struct {
	Text     string        // what the model writes; see Answer and Handoff
	CutOff   bool          // the model was stopped before it finished
	NoTokens bool          // leave the token counts out
	Status   int           // other than 0 or 200, the API refuses, with Text as its reason
	After    time.Duration // answer only after this long, or never if the caller leaves first
}

// The tokens every answer reports.
const TokensRead, TokensWritten = 205, 21

// Server is the fake API. Respond decides each response; call is 1 for the first request.
type Server struct {
	Respond func(call int, a Asked) Response

	mu    sync.Mutex
	asked []Asked
}

// Always responds to every request with r.
func Always(r Response) *Server {
	return &Server{Respond: func(int, Asked) Response { return r }}
}

// Answer is the text of a model that answers from the named facts. It quotes the first one's
// text, as the request gave it, or quotes nothing if the request has no such fact.
func Answer(reply string, facts ...string) string { return text("answer", reply, facts) }

// quoteMark stands for the quote in Answer's text until the server knows the request's facts.
const quoteMark = "quote-of-the-first-fact"

// Handoff is the text of a model that hands off, with a reply beside it if one is given.
func Handoff(reply string) string { return text("handoff", reply, nil) }

func text(action, reply string, facts []string) string {
	if facts == nil {
		facts = []string{}
	}
	quote := ""
	if action == "answer" {
		quote = quoteMark
	}
	b, _ := json.Marshal(map[string]any{"asked": "", "quote": quote, "action": action, "reply": reply, "facts": facts})
	return string(b)
}

// Asked lists the requests so far, in order.
func (s *Server) Asked() []Asked {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Asked(nil), s.asked...)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		http.Error(w, "body is not a JSON request", http.StatusBadRequest)
		return
	}
	a := Asked{Key: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), Model: body.Model}
	for _, m := range body.Messages {
		if m.Role == "system" {
			a.Instructions += m.Content
		} else {
			a.Customer = strings.TrimPrefix(a.Customer+"\n"+m.Content, "\n")
		}
	}
	s.mu.Lock()
	s.asked = append(s.asked, a)
	call := len(s.asked)
	s.mu.Unlock()

	resp := s.Respond(call, a)
	resp.Text = quoted(resp.Text, a.Instructions)
	select {
	case <-time.After(resp.After):
	case <-r.Context().Done():
		return
	}
	if resp.Status != 0 && resp.Status != http.StatusOK {
		http.Error(w, resp.Text, resp.Status)
		return
	}
	finish := "stop"
	if resp.CutOff {
		finish = "length"
	}
	out := map[string]any{"choices": []any{map[string]any{"finish_reason": finish,
		"message": map[string]string{"role": "assistant", "content": resp.Text}}}}
	if !resp.NoTokens {
		out["usage"] = map[string]int{"prompt_tokens": TokensRead, "completion_tokens": TokensWritten}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// quoted puts the text of the first fact an answer names in place of its quote mark. The
// instructions list each fact on a line of its own, as name: text.
func quoted(text, instructions string) string {
	var answer struct {
		Facts []string `json:"facts"`
	}
	if !strings.Contains(text, quoteMark) || json.Unmarshal([]byte(text), &answer) != nil {
		return text
	}
	body := ""
	for _, line := range strings.Split(instructions, "\n") {
		if len(answer.Facts) > 0 && strings.HasPrefix(line, answer.Facts[0]+": ") {
			body = strings.TrimPrefix(line, answer.Facts[0]+": ")
		}
	}
	b, _ := json.Marshal(body)
	return strings.Replace(text, `"`+quoteMark+`"`, string(b), 1)
}

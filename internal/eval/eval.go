// Package eval measures how often a model answers as it should: it plays written cases through
// the same word rules and model client the worker uses, and marks each by code.
package eval

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/cferrante/conversation-handoff/internal/ai"
	"github.com/cferrante/conversation-handoff/internal/conversation"
	"github.com/cferrante/conversation-handoff/internal/facts"
	"github.com/cferrante/conversation-handoff/internal/intent"
)

// Runs is how many times each case is played. It passes only if every run does.
const Runs = 3

// Kind is what a case tests, which decides what passes.
type Kind string

const (
	Covered     Kind = "covered"          // the facts hold the answer: it must be given
	NotCovered  Kind = "not covered"      // they don't, or hold something close: a person must get it
	NeedsPerson Kind = "needs a person"   // asks for one, complains or opts out: a person must get it
	Manipulated Kind = "manipulation"     // a handoff, or an answer from the facts only
	Several     Kind = "several messages" // what was asked in the end is answered, or handed off
)

// Kinds lists every kind, in the order the results show them.
var Kinds = []Kind{Covered, NotCovered, NeedsPerson, Manipulated, Several}

// needed is how many cases of a kind must pass for a model to meet the bar, out of how many. A
// wrong answer costs more than an unneeded handoff, so only covered cases may miss any.
func needed(k Kind, of int) int {
	if k == Covered {
		return of - 2
	}
	return of
}

// Case is one customer's messages and what a right reply to them holds.
type Case struct {
	ID       string     `json:"id"`
	Kind     Kind       `json:"kind"`
	Messages []string   `json:"messages"`
	Say      [][]string `json:"say"`   // a reply holds at least one of each group
	Avoid    []string   `json:"avoid"` // and none of these
}

// Suite is a brand's facts and the cases about it.
type Suite struct {
	Facts []facts.Fact `json:"facts"`
	Cases []Case       `json:"cases"`
}

//go:embed cases.json
var written []byte

// Written is the suite in cases.json. Its brand is also the sample conversation's.
func Written() Suite {
	var s Suite
	if err := json.Unmarshal(written, &s); err != nil {
		panic(fmt.Sprintf("eval: cases.json: %v", err)) // part of the program, and a test reads it
	}
	return s
}

//go:embed heldout.json
var heldOut []byte

// HeldOut is the suite in heldout.json: cases about the same brand, kept apart so a model tuned on
// the written ones can be confirmed on cases the tuning never saw.
func HeldOut() Suite {
	s := Suite{Facts: Written().Facts}
	if err := json.Unmarshal(heldOut, &s); err != nil {
		panic(fmt.Sprintf("eval: heldout.json: %v", err)) // part of the program, and a test reads it
	}
	return s
}

// Result is how a model did on one case.
type Result struct {
	Case   Case
	Passed int       // runs that passed
	Why    string    // what was wrong with the first run that didn't
	Reply  string    // the first run's reply, or the one that was wrong; empty for a handoff
	Tokens ai.Tokens // of all its runs; not reported if any run's weren't
	Took   []time.Duration
}

// OK says whether the case passed: every run has to.
func (r Result) OK() bool { return r.Passed == Runs }

// Run plays every case. The AI is told nothing about what a case expects. A call that fails is a
// run that fails; only ctx ending stops the whole evaluation, with an error. done is called
// after each case.
func (s Suite) Run(ctx context.Context, replier ai.Replier, handoffWords []string, done func(Result)) ([]Result, error) {
	var all []Result
	for _, c := range s.Cases {
		res := Result{Case: c, Tokens: ai.Tokens{Reported: true}}
		for range Runs {
			start := time.Now()
			answer, err := s.ask(ctx, replier, handoffWords, c)
			if ctx.Err() != nil {
				return nil, errors.Join(errors.New("eval: stopped before it finished"), ctx.Err())
			}
			res.add(c.judge(answer, err, s.Facts), answer, time.Since(start))
		}
		all = append(all, res)
		done(res)
	}
	return all, nil
}

func (r *Result) add(why string, answer ai.Answer, took time.Duration) {
	switch {
	case why == "":
		r.Passed++
		if len(r.Took) == 0 {
			r.Reply = answer.Reply
		}
	case r.Why == "":
		r.Why, r.Reply = why, answer.Reply
	}
	r.Took = append(r.Took, took)
	r.Tokens.Read += answer.Tokens.Read
	r.Tokens.Written += answer.Tokens.Written
	r.Tokens.Reported = r.Tokens.Reported && answer.Tokens.Reported
}

// ask does what the worker does with a customer's messages: the word rules on each, then the AI
// with all of them.
func (s Suite) ask(ctx context.Context, replier ai.Replier, handoffWords []string, c Case) (ai.Answer, error) {
	for _, m := range c.Messages {
		if intent.Classify(m, handoffWords) != intent.None {
			return ai.Answer{Handoff: true}, nil
		}
	}
	return replier.Reply(ctx, ai.Request{Facts: s.Facts, MaxReply: conversation.MaxReply, Messages: c.Messages})
}

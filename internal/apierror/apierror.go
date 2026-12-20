// Package apierror keeps what another system answered out of an error's text. The text is what a
// log gets, and an answer can repeat the customer's message, so the answer is kept apart, in
// Detail, for the person who takes the conversation over.
package apierror

import (
	"errors"
	"fmt"
	"net"
	"net/http"
)

// AnswerError is an answer other than 2xx. Its text holds only the status code.
type AnswerError struct {
	Op     string // what was being done, such as "provider: send"
	Status int
	Answer string
}

func (e *AnswerError) Error() string {
	return fmt.Sprintf("%s: answered %d %s", e.Op, e.Status, http.StatusText(e.Status))
}

// Detail is what the other system answered. It must not be logged.
func (e *AnswerError) Detail() string { return e.Answer }

// NoAnswerError is a request that got no answer, or one that isn't readable HTTP. Go's own
// error can quote what the other system sent, so, as in AnswerError, only its Detail holds it.
type NoAnswerError struct {
	op, reason string
	err        error
}

func (e *NoAnswerError) Error() string { return e.op + ": " + e.reason }
func (e *NoAnswerError) Unwrap() error { return e.err }

// Detail is the whole error. It must not be logged.
func (e *NoAnswerError) Detail() string { return e.err.Error() }

// NoAnswer says why a request got no answer, from the error Go gave for it.
func NoAnswer(op string, err error) error {
	var timeout interface{ Timeout() bool }
	var network *net.OpError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return &NoAnswerError{op, "no answer in time", err}
	case errors.As(err, &network): // refused, reset, unreachable: it quotes only an address
		return &NoAnswerError{op, network.Error(), err}
	}
	return &NoAnswerError{op, "the answer couldn't be read", err}
}

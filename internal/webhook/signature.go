// Package webhook receives inbound messages from the SMS provider.
package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
)

// SignatureHeader carries "sha256=" and the hex HMAC-SHA256 of the raw body.
const SignatureHeader = "X-Webhook-Signature"

// MaxBody is the largest request body accepted, in bytes.
const MaxBody = 64 << 10

const prefix = "sha256="

// Sign returns the signature header value for body.
func Sign(secret, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return prefix + hex.EncodeToString(m.Sum(nil))
}

// RequireSignature passes on only requests whose body is signed with secret, before anything
// reads or saves them; the rest get 401. With no secret every request is refused, since an
// empty key would let anyone sign. The signature covers the raw bytes as received, and is
// compared in constant time so its timing reveals nothing.
func RequireSignature(secret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "can't read request body", http.StatusBadRequest)
			return
		}
		if !valid(secret, body, r.Header.Get(SignatureHeader)) {
			http.Error(w, "bad or missing signature", http.StatusUnauthorized)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

func valid(secret, body []byte, header string) bool {
	if len(secret) == 0 || !strings.HasPrefix(header, prefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return hmac.Equal(got, m.Sum(nil))
}

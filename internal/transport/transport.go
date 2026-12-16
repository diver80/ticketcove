// Package transport carries a REST call to a ticket system. Clients build
// requests against a Doer and do not care whether an API token or a signed-in
// browser session authenticates them.
package transport

import (
	"context"
	"errors"
	"fmt"
)

// Request is one REST call. Path is relative to the source's base URL.
type Request struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Header map[string]string `json:"header,omitempty"`
	Body   string            `json:"body,omitempty"`
}

// Response is the answer to a Request.
type Response struct {
	Status int
	Body   []byte
}

// Doer runs a Request against one source.
type Doer interface {
	Do(ctx context.Context, req Request) (Response, error)
}

// ErrLoginRequired means the source did not accept the call because nobody
// is signed in (any more).
var ErrLoginRequired = errors.New("sign-in required")

// StatusError describes an answer the caller did not expect.
type StatusError struct {
	Status int
	Detail string
}

func (e *StatusError) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Detail)
}

// NewStatusError builds a StatusError with a short excerpt of the body.
func NewStatusError(resp Response) *StatusError {
	detail := string(resp.Body)
	if len(detail) > 200 {
		detail = detail[:200] + "…"
	}
	return &StatusError{Status: resp.Status, Detail: detail}
}

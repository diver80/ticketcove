package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Evaluator is the part of a web page a Session needs; *mygo.Page is one.
type Evaluator interface {
	// EvalContext runs code as the body of an async function in the page
	// and returns its JSON-decoded result.
	EvalContext(ctx context.Context, code string) (any, error)
	// URL is the address the page shows now.
	URL() string
}

// Session runs requests with fetch inside a page that is signed in to the
// source, so the page's own cookies authenticate them and they are
// same-origin. Nothing of the session leaves the web view.
//
// Do blocks until the page answers: call it from a goroutine, never from the
// UI thread.
type Session struct {
	// BaseURL is the source's scheme://host.
	BaseURL string
	Page    Evaluator
	// PrepareJS are JavaScript statements run before the fetch. They may
	// await, and may add entries to the object `headers`.
	PrepareJS string
}

// sameOrigin reports whether the page at pageURL may fetch from base.
func sameOrigin(pageURL, base string) bool {
	p, err1 := url.Parse(pageURL)
	b, err2 := url.Parse(base)
	if err1 != nil || err2 != nil {
		return false
	}
	return p.Scheme == b.Scheme && strings.EqualFold(p.Host, b.Host)
}

// OnSource reports whether the page currently shows the source itself and
// not, say, the identity provider's sign-in page.
func (s *Session) OnSource() bool { return sameOrigin(s.Page.URL(), s.BaseURL) }

const fetchJS = `const req = %s;
const headers = Object.assign({}, req.header || {});
%s
const r = await fetch(req.path, {
  method: req.method || "GET",
  headers,
  body: req.body ? req.body : undefined,
  credentials: "same-origin",
  redirect: "manual",
});
return {status: r.status, body: await r.text()};`

// Do implements Doer.
func (s *Session) Do(ctx context.Context, req Request) (Response, error) {
	if !strings.HasPrefix(req.Path, "/") || strings.HasPrefix(req.Path, "//") {
		return Response{}, fmt.Errorf("transport: path %q is not relative to the source", req.Path)
	}
	// A page on another origin (the identity provider, a blank page) cannot
	// make the call, and means the user is not signed in.
	if !s.OnSource() {
		return Response{}, ErrLoginRequired
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	raw, err := s.Page.EvalContext(ctx, fmt.Sprintf(fetchJS, payload, s.PrepareJS))
	if err != nil {
		return Response{}, fmt.Errorf("transport: %w", err)
	}
	// Round-trip through JSON: the evaluator hands back generic values.
	data, err := json.Marshal(raw)
	if err != nil {
		return Response{}, err
	}
	var out struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Response{}, fmt.Errorf("transport: unexpected answer from the page: %w", err)
	}
	// Status 0 is a redirect the fetch did not follow: REST calls redirect
	// only to a sign-in page.
	if out.Status == 0 || out.Status == 401 {
		return Response{}, ErrLoginRequired
	}
	return Response{Status: out.Status, Body: []byte(out.Body)}, nil
}

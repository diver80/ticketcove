package transport

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakePage struct {
	url    string
	result any
	err    error
	code   string
}

func (p *fakePage) EvalContext(_ context.Context, code string) (any, error) {
	p.code = code
	return p.result, p.err
}
func (p *fakePage) URL() string { return p.url }

func TestSessionDo(t *testing.T) {
	answer := func(status float64, body string) any { return map[string]any{"status": status, "body": body} }
	cases := []struct {
		name      string
		pageURL   string
		result    any
		evalErr   error
		wantLogin bool
		wantErr   bool
		wantBody  string
	}{
		{name: "ok", pageURL: "https://acme.example/now/nav/ui/home", result: answer(200, `{"a":1}`), wantBody: `{"a":1}`},
		{name: "host compares case-insensitively", pageURL: "https://ACME.example/", result: answer(200, "x"), wantBody: "x"},
		{name: "page on the identity provider", pageURL: "https://login.idp.example/saml", result: answer(200, "x"), wantLogin: true},
		{name: "blank page", pageURL: "about:blank", wantLogin: true},
		{name: "other scheme", pageURL: "http://acme.example/", wantLogin: true},
		{name: "unauthorized", pageURL: "https://acme.example/", result: answer(401, "no"), wantLogin: true},
		{name: "redirect not followed", pageURL: "https://acme.example/", result: answer(0, ""), wantLogin: true},
		{name: "forbidden is not a sign-in problem", pageURL: "https://acme.example/", result: answer(403, "acl"), wantBody: "acl"},
		{name: "script error", pageURL: "https://acme.example/", evalErr: errors.New("TypeError: Load failed"), wantErr: true},
		{name: "unexpected shape", pageURL: "https://acme.example/", result: "nope", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := &fakePage{url: tc.pageURL, result: tc.result, err: tc.evalErr}
			s := &Session{BaseURL: "https://acme.example", Page: page, PrepareJS: `headers["X-Test"] = "1";`}
			resp, err := s.Do(context.Background(), Request{Method: "GET", Path: "/api/x?q=a%20b", Header: map[string]string{"Accept": "application/json"}})
			switch {
			case tc.wantLogin:
				if !errors.Is(err, ErrLoginRequired) {
					t.Fatalf("err = %v, want ErrLoginRequired", err)
				}
			case tc.wantErr:
				if err == nil || errors.Is(err, ErrLoginRequired) {
					t.Fatalf("err = %v, want another error", err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if string(resp.Body) != tc.wantBody {
					t.Fatalf("body = %q, want %q", resp.Body, tc.wantBody)
				}
				for _, want := range []string{`"path":"/api/x?q=a%20b"`, `headers["X-Test"] = "1";`, `redirect: "manual"`} {
					if !strings.Contains(page.code, want) {
						t.Errorf("script lacks %s", want)
					}
				}
			}
		})
	}
}

// A request must never leave the source: the page would send its cookies
// along, or the call would go to a foreign host.
func TestSessionRejectsForeignPaths(t *testing.T) {
	page := &fakePage{url: "https://acme.example/"}
	s := &Session{BaseURL: "https://acme.example", Page: page}
	for _, path := range []string{"https://evil.example/x", "//evil.example/x", "api/x", ""} {
		if _, err := s.Do(context.Background(), Request{Path: path}); err == nil {
			t.Errorf("path %q was accepted", path)
		}
		if page.code != "" {
			t.Fatalf("path %q reached the page", path)
		}
	}
}

// The request is embedded in the script as JSON, so its content cannot
// break out of the string it is in.
func TestSessionEscapesRequest(t *testing.T) {
	page := &fakePage{url: "https://acme.example/", result: map[string]any{"status": 200.0, "body": ""}}
	s := &Session{BaseURL: "https://acme.example", Page: page}
	_, err := s.Do(context.Background(), Request{Path: `/x?q="};alert(1);//`, Body: "</script> "})
	if err != nil {
		t.Fatal(err)
	}
	// The quote is escaped, and neither the raw line separator nor a closing
	// script tag is in the script.
	if !strings.Contains(page.code, `/x?q=\"};alert(1);//`) || strings.Contains(page.code, " ") || strings.Contains(page.code, "</script>") {
		t.Fatalf("request was not escaped:\n%s", page.code)
	}
}

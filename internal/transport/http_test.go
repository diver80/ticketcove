package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPAuthAndHeaders(t *testing.T) {
	var gotAuth, gotBody, gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if r.URL.Path == "/unauth" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	// Cloud Basic Auth
	h := NewHTTP(srv.URL, "alice@example.com", "secret-token")
	resp, err := h.Do(context.Background(), Request{Method: http.MethodPost, Path: "/rest/api/3/search/jql", Body: `{"jql":"x"}`})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || string(resp.Body) != `{"ok":true}` {
		t.Fatalf("resp = %+v", resp)
	}
	if gotAuth != AuthHeader("alice@example.com", "secret-token") || gotContentType != "application/json" || gotBody != `{"jql":"x"}` {
		t.Errorf("auth=%q ct=%q body=%q", gotAuth, gotContentType, gotBody)
	}

	// Data Center Bearer PAT
	dc := NewHTTP(srv.URL, "", "pat-123")
	if _, err := dc.Do(context.Background(), Request{Method: http.MethodGet, Path: "/rest/api/2/myself"}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer pat-123" {
		t.Errorf("dc auth = %q", gotAuth)
	}

	// 401 maps to ErrLoginRequired
	if _, err := dc.Do(context.Background(), Request{Method: http.MethodGet, Path: "/unauth"}); !errors.Is(err, ErrLoginRequired) {
		t.Errorf("401 err = %v, want ErrLoginRequired", err)
	}

	// Absolute URL rejected
	if _, err := dc.Do(context.Background(), Request{Method: http.MethodGet, Path: "https://evil.example/x"}); err == nil {
		t.Error("absolute path accepted")
	}
}

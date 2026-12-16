package transport

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxHTTPResponseBytes = 8 << 20

// HTTP executes REST calls directly from Go using a Jira API token
// (Basic Auth when Email is set for Jira Cloud, or Bearer PAT when Email is
// empty for Jira Data Center).
type HTTP struct {
	BaseURL string
	Email   string
	Token   string
	Client  *http.Client
}

// NewHTTP builds an HTTP Doer with a pooled transport that respects proxy env vars.
func NewHTTP(baseURL, email, token string) *HTTP {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 20
	tr.MaxIdleConnsPerHost = 10
	return &HTTP{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Email:   strings.TrimSpace(email),
		Token:   strings.TrimSpace(token),
		Client:  &http.Client{Transport: tr, Timeout: 20 * time.Second},
	}
}

// AuthHeader returns the Authorization header value for email/token.
func AuthHeader(email, token string) string {
	email = strings.TrimSpace(email)
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	if email == "" {
		return "Bearer " + token
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(email+":"+token))
}

// Do implements Doer.
func (h *HTTP) Do(ctx context.Context, req Request) (Response, error) {
	if !strings.HasPrefix(req.Path, "/") || strings.HasPrefix(req.Path, "//") {
		return Response{}, fmt.Errorf("transport: path %q is not relative to the source", req.Path)
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if req.Body != "" {
		body = bytes.NewBufferString(req.Body)
	}
	fullURL := strings.TrimRight(h.BaseURL, "/") + req.Path
	httpReq, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return Response{}, fmt.Errorf("transport: %w", err)
	}
	for k, v := range req.Header {
		httpReq.Header.Set(k, v)
	}
	if httpReq.Header.Get("Accept") == "" {
		httpReq.Header.Set("Accept", "application/json")
	}
	if req.Body != "" && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if auth := AuthHeader(h.Email, h.Token); auth != "" {
		httpReq.Header.Set("Authorization", auth)
	}
	client := h.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("transport: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
	if err != nil {
		return Response{}, fmt.Errorf("transport: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return Response{}, ErrLoginRequired
	}
	return Response{Status: resp.StatusCode, Body: data}, nil
}

package chat

import (
	"context"
	"net/http"
	"strings"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/upstream"
)

const maxRequestSize = 96 << 20

// Some desktop builds send a Chat Completions probe even for Responses
// models. Only the exact connection test is accepted at these paths.
func probeOnly(path string) bool {
	return path == "/v1/chat/completions" || path == "/v1/responses/chat/completions" || path == "/v1"
}

func (p *Proxy) authorize(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && (path == "/v1/responses" || path == "/v1/responses/compact" || probeOnly(path)):
	case r.Method == http.MethodGet && path == "/v1/models":
	case strings.HasSuffix(path, "/chat/completions"):
		p.fail(w, "local", 400, "protocol", "Enable OpenAI Responses API in WorkBuddy. Chat Completions is not supported.")
		return false
	default:
		p.fail(w, "local", 404, "route", "Use http://"+p.host+"/v1 with OpenAI Responses API enabled, or the full /v1/responses endpoint.")
		return false
	}
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || strings.TrimSpace(auth[0][7:]) == "" {
		p.fail(w, "local", 401, "auth", "Enter an OpenAI API key in WorkBuddy.")
		return false
	}
	return true
}

// Construct a new request to a fixed origin. Host, cookies and other client
// headers outside the allowlist are never forwarded.
func (p *Proxy) prepareRequest(ctx context.Context, w http.ResponseWriter, r *http.Request) (*http.Request, *connectionProbe) {
	path := r.URL.Path
	target := p.ModelOverride()
	req, err := http.NewRequestWithContext(ctx, r.Method, upstream.BaseURL+path, nil)
	if err != nil {
		p.fail(w, "local", 400, "route", "Invalid request.")
		return nil, nil
	}
	for _, key := range []string{"Authorization", "Accept", "OpenAI-Organization", "OpenAI-Project", "OpenAI-Beta", "X-Client-Request-Id", "Idempotency-Key"} {
		if v := r.Header.Get(key); v != "" {
			req.Header.Set(key, v)
		}
	}
	req.Header.Set("User-Agent", "WorkBuddyLocalProxy/"+buildinfo.Version)
	if r.Method == http.MethodGet {
		return req, nil
	}

	if r.ContentLength > maxRequestSize {
		p.fail(w, "local", 413, "size", "Request exceeds 96 MiB.")
		return nil, nil
	}
	if enc := r.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
		p.fail(w, "local", 415, "format", "Expected uncompressed JSON.")
		return nil, nil
	}
	req.Header.Set("Content-Type", "application/json")
	if path != "/v1/responses/compact" {
		test, err := inspectProbe(r)
		if err != nil {
			p.fail(w, "local", 400, "format", "Could not read request.")
			return nil, nil
		}
		if test != nil {
			test.prepare(req)
			return req, test
		}
		if probeOnly(path) {
			p.fail(w, "local", 400, "protocol", "Only WorkBuddy connection tests use this route. Enable OpenAI Responses API for chat.")
			return nil, nil
		}
	}
	req.Body = http.MaxBytesReader(w, r.Body, maxRequestSize)
	req.ContentLength = r.ContentLength
	// Connection tests above always check the configured ID, even while pinned.
	if target != "" && !p.pinRequest(w, req, target) {
		return nil, nil
	}
	return req, nil
}

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var indexPage []byte

const (
	maxDuration    = 30 * time.Minute
	upstreamBase   = "https://api.openai.com"
	maxJSONSize    = 64 << 20
	maxRequestSize = 96 << 20
)

// Aggregate counts only. No URLs, keys, model inputs or responses are recorded.
type status struct {
	Version    string `json:"version"`
	Requests   int    `json:"requests"`
	Patched    int    `json:"patched"`
	LastStatus int    `json:"last_status"`
	LastIssue  string `json:"last_issue"`
	LastKind   string `json:"last_kind"`
	Probes     int    `json:"probes"`
	ProxyPort  int    `json:"proxy_port"`
}

type proxy struct {
	host       string
	transport  http.RoundTripper
	slots      chan struct{}
	diagnostic chan struct{}
	mu         sync.Mutex
	stats      status
}

func newProxy(host string, transport http.RoundTripper) *proxy {
	return &proxy{
		host: host, transport: transport, slots: make(chan struct{}, 8),
		stats: status{Version: version}, diagnostic: make(chan struct{}, 1),
	}
}

func (p *proxy) snapshot() status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *proxy) record(kind string, code, changes int, issue string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stats.Patched += changes
	p.stats.LastStatus = code
	p.stats.LastIssue = issue
	p.stats.LastKind = kind
}

func (p *proxy) fail(w http.ResponseWriter, kind string, code int, issue, message string) {
	p.record(kind, code, 0, issue)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
		"type": "workbuddy_local_proxy", "code": issue, "message": message,
	}})
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")

	// The listener is IPv4 loopback only. Also reject DNS rebinding and cross-site requests.
	if r.Host != p.host || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.RawQuery != "" ||
		(r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+p.host) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/diagnose" {
		p.diagnose(w, r)
		return
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/":
			h.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(indexPage)
			return
		case "/healthz":
			h.Set("Content-Type", "application/json")
			h.Set("X-WorkBuddy-Local-Proxy", "1")
			_ = json.NewEncoder(w).Encode(p.snapshot())
			return
		case "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		http.Error(w, "API access from browser pages is disabled", http.StatusForbidden)
		return
	}

	kind := "local"
	path := r.URL.Path
	probeOnly := path == "/v1/chat/completions" || path == "/v1/responses/chat/completions" || path == "/v1"
	switch {
	case r.Method == http.MethodPost && (path == "/v1/responses" || path == "/v1/responses/compact" || probeOnly):
	case r.Method == http.MethodGet && path == "/v1/models":
	case strings.HasSuffix(path, "/chat/completions"):
		p.fail(w, kind, 400, "protocol", "Enable OpenAI Responses API in WorkBuddy. Chat Completions is not supported.")
		return
	default:
		p.fail(w, kind, 404, "route", "Use http://"+p.host+"/v1 with OpenAI Responses API enabled, or the full /v1/responses endpoint.")
		return
	}
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || strings.TrimSpace(auth[0][7:]) == "" {
		p.fail(w, kind, 401, "auth", "Enter an OpenAI API key in WorkBuddy.")
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		p.fail(w, kind, 503, "busy", "Too many simultaneous requests.")
		return
	}

	// Construct a new request to a fixed origin. Neither Host nor a target URL
	// nor cookies from the client can affect the upstream destination.
	ctx, cancel := context.WithTimeout(r.Context(), maxDuration)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.Method, upstreamBase+path, nil)
	if err != nil {
		p.fail(w, kind, 400, "route", "Invalid request.")
		return
	}
	var test *connectionProbe
	if r.Method == http.MethodPost {
		if r.ContentLength > maxRequestSize {
			p.fail(w, kind, 413, "size", "Request exceeds 96 MiB.")
			return
		}
		if enc := r.Header.Get("Content-Encoding"); enc != "" && enc != "identity" {
			p.fail(w, kind, 415, "format", "Expected uncompressed JSON.")
			return
		}
		if probeOnly || path == "/v1/responses" {
			test, err = inspectProbe(r)
			if err != nil {
				p.fail(w, kind, 400, "format", "Could not read request.")
				return
			}
			if test == nil && probeOnly {
				p.fail(w, kind, 400, "protocol", "Only WorkBuddy connection tests use this route. Enable OpenAI Responses API for chat.")
				return
			}
		}
		if test == nil {
			req.Body = http.MaxBytesReader(w, r.Body, maxRequestSize)
			req.ContentLength = r.ContentLength
		}
		req.Header.Set("Content-Type", "application/json")
	}
	for _, key := range []string{"Authorization", "Accept", "OpenAI-Organization", "OpenAI-Project", "OpenAI-Beta", "X-Client-Request-Id", "Idempotency-Key"} {
		if v := r.Header.Get(key); v != "" {
			req.Header.Set(key, v)
		}
	}
	req.Header.Set("User-Agent", "WorkBuddyLocalProxy/"+version)
	switch {
	case test != nil:
		kind = "probe"
		test.prepare(req)
	case path == "/v1/models":
		kind = "models"
	default:
		kind = "responses"
	}
	p.mu.Lock()
	if test != nil {
		p.stats.Probes++
	}
	p.stats.Requests++
	p.mu.Unlock()
	// RoundTrip does not follow redirects (including 307/308 with a body).
	res, err := p.transport.RoundTrip(req)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			p.fail(w, kind, 413, "size", "Request exceeds 96 MiB.")
		} else {
			p.fail(w, kind, 502, networkIssue(err), "Cannot reach api.openai.com. Check local network diagnostics.")
		}
		return
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		p.fail(w, kind, 502, "upstream", "Unexpected upstream redirect refused.")
		return
	}
	for _, key := range []string{"X-Request-Id", "Retry-After", "OpenAI-Processing-Ms", "X-Ratelimit-Remaining-Requests", "X-Ratelimit-Remaining-Tokens"} {
		if v := res.Header.Get(key); v != "" {
			h.Set(key, v)
		}
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode >= 400 {
		if media == "application/json" {
			h.Set("Content-Type", media)
		} else {
			h.Set("Content-Type", "text/plain; charset=utf-8")
		}
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
		p.record(kind, res.StatusCode, 0, "upstream")
		return
	}
	if test != nil {
		const maxReply = 1 << 20
		data, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
		if err != nil || len(data) > maxReply || media != "application/json" || !test.reply(w, data) {
			p.fail(w, kind, 502, "probe", "OpenAI did not return a completed text response to the connection test.")
			return
		}
		p.record(kind, 200, 0, "")
		return
	}
	switch media {
	case "text/event-stream":
		h.Set("Content-Type", "text/event-stream")
		w.WriteHeader(res.StatusCode)
		_ = http.NewResponseController(w).Flush()
		count, err := forwardSSE(w, res.Body)
		if err != nil {
			p.record(kind, res.StatusCode, count, "stream")
			// Never report a clean EOF for a truncated response.
			panic(http.ErrAbortHandler)
		}
		p.record(kind, res.StatusCode, count, "")
	case "application/json":
		body, err := io.ReadAll(io.LimitReader(res.Body, maxJSONSize+1))
		if err != nil {
			p.fail(w, kind, 502, networkIssue(err), "Upstream response was interrupted.")
			return
		}
		if len(body) > maxJSONSize {
			p.fail(w, kind, 502, "size", "JSON response exceeds 64 MiB. Try streaming.")
			return
		}
		h.Set("Content-Type", "application/json")
		result, patched := normalizeJSON(body)
		n := 0
		if patched {
			n = 1
		}
		p.record(kind, res.StatusCode, n, "")
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(result)
	default:
		p.fail(w, kind, 502, "format", "Expected JSON or an event stream from OpenAI.")
	}
}

func directTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.ResponseHeaderTimeout = 5 * time.Minute
	return t
}

// Package chat adapts OpenAI Responses and Gemini chat for local WorkBuddy clients.
package chat

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"sync"
	"time"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/upstream"
)

//go:embed index.html
var indexPage []byte

// MaxDuration bounds an upstream call, including a streaming response.
const MaxDuration = 30 * time.Minute

// Aggregate counts only. No URLs, keys, model inputs or responses are recorded.
type Status struct {
	Version    string `json:"version"`
	Requests   int    `json:"requests"`
	Patched    int    `json:"patched"`
	LastStatus int    `json:"last_status"`
	LastIssue  string `json:"last_issue"`
	LastKind   string `json:"last_kind"`
	Probes     int    `json:"probes"`
	ProxyPort  int    `json:"proxy_port"`
}

type Proxy struct {
	// Optional per-run hook, installed by the desktop entry point only.
	begin      func(*http.Request) func()
	host       string
	transport  http.RoundTripper
	slots      chan struct{}
	diagnostic chan struct{}
	mu         sync.Mutex
	stats      Status
	override   string
	signatures signatureCache
}

// New serves a single loopback address. The port is only for reporting the
// upstream route on the local status page; transport owns the actual route.
func New(host string, transport http.RoundTripper, proxyPort int) *Proxy {
	return NewDesktop(host, transport, proxyPort, nil)
}

func NewDesktop(host string, transport http.RoundTripper, proxyPort int, begin func(*http.Request) func()) *Proxy {
	return &Proxy{
		begin:      begin,
		host:       host,
		transport:  transport,
		slots:      make(chan struct{}, 8),
		diagnostic: make(chan struct{}, 1),
		stats:      Status{Version: buildinfo.Version, ProxyPort: proxyPort},
	}
}

func (p *Proxy) Snapshot() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *Proxy) record(kind string, code, changes int, issue string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stats.Patched += changes
	p.stats.LastStatus = code
	p.stats.LastIssue = issue
	p.stats.LastKind = kind
}

func (p *Proxy) fail(w http.ResponseWriter, kind string, code int, issue, message string) {
	p.record(kind, code, 0, issue)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
		"type": "workbuddy_local_proxy", "code": issue, "message": message,
	}})
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	if p.serveLocal(w, r) {
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		http.Error(w, "API access from browser pages is disabled", http.StatusForbidden)
		return
	}

	if !p.authorize(w, r) {
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		p.fail(w, "local", 503, "busy", "Too many simultaneous requests.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), MaxDuration)
	defer cancel()
	if geminiRoute(r) {
		p.serveGemini(ctx, w, r)
		return
	}
	req, test := p.prepareRequest(ctx, w, r)
	if req != nil {
		p.forward(w, req, test)
	}
}

// serveLocal handles browser-facing routes without accepting browser calls
// to the authenticated model endpoints.
func (p *Proxy) serveLocal(w http.ResponseWriter, r *http.Request) bool {
	h := w.Header()
	if r.URL.Path == "/diagnose" {
		p.diagnose(w, r)
		return true
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/":
			h.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(indexPage)
			return true
		case "/healthz":
			h.Set("Content-Type", "application/json")
			h.Set("X-WorkBuddy-Local-Proxy", "1")
			_ = json.NewEncoder(w).Encode(p.Snapshot())
			return true
		case "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	return false
}

func (p *Proxy) forward(w http.ResponseWriter, req *http.Request, test *connectionProbe) {
	var kind string
	switch {
	case test != nil:
		kind = "probe"
	case req.URL.Path == "/v1/models":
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
	var accepted func()
	if p.begin != nil && kind == "responses" && req.URL.Path == "/v1/responses" {
		accepted = p.begin(req)
	}
	res, err := p.transport.RoundTrip(req)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			p.fail(w, kind, 413, "size", "Request exceeds 96 MiB.")
		} else {
			p.fail(w, kind, 502, upstream.Issue(err), "Cannot reach api.openai.com. Check local network diagnostics.")
		}
		return
	}
	defer res.Body.Close()
	if accepted != nil && res.StatusCode == http.StatusOK {
		media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if media == "application/json" || media == "text/event-stream" {
			accepted()
		}
	}
	p.writeResponse(w, kind, res, test)
}

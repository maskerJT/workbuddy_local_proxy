// Package chat adapts OpenAI Responses for a local WorkBuddy client.
package chat

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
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

// New serves a single loopback address. The port is only for reporting the
// upstream route on the local status page; transport owns the actual route.
func New(host string, transport http.RoundTripper, proxyPort int) http.Handler {
	return &proxy{
		host:       host,
		transport:  transport,
		slots:      make(chan struct{}, 8),
		diagnostic: make(chan struct{}, 1),
		stats:      status{Version: buildinfo.Version, ProxyPort: proxyPort},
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
	req, test := p.prepareRequest(ctx, w, r)
	if req != nil {
		p.forward(w, req, test)
	}
}

// serveLocal handles browser-facing routes without accepting browser calls
// to the authenticated model endpoints.
func (p *proxy) serveLocal(w http.ResponseWriter, r *http.Request) bool {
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
			_ = json.NewEncoder(w).Encode(p.snapshot())
			return true
		case "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	return false
}

func (p *proxy) forward(w http.ResponseWriter, req *http.Request, test *connectionProbe) {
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
	p.writeResponse(w, kind, res, test)
}

package chat

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"workbuddy_local_proxy/internal/upstream"
)

// Only the status page can initiate a browser diagnostic. It takes no input
// and never shares the headers, body or business counters of a model request.
func (p *Proxy) diagnose(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Values("Origin")
	marker := r.Header.Values("X-WorkBuddy-Diagnostic")
	site := r.Header.Values("Sec-Fetch-Site")
	if r.Method != http.MethodPost || r.ContentLength != 0 || len(r.TransferEncoding) != 0 ||
		len(origin) != 1 || origin[0] != "http://"+p.host ||
		len(marker) != 1 || marker[0] != "1" ||
		len(site) > 1 || (len(site) == 1 && site[0] != "" && site[0] != "same-origin") {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if r.Body != nil && r.Body != http.NoBody {
		b, err := io.ReadAll(io.LimitReader(r.Body, 1))
		if err != nil || len(b) != 0 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}
	select {
	case p.diagnostic <- struct{}{}:
		defer func() { <-p.diagnostic }()
	default:
		http.Error(w, "Diagnostic already running", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	code, issue := p.CheckNetwork(ctx)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": code, "issue": issue})
}

// Use a fresh connection on the configured route, including DNS and TLS.
func (p *Proxy) CheckNetwork(ctx context.Context) (int, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstream.BaseURL+"/v1/models", nil)
	if err != nil {
		return 0, upstream.Issue(err)
	}
	transport := p.transport
	if t, ok := transport.(*http.Transport); ok {
		fresh := t.Clone()
		defer fresh.CloseIdleConnections()
		transport = fresh
	}
	res, err := transport.RoundTrip(req) // Do not follow redirects.
	if err != nil {
		return 0, upstream.Issue(err)
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode == http.StatusUnauthorized && media == "application/json" {
		return res.StatusCode, "reachable"
	}
	return res.StatusCode, "unexpected"
}

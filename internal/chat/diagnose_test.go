package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticPreservesProxyRoute(t *testing.T) {
	// The injected dialer always fails before any socket can be opened.
	dialed := make(chan string, 1)
	transport := &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "127.0.0.1:3128"}),
		DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
			dialed <- addr
			return nil, errors.New("private proxy error")
		},
	}
	w := send(newProxy(testHost, transport), diagnosticRequest())
	select {
	case target := <-dialed:
		if target != "127.0.0.1:3128" {
			t.Fatal("diagnostic bypassed the configured proxy")
		}
	default:
		t.Fatal("diagnostic did not use the supplied transport")
	}
	if w.Code != 200 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("unexpected or unsanitized error")
	}
}

func diagnosticRequest() *http.Request {
	r := request("POST", "/diagnose")
	r.Header.Set("Origin", "http://"+testHost)
	r.Header.Set("X-WorkBuddy-Diagnostic", "1")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func TestDiagnosticGuards(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("rejected diagnostic made an upstream request")
		return nil, nil
	}))
	for name, change := range map[string]func(*http.Request){
		"GET":              func(r *http.Request) { r.Method = "GET" },
		"missing origin":   func(r *http.Request) { r.Header.Del("Origin") },
		"wrong origin":     func(r *http.Request) { r.Header.Set("Origin", "https://"+testHost) },
		"repeated origin":  func(r *http.Request) { r.Header.Add("Origin", "http://example.invalid") },
		"missing marker":   func(r *http.Request) { r.Header.Del("X-WorkBuddy-Diagnostic") },
		"wrong marker":     func(r *http.Request) { r.Header.Set("X-WorkBuddy-Diagnostic", "0") },
		"repeated marker":  func(r *http.Request) { r.Header.Add("X-WorkBuddy-Diagnostic", "1") },
		"other site":       func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"repeated site":    func(r *http.Request) { r.Header.Add("Sec-Fetch-Site", "cross-site") },
		"nonempty":         func(r *http.Request) { r.ContentLength = 1 },
		"unexpected bytes": func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("x")) },
		"chunked":          func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
	} {
		r := diagnosticRequest()
		change(r)
		if w := send(p, r); w.Code != http.StatusForbidden {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
	select {
	case p.diagnostic <- struct{}{}:
		defer func() { <-p.diagnostic }()
	default:
		t.Fatal("diagnostic semaphore unavailable")
	}
	if w := send(p, diagnosticRequest()); w.Code != http.StatusTooManyRequests {
		t.Errorf("busy: status %d", w.Code)
	}
}

func TestDiagnosticNoSecretsOrStats(t *testing.T) {
	for _, tc := range []struct {
		code  int
		media string
		issue string
	}{
		{401, "application/json; charset=utf-8", "reachable"},
		{401, "text/html", "unexpected"},
		{403, "application/json", "unexpected"},
		{429, "application/json", "unexpected"},
		{200, "text/html", "unexpected"},
		{307, "application/json", "unexpected"},
		{502, "text/plain", "unexpected"},
		{0, "", "network_dns"},
	} {
		calls := 0
		p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.String() != "https://api.openai.com/v1/models" ||
				len(r.Header) != 0 || r.Body != nil {
				t.Fatal("must make an independent, unauthenticated request")
			}
			if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 10*time.Second {
				t.Fatal("missing or excessive timeout")
			}
			if tc.code == 0 {
				return nil, &net.DNSError{Name: "secret.invalid", Err: "sensitive network details"}
			}
			res := response(tc.code, tc.media, "sensitive response body")
			res.Header.Set("Location", "https://secret.invalid/")
			return res, nil
		}))
		p.record("responses", 502, 1, "network")
		before := p.Snapshot()
		for _, site := range []string{"same-origin", ""} {
			r := diagnosticRequest()
			if site == "" {
				r.Header.Del("Sec-Fetch-Site")
			}
			r.Header.Set("Cookie", "private-cookie")
			r.Header.Set("OpenAI-Project", "private-project")
			w := send(p, r)
			var data map[string]any
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" ||
				w.Header().Get("Location") != "" || w.Header().Get("Set-Cookie") != "" ||
				json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 2 ||
				data["status"] != float64(tc.code) || data["issue"] != tc.issue {
				t.Fatalf("%+v: unexpected diagnostic %d %s", tc, w.Code, w.Body.String())
			}
		}
		if p.Snapshot() != before || calls != 2 {
			t.Fatal("diagnostic altered counters or followed redirects")
		}
	}
}

func TestDesktopChecksBothNetworksWithoutKeys(t *testing.T) {
	for _, tc := range []struct {
		code  int
		media string
		want  string
	}{
		{400, "application/json", "可达"},
		{401, "application/json", "可达"},
		{403, "application/json; charset=UTF-8", "可达"},
		{200, "text/html", "响应异常"},
		{307, "application/json", "响应异常"},
		{403, "text/html", "响应异常"},
		{404, "application/json", "响应异常"},
		{429, "application/json", "响应异常"},
		{503, "application/json", "响应异常"},
		{0, "", "未连通"},
	} {
		var googleCalls int
		p := newProxy(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
			if len(req.Header) != 0 || req.Method != "GET" || req.Body != nil {
				t.Error("network check must be keyless")
			}
			switch req.URL.String() {
			case "https://api.openai.com/v1/models":
				return nil, errors.New("sensitive")
			case "https://generativelanguage.googleapis.com/v1beta/models":
				googleCalls++
				if tc.code == 0 {
					return nil, errors.New("sensitive")
				}
				res := response(tc.code, tc.media, `{"error":{"message":"sensitive"}}`)
				res.Header.Set("Location", "https://secret.invalid/")
				return res, nil
			default:
				t.Error("unexpected network probe")
				return nil, errors.New("bad route")
			}
		}))
		p.record("gemini", 200, 0, "")
		before := p.Snapshot()
		msg := p.CheckNetworks(t.Context())
		if googleCalls != 1 || p.Snapshot() != before || strings.Contains(msg, "sensitive") ||
			!strings.Contains(msg, "OpenAI 未连通") || !strings.Contains(msg, "Google "+tc.want) {
			t.Fatalf("%+v: Google calls=%d, result=%s", tc, googleCalls, msg)
		}
	}
}

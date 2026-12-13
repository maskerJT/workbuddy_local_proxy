package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/upstream"
)

const testHost = "127.0.0.1:8765"

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func response(code int, media, content string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{
		"Content-Type": {media}, "Set-Cookie": {"upstream-cookie"}, "X-Request-Id": {"test-id"}, "Content-Length": {"9999"},
	}, Body: io.NopCloser(strings.NewReader(content))}
}

func request(method, path string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.Host = testHost
	r.Header.Set("Authorization", "Bearer local-fixture")
	return r
}

func newProxy(host string, transport http.RoundTripper) *proxy {
	return New(host, transport, 0).(*proxy)
}

func send(p http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}

func TestStartupAndStatus(t *testing.T) {
	if !SelfCheck() {
		t.Fatal("built-in self-check failed")
	}
	if upstream.Transport(0).Proxy != nil {
		t.Fatal("must not inherit proxy settings")
	}
	p := New(testHost, nil, 3128)
	if w := send(p, request("GET", "/favicon.ico")); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	for _, path := range []string{"/", "/healthz"} {
		w := send(p, request("GET", path))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "local-fixture") {
			t.Fatal(path, w.Code)
		}
		if path == "/" && !strings.Contains(w.Body.String(), "gpt-6.2-sol") {
			t.Fatal("setup guide missing")
		}
		if path == "/healthz" {
			var result status
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || result != (status{Version: buildinfo.Version, ProxyPort: 3128}) {
				t.Fatal(w.Body.String())
			}
		}
	}
}

func TestRequestAndResponse(t *testing.T) {
	const prompt = `{"model":"gpt-6.2-sol","input":"你好","tools":[{"type":"function","name":"sample"}],"stream":false}`
	for _, path := range []string{"/v1/responses", "/v1/responses/compact"} {
		p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != prompt || r.URL.String() != "https://api.openai.com"+path || r.Method != "POST" {
				t.Fatal(r.URL, err)
			}
			if r.Header.Get("Authorization") != "Bearer local-fixture" || r.Header.Get("OpenAI-Project") != "demo" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Forwarded-Host") != "" {
				t.Fatal("header mismatch")
			}
			return response(200, "application/json; charset=utf-8", usageFixture), nil
		}))
		r := request("POST", path)
		r.Body = io.NopCloser(strings.NewReader(prompt))
		r.ContentLength = int64(len(prompt))
		r.Header.Set("OpenAI-Project", "demo")
		r.Header.Set("Cookie", "local-cookie")
		r.Header.Set("X-Forwarded-Host", "example.invalid")
		w := send(p, r)
		if w.Code != 200 || w.Body.String() != fixedFixture || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Content-Length") != "" || w.Header().Get("X-Request-Id") != "test-id" {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if p.snapshot() != (status{Version: buildinfo.Version, Requests: 1, Patched: 1, LastStatus: 200, LastKind: "responses"}) {
			t.Fatal(p.snapshot())
		}
	}
}

func TestInvalidRequests(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) { t.Fatal("request escaped local checks"); return nil, nil }))
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"POST", "/v1/chat/completions", 400}, {"GET", "/v1/chat/completions", 400}, {"POST", "/v1/responses/responses", 404},
		{"GET", "/v1/responses", 404}, {"POST", "/v1/files", 404}, {"GET", "/v1/models?key=abc", 403},
		{"POST", "/v1/%72esponses", 403}, {"POST", "https://example.invalid/v1/responses", 403},
	} {
		if w := send(p, request(tc.method, tc.path)); w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
	}
	for _, tc := range []struct {
		name   string
		code   int
		change func(*http.Request)
	}{
		{"DNS rebinding", 403, func(r *http.Request) { r.Host = "example.invalid" }},
		{"cross origin", 403, func(r *http.Request) { r.Header.Set("Origin", "https://example.invalid") }},
		{"same origin API", 403, func(r *http.Request) { r.Header.Set("Origin", "http://"+testHost) }},
		{"browser", 403, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
		{"missing auth", 401, func(r *http.Request) { r.Header.Del("Authorization") }},
		{"double auth", 401, func(r *http.Request) { r.Header.Add("Authorization", "Bearer another") }},
		{"compressed", 415, func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }},
		{"too large", 413, func(r *http.Request) { r.ContentLength = maxRequestSize + 1 }},
	} {
		r := request("POST", "/v1/responses")
		tc.change(r)
		if w := send(p, r); w.Code != tc.code {
			t.Fatal(tc.name, w.Code)
		}
	}
	for range cap(p.slots) {
		p.slots <- struct{}{}
	}
	if w := send(p, request("GET", "/v1/models")); w.Code != 503 || p.snapshot().LastIssue != "busy" {
		t.Fatal(w.Code, p.snapshot())
	}
	if p.snapshot().Requests != 0 {
		t.Fatal(p.snapshot())
	}
}

func TestUpstreamErrors(t *testing.T) {
	for _, code := range []int{401, 403, 429, 500, 307, 0} {
		calls := 0
		p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if code == 0 {
				return nil, errors.New("local-fixture")
			}
			res := response(code, "application/json", usageFixture)
			res.Header.Set("Retry-After", "15")
			res.Header.Set("Location", "https://example.invalid")
			return res, nil
		}))
		w := send(p, request("GET", "/v1/models"))
		if calls != 1 || w.Header().Get("Location") != "" || strings.Contains(w.Body.String(), "local-fixture") {
			t.Fatal(code, w.Body.String())
		}
		if code == 307 || code == 0 {
			if w.Code != 502 {
				t.Fatal(w.Code)
			}
		} else if w.Code != code || w.Body.String() != usageFixture || w.Header().Get("Retry-After") != "15" {
			t.Fatal(w.Code, w.Body.String())
		}
		if got := p.snapshot(); got.Patched != 0 || got.LastIssue == "" || got.LastKind != "models" {
			t.Fatal(p.snapshot())
		}
	}
}

func TestInterruptedStream(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
		res := response(200, "text/event-stream", "data: "+usageFixture+"\n\n")
		res.Body = io.NopCloser(io.MultiReader(res.Body, iotest.ErrReader(io.ErrUnexpectedEOF)))
		return res, nil
	}))
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Fatalf("expected stream abort, got %v", got)
		}
		if got := p.snapshot(); got.LastIssue != "stream" || got.Patched != 1 || len(p.slots) != 0 {
			t.Fatal(got)
		}
	}()
	send(p, request("POST", "/v1/responses"))
}

// Both servers are local. The upstream waits until the first event is
// actually read by a client, detecting whole-response buffering regressions.
func TestLoopbackStreaming(t *testing.T) {
	const delta = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"你好\"}\n\n"
	done := func(data string) string {
		return "event: response.completed\ndata: {\"response\":" + data + ",\"type\":\"response.completed\"}\n\ndata: [DONE]\n\n"
	}
	ready := make(chan struct{})
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer local-fixture" {
			t.Error("upstream mismatch")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, delta)
		w.(http.Flusher).Flush()
		select {
		case <-ready:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, done(usageFixture))
	}))
	defer up.Close()
	p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.openai.com" {
			t.Error("invalid upstream")
		}
		r.URL.Host = up.Listener.Addr().String()
		r.Host = r.URL.Host
		return up.Client().Transport.RoundTrip(r)
	}))
	srv := httptest.NewServer(p)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "POST", srv.URL+"/v1/responses", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	r.Host = testHost
	r.Header.Set("Authorization", "Bearer local-fixture")
	res, err := srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := bufio.NewReader(res.Body)
	prefix := make([]byte, len(delta))
	_, err = io.ReadFull(b, prefix)
	close(ready)
	if err != nil || string(prefix) != delta {
		t.Fatal(err, string(prefix))
	}
	rest, err := io.ReadAll(b)
	if err != nil || string(rest) != done(fixedFixture) || p.snapshot().Patched != 1 {
		t.Fatal(err, string(rest), p.snapshot())
	}
}

func TestConcurrentStats(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
		return response(200, "application/json", usageFixture), nil
	}))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			send(p, request("POST", "/v1/responses"))
			_ = p.snapshot()
		}()
	}
	wg.Wait()
	if got := p.snapshot(); got.Requests != 8 || got.Patched != 8 {
		t.Fatal(got)
	}
}

package images

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
)

func chatRequest(token string) *http.Request {
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"test","input":"chat"}`))
	r.Host = "127.0.0.1:8765"
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

func upstreamChatRequest(token string) *http.Request {
	req := chatRequest(token)
	req.URL.Scheme, req.URL.Host = "https", "api.openai.com"
	return req
}

func TestOnlyAcceptedChatsEnableDesktopImages(t *testing.T) {
	s := new(Session)
	if s.Begin(upstreamChatRequest(fakeImageToken)) != nil {
		t.Fatal("uninitialized sessions must not retain chat keys")
	}
	s.Share(true)
	code, media := 401, "application/json"
	p := chat.NewDesktop("127.0.0.1:8765", mockTransport(func(r *http.Request) (*http.Response, error) {
		return response(code, media, `{"id":"r","status":"completed","output":[]}`), nil
	}), 0, s.Begin)
	send := func(r *http.Request) {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), fakeImageToken) {
			t.Fatal("response exposed authentication data")
		}
	}
	send(chatRequest(fakeImageToken))
	code = 200
	for _, path := range []string{"/v1/models", "/v1/responses/compact", "/healthz"} {
		r := chatRequest(fakeImageToken)
		r.URL.Path = path
		if path != "/v1/responses/compact" {
			r.Method = "GET"
		}
		send(r)
	}
	for _, h := range []string{"OpenAI-Project", "OpenAI-Organization"} {
		r := chatRequest(fakeImageToken)
		r.Header.Set(h, "test")
		send(r)
	}
	probe := chatRequest(fakeImageToken)
	raw := `{"model":"test","messages":[{"role":"user","content":"Reply with OK."}],"max_tokens":1,"stream":true}`
	probe.Body = io.NopCloser(strings.NewReader(raw))
	probe.ContentLength = int64(len(raw))
	send(probe)
	if s.Mode() != Waiting {
		t.Fatal("failures, probes, scoped requests and non-chat routes must not enable reuse")
	}
	media = "text/event-stream"
	send(chatRequest(fakeImageToken))
	if s.Mode() != Shared {
		t.Fatal("a successful SSE response must enable the very first tool call")
	}
	sent := 0
	g := testImageGenerator(t.TempDir(), mockTransport(func(r *http.Request) (*http.Response, error) {
		sent++
		if r.Header.Get("Authorization") != "Bearer "+fakeImageToken || r.URL.String() != "https://api.openai.com/v1/images/generations" {
			t.Fatal("wrong destination or image credential")
		}
		return response(403, "application/json", "{}"), nil
	}))
	g.credential = func() (string, error) { t.Fatal("unexpected access to stored credentials"); return "", nil }
	if _, err := s.generate(context.Background(), g, imageArgs{Prompt: "fixture"}); err == nil || sent != 1 || strings.Contains(err.Error(), fakeImageToken) {
		t.Fatal("unexpected simulated image handling")
	}
	data := s.openai.key
	media = "application/json"
	send(chatRequest(fakeImageToken + "-changed"))
	if s.Mode() != Changed || !bytes.Equal(data, make([]byte, len(data))) {
		t.Fatal("different accounts must suspend and clear reuse")
	}
	if _, err := s.generate(context.Background(), g, imageArgs{Prompt: "fixture"}); err == nil || sent != 1 {
		t.Fatal("unexpected billing after account switch")
	}
}

func TestDisableCancelsAndForgetsSharedKey(t *testing.T) {
	s := new(Session)
	s.Share(true)
	late := s.Begin(upstreamChatRequest(fakeImageToken))
	s.Share(false)
	s.Share(true)
	late()
	if s.Mode() != Waiting {
		t.Fatal("stale approval")
	}
	s.Begin(upstreamChatRequest(fakeImageToken))()
	g := testImageGenerator(t.TempDir(), mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("sent a request after revocation")
		return nil, nil
	}))
	g.confirm = func(ctx context.Context, _ imageArgs) bool { s.Share(false); return true }
	_, err := s.generate(context.Background(), g, imageArgs{Prompt: "fixture"})
	if err == nil || s.Mode() != Independent || s.openai.key != nil {
		t.Fatal("expected pending action cancelled and key discarded")
	}
}

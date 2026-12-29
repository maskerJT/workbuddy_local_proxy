package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/images"
)

type providerStub func(*http.Request) (*http.Response, error)

func (f providerStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the real desktop handler and both credential slots together. The
// mock transport owns every outbound request, including negative cases.
func TestDesktopChatProviderIsolation(t *testing.T) {
	const host = "127.0.0.1:8765"
	const oa = "sk-test-not-a-key"
	const google = "AQ.test-not-a-key"
	const responses = "/v1/responses"
	const completions = "/gemini/v1/chat/completions"
	const chatBody = `{"model":"` + geminiExample + `","messages":[{"role":"user","content":"test"}],"stream":true}`
	const gptBody = `{"model":"gpt-6.2-sol","input":"test"}`
	var session images.Session
	session.Share(true)
	calls := 0
	proxy := chat.NewDesktop(host, providerStub(func(r *http.Request) (*http.Response, error) {
		calls++
		key := r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		var media, text string
		switch r.URL.String() {
		case "https://api.openai.com/v1/responses":
			if key != "Bearer "+oa || !strings.Contains(string(body), chat.AstraModel) {
				t.Fatal("incorrect OpenAI route or pin")
			}
			media, text = "application/json", `{"object":"response","status":"completed"}`
		case "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions":
			if key != "Bearer "+google && key != "Bearer "+google+"-changed" || !strings.Contains(string(body), geminiExample) {
				t.Fatal("incorrect Gemini route or pin")
			}
			media, text = "text/event-stream", "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n"
		default:
			t.Fatal("unexpected upstream")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {media}}, Body: io.NopCloser(strings.NewReader(text))}, nil
	}), 0, session.Begin)
	if !proxy.SetModelOverride(chat.AstraModel) {
		t.Fatal("cannot set GPT override")
	}
	send := func(path, key, body string, ok bool) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Host = host
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		if (w.Code == 200) != ok || strings.Contains(w.Body.String(), key) {
			t.Fatal("wrong status or leaked credential", w.Code)
		}
	}
	check := func(wantCalls int, a, g images.Mode) {
		t.Helper()
		if calls != wantCalls || session.Mode() != a || session.GeminiMode() != g {
			t.Fatalf("upstream calls=%d, OpenAI %d, Gemini %d", calls, session.Mode(), session.GeminiMode())
		}
	}
	send(responses, google, gptBody, false)
	send(completions, oa, chatBody, false)
	check(0, images.Waiting, images.Waiting)
	send(completions, google, chatBody, true)
	check(1, images.Waiting, images.Shared)
	send(responses, oa, gptBody, true)
	check(2, images.Shared, images.Shared)
	send(completions, google+"-changed", chatBody, true)
	check(3, images.Shared, images.Changed)
	session.Share(false)
	check(3, images.Independent, images.Independent)
	send(completions, google, chatBody, true)
	check(4, images.Independent, images.Independent)
}

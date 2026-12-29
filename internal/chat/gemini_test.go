package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	googleFixture = "AQ.test-only-no-secret"
	legacyFixture = "AIzafake-fixture"
	googleChat    = "/gemini/v1/chat/completions"
	geminiBody    = `{"model":"gemini-3.8-flash","messages":[{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"weather"}}],"max_tokens":105}`
	geminiText    = `{"id":"fake","model":"gemini-3.8-flash","choices":[{"message":{"content":"text"},"finish_reason":"stop"}],"usage":{"input_tokens_details":{"cache_write_tokens_details":{"fixture":true}}}}`
)

func geminiRequest(body string) *http.Request {
	r := fixtureProbeRequest(googleChat, body)
	r.Header.Set("Authorization", "Bearer "+googleFixture)
	return r
}

func TestGeminiSeparateRoute(t *testing.T) {
	begin, accepted := 0, 0
	p := NewDesktop(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer "+googleFixture || req.Header.Get("Cookie") != "" || req.Header.Get("OpenAI-Project") != "" || req.Header.Get("X-Goog-Api-Key") != "" {
			t.Fatal("incorrect provider credential/header isolation")
		}
		switch req.Method {
		case "GET":
			if req.URL.String() != "https://generativelanguage.googleapis.com/v1beta/openai/models" {
				t.Fatal("bad model endpoint")
			}
			return response(200, "application/json", `{"data":[{"id":"gemini-3.8-flash"}]}`), nil
		case "POST":
			body, err := io.ReadAll(req.Body)
			if err != nil || string(body) != geminiBody || int64(len(body)) != req.ContentLength || req.URL.String() != "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions" {
				t.Fatal("Gemini request changed")
			}
		}
		return response(200, "application/json; charset=utf-8", geminiText), nil
	}), 0, func(req *http.Request) func() {
		begin++
		if req.URL.Host != "generativelanguage.googleapis.com" || req.URL.Path != "/v1beta/openai/chat/completions" {
			t.Fatal("invalid session dispatch")
		}
		return func() { accepted++ }
	})
	p.SetModelOverride(AstraModel)
	get := request("GET", "/gemini/v1/models")
	get.Header.Set("Authorization", "Bearer "+googleFixture)
	if w := send(p, get); w.Code != 200 || !strings.Contains(w.Body.String(), "gemini-3.8-flash") || begin != 0 {
		t.Fatal("models list", w.Code, begin)
	}
	r := geminiRequest(geminiBody)
	r.ContentLength = -1
	for _, k := range []string{"Cookie", "OpenAI-Project", "X-Goog-Api-Key"} {
		r.Header.Set(k, "must-not-escape")
	}
	w := send(p, r)
	if w.Code != 200 || w.Body.String() != geminiText || w.Header().Get("Set-Cookie") != "" || accepted != 1 || begin != 1 {
		t.Fatal("unexpected Gemini reply", w.Code, accepted, begin)
	}
	s := p.Snapshot()
	if s.Requests != 2 || s.Probes != 0 || s.LastKind != "gemini" || s.Patched != 0 || s.LastStatus != 200 {
		t.Fatal(s)
	}
}

func TestGeminiRejectsWrongRouteAndKey(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("local validation missed")
		return nil, nil
	}))
	for _, path := range []string{"/v1/responses", "/v1/responses/compact", "/v1/chat/completions", "/v1/models", "/gemini/v1/responses", "/gemini/v1/models?key=bad", "/gemini/v1", "/gemini/v1/../v1/responses", "/gemini/v1/chat%2Fcompletions"} {
		for _, key := range []string{googleFixture, legacyFixture, "Bearer " + googleFixture} {
			r := fixtureProbeRequest(path, geminiBody)
			if strings.Contains(path, "/models") {
				r.Method = "GET"
			}
			r.Header.Set("Authorization", "Bearer "+key)
			w := send(p, r)
			if w.Code < 400 || strings.Contains(w.Body.String(), key) {
				t.Fatal(path, w.Code)
			}
		}
	}
	for _, key := range []string{"", "sk-fixture-only", "Bearer " + googleFixture, "AQ.fake with space"} {
		r := geminiRequest(geminiBody)
		r.Header.Set("Authorization", "Bearer "+key)
		if w := send(p, r); w.Code != 401 {
			t.Fatal("wrong key accepted")
		}
	}
	for _, body := range []string{"", "null", "{}", `{"model":"gpt-6.2-sol"}`, `{"model":"gemini-a","mo\u0064el":"gpt"}`, `{"model":"gemini-a","Model":"other"}`, `{"model":"gemini-x/../foo"}`, `{"model":"gemini-a"}{}`, `{"model":"gemini-a",42:1}`} {
		if w := send(p, geminiRequest(body)); w.Code != 400 {
			t.Fatal("invalid model accepted", body)
		}
	}
	for _, key := range []string{"Authorization", "Origin", "Sec-Fetch-Site", "Content-Encoding"} {
		r := geminiRequest(geminiBody)
		r.Header.Add(key, "bad")
		if w := send(p, r); w.Code < 400 {
			t.Fatal(key, w.Code)
		}
	}
}

func TestGeminiProbe(t *testing.T) {
	p := NewDesktop(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
		var data struct {
			Model    string
			Stream   bool
			Messages []struct{ Role, Content string }
			Limit    int `json:"max_tokens"`
		}
		if json.NewDecoder(req.Body).Decode(&data) != nil || data.Stream || data.Model != "gemini-3.8-flash" || data.Limit != 128 || len(data.Messages) != 1 || data.Messages[0].Content != probePrompt {
			t.Fatal("bad Gemini probe")
		}
		return response(200, "application/json", geminiText), nil
	}), 0, func(*http.Request) func() { t.Fatal("probe tried to share credentials"); return nil })
	for _, stream := range []bool{true, false} {
		r := geminiRequest(strings.NewReplacer(SolModel, "gemini-3.8-flash", "true", fmt.Sprint(stream)).Replace(probeFixture))
		if !stream {
			r.URL.Path = "/gemini/v1"
		}
		w := send(p, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"content":"text"`) || strings.Contains(w.Body.String(), "[DONE]") != stream {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if p.Snapshot().Probes != 2 {
		t.Fatal(p.Snapshot())
	}
}

func TestGeminiErrorsAreLocal(t *testing.T) {
	for _, code := range []int{0, 200, 307, 400, 401, 403, 404, 429, 500} {
		calls := 0
		p := NewDesktop(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if code == 0 {
				return nil, errors.New(googleFixture)
			}
			res := response(code, "application/json", `{"error":{"message":"`+googleFixture+`"}}`)
			res.Header.Set("Location", "https://example.invalid")
			res.Header.Set("X-Request-Id", googleFixture)
			return res, nil
		}), 0, func(*http.Request) func() { return func() { t.Fatal("accepted failed request") } })
		w := send(p, geminiRequest(geminiBody))
		want := code
		if code < 400 {
			want = 502
		}
		if calls != 1 || w.Code != want || strings.Contains(w.Body.String()+fmt.Sprint(w.Header()), googleFixture) || w.Header().Get("Location") != "" || p.Snapshot().LastIssue == "" {
			t.Fatal("unsanitized error or retry", code, calls, w.Code)
		}
	}
}

func TestGeminiStreamError(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
		return response(200, "text/event-stream", "data: {\"error\":{\"message\":\""+googleFixture+"\"}}\n\n"), nil
	}))
	w := httptest.NewRecorder()
	defer func() {
		if recover() != http.ErrAbortHandler || strings.Contains(w.Body.String(), googleFixture) || p.Snapshot().LastIssue != "stream" {
			t.Fatal("stream must abort without disclosing upstream errors")
		}
	}()
	p.ServeHTTP(w, geminiRequest(geminiBody))
}

func TestGeminiToolRoundTrip(t *testing.T) {
	const tool = `{"id":"call-1","function":{"name":"weather","arguments":"{}"}}`
	const extra = `"extra_content":{"google":{"thought_signature":"opaque"}}`
	const follow = `{"model":"gemini-3.8-flash","metadata":{"id":9007199254740993},"messages":[{"role":"assistant","tool_calls":[` + tool + `]}, {"role":"tool","tool_call_id":"call-1","content":"ok"}]}`
	for _, stream := range []bool{true, false} {
		first := `{"choices":[{"message":{"tool_calls":[{` + extra + `,` + tool[1:] + `]}}]}`
		media := "application/json"
		if stream {
			first = "data: " + `{"choices":[{"delta":{"tool_calls":[` + tool + `]}}]}` + "\r\n\r\n" +
				"data: " + `{"choices":[{"delta":{"tool_calls":[{` + extra + `}]}}]}` + "\n\n" +
				"data: " + `{"choices":[],"usage":{"input_tokens_details":{"cache_write_tokens_details":{}}}}` + "\n\ndata: [DONE]\n\n"
			media = "text/event-stream"
		}
		var forwarded string
		accepted := 0
		p := NewDesktop(testHost, mockTransport(func(req *http.Request) (*http.Response, error) {
			data, _ := io.ReadAll(req.Body)
			forwarded = string(data)
			if forwarded == geminiBody {
				return response(200, media, first), nil
			}
			return response(200, "application/json", geminiText), nil
		}), 0, func(*http.Request) func() { return func() { accepted++ } })
		if w := send(p, geminiRequest(geminiBody)); w.Code != 200 || w.Body.String() != first || w.Flushed != stream || accepted != 1 {
			t.Fatal("invalid tool response", stream, w.Code, accepted)
		}
		for _, tc := range []struct {
			key, body string
			restored  bool
		}{
			{googleFixture, follow, true},
			{legacyFixture, follow, false},
			{googleFixture, strings.ReplaceAll(follow, "call-1", "different"), false},
			{googleFixture, strings.ReplaceAll(follow, "weather", "other"), false},
			{googleFixture, strings.ReplaceAll(follow, "gemini-3.8-flash", "gemini-other"), false},
			{googleFixture, strings.Replace(follow, tool, `{"extra_content":{"google":{"thought_signature":"client-provided"}},`+tool[1:], 1), false},
		} {
			r := geminiRequest(tc.body)
			r.Header.Set("Authorization", "Bearer "+tc.key)
			if w := send(p, r); w.Code != 200 || strings.Contains(forwarded, extra) != tc.restored || !strings.Contains(forwarded, "9007199254740993") || !tc.restored && forwarded != tc.body {
				t.Fatal("signature isolation", w.Code, forwarded)
			}
		}
	}
}

func TestGeminiSignatureBounds(t *testing.T) {
	var c signatureCache
	turn := c.turn(googleFixture, "gemini-model")
	for i := range signatureLimit + 2 {
		c.save(turn.index(callIdentity{fmt.Sprint(i), "f"}), "opaque")
	}
	if len(c.entries) != signatureLimit {
		t.Fatal(len(c.entries))
	}
	key := turn.index(callIdentity{"call", "f"})
	c.entries[key] = signature{"expired", time.Now().Add(-signatureTTL)}
	if c.get(key) != "" {
		t.Fatal("expired signature restored")
	}
}

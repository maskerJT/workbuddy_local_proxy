package chat

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	probeFixture      = `{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"Reply with OK."}],"max_tokens":1,"stream":true}`
	probeReplyFixture = `{"id":"resp_123","object":"response","status":"completed","model":"gpt-6.2-sol","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"实际文本"}]}]}`
)

func fixtureProbeRequest(path, body string) *http.Request {
	r := request("POST", path)
	r.Header.Set("Content-Type", "application/json")
	r.Body = io.NopCloser(strings.NewReader(body))
	r.ContentLength = int64(len(body))
	return r
}

func TestWorkBuddyProbe(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		stream     bool
	}{
		{"/v1", probeFixture, true},
		{"/v1/chat/completions", probeFixture, true},
		{"/v1/responses/chat/completions", probeFixture, true},
		{"/v1/responses", strings.Replace(probeFixture, "max_tokens", "max_completion_tokens", 1), true},
		{"/v1/chat/completions", strings.Replace(probeFixture, "true", "false", 1), false},
	} {
		calls := 0
		p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "POST" || r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer local-fixture" {
				t.Fatal("unexpected probe destination or authorization")
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["model"] != "gpt-6.2-sol" || body["input"] != "Reply with OK." || body["store"] != false ||
				body["stream"] != false || body["max_output_tokens"] != float64(128) ||
				body["messages"] != nil || body["max_tokens"] != nil || body["max_completion_tokens"] != nil {
				t.Fatalf("invalid Responses probe: %v", body)
			}
			return response(200, "application/json", probeReplyFixture), nil
		}))
		w := send(p, fixtureProbeRequest(tc.path, tc.body))
		if calls != 1 || w.Code != 200 {
			t.Fatalf("%s: %d upstream calls, HTTP %d: %s", tc.path, calls, w.Code, w.Body)
		}
		var result struct {
			Choices []struct {
				Delta, Message struct{ Content string }
			}
		}
		media := w.Header().Get("Content-Type")
		if !tc.stream {
			if !strings.HasPrefix(media, "application/json") || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
				len(result.Choices) == 0 || result.Choices[0].Message.Content != "实际文本" {
				t.Fatalf("invalid chat response: %s", w.Body)
			}
			continue
		}
		var text string
		for line := range strings.SplitSeq(w.Body.String(), "\n") {
			data, ok := strings.CutPrefix(line, "data:")
			if !ok || strings.TrimSpace(data) == "[DONE]" {
				continue
			}
			if err := json.Unmarshal([]byte(data), &result); err != nil {
				t.Fatal(err)
			}
			for _, choice := range result.Choices {
				text += choice.Delta.Content
			}
			result.Choices = nil
		}
		if !strings.HasPrefix(media, "text/event-stream") || text != "实际文本" || !strings.HasSuffix(strings.TrimSpace(w.Body.String()), "[DONE]") {
			t.Fatalf("invalid chat stream: %s", w.Body)
		}
	}
}

func TestWorkBuddyProbeErrors(t *testing.T) {
	const denied = `{"error":{"message":"denied"}}`
	for _, tc := range []struct {
		code int
		body string
		want int
	}{
		{401, denied, 401}, {403, denied, 403}, {429, denied, 429},
		{200, `{"status":"completed","output":[]}`, 502},
		{200, strings.Replace(probeReplyFixture, "completed", "incomplete", 1), 502},
	} {
		calls := 0
		p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return response(tc.code, "application/json", tc.body), nil
		}))
		w := send(p, fixtureProbeRequest("/v1/chat/completions", probeFixture))
		if calls != 1 || w.Code != tc.want || (tc.code >= 400 && w.Body.String() != tc.body) || strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatalf("upstream %d: %d calls, got %d %s", tc.code, calls, w.Code, w.Body)
		}
	}
}

func TestWorkBuddyProbeIsNarrow(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("ordinary Chat Completions request escaped the proxy")
		return nil, nil
	}))
	for _, body := range []string{
		strings.Replace(probeFixture, "Reply with OK.", "Hello", 1),
		strings.Replace(probeFixture, `"stream":true`, `"tools":[{"type":"function","function":{"name":"lookup"}}]`, 1),
		strings.Replace(probeFixture, `"messages":[`, `"messages":[{"role":"system","content":"test"},`, 1),
	} {
		if w := send(p, fixtureProbeRequest("/v1/chat/completions", body)); w.Code != 400 {
			t.Fatalf("expected local rejection, got HTTP %d", w.Code)
		}
	}
}

func TestWorkBuddyNativeResponsesPassThrough(t *testing.T) {
	const body = `{"model":"gpt-6.2-sol","input":"Reply with OK.","stream":false}`
	p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body {
			t.Fatal("native Responses request was changed")
		}
		return response(200, "application/json", probeReplyFixture), nil
	}))
	if w := send(p, fixtureProbeRequest("/v1/responses", body)); w.Code != 200 || w.Body.String() != probeReplyFixture {
		t.Fatalf("expected unchanged Responses output, got %d %s", w.Code, w.Body)
	}
}

func TestProxyReportsLocalOrUpstream400(t *testing.T) {
	p := newProxy(testHost, mockTransport(func(r *http.Request) (*http.Response, error) {
		return response(400, "application/json", `{"error":{"code":"invalid_request_error"}}`), nil
	}))
	other := strings.Replace(probeFixture, "Reply with OK.", "ordinary prompt", 1)
	send(p, fixtureProbeRequest("/v1/chat/completions", other))
	if s := p.Snapshot(); s.LastKind != "local" || s.Requests != 0 || s.Probes != 0 || s.LastStatus != 400 || s.LastIssue != "protocol" {
		t.Fatal(s)
	}
	send(p, fixtureProbeRequest("/v1/chat/completions", probeFixture))
	if s := p.Snapshot(); s.LastKind != "probe" || s.Requests != 1 || s.Probes != 1 || s.LastStatus != 400 || s.LastIssue != "upstream" {
		t.Fatal(s)
	}
}

func TestReplayChunkedResponses(t *testing.T) {
	for _, n := range []int{5, maxProbeBytes, maxProbeBytes * 3} {
		original := `{"input":"` + strings.Repeat("A", n) + `"}`
		r := fixtureProbeRequest("/v1/responses", original)
		r.ContentLength = -1
		p := newProxy(testHost, mockTransport(func(up *http.Request) (*http.Response, error) {
			data, err := io.ReadAll(up.Body)
			if err != nil || string(data) != original {
				t.Fatal("chunked body modified")
			}
			return response(200, "application/json", fixedFixture), nil
		}))
		if w := send(p, r); w.Code != 200 || p.Snapshot().LastKind != "responses" {
			t.Fatal(w.Code)
		}
	}
}

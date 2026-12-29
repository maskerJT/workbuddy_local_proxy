package chat

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Some WorkBuddy builds always use a one-token Chat Completions request
// for "Test connection", even for models configured for the Responses API.
// Never treat an ordinary conversation as a connectivity test.
const (
	probePrompt   = "Reply with OK."
	maxProbeBytes = 8 << 10
)

type connectionProbe struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
	Stream              bool            `json:"stream"`
	MaxTokens           *int            `json:"max_tokens"`
	MaxCompletionTokens *int            `json:"max_completion_tokens"`
	StreamOptions       json.RawMessage `json:"stream_options"`
}

func detectProbe(body []byte) *connectionProbe {
	if !bytes.Contains(body, []byte(probePrompt)) || !json.Valid(body) {
		return nil
	}
	var test connectionProbe
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&test) != nil || strings.TrimSpace(test.Model) == "" || len(test.Messages) != 1 ||
		test.Messages[0].Role != "user" || test.Messages[0].Content != probePrompt {
		return nil
	}
	if (test.MaxTokens == nil) == (test.MaxCompletionTokens == nil) {
		return nil
	}
	if (test.MaxTokens != nil && *test.MaxTokens != 1) || (test.MaxCompletionTokens != nil && *test.MaxCompletionTokens != 1) {
		return nil
	}
	return &test
}

// Inspect only small requests. Replay the same bytes for regular Responses
// calls, including those sent without a Content-Length header.
func inspectProbe(r *http.Request) (*connectionProbe, error) {
	if r.ContentLength > maxProbeBytes {
		return nil, nil
	}
	prefix, err := io.ReadAll(io.LimitReader(r.Body, maxProbeBytes+1))
	if err != nil {
		return nil, err
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(prefix), r.Body), r.Body}
	if len(prefix) > maxProbeBytes {
		return nil, nil
	}
	return detectProbe(prefix), nil
}

func (test *connectionProbe) prepare(req *http.Request) {
	// Send one real request with a bounded budget for reasoning + text.
	// The user's API key is forwarded exactly as on a regular task.
	payload := map[string]any{
		"model": test.Model, "input": probePrompt, "stream": false,
		"store": false, "max_output_tokens": 128,
	}
	if selectable(test.Model) {
		payload["reasoning"] = map[string]string{"effort": "low"}
	}
	body, _ := json.Marshal(payload)
	req.URL.Path = "/v1/responses"
	req.Header.Set("Accept", "application/json")
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
}

// Report success only for a completed upstream response with actual output.
// Never manufacture an "OK" if a request fails or exhausts its budget.
func (test *connectionProbe) reply(w http.ResponseWriter, body []byte) bool {
	var reply struct {
		ID, Model, Status string
		CreatedAt         int64 `json:"created_at"`
		Error             json.RawMessage
		Output            []struct {
			Type, Role string
			Content    []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(body, &reply) != nil || reply.Status != "completed" ||
		(len(reply.Error) > 0 && string(reply.Error) != "null") {
		return false
	}
	var text strings.Builder
	for _, item := range reply.Output {
		if item.Type != "message" || item.Role != "assistant" {
			continue
		}
		for _, c := range item.Content {
			if c.Type == "output_text" {
				text.WriteString(c.Text)
			}
		}
	}
	return test.writeText(w, reply.ID, reply.Model, reply.CreatedAt, text.String())
}

func (test *connectionProbe) writeText(w http.ResponseWriter, id, model string, created int64, text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	object, field := "chat.completion", "message"
	if test.Stream {
		object, field = "chat.completion.chunk", "delta"
	}
	data, _ := json.Marshal(map[string]any{
		"id": id, "model": model, "created": created, "object": object,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop",
			field: map[string]string{"role": "assistant", "content": text},
		}},
	})
	if test.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+string(data)+"\n\ndata: [DONE]\n\n")
	} else {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
	return true
}

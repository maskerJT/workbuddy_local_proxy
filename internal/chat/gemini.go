package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/upstream"
)

const (
	geminiBase   = "/gemini/v1"
	googleCompat = upstream.GoogleBaseURL + "/v1beta/openai"
)

var geminiModel = regexp.MustCompile(`^gemini-[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func geminiRoute(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == geminiBase+"/models" ||
		r.Method == http.MethodPost && (r.URL.Path == geminiBase+"/chat/completions" || r.URL.Path == geminiBase)
}

// Google speaks Chat Completions directly. Never run a Responses transform,
// model pin, or OpenAI-specific account header through this route.
func (p *Proxy) serveGemini(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	kind, target := "gemini_models", googleCompat+"/models"
	var test *connectionProbe
	var body []byte
	var turn geminiTurn
	if r.Method == http.MethodPost {
		kind, target = "gemini", googleCompat+"/chat/completions"
		var err error
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestSize))
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				p.fail(w, "local", 413, "size", "Request exceeds 96 MiB.")
			} else {
				p.fail(w, "local", 400, "format", "Could not read request.")
			}
			return
		}
		model, _, _, err := requestModel(body)
		if err != nil || !geminiModel.MatchString(model) {
			p.fail(w, "local", 400, "format", "Specify a single Gemini model ID starting with gemini-.")
			return
		}
		if len(body) <= maxProbeBytes {
			test = detectProbe(body)
		}
		switch {
		case test != nil:
			kind = "gemini_probe"
			// Same bounded real test as for OpenAI. Ask for JSON so we can
			// verify completion before returning JSON or SSE to WorkBuddy.
			body, _ = json.Marshal(map[string]any{
				"model": model, "messages": test.Messages, "stream": false,
				"max_tokens": 128, "reasoning_effort": "low",
			})
		case r.URL.Path == geminiBase:
			p.fail(w, "local", 400, "protocol", "Disable custom protocol or use /gemini/v1/chat/completions.")
			return
		default:
			turn = p.signatures.turn(auth, model)
			body = turn.restore(body)
		}
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, target, bytes.NewReader(body))
	if err != nil {
		p.fail(w, "local", 400, "route", "Invalid Gemini request.")
		return
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("User-Agent", "WorkBuddyLocalProxy/"+buildinfo.Version)
	if r.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if kind == "gemini" {
		if accept := r.Header.Get("Accept"); accept != "" {
			req.Header.Set("Accept", accept)
		}
		if p.begin != nil {
			turn.accept = p.begin(req)
		}
	}
	p.mu.Lock()
	p.stats.Requests++
	if test != nil {
		p.stats.Probes++
	}
	p.mu.Unlock()
	res, err := p.transport.RoundTrip(req) // No redirects, retries or fallback.
	if err != nil {
		p.fail(w, kind, 502, upstream.Issue(err), "Cannot reach the Gemini API. Check your network.")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		code := res.StatusCode
		if code < 400 || code > 599 {
			code = 502
		}
		// Google errors can contain rejected inputs, key fragments and
		// project identifiers. Do not relay their bodies or headers.
		p.fail(w, kind, code, "upstream", geminiError(code))
		return
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind == "gemini" && media == "text/event-stream" {
		w.Header().Set("Content-Type", media)
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		if _, err := streamEvents(w, res.Body, maxSSEEventSize, turn.event); err != nil {
			p.record(kind, 200, 0, "stream")
			panic(http.ErrAbortHandler)
		}
		p.record(kind, 200, 0, "")
		return
	}
	if media != "application/json" {
		p.fail(w, kind, 502, "format", "Expected Gemini JSON or event stream.")
		return
	}
	limit := int64(maxJSONSize)
	if test != nil {
		limit = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var reply geminiReply
	if err != nil || int64(len(data)) > limit || json.Unmarshal(data, &reply) != nil || reply.Error != nil {
		p.fail(w, kind, 502, "format", "Invalid or incomplete Gemini response.")
		return
	}
	switch {
	case test != nil:
		if len(reply.Choices) != 1 || reply.Choices[0].Finish != "stop" || !test.writeText(w, reply.ID, reply.Model, reply.Created, reply.Choices[0].Message.Content) {
			p.fail(w, kind, 502, "probe", "Gemini did not return completed text for this test.")
			return
		}
		p.record(kind, 200, 0, "")
		return
	case kind == "gemini" && len(reply.Choices) > 0:
		turn.observe(reply, false)
	case kind == "gemini_models" && reply.Data != nil:
	default:
		p.fail(w, kind, 502, "format", "Unexpected Gemini response.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	p.record(kind, 200, 0, "")
	_, _ = w.Write(data)
}

func geminiError(code int) string {
	switch code {
	case 400:
		return "Gemini rejected the request. Check model ID, Google API key, parameters and tool history."
	case 401, 403:
		return "Check the Google AI Studio API key, project access, billing and region."
	case 404:
		return "Gemini model not available. Check the model ID in AI Studio."
	case 429:
		return "Gemini quota or rate limit reached. Check AI Studio usage and billing."
	default:
		return "Gemini request failed. Check API availability."
	}
}

type geminiReply struct {
	ID, Model string
	Created   int64
	Error     *json.RawMessage
	Data      []json.RawMessage
	Usage     *skippedValue
	Choices   []struct {
		Index          int
		Finish         string `json:"finish_reason"`
		Message, Delta struct {
			Content string
			Calls   []struct {
				Index    int
				ID       string
				Function struct{ Name string }
				Extra    struct {
					Google struct {
						Signature string `json:"thought_signature"`
					}
				} `json:"extra_content"`
			} `json:"tool_calls"`
		}
	}
}

func (t *geminiTurn) event(raw []byte) ([]byte, bool, error) {
	payload, last := eventPayload(raw)
	if last >= 0 && len(payload) > 0 && !bytes.Equal(bytes.TrimSpace(payload), []byte("[DONE]")) {
		var reply geminiReply
		if json.Unmarshal(payload, &reply) != nil || reply.Error != nil || (reply.Choices == nil && reply.Usage == nil) {
			return nil, false, errors.New("invalid Gemini event")
		}
		t.observe(reply, true)
	}
	return raw, false, nil
}

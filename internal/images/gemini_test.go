package images

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
)

const fakeGoogleToken = "AQ." + "local-test-only"

func googleChat(token string) *http.Request {
	r := upstreamChatRequest(token)
	r.URL.Host, r.URL.Path = "generativelanguage.googleapis.com", "/v1beta/openai/chat/completions"
	return r
}

func googleBody(parts ...any) string {
	b, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{
		"finishReason": "STOP", "content": map[string]any{"parts": parts},
	}}})
	return string(b)
}

func googlePart(t *testing.T, mime string, w, h int) map[string]any {
	t.Helper()
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var err error
	if mime == "image/jpeg" {
		err = jpeg.Encode(&data, img, nil)
	} else {
		err = png.Encode(&data, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"inlineData": map[string]any{"mimeType": mime, "data": data.Bytes()}}
}

func TestGoogleGeneration(t *testing.T) {
	for _, tc := range []struct{ shape, ratio, mime string }{
		{"", "1:1", "image/png"}, {"square", "1:1", "image/jpeg"}, {"portrait", "2:3", "image/png"}, {"landscape", "3:2", "image/jpeg"},
	} {
		t.Run(tc.ratio+"/"+tc.mime, func(t *testing.T) {
			var s Session
			s.Share(true)
			s.Begin(googleChat(fakeGoogleToken))()
			if s.Mode() != Waiting || s.GeminiMode() != Shared {
				t.Fatal("unexpected credential")
			}
			calls, asked := 0, 0
			g := testImageGenerator(t.TempDir(), mockTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.String() != "https://generativelanguage.googleapis.com/v1beta/models/gemini-nano-banana-3:generateContent" ||
					r.Header.Get("x-goog-api-key") != fakeGoogleToken || r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected Google image destination or authentication")
				}
				var payload struct {
					Contents []struct {
						Role  string
						Parts []struct{ Text string }
					}
					GenerationConfig struct {
						CandidateCount     int
						ResponseModalities []string
						ImageConfig        struct{ AspectRatio, ImageSize string }
					}
				}
				if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Contents) != 1 || payload.Contents[0].Role != "user" ||
					len(payload.Contents[0].Parts) != 1 || payload.Contents[0].Parts[0].Text != "test input" {
					t.Fatal("unexpected body")
				}
				cfg := payload.GenerationConfig
				if cfg.CandidateCount != 1 || len(cfg.ResponseModalities) != 1 || cfg.ResponseModalities[0] != "IMAGE" ||
					cfg.ImageConfig.AspectRatio != tc.ratio || cfg.ImageConfig.ImageSize != "1K" {
					t.Fatal("unexpected Google configuration")
				}
				thought := googlePart(t, "image/png", 8, 8)
				thought["thought"] = true
				return response(200, "application/json; charset=utf-8", googleBody(thought, map[string]any{"text": "note"}, googlePart(t, tc.mime, 48, 32))), nil
			}))
			g.credential = func() (string, error) { t.Fatal("Google accessed independent key"); return "", nil }
			g.confirm = func(_ context.Context, a imageArgs) bool {
				asked++
				if !strings.Contains(a.details(), "Google") || !strings.Contains(a.details(), tc.ratio) {
					t.Fatal("consent preview lacks provider or aspect")
				}
				return true
			}
			path, err := s.generate(t.Context(), g, imageArgs{Prompt: "test input", Shape: tc.shape, gemini: true})
			if err != nil || calls != 1 || asked != 1 || filepath.Ext(path) != ".png" || !strings.HasPrefix(filepath.Base(path), "Google") {
				t.Fatal("unexpected Google generation result", err)
			}
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(file))
			if err != nil || img.Bounds().Dx() != 48 || img.Bounds().Dy() != 32 {
				t.Fatal("did not publish final PNG")
			}
		})
	}
}

func TestGoogleRequiresSuccessfulChat(t *testing.T) {
	var s Session
	s.Share(true)
	const host = "127.0.0.1:8765"
	const msg = `{"model":"gemini-example","messages":[{"role":"user","content":"hello"}]}`
	const probe = `{"model":"gemini-example","messages":[{"role":"user","content":"Reply with OK."}],"max_tokens":1}`
	status := 200
	answer := `{"id":"test","model":"gemini-example","choices":[{"message":{"content":"OK"},"finish_reason":"stop"}]}`
	p := chat.NewDesktop(host, mockTransport(func(req *http.Request) (*http.Response, error) {
		return response(status, "application/json", answer), nil
	}), 0, s.Begin)
	send := func(body string) {
		req := httptest.NewRequest("POST", "/gemini/v1/chat/completions", strings.NewReader(body))
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+fakeGoogleToken)
		p.ServeHTTP(httptest.NewRecorder(), req)
	}
	send(probe)
	status = 403
	send(msg)
	if s.Mode() != Waiting || s.GeminiMode() != Waiting {
		t.Fatal("probe or failure enabled sharing")
	}
	status = 200
	send(msg)
	if s.Mode() != Waiting || s.GeminiMode() != Shared {
		t.Fatal("successful Google chat not accepted")
	}
}

func TestTwoProviderIsolation(t *testing.T) {
	var s Session
	g := testImageGenerator(t.TempDir(), mockTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unapproved image request")
		return nil, nil
	}))
	g.credential = func() (string, error) { t.Fatal("unexpected OpenAI credential lookup"); return "", nil }
	google := imageArgs{gemini: true, Prompt: "test"}
	blocked := func() {
		if _, err := s.generate(t.Context(), g, google); err == nil {
			t.Fatal("missing Google credential accepted")
		}
	}
	blocked()
	s.Share(true)
	for _, r := range []*http.Request{googleChat(fakeImageToken), upstreamChatRequest(fakeGoogleToken), chatRequest(fakeGoogleToken)} {
		if s.Begin(r) != nil {
			t.Fatal("accepted mixed provider")
		}
	}
	s.Begin(upstreamChatRequest(fakeImageToken))()
	blocked()
	stale := s.Begin(googleChat(fakeGoogleToken))
	s.Share(false)
	s.Share(true)
	stale()
	if s.GeminiMode() != Waiting {
		t.Fatal("Google consent reused across sessions")
	}
	s.Begin(upstreamChatRequest(fakeImageToken))()
	s.Begin(googleChat(fakeGoogleToken))()
	old := s.gemini.key
	g.confirm = func(_ context.Context, _ imageArgs) bool {
		s.Begin(googleChat(fakeGoogleToken + "-changed"))()
		return true
	}
	blocked()
	if s.Mode() != Shared || s.GeminiMode() != Changed || string(s.openai.key) != fakeImageToken || !bytes.Equal(old, make([]byte, len(old))) {
		t.Fatal("Google account change must only revoke the Google credential")
	}
	blocked()
	s.Share(false)
	if s.openai.key != nil || s.gemini.key != nil {
		t.Fatal("credential retained after revocation")
	}
}

func TestGeminiFailureNoRetryOrLeaks(t *testing.T) {
	var s Session
	s.Share(true)
	s.Begin(googleChat(fakeGoogleToken))()
	part := googlePart(t, "image/png", 24, 24)
	for _, tc := range []struct {
		code int
		body string
	}{
		{307, fakeGoogleToken}, {403, fakeGoogleToken}, {429, fakeGoogleToken}, {500, fakeGoogleToken},
		{200, googleBody(part, part)}, {200, googleBody(googlePart(t, "image/png", 2049, 8))},
		{200, googleBody(googlePart(t, "image/jpeg", 8, 2049))}, {200, googleBody(googlePart(t, "image/svg+xml", 8, 8))},
		{200, googleBody(map[string]any{"fileData": map[string]any{"fileUri": "https://invalid.example/file"}})},
		{200, strings.Replace(googleBody(part), "STOP", "SAFETY", 1)},
		{200, googleBody(map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": []byte(fakeGoogleToken)}})},
	} {
		calls := 0
		g := testImageGenerator(t.TempDir(), mockTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return response(tc.code, "application/json", tc.body), nil
		}))
		path, err := s.generate(t.Context(), g, imageArgs{gemini: true, Prompt: "secret prompt"})
		if err == nil || path != "" || calls != 1 || strings.Contains(err.Error(), fakeGoogleToken) || strings.Contains(err.Error(), "secret prompt") {
			t.Fatal("Google failure retried or leaked")
		}
		if files, e := os.ReadDir(filepath.Join(g.home, imageFolder)); e != nil || len(files) != 0 {
			t.Fatal("invalid output saved")
		}
	}
}

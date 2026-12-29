package images

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/connector"
)

const openRow = `{"name":"gpt-6.3-astra","id":"open-id","apiKey":"` + fakeImageToken + `","url":"http://127.0.0.1:8765/v1"}`
const googleRow = `{"name":"gemini-4-neon","id":"google-id","apiKey":"` + fakeGoogleToken + `","url":"https://generativelanguage.googleapis.com/v1beta/openai/"}`
const modelRows = "[" + openRow + "," + googleRow + "]"

func writeModels(t *testing.T, home, data string) string {
	t.Helper()
	dir := filepath.Join(home, ".workbuddy-ai")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "models.json")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestReadOnlySources(t *testing.T) {
	home := t.TempDir()
	var s Session
	s.Share(true)
	file := writeModels(t, home, "\ufeff"+modelRows)
	o, g, err := s.Sources(home, connector.AI)
	if err != nil || len(o) != 2 || len(g) != 2 || g[1].Name != "gemini-4-neon" || o[1].Name != "gpt-6.3-astra" || g[1].Selected || o[1].Selected {
		t.Fatal("model selection failed")
	}
	if s.GeminiMode() != Waiting || s.Mode() != Waiting {
		t.Fatal("listing implicitly granted access")
	}
	for _, p := range []connector.Profile{connector.Unknown, connector.Both, connector.Standard} {
		if _, _, err := s.Sources(home, p); err == nil {
			t.Fatal("followed a different profile")
		}
	}
	b := bindings{google: g[1].binding}
	if err := s.setSources(home, b, func([]byte) error { return os.ErrPermission }); err == nil || s.GeminiMode() != Waiting {
		t.Fatal("write failure enabled access")
	}
	var record []byte
	if err := s.setSources(home, b, func(data []byte) error { record = data; return nil }); err != nil {
		t.Fatal(err)
	}
	if v, err := decodeBindings(record); err != nil || v != b || s.Mode() != Waiting || s.GeminiMode() != Configured {
		t.Fatal("wrong persisted selection")
	}
	for _, str := range []string{fakeGoogleToken, fakeImageToken, "gemini-4-neon", "google-id"} {
		if bytes.Contains(record, []byte(str)) {
			t.Fatal("preference contains plaintext")
		}
	}
	if s.Begin(googleChat(fakeGoogleToken+"-unrelated")) != nil || s.gemini.key != nil {
		t.Fatal("chat can override selected provider")
	}
	o, g, err = s.Sources(home, connector.AI)
	if err != nil || !g[1].Selected || o[1].Selected {
		t.Fatal("selection not restored")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "\ufeff"+modelRows {
		t.Fatal("configuration modified")
	}
	if err := s.setSources(home, bindings{}, func(d []byte) error {
		if len(d) > 0 {
			t.Fatal("empty selections not removed")
		}
		return nil
	}); err != nil || s.GeminiMode() != Waiting {
		t.Fatal("failed to return to chat")
	}
	for _, bad := range [][]byte{record[:20], append([]byte{9}, record[1:]...), append([]byte{1, 3}, record[2:]...), append(record, 1)} {
		if _, err := decodeBindings(bad); err == nil {
			t.Fatal("accepted malformed selection")
		}
	}
}

func TestSourceValidation(t *testing.T) {
	home := t.TempDir()
	file := writeModels(t, home, modelRows)
	var s Session
	_, g, err := s.Sources(home, connector.AI)
	if err != nil || len(g) != 2 {
		t.Fatal("missing test model")
	}
	b := g[1].binding
	for _, bad := range []string{
		"[]", "null", modelRows + modelRows,
		strings.Replace(modelRows, googleRow, googleRow+","+googleRow, 1),
		strings.Replace(modelRows, "google-id", "other-id", 1),
		strings.Replace(modelRows, fakeGoogleToken, fakeGoogleToken+"2", 1),
		strings.Replace(modelRows, "gemini-4-neon", "gemini-other", 1),
		strings.Replace(modelRows, "generativelanguage.googleapis.com", "generativelanguage.googleapis.com.evil.invalid", 1),
		strings.Replace(modelRows, `"id":"google-id"`, `"id":"google-id","id":"google-id"`, 1),
	} {
		writeModels(t, home, bad)
		if value, err := b.resolve(home, true); err == nil || value != "" {
			t.Fatal("stale or ambiguous access")
		}
	}
	for _, row := range []string{
		strings.Replace(googleRow, fakeGoogleToken, fakeImageToken, 1),
		strings.Replace(googleRow, "/v1beta/openai/", "/v1beta/openai/?redirect=1", 1),
		strings.Replace(googleRow, "gemini-4-neon", "gemini-"+fakeGoogleToken, 1),
		strings.Replace(openRow, fakeImageToken, fakeGoogleToken, 1),
		strings.Replace(openRow, "127.0.0.1", "10.0.0.1", 1),
		strings.Replace(openRow, "/v1", "/v1/chat/completions/responses", 1),
	} {
		writeModels(t, home, "["+row+"]")
		o, g, err := s.Sources(home, connector.AI)
		if err != nil || len(o) != 1 || len(g) != 1 {
			t.Fatal("unexpected source offered")
		}
	}
	writeModels(t, home, modelRows)
	if err := os.Link(file, filepath.Join(home, "linked")); err == nil {
		if _, err := b.resolve(home, true); err == nil {
			t.Fatal("hardlink accepted")
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "linked"), file); err == nil {
		if _, err := b.resolve(home, true); err == nil {
			t.Fatal("symlink accepted")
		}
	}
}

func TestBoundGeneration(t *testing.T) {
	home := t.TempDir()
	writeModels(t, home, modelRows)
	var s Session
	o, g, err := s.Sources(home, connector.AI)
	if err != nil || len(o) != 2 || len(g) != 2 {
		t.Fatal("fixture")
	}
	b := bindings{o[1].binding, g[1].binding}
	s.applySources(b)
	calls, asks := 0, 0
	gen := testImageGenerator(home, mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Host {
		case "generativelanguage.googleapis.com":
			if r.Header.Get("x-goog-api-key") != fakeGoogleToken || r.Header.Get("Authorization") != "" {
				t.Fatal("wrong Google authorization")
			}
			return response(200, "application/json", googleBody(googlePart(t, "image/png", 24, 24))), nil
		case "api.openai.com":
			if r.Header.Get("Authorization") != "Bearer "+fakeImageToken || r.Header.Get("x-goog-api-key") != "" {
				t.Fatal("wrong OpenAI authorization")
			}
			return response(403, "application/json", "sensitive"), nil
		default:
			t.Fatal("unexpected destination")
			return nil, os.ErrInvalid
		}
	}))
	gen.loadBindings = func() (bindings, error) { return b, nil }
	gen.credential = func() (string, error) { t.Fatal("unexpected credential fallback"); return "", nil }
	gen.confirm = func(context.Context, imageArgs) bool { asks++; return true }
	a := imageArgs{Prompt: "dry run", gemini: true}
	if path, err := s.generate(t.Context(), gen, a); err != nil || filepath.Ext(path) != ".png" || calls != 1 || asks != 1 {
		t.Fatal("first call failed without prior chat", err)
	}
	if _, err := s.generate(t.Context(), gen, imageArgs{Prompt: "test"}); err == nil || calls != 2 || asks != 2 || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("bad response handling")
	}
	gen.confirm = func(context.Context, imageArgs) bool {
		writeModels(t, home, strings.Replace(modelRows, fakeGoogleToken, fakeGoogleToken+"-new", 1))
		return true
	}
	if _, err := s.generate(t.Context(), gen, a); !errors.Is(err, errModel) || calls != 2 || s.GeminiMode() != Unavailable || s.Mode() != Configured {
		t.Fatal("model switch during approval did not block request")
	}
	gen.confirm = func(context.Context, imageArgs) bool { b.openai = modelBinding{}; return true }
	if _, err := s.generate(t.Context(), gen, imageArgs{Prompt: "test"}); !errors.Is(err, errBinding) || calls != 2 {
		t.Fatal("revocation during approval ignored")
	}
}

func TestStandaloneModelMCP(t *testing.T) {
	home := t.TempDir()
	writeModels(t, home, modelRows)
	var s Session
	_, gg, err := s.Sources(home, connector.AI)
	if err != nil || len(gg) != 2 {
		t.Fatal("fixture")
	}
	saved := bindings{google: gg[1].binding}
	calls, approvals := 0, 0
	gen := testImageGenerator(home, mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("x-goog-api-key") != fakeGoogleToken || r.URL.Host != "generativelanguage.googleapis.com" {
			t.Error("standalone credential mismatch")
		}
		return response(200, "application/json", googleBody(googlePart(t, "image/png", 24, 24))), nil
	}))
	gen.credential = func() (string, error) { t.Error("credential fallback"); return "", nil }
	gen.confirm = func(context.Context, imageArgs) bool { approvals++; return approvals == 1 }
	gen.loadBindings = func() (bindings, error) { return saved, nil }
	c := newImageClient(t, func(ctx context.Context, a imageArgs) (string, error) { return gen.standalone(ctx, a, true) })
	c.initialize(t)
	c.send(t, mcpCall)
	c.expect(t, `"isError":true`, "密钥来源")
	first := strings.Replace(strings.Replace(mcpCall, "openai_generate_image", "gemini_generate_image", 1), `"id":2`, `"id":3`, 1)
	c.send(t, first)
	c.expect(t, `"isError":false`, ".png")
	c.send(t, strings.Replace(first, `"id":3`, `"id":4`, 1))
	c.expect(t, `"isError":true`, "已取消")
	if calls != 1 || approvals != 2 {
		t.Fatal("unexpected approvals or submissions")
	}
}

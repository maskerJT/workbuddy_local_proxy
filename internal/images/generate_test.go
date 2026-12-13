package images

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func response(code int, media, content string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Content-Type": {media}},
		Body:       io.NopCloser(strings.NewReader(content)),
	}
}

const fakeImageToken = "sk-" + "local-test-only"

func testImageGenerator(home string, tr http.RoundTripper) imageGenerator {
	return imageGenerator{
		home: home, transport: tr, credential: func() (string, error) { return fakeImageToken, nil },
		confirm: func(context.Context, imageArgs) bool { return true },
	}
}

func TestImageConfig(t *testing.T) {
	const exe = "C:\\工具 文件夹\\workbuddy-local-proxy.exe"
	for _, port := range []int{0, 9123} {
		payload := imageConfig(exe, port)
		var result struct {
			Servers map[string]struct {
				Command, Type string
				Args          []string
				Env           json.RawMessage
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(payload), &result); err != nil {
			t.Fatal(err)
		}
		srv := result.Servers["openai-images"]
		if len(result.Servers) != 1 || srv.Type != "stdio" || srv.Command != exe || len(srv.Env) != 0 || strings.Contains(payload, "API_KEY") {
			t.Fatal("invalid config")
		}
		want := "-image-mcp"
		if port != 0 {
			want += " -proxy-port 9123"
		}
		if strings.Join(srv.Args, " ") != want {
			t.Fatal("invalid arguments")
		}
	}
}

func TestImageGenerationAndSaving(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct {
		shape string
		w, h  int
		size  string
	}{
		{"", 1024, 1024, "1024x1024"}, {"landscape", 1536, 1024, "1536x1024"}, {"portrait", 1024, 1536, "1024x1536"},
	} {
		var data bytes.Buffer
		if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, tc.w, tc.h))); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"data": []any{map[string]any{"b64_json": data.Bytes()}}})
		calls := 0
		g := testImageGenerator(home, mockTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != "https://api.openai.com/v1/images/generations" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+fakeImageToken || r.Header.Get("Content-Type") != "application/json" {
				t.Fatal("unexpected image destination or metadata")
			}
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 6 || payload["model"] != imageModel || payload["n"] != float64(1) || payload["prompt"] != "test input" || payload["size"] != tc.size || payload["quality"] != "medium" || payload["output_format"] != "png" {
				t.Fatal("request payload mismatch")
			}
			return response(200, "application/json; charset=utf-8", string(body)), nil
		}))
		path, err := g.generate(context.Background(), imageArgs{Prompt: "test input", Shape: tc.shape})
		if err != nil || filepath.Dir(path) != filepath.Join(home, imageFolder) || filepath.Ext(path) != ".png" || calls != 1 || strings.Contains(filepath.Base(path), "test input") {
			t.Fatal(err, "wrong path or call count")
		}
		file, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(file, data.Bytes()) {
			t.Fatal("saved file mismatch")
		}
	}
	files, err := os.ReadDir(filepath.Join(home, imageFolder))
	if err != nil || len(files) != 3 {
		t.Fatal("files overwritten")
	}
}

func TestImageNoAuthorizationOrInvalidInput(t *testing.T) {
	home := t.TempDir()
	g := testImageGenerator(home, mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("an unapproved request left the generator")
		return nil, nil
	}))
	check := func(ctx context.Context, a imageArgs) {
		if path, err := g.generate(ctx, a); err == nil || path != "" || strings.Contains(err.Error(), fakeImageToken) {
			t.Fatal("unsafe image result")
		}
	}
	for _, a := range []imageArgs{{Prompt: "  "}, {Prompt: "a", Shape: "../bad"}, {Prompt: "a\x00b"}, {Prompt: strings.Repeat("文", maxImagePrompt+1)}} {
		check(context.Background(), a)
	}
	valid := imageArgs{Prompt: "private test"}
	g.confirm = func(context.Context, imageArgs) bool { return false }
	check(context.Background(), valid)
	ctx, cancel := context.WithCancel(context.Background())
	g.confirm = func(context.Context, imageArgs) bool { cancel(); return true }
	check(ctx, valid)
	g.credential = func() (string, error) { return "", errors.New(fakeImageToken) }
	check(context.Background(), valid)
	if files, _ := os.ReadDir(home); len(files) != 0 {
		t.Fatal("unexpected file created")
	}
	for _, invalid := range []string{"", "short", fakeImageToken + "\n", fakeImageToken + " x", strings.Repeat("a", 1500)} {
		if validImageKey(invalid) {
			t.Fatal("accepted malformed credential")
		}
	}
}

func TestImageErrorsDoNotRetryOrLeak(t *testing.T) {
	home := t.TempDir()
	for _, status := range []int{0, 307, 400, 401, 403, 404, 429, 500, 200, 201, -1, -2} {
		calls := 0
		g := testImageGenerator(home, mockTransport(func(*http.Request) (*http.Response, error) {
			calls++
			switch status {
			case 0:
				return nil, errors.New(fakeImageToken)
			case -1:
				return response(200, "application/json", `{"data":[{"b64_json":"aGVsbG8="}]}`), nil
			case -2:
				r := response(200, "application/json", "{}")
				r.ContentLength = maxImageJSON + 1
				return r, nil
			}
			return response(status, "application/json", fakeImageToken), nil
		}))
		path, err := g.generate(context.Background(), imageArgs{Prompt: "private text"})
		if calls != 1 || path != "" || err == nil || strings.Contains(err.Error(), fakeImageToken) || strings.Contains(err.Error(), "private text") {
			t.Fatal("unsafe failure", status)
		}
		if files, e := os.ReadDir(filepath.Join(home, imageFolder)); e != nil || len(files) != 0 {
			t.Fatal("left a broken file", status)
		}
	}
}

func TestImageConfigPort(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		if _, err := Config(port); err == nil {
			t.Fatal("invalid proxy port accepted")
		}
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if payload, err := Config(1234); err != nil || payload != imageConfig(path, 1234) {
		t.Fatal("expected the executable that was actually started")
	}
}

func TestCanceledGenerationDoesNotPublish(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, imageFolder)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := testImageGenerator(home, mockTransport(func(*http.Request) (*http.Response, error) {
		before, err := os.ReadDir(dir)
		if err != nil || len(before) != 1 || filepath.Ext(before[0].Name()) != ".part" {
			t.Fatal("writability check should use only a staging file")
		}
		cancel()
		return nil, context.Canceled
	}))
	if path, err := g.generate(ctx, imageArgs{Prompt: "test"}); path != "" || err == nil {
		t.Fatal("unexpected cancellation result")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("canceled request left a partial file")
	}
}

func TestPublishImageNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	temp, name := filepath.Join(dir, "new.part"), filepath.Join(dir, "old.png")
	if err := os.WriteFile(temp, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishImage(temp, name); err == nil {
		t.Fatal("published over an existing image")
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "old" {
		t.Fatal("existing image changed")
	}
}

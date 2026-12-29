package images

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	mcpInit  = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	mcpReady = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	mcpPing  = `{"jsonrpc":"2.0","id":"ping","method":"ping"}`
	mcpCall  = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"openai_generate_image","arguments":{"prompt":"secret prompt","shape":"portrait"}}}`
)

// Keep stdin open for the duration of a tool call, like a real MCP client.
type imageClient struct {
	in      *io.PipeWriter
	replies *bufio.Scanner
}

func newImageClient(t *testing.T, generate func(context.Context, imageArgs) (string, error)) imageClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	stdin, in := io.Pipe()
	out, stdout := io.Pipe()
	done := make(chan error, 1)
	context.AfterFunc(ctx, func() {
		_ = stdin.Close()
		_ = out.Close()
	})
	go func() {
		err := serveImageMCP(ctx, stdin, stdout, generate, nil)
		_ = stdout.Close()
		done <- err
	}()
	t.Cleanup(func() {
		_ = in.Close()
		defer cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-ctx.Done():
			t.Error("MCP server did not exit on stdin EOF")
		}
	})
	return imageClient{in, bufio.NewScanner(out)}
}

func (c imageClient) send(t *testing.T, message string) {
	t.Helper()
	if _, err := io.WriteString(c.in, message+"\n"); err != nil {
		t.Fatal(err)
	}
}

func (c imageClient) expect(t *testing.T, checks ...string) {
	t.Helper()
	if !c.replies.Scan() {
		t.Fatal("no MCP reply", c.replies.Err())
	}
	line := c.replies.Text()
	if !json.Valid([]byte(line)) || !strings.Contains(line, `"jsonrpc":"2.0"`) || strings.Contains(line, "secret") {
		t.Fatal("invalid or unsafe JSON-RPC output")
	}
	for _, check := range checks {
		if !strings.Contains(line, check) {
			t.Fatalf("expected %s in %s", check, line)
		}
	}
}

func (c imageClient) initialize(t *testing.T) {
	t.Helper()
	c.send(t, mcpInit)
	c.expect(t, `"protocolVersion":"2025-11-25"`, `"tools":{}`)
	c.send(t, mcpReady)
}

func TestImageMCPStreamBOM(t *testing.T) {
	c := newImageClient(t, func(context.Context, imageArgs) (string, error) {
		t.Error("unexpected generation")
		return "", nil
	})
	c.send(t, "\ufeff"+mcpInit)
	c.expect(t, `"protocolVersion":"2025-11-25"`)
	c.send(t, mcpReady)
	c.send(t, "\ufeff"+mcpCall)
	c.expect(t, `"code":-32700`)
	c.send(t, mcpPing)
	c.expect(t, `"id":"ping"`, `"result":{}`)
}

func TestImageMCPTool(t *testing.T) {
	var calls atomic.Int32
	c := newImageClient(t, func(_ context.Context, args imageArgs) (string, error) {
		switch calls.Add(1) {
		case 1:
			if args != (imageArgs{Prompt: "secret prompt", Shape: "portrait"}) {
				t.Error("wrong tool arguments")
			}
			return `C:\WorkBuddy Images\test.png`, nil
		default:
			return "", errors.New("用户未确认")
		}
	})
	c.initialize(t)
	c.send(t, `{"jsonrpc":"2.0","id":"list","method":"tools/list","params":{}}`)
	c.expect(t, `"name":"openai_generate_image"`, `"additionalProperties":false`, `"required":["prompt"]`, `"enum":["square","landscape","portrait"]`)
	c.send(t, mcpCall)
	c.expect(t, `"id":2`, `"isError":false`, `"text":"C:\\WorkBuddy Images\\test.png"`)
	c.send(t, mcpCall)
	c.expect(t, `"code":-32600`)
	// String ID "2" differs from integer 2; missing shape uses the default.
	c.send(t, strings.Replace(strings.Replace(mcpCall, `"id":2`, `"id":"2"`, 1), `,"shape":"portrait"`, "", 1))
	c.expect(t, `"id":"2"`, `"isError":true`, "用户未确认", "请勿自动重试")
	if calls.Load() != 2 {
		t.Fatal("unexpected retry")
	}
}

func TestImageMCPRejectInvalidCalls(t *testing.T) {
	var calls atomic.Int32
	c := newImageClient(t, func(context.Context, imageArgs) (string, error) {
		calls.Add(1)
		return "", nil
	})
	c.send(t, mcpCall)
	c.expect(t, `"code":-32002`)
	c.send(t, strings.Replace(mcpInit, "2025-11-25", "2024-11-05", 1))
	c.expect(t, `"protocolVersion":"2024-11-05"`)
	c.send(t, mcpCall)
	c.expect(t, `"code":-32002`)
	c.send(t, mcpReady)
	c.send(t, strings.Replace(mcpCall, `"id":2,`, "", 1))
	c.send(t, mcpPing)
	c.expect(t, `"id":"ping"`, `"result":{}`)
	for _, bad := range []string{"null", "true", "{}", "[]", "2.5"} {
		c.send(t, strings.Replace(mcpCall, `"id":2`, `"id":`+bad, 1))
		c.expect(t, `"id":null`, `"code":-32600`)
	}
	for _, bad := range []string{
		`"prompt":""`, `"prompt":"   "`, `"prompt":null`, `"prompt":"x\u0000"`, `"prompt":42`,
		`"Prompt":"x"`, `"prompt":"x","prompt":"y"`, `"prompt":"` + strings.Repeat("图", maxImagePrompt+1) + `"`,
		`"prompt":"x","shape":"wide"`, `"prompt":"x","shape":""`, `"prompt":"x","shape":null`,
		`"prompt":"x","path":"../../secret.png"`, `"prompt":"x","n":5`, `"prompt":"x","model":"secret"`,
	} {
		c.send(t, strings.Replace(mcpCall, `"prompt":"secret prompt","shape":"portrait"`, bad, 1))
		c.expect(t, `"code":-32602`)
	}
	c.send(t, strings.Replace(mcpCall, imageToolName, "secret_tool", 1))
	c.expect(t, `"code":-32602`)
	c.send(t, mcpCall+"{}")
	c.expect(t, `"code":-32700`)
	if calls.Load() != 0 {
		t.Fatal("invalid call triggered image generation")
	}
}

func TestImageMCPCancelAndDisconnect(t *testing.T) {
	for _, action := range []string{"cancel", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			started, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
			var calls atomic.Int32
			c := newImageClient(t, func(ctx context.Context, _ imageArgs) (string, error) {
				calls.Add(1)
				started <- struct{}{}
				<-ctx.Done()
				stopped <- struct{}{}
				return "secret-late-result", nil
			})
			c.initialize(t)
			c.send(t, mcpCall)
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("worker did not start")
			}
			c.send(t, strings.Replace(mcpCall, `"id":2`, `"id":3`, 1))
			c.expect(t, `"id":3`, `"isError":true`, "本次请求未执行")
			if action == "disconnect" {
				_ = c.in.Close()
			} else {
				c.send(t, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`)
			}
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("worker did not receive cancellation")
			}
			if action == "cancel" {
				c.send(t, mcpPing)
				c.expect(t, `"id":"ping"`)
			}
			if calls.Load() != 1 {
				t.Fatal("overlap triggered a second call")
			}
		})
	}
}

func TestOfflineSelfCheck(t *testing.T) {
	if !SelfCheck() {
		t.Fatal("in-memory MCP handshake and tool discovery failed")
	}
}

func TestImageMCPReadyLifetime(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		want  int
	}{
		{"no initialize", []string{mcpReady}, 0},
		{"out of order", []string{mcpReady, mcpInit}, 0},
		{"invalid notification", []string{mcpInit, `{"jsonrpc":"2.0","method":"notifications/initialized","params":1}`}, 0},
		{"one session", []string{mcpInit, mcpReady, mcpReady, mcpPing}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output strings.Builder
			var opened, closed int
			onReady := func() func() {
				opened++
				if !strings.Contains(output.String(), `"protocolVersion"`) || strings.Contains(output.String(), `"ping"`) {
					t.Error("ready must follow the initialize reply and precede ping")
				}
				return func() {
					closed++
					if !strings.Contains(output.String(), `"ping"`) {
						t.Error("released before the last reply")
					}
				}
			}
			input := strings.NewReader(strings.Join(tc.lines, "\n"))
			if err := serveImageMCP(context.Background(), input, &output, nil, onReady); err != nil {
				t.Fatal(err)
			}
			if opened != tc.want || closed != tc.want {
				t.Fatalf("opened %d, closed %d, want %d each", opened, closed, tc.want)
			}
		})
	}
}

func TestCheckMCPRejectsBadReplies(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"workbuddy-local-proxy", "other"},
		{"openai_generate_image", "other"},
		{"gemini_generate_image", "other"},
		{`"id":2`, `"id":3`},
		{`"id":2`, `"error":{},"id":2`},
		{`"id":1`, `"id":1,"error":"private"`},
	} {
		err := CheckMCP(func(input io.Reader, output io.Writer) error {
			var replies strings.Builder
			if err := serveImageMCP(t.Context(), input, &replies, nil, nil); err != nil {
				return err
			}
			_, err := io.WriteString(output, strings.Replace(replies.String(), tc.from, tc.to, 1))
			return err
		})
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid reply accepted or leaked for %q", tc.from)
		}
	}
}

func TestProbeCannotGenerate(t *testing.T) {
	c := newImageClient(t, nil)
	c.initialize(t)
	c.send(t, mcpCall)
	c.expect(t, `"code":-32601`)
}

func TestGeminiMCPTool(t *testing.T) {
	var calls atomic.Int32
	c := newImageClient(t, func(_ context.Context, a imageArgs) (string, error) {
		calls.Add(1)
		if !a.gemini || a.Prompt != "secret prompt" || a.Shape != "portrait" {
			t.Error("wrong provider or arguments")
		}
		return "/tmp/google.png", nil
	})
	c.initialize(t)
	c.send(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	c.expect(t, `"name":"openai_generate_image"`, `"name":"gemini_generate_image"`, "Nano Banana")
	call := strings.Replace(mcpCall, imageToolName, geminiToolName, 1)
	for _, bad := range []string{
		strings.Replace(call, `"shape":"portrait"`, `"shape":"portrait","gemini":false`, 1),
		strings.Replace(call, `"shape":"portrait"`, `"shape":"portrait","model":"other"`, 1),
		strings.Replace(call, `"arguments":`, `"name":"openai_generate_image","arguments":`, 1),
	} {
		c.send(t, bad)
		c.expect(t, `"code":-32602`)
	}
	c.send(t, call)
	c.expect(t, `"isError":false`, `"text":"/tmp/google.png"`)
	c.send(t, mcpCall)
	c.expect(t, `"code":-32600`)
	if calls.Load() != 1 {
		t.Fatal("unexpected billable calls")
	}
}

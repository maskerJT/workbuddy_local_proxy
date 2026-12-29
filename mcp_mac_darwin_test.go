//go:build darwin && cgo

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/images"
)

func TestKeylessDesktopMCP(t *testing.T) {
	if os.Getenv("WB_MAC_TEST_STDIO") == "1" {
		if images.Serve(0, true) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	// Synthetic HOME, never read model settings or pass a credential.
	home, err := os.MkdirTemp("/private/tmp", "wb-mac-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var s images.Session
	s.Share(true)
	defer s.Share(false)
	listener, err := bridge.Listen(ctx, func(ctx context.Context, prompt, shape string) (string, error) {
		path, err := s.Generate(ctx, prompt, shape)
		return path, bridge.SafeError(err)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestKeylessDesktopMCP$")
	cmd.Env = append(os.Environ(), "WB_MAC_TEST_STDIO=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); cmd.Wait() }()
	reader := bufio.NewReader(output)
	send := func(msg string, reply bool) map[string]any {
		t.Helper()
		if _, err := io.WriteString(input, msg+"\n"); err != nil {
			t.Fatal(err)
		}
		if !reply {
			return nil
		}
		b, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var v struct{ Result map[string]any }
		if json.Unmarshal(b, &v) != nil || v.Result == nil {
			t.Fatal("invalid MCP response")
		}
		return v.Result
	}
	send(`{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"local","version":"1"},"capabilities":{}}}`, true)
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, false)
	list := send(`{"jsonrpc":"2.0","method":"tools/list","id":2,"params":{}}`, true)
	tools := list["tools"].([]any)
	if len(tools) != 2 || tools[0].(map[string]any)["name"] != "openai_generate_image" || tools[1].(map[string]any)["name"] != "gemini_generate_image" {
		t.Fatal("expected both MCP tools")
	}
	if !images.Connected(0) {
		t.Fatal("no MCP signal")
	}
	result := send(`{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"openai_generate_image","arguments":{"prompt":"local dry run"}}}`, true)
	if result["isError"] != true {
		t.Fatal("expected denial")
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "普通对话") {
		t.Fatal("waiting gate not reached", text)
	}

	google := send(`{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"gemini_generate_image","arguments":{"prompt":"local dry run"}}}`, true)
	if google["isError"] != true || !strings.Contains(google["content"].([]any)[0].(map[string]any)["text"].(string), "Gemini") {
		t.Fatal("missing Gemini credential gate", google)
	}
}

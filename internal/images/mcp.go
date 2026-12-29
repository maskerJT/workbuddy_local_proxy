package images

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"workbuddy_local_proxy/internal/buildinfo"
)

const imageToolName = "openai_generate_image"
const geminiToolName = "gemini_generate_image"

func imageTool(gemini bool) map[string]any {
	name, provider := imageToolName, "OpenAI"
	if gemini {
		name, provider = geminiToolName, "Google Gemini（Nano Banana 3）"
	}
	return map[string]any{
		"name":        name,
		"description": "仅在用户明确要求使用 " + provider + " 生图时调用，消耗对应 API 额度。每次生成一张 PNG，只返回本机文件绝对路径。出错时请告知用户，不要自动重试、切换服务商或改用 WorkBuddy 原生 ImageGen。",
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"prompt"},
			"properties": map[string]any{
				"prompt": map[string]any{"type": "string", "minLength": 1, "maxLength": maxImagePrompt, "description": "要生成的图片描述"},
				"shape":  map[string]any{"type": "string", "enum": []string{"square", "landscape", "portrait"}},
			},
		},
	}
}

// Only called on a validated JSON value. Reject repeated or case-folded names
// rather than letting encoding/json silently override a paid tool's arguments.
func mcpObject(raw []byte, fields ...string) map[string]json.RawMessage {
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	obj := make(map[string]json.RawMessage)
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || obj[key] != nil || !slices.Contains(fields, key) {
			return nil
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil
		}
		obj[key] = value
	}
	return obj
}

func mcpString(raw []byte) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// Preserve integer IDs exactly and keep them distinct from string IDs.
func mcpID(raw []byte) any {
	if len(raw) > 0 {
		if raw[0] == '"' {
			return mcpString(raw)
		}
		if (raw[0] == '-' || (raw[0] >= '0' && raw[0] <= '9')) && !bytes.ContainsAny(raw, ".eE") {
			return json.Number(raw)
		}
	}
	return nil
}

func parseImageCall(raw []byte) (imageArgs, bool) {
	params := mcpObject(raw, "name", "arguments", "_meta")
	name := mcpString(params["name"])
	if name != imageToolName && name != geminiToolName {
		return imageArgs{}, false
	}
	if meta := params["_meta"]; len(meta) != 0 && meta[0] != '{' {
		return imageArgs{}, false
	}
	args := mcpObject(params["arguments"], "prompt", "shape")
	a := imageArgs{Prompt: mcpString(args["prompt"]), Shape: mcpString(args["shape"]), gemini: name == geminiToolName}
	if strings.TrimSpace(a.Prompt) == "" || strings.ContainsRune(a.Prompt, 0) || utf8.RuneCountInString(a.Prompt) > maxImagePrompt {
		return imageArgs{}, false
	}
	if args["shape"] != nil && (a.Shape == "" || a.size() == "") {
		return imageArgs{}, false
	}
	return a, true
}

func mcpError(id any, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

func mcpResult(id, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func imageToolResult(id any, text string, failed bool) map[string]any {
	if failed {
		text += " 请勿自动重试、切换服务商或改用 WorkBuddy 原生 ImageGen。"
	}
	return mcpResult(id, map[string]any{
		"content": []any{map[string]string{"type": "text", "text": text}},
		"isError": failed,
	})
}

type imageMCP struct {
	generate           func(context.Context, imageArgs) (string, error)
	initialized, ready bool
	used               map[any]bool
	active             any
	cancel             context.CancelFunc
	done               chan map[string]any
}

func (s *imageMCP) handle(ctx context.Context, line []byte) map[string]any {
	if !utf8.Valid(line) || !json.Valid(line) {
		return mcpError(nil, -32700, "JSON 格式错误")
	}
	m := mcpObject(line, "jsonrpc", "id", "method", "params")
	method, params, id := mcpString(m["method"]), m["params"], mcpID(m["id"])
	if mcpString(m["jsonrpc"]) != "2.0" || method == "" || (m["id"] != nil && id == nil) {
		return mcpError(nil, -32600, "无效的 JSON-RPC 请求")
	}
	if id == nil {
		switch method {
		case "notifications/initialized":
			if s.initialized && (params == nil || mcpObject(params, "_meta") != nil) {
				s.ready = true
			}
		case "notifications/cancelled":
			p := mcpObject(params, "requestId", "reason", "_meta")
			if s.active != nil && mcpID(p["requestId"]) == s.active {
				s.cancel()
				s.active = nil // Discard late results, but stay busy until the worker exits.
			}
		}
		return nil
	}
	switch method {
	case "ping":
		return mcpResult(id, struct{}{})
	case "initialize":
		p := mcpObject(params, "protocolVersion", "capabilities", "clientInfo", "_meta")
		v := mcpString(p["protocolVersion"])
		if v == "" || s.initialized {
			return mcpError(id, -32602, "无效或重复的初始化请求")
		}
		switch v {
		case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			v = "2025-11-25"
		}
		s.initialized = true
		return mcpResult(id, map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": struct{}{}},
			"serverInfo":      map[string]string{"name": "workbuddy-local-proxy", "version": buildinfo.Version},
		})
	case "tools/list", "tools/call":
		if !s.ready {
			return mcpError(id, -32002, "请先完成 MCP 初始化")
		}
		if method == "tools/list" {
			return mcpResult(id, map[string]any{"tools": []any{imageTool(false), imageTool(true)}})
		}
		if s.generate == nil {
			return mcpError(id, -32601, "自检时仅支持工具发现")
		}
		args, ok := parseImageCall(params)
		if !ok {
			return mcpError(id, -32602, "请使用 openai_generate_image 或 gemini_generate_image，提供有效的 prompt 和可选的 shape")
		}
		if s.used[id] {
			return mcpError(id, -32600, "重复的生图请求 ID")
		}
		if s.done != nil {
			return imageToolResult(id, "正在生成另一张图片，本次请求未执行。", true)
		}
		s.used[id] = true
		job, cancel := context.WithCancel(ctx)
		done := make(chan map[string]any, 1)
		s.active, s.cancel, s.done = id, cancel, done
		go func() {
			if job.Err() != nil {
				done <- nil
				return
			}
			path, err := s.generate(job, args)
			if err != nil {
				done <- imageToolResult(id, err.Error(), true)
			} else {
				done <- imageToolResult(id, path, false)
			}
		}()
		return nil
	default:
		return mcpError(id, -32601, "不支持的 MCP 方法")
	}
}

// A single event loop owns stdout and session state. The reader and at most
// one active generation run independently so cancellation and ping stay live.
func serveImageMCP(ctx context.Context, input io.Reader, output io.Writer, generate func(context.Context, imageArgs) (string, error), onReady func() func()) error {
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	s := imageMCP{generate: generate, used: make(map[any]bool)}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 128<<10)
	lines := make(chan []byte)
	go func() {
		defer close(lines)
		// EOF means the client has left. Cancel a pending confirmation or
		// HTTP request immediately, even when stdout is blocked.
		defer cancel()
		for first := true; scanner.Scan(); first = false {
			line := scanner.Bytes()
			// Some Windows pipes add a UTF-8 BOM at the start of the stream.
			// Never strip bytes from subsequent JSON-RPC messages.
			if first {
				line = bytes.TrimPrefix(line, []byte("\ufeff"))
			}
			select {
			case lines <- bytes.Clone(line):
			case <-session.Done():
				return
			}
		}
	}()

	encoder := json.NewEncoder(output)
	for {
		var reply map[string]any
		select {
		case <-ctx.Done():
			return ctx.Err()
		case line, ok := <-lines:
			if !ok {
				return scanner.Err()
			}
			reply = s.handle(session, line)
			if s.ready && onReady != nil {
				if release := onReady(); release != nil {
					defer release()
				}
				onReady = nil
			}
		case result := <-s.done:
			if s.active != nil && session.Err() == nil {
				reply = result
			}
			s.cancel()
			s.active, s.cancel, s.done = nil, nil, nil
		}
		if reply != nil {
			if err := encoder.Encode(reply); err != nil {
				return err
			}
		}
	}
}

// SelfCheck performs an in-memory MCP handshake and tool discovery. There is
// no generator, network transport, desktop prompt or credential store involved.
func SelfCheck() bool {
	return CheckMCP(func(input io.Reader, output io.Writer) error {
		return serveImageMCP(context.Background(), input, output, nil, nil)
	}) == nil
}

// CheckMCP uses the same discovery transcript in memory and over child stdio.
// The transcript never requests generation, and no response text is displayed.
func CheckMCP(run func(input io.Reader, output io.Writer) error) error {
	const input = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"offline","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}
`
	var buf bytes.Buffer
	if err := run(strings.NewReader(input), &buf); err != nil {
		return err
	}
	type reply struct {
		JSONRPC string
		ID      int
		Error   json.RawMessage
		Result  struct {
			ProtocolVersion string
			ServerInfo      struct{ Name, Version string }
			Tools           []struct{ Name string }
		}
	}
	var hello, list reply
	decoder := json.NewDecoder(&buf)
	if decoder.Decode(&hello) != nil || hello.JSONRPC != "2.0" || hello.ID != 1 || hello.Error != nil ||
		hello.Result.ProtocolVersion != "2025-11-25" || hello.Result.ServerInfo.Name != "workbuddy-local-proxy" ||
		hello.Result.ServerInfo.Version != buildinfo.Version {
		return errors.New("MCP 握手失败，请检查代理版本。")
	}
	if decoder.Decode(&list) != nil || list.JSONRPC != "2.0" || list.ID != 2 || list.Error != nil ||
		len(list.Result.Tools) != 2 || list.Result.Tools[0].Name != imageToolName ||
		list.Result.Tools[1].Name != geminiToolName || decoder.Decode(new(any)) != io.EOF {
		return errors.New("MCP 工具列表异常，请检查代理版本。")
	}
	return nil
}

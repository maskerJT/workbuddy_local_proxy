// Package bridge carries one image request per authenticated local connection.
// Only a missing pipe is safe for the caller to handle with another generator.
package bridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrOffline = errors.New("桌面应用未运行。")
	errFailed  = errors.New("桌面生图未完成或连接中断，请检查保存目录。为防止重复计费，请勿自动重试。")
	errPeer    = errors.New("无法验证本机生图连接，请确认连接器和桌面应用来自同一安装目录。")
)

type generator = func(context.Context, string, string) (string, error)

type geminiContextKey struct{}

// IsGemini identifies a Google image call on the desktop side of a validated
// connection. No model names, destinations or credentials cross this bridge.
func IsGemini(ctx context.Context) bool { return ctx.Value(geminiContextKey{}) == true }

type request struct {
	Prompt string `json:"prompt"`
	Shape  string `json:"shape"`
	// The original two-field record remains OpenAI. Older desktops reject
	// the extended record because receive requires a canonical encoding.
	Gemini bool `json:"gemini,omitempty"`
}
type response struct {
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

func (r request) valid() bool {
	switch r.Shape {
	case "", "square", "landscape", "portrait":
		return utf8.ValidString(r.Prompt) && utf8.RuneCountInString(r.Prompt) <= 4000 &&
			strings.TrimSpace(r.Prompt) != "" && !strings.ContainsRune(r.Prompt, 0)
	}
	return false
}

type safeError struct{ error }

// SafeError marks a reviewed message suitable for the MCP user. Never pass
// arbitrary OS errors, prompts, credentials or raw upstream messages here.
func SafeError(err error) error {
	if err == nil {
		return nil
	}
	if !safeText(err.Error()) {
		return errFailed
	}
	return safeError{err}
}

func safeText(s string) bool {
	return s != "" && len(s) <= 1024 && !strings.ContainsAny(s, "\x00\r\n") &&
		!strings.Contains(strings.ToLower(s), "sk-") && !strings.Contains(s, "AIza") && !strings.Contains(s, "AQ.")
}

func validPath(s string) bool {
	return len(s) <= 8192 && filepath.IsAbs(s) && filepath.Ext(s) == ".png" &&
		!strings.ContainsAny(s, "\x00\r\n")
}

// Accept only a bounded, canonical JSON line from our own encoder. This also
// rejects unknown or duplicate fields, trailing bytes and malformed UTF-8.
func receive(c net.Conn, v any) bool {
	line, err := bufio.NewReaderSize(c, 64<<10).ReadSlice('\n')
	if err != nil || json.Unmarshal(line, v) != nil {
		return false
	}
	canonical, err := json.Marshal(v)
	return err == nil && bytes.Equal(line[:len(line)-1], canonical)
}

func exchange(ctx context.Context, c net.Conn, r request) (string, error) {
	defer c.Close()
	if !r.valid() || ctx.Err() != nil {
		return "", errFailed
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	c.SetReadDeadline(time.Now().Add(6 * time.Minute))
	var result response
	if json.NewEncoder(c).Encode(r) != nil || !receive(c, &result) {
		return "", errFailed
	}
	if result.Error == "" && validPath(result.Path) {
		return result.Path, nil
	}
	if result.Path == "" && safeText(result.Error) {
		return "", errors.New(result.Error)
	}
	return "", errFailed
}

func handle(ctx context.Context, c net.Conn, generate generator) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r request
	if !receive(c, &r) || !r.valid() || ctx.Err() != nil {
		return
	}
	// The MCP client closes its end on cancellation. Interrupt pending
	// consent or network I/O even while there is no response to write.
	c.SetReadDeadline(time.Time{})
	go func() { var b [1]byte; c.Read(b[:]); cancel() }()
	if r.Gemini {
		ctx = context.WithValue(ctx, geminiContextKey{}, true)
	}
	path, err := generate(ctx, r.Prompt, r.Shape)
	result := response{Error: errFailed.Error()}
	if err == nil && validPath(path) {
		result = response{Path: path}
	}
	if safe, ok := err.(safeError); ok {
		result.Error = safe.Error()
	}
	c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if json.NewEncoder(c).Encode(result) == nil {
		// Give the reader time to drain the Windows pipe before closing it.
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

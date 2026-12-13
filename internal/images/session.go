package images

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"

	"workbuddy_local_proxy/internal/upstream"
)

// Session lives only in the desktop process. A connector can request an image
// but cannot ask for the credential. No HTTP or MCP method can enable sharing.
type Session struct {
	mu     sync.Mutex
	mode   Mode
	key    []byte
	epoch  uint64
	cancel context.CancelFunc
}

type Mode uint8

const (
	Independent Mode = iota
	Waiting
	Shared
	Changed
)

func (s *Session) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

func (s *Session) reset(mode Mode) {
	if s.cancel != nil {
		s.cancel()
	}
	clear(s.key)
	s.key = nil
	s.epoch++
	s.mode = mode
}

// Share is controlled by the local App. Turning it off drops the in-memory credential.
func (s *Session) Share(enable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if enable {
		s.reset(Waiting)
	} else {
		s.reset(Independent)
	}
}

// Begin is called only for real Responses requests, before dispatch. A
// successful upstream response must arrive in the same consent epoch.
// Scoped organization/project headers cannot safely be dropped for billing.
func (s *Session) Begin(req *http.Request) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode != Waiting && s.mode != Shared {
		return nil
	}
	if req.Header.Get("OpenAI-Project") != "" || req.Header.Get("OpenAI-Organization") != "" {
		return nil
	}
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok || !validImageKey(key) {
		return nil
	}
	epoch := s.epoch
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.epoch != epoch {
			return
		}
		if s.mode == Shared && string(s.key) != key {
			// Never silently switch which account pays for a tool call.
			s.reset(Changed)
		} else if s.mode == Waiting {
			s.key = []byte(key)
			s.mode = Shared
		}
	}
}

// Generate never returns a key. Mode changes cancel in-flight confirmations.
func (s *Session) Generate(ctx context.Context, prompt, shape string) (string, error) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return "", errors.New("已有生图请求在处理。")
	}
	var key string
	switch s.mode {
	case Waiting, Changed:
		s.mu.Unlock()
		return "", errors.New("请在 WorkBuddy Proxy 中确认本次复用，并用已配置的自定义模型成功发送一条普通对话。")
	case Shared:
		key = string(s.key)
	}
	job, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()
	credential := readImageCredential
	if key != "" {
		credential = func() (string, error) { return key, nil }
	}
	tr := upstream.Transport(0)
	defer tr.CloseIdleConnections()
	home, _ := os.UserHomeDir()
	g := imageGenerator{home: home, transport: tr, credential: credential, confirm: confirmImage}
	return g.generate(job, imageArgs{Prompt: prompt, Shape: shape})
}

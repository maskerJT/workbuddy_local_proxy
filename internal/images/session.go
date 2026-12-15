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
	mu           sync.Mutex
	mode         Mode
	confirmation Confirmation
	key          []byte
	epoch        uint64
	cancel       context.CancelFunc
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
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	eligible := ok && validImageKey(key) && req.Header.Get("OpenAI-Project") == "" && req.Header.Get("OpenAI-Organization") == ""
	if !eligible && s.mode == Waiting {
		return nil
	}
	epoch := s.epoch
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.epoch != epoch {
			return
		}
		if s.mode == Shared && (!eligible || string(s.key) != key) {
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
	tr := upstream.Transport(0)
	defer tr.CloseIdleConnections()
	home, _ := os.UserHomeDir()
	g := imageGenerator{home: home, transport: tr, credential: readImageCredential, confirm: confirmImage}
	return s.generate(ctx, g, imageArgs{Prompt: prompt, Shape: shape})
}

func (s *Session) generate(ctx context.Context, g imageGenerator, args imageArgs) (string, error) {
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
	// Snapshot the desktop preference for this call only. A pending prompt
	// still requires an answer, and a standalone generator always prompts.
	if s.confirmation == SkipThisRun || s.confirmation == SkipAlways {
		g.confirm = func(ctx context.Context, _ imageArgs) bool { return ctx.Err() == nil }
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
	if key != "" {
		g.credential = func() (string, error) { return key, nil }
	}
	return g.generate(job, args)
}

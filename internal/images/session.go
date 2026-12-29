package images

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"

	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/upstream"
)

// Session lives only in the desktop process. A connector can request an image
// but cannot ask for the credential. No HTTP or MCP method can enable sharing.
type Session struct {
	mu             sync.Mutex
	confirmation   Confirmation
	openai, gemini imageAccount
	active         *imageAccount
	cancel         context.CancelFunc
}

type imageAccount struct {
	mode    Mode
	key     []byte
	epoch   uint64
	binding modelBinding
}

type Mode uint8

const (
	Independent Mode = iota
	Waiting
	Shared
	Changed
	Configured // Explicit, account-pinned access to WorkBuddy models.json.
	Unavailable
)

func (s *Session) Mode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openai.mode
}

func (s *Session) GeminiMode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gemini.mode
}

func (s *Session) reset(account *imageAccount, mode Mode) {
	if s.active == account {
		s.cancel()
	}
	clear(account.key)
	account.key = nil
	account.binding = modelBinding{}
	account.epoch++
	account.mode = mode
}

// Share is controlled by the local App. Turning it off revokes both providers.
func (s *Session) Share(enable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mode := Independent
	if enable {
		mode = Waiting
	}
	s.reset(&s.openai, mode)
	s.reset(&s.gemini, mode)
}

// Begin is called only for real chat requests, before dispatch. Each provider
// has its own consent epoch so one account switch cannot replace the other.
// Scoped organization/project headers cannot safely be dropped for billing.
func (s *Session) Begin(req *http.Request) func() {
	if req.Method != http.MethodPost || len(req.Header.Values("Authorization")) != 1 {
		return nil
	}
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	var account *imageAccount
	var eligible bool
	switch req.URL.String() {
	case upstream.BaseURL + "/v1/responses":
		account = &s.openai
		eligible = ok && validImageKey(key) && req.Header.Get("OpenAI-Project") == "" && req.Header.Get("OpenAI-Organization") == ""
	case upstream.GoogleBaseURL + "/v1beta/openai/chat/completions":
		account = &s.gemini
		eligible = ok && upstream.ValidGeminiKey(key)
	default:
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if account.mode != Shared && (account.mode != Waiting || !eligible) {
		return nil
	}
	epoch := account.epoch
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if account.epoch != epoch {
			return
		}
		if account.mode == Shared && (!eligible || string(account.key) != key) {
			// Never silently switch which account pays for a tool call.
			s.reset(account, Changed)
		} else if account.mode == Waiting {
			account.key = []byte(key)
			account.mode = Shared
		}
	}
}

// Generate never returns a key. Mode changes cancel in-flight confirmations.
func (s *Session) Generate(ctx context.Context, prompt, shape string) (string, error) {
	tr := upstream.Transport(0)
	defer tr.CloseIdleConnections()
	home, _ := os.UserHomeDir()
	g := imageGenerator{home: home, transport: tr, credential: readImageCredential, confirm: confirmImage}
	return s.generate(ctx, g, imageArgs{Prompt: prompt, Shape: shape, gemini: bridge.IsGemini(ctx)})
}

func (s *Session) generate(ctx context.Context, g imageGenerator, args imageArgs) (string, error) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return "", errors.New("已有生图请求在处理。")
	}
	account := &s.openai
	if args.gemini {
		account = &s.gemini
	}
	switch account.mode {
	case Unavailable:
		s.mu.Unlock()
		return "", errModel
	case Configured:
		g.binding = account.binding
	case Independent:
		if args.gemini {
			s.mu.Unlock()
			return "", errors.New("Nano Banana 需要在 WorkBuddy Proxy 中开启密钥复用，并用 Gemini 成功发送一条普通对话。")
		}
	case Waiting, Changed:
		s.mu.Unlock()
		return "", errors.New("请在 WorkBuddy Proxy 中确认密钥复用，并用 " + args.provider() + " 自定义模型成功发送一条普通对话。")
	case Shared:
		key := string(account.key)
		g.credential = func() (string, error) { return key, nil }
	}
	// Snapshot the desktop preference for this call only. A pending prompt
	// still requires an answer, and a standalone generator always prompts.
	if s.confirmation == SkipThisRun || s.confirmation == SkipAlways {
		g.confirm = func(ctx context.Context, _ imageArgs) bool { return ctx.Err() == nil }
	}
	job, cancel := context.WithCancel(ctx)
	s.active, s.cancel = account, cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.active, s.cancel = nil, nil
		s.mu.Unlock()
	}()
	path, err := g.generate(job, args)
	if errors.Is(err, errModel) || errors.Is(err, errBinding) {
		s.mu.Lock()
		if account.mode == Configured && account.binding == g.binding {
			account.mode = Unavailable
		}
		s.mu.Unlock()
	}
	return path, err
}

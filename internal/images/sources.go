package images

import (
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"

	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/upstream"
)

// The desktop grants access to one exact profile, model and account per provider.
// Only a non-reversible comparison value is stored, never an API key or URL.
type modelBinding struct {
	profile connector.Profile
	digest  [32]byte
}

type bindings struct{ openai, google modelBinding }

type Source struct {
	Name     string
	Selected bool
	binding  modelBinding
}

var (
	errBinding = errors.New("生图授权记录不可用，请在桌面「密钥来源」重新选择。")
	errModel   = errors.New("WorkBuddy 模型或密钥已变更、删除或不可读取。请在「密钥来源」重新授权。")
	modelName  = regexp.MustCompile(`^(gpt|gemini)-[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
)

func (b bindings) encode() []byte {
	if b == (bindings{}) {
		return nil
	}
	data := []byte{1, byte(b.openai.profile), byte(b.google.profile)}
	data = append(data, b.openai.digest[:]...)
	return append(data, b.google.digest[:]...)
}

func decodeBindings(data []byte) (bindings, error) {
	if len(data) == 0 {
		return bindings{}, nil
	}
	if len(data) != 67 || data[0] != 1 {
		return bindings{}, errBinding
	}
	var b bindings
	for i, x := range []*modelBinding{&b.openai, &b.google} {
		x.profile = connector.Profile(data[1+i])
		copy(x.digest[:], data[3+32*i:3+32*(i+1)])
		if *x != (modelBinding{}) && ((x.profile != connector.Standard && x.profile != connector.AI) || x.digest == [32]byte{}) {
			return bindings{}, errBinding
		}
	}
	return b, nil
}

func currentBindings() (bindings, error) {
	data, err := loadBindingData()
	if err != nil {
		return bindings{}, errBinding
	}
	return decodeBindings(data)
}

func (b bindings) forProvider(google bool) modelBinding {
	if google {
		return b.google
	}
	return b.openai
}

// A custom provider may use an OpenAI-compatible key format. Only list models
// whose exact URL identifies the same provider as the fixed image destination.
func eligibleModel(name, address, key string, google bool) bool {
	if !modelName.MatchString(name) || strings.Contains(name, key) || strings.Contains(name, "sk-") ||
		strings.Contains(name, "AQ.") || strings.Contains(name, "AIza") {
		return false
	}
	base := strings.TrimSuffix(address, "/")
	if google {
		base = strings.TrimSuffix(base, "/chat/completions")
		return strings.HasPrefix(name, "gemini-") && upstream.ValidGeminiKey(key) &&
			(base == upstream.GoogleBaseURL+"/v1beta/openai" || base == "http://127.0.0.1:8765/gemini/v1")
	}
	if strings.HasSuffix(base, "/responses") {
		base = strings.TrimSuffix(base, "/responses")
	} else {
		base = strings.TrimSuffix(base, "/chat/completions")
	}
	return strings.HasPrefix(name, "gpt-") && validImageKey(key) &&
		(base == upstream.BaseURL+"/v1" || base == "http://127.0.0.1:8765/v1")
}

func identify(profile connector.Profile, id, name, address, key string) modelBinding {
	return modelBinding{profile, sha256.Sum256([]byte(strings.Join([]string{id, name, address, key}, "\x00")))}
}

// Reject ambiguous display names, even when a previously unique model has
// gained another entry. A name alone must never choose which account pays.
func visitSources(home string, p connector.Profile, visit func(bool, Source, string)) error {
	seen := map[string]bool{}
	return p.VisitModels(home, func(id, name, address, key string) {
		google := strings.HasPrefix(name, "gemini-")
		if strings.ContainsRune(id, 0) || !eligibleModel(name, address, key, google) {
			return
		}
		if seen[name] {
			visit(google, Source{Name: name}, "")
			return
		}
		seen[name] = true
		visit(google, Source{Name: name, binding: identify(p, id, name, address, key)}, key)
	})
}

// Sources is called only after the user approves reading the named profile.
// Index zero is always the original in-memory chat route.
func (s *Session) Sources(home string, p connector.Profile) (openai, google []Source, err error) {
	s.mu.Lock()
	current := bindings{s.openai.binding, s.gemini.binding}
	s.mu.Unlock()
	options := []Source{}
	duplicate := map[string]bool{}
	err = visitSources(home, p, func(g bool, src Source, k string) {
		if k == "" {
			duplicate[src.Name] = true
			return
		}
		src.Selected = current.forProvider(g) == src.binding
		options = append(options, src)
	})
	if err != nil {
		return nil, nil, errModel
	}
	openai = []Source{{}}
	google = []Source{{}}
	for _, src := range options {
		if duplicate[src.Name] {
			continue
		}
		if strings.HasPrefix(src.Name, "gemini-") {
			google = append(google, src)
		} else {
			openai = append(openai, src)
		}
	}
	return openai, google, nil
}

func (b modelBinding) resolve(home string, google bool) (string, error) {
	var value, name string
	ambiguous := false
	err := visitSources(home, b.profile, func(g bool, src Source, k string) {
		if g != google {
			return
		}
		if k == "" && src.Name == name {
			ambiguous = true
		}
		if src.binding == b && k != "" {
			name, value = src.Name, k
		}
	})
	if err != nil || ambiguous || value == "" {
		return "", errModel
	}
	return value, nil
}

// Restore only opt-in metadata. Startup and tool discovery never open models.json.
func (s *Session) LoadSources() error {
	b, err := currentBindings()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.reset(&s.openai, Unavailable)
		s.reset(&s.gemini, Unavailable)
		return err
	}
	s.applySources(b)
	return nil
}

func (s *Session) applySources(b bindings) {
	apply := func(a *imageAccount, bind modelBinding) {
		if bind == (modelBinding{}) {
			if a.mode != Shared && a.mode != Waiting {
				s.reset(a, Waiting)
			}
			return
		}
		s.reset(a, Configured)
		a.binding = bind
	}
	apply(&s.openai, b.openai)
	apply(&s.gemini, b.google)
}

func (s *Session) SetSources(home string, openai, google Source) error {
	return s.setSources(home, bindings{openai.binding, google.binding}, saveBindingData)
}

func (s *Session) setSources(home string, b bindings, write func([]byte) error) error {
	for _, google := range []bool{false, true} {
		if src := b.forProvider(google); src != (modelBinding{}) {
			if _, err := src.resolve(home, google); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := write(b.encode()); err != nil {
		return errBinding
	}
	s.applySources(b)
	return nil
}

// Explicit UI revocation is persistent. Closing the app only clears memory.
func (s *Session) DisableSharing() error {
	if err := saveBindingData(nil); err != nil {
		return errBinding
	}
	s.Share(false)
	return nil
}

// A chat credential change cannot opt a different provider out of a binding.
func (s *Session) ResetChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range []*imageAccount{&s.openai, &s.gemini} {
		if a.mode == Changed {
			s.reset(a, Waiting)
		}
	}
}

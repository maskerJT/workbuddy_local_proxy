package chat

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// The Google Chat Completions shim puts an opaque thought signature in
// tool_calls[].extra_content.google. Some clients retain only standard fields.
// Restore an actual signature only for the same credential, model, call ID
// and function name. Never synthesize signatures or retain tool arguments.
type signatureCache struct {
	mu      sync.Mutex
	entries map[[32]byte]signature
}

type signature struct {
	value string
	saved time.Time
}

const (
	signatureLimit = 128
	signatureTTL   = 15 * time.Minute
)

type geminiTurn struct {
	cache   *signatureCache
	scope   [32]byte
	partial map[[2]int]callIdentity
	accept  func()
}

type callIdentity struct{ id, name string }

func (c callIdentity) valid() bool {
	return c.id != "" && c.name != "" && len(c.id) <= 512 && len(c.name) <= 512 &&
		!strings.ContainsRune(c.id, 0) && !strings.ContainsRune(c.name, 0)
}

func (c *signatureCache) turn(auth, model string) geminiTurn {
	return geminiTurn{cache: c, scope: sha256.Sum256([]byte(auth + "\x00" + model))}
}

func (t *geminiTurn) index(call callIdentity) [32]byte {
	return sha256.Sum256([]byte(string(t.scope[:]) + "\x00" + call.id + "\x00" + call.name))
}

func (c *signatureCache) save(key [32]byte, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[[32]byte]signature)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= signatureLimit {
		var oldest [32]byte
		var when time.Time
		for k, v := range c.entries {
			if when.IsZero() || v.saved.Before(when) {
				when, oldest = v.saved, k
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = signature{value, time.Now()}
}

func (c *signatureCache) get(key [32]byte) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if ok && time.Since(entry.saved) >= signatureTTL {
		delete(c.entries, key)
		return ""
	}
	return entry.value
}

func (t *geminiTurn) observe(reply geminiReply, stream bool) {
	if t.accept != nil && len(reply.Choices) > 0 {
		t.accept()
		t.accept = nil
	}
	for _, choice := range reply.Choices {
		calls := choice.Message.Calls
		if stream {
			calls = choice.Delta.Calls
		}
		for _, call := range calls {
			// In a stream the ID/name and signature can arrive in different deltas.
			idx := [2]int{choice.Index, call.Index}
			ident := t.partial[idx]
			if call.ID != "" && call.ID != ident.id {
				ident = callIdentity{id: call.ID}
			}
			if call.Function.Name != "" {
				ident.name = call.Function.Name
			}
			if len(ident.id) > 512 || len(ident.name) > 512 {
				continue
			}
			if stream && len(t.partial) < signatureLimit {
				if t.partial == nil {
					t.partial = make(map[[2]int]callIdentity)
				}
				t.partial[idx] = ident
			}
			sig := call.Extra.Google.Signature
			if ident.valid() && sig != "" && len(sig) <= 64<<10 {
				t.cache.save(t.index(ident), sig)
			}
		}
	}
}

func (t *geminiTurn) restore(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"tool_calls"`)) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root map[string]any
	if dec.Decode(&root) != nil {
		return body
	}
	messages, _ := root["messages"].([]any)
	restored := 0
	for _, raw := range messages {
		msg, _ := raw.(map[string]any)
		if msg["role"] != "assistant" {
			continue
		}
		calls, _ := msg["tool_calls"].([]any)
		for _, item := range calls {
			call, _ := item.(map[string]any)
			if call["extra_content"] != nil {
				continue
			}
			id, _ := call["id"].(string)
			fn, _ := call["function"].(map[string]any)
			name, _ := fn["name"].(string)
			ident := callIdentity{id, name}
			if !ident.valid() {
				continue
			}
			if sig := t.cache.get(t.index(ident)); sig != "" {
				call["extra_content"] = map[string]any{"google": map[string]string{"thought_signature": sig}}
				restored++
				if restored > signatureLimit {
					return body
				}
			}
		}
	}
	if restored > 0 {
		if out, err := json.Marshal(root); err == nil && len(out) <= maxRequestSize {
			return out
		}
	}
	return body
}

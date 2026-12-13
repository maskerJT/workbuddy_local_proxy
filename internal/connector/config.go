// Package connector manages only the openai-images entry in WorkBuddy's
// per-user MCP configuration. No configuration values leave this package.
package connector

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// State describes the on-disk configuration, not a running MCP session.
type State uint8

const (
	Unavailable State = iota // Invalid source, unsupported layout or I/O error.
	Missing                  // An entry can be added without replacing one.
	Ready                    // An enabled entry points at this installation.
	Conflict                 // An existing entry would require a user decision.
)

const name = "openai-images"

type server struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

func desired(executable string, port int) server {
	args := []string{"-image-mcp"}
	if port != 0 {
		args = append(args, "-proxy-port", strconv.Itoa(port))
	}
	return server{"stdio", executable, args}
}

// The standard decoder otherwise silently accepts duplicate keys. Check
// even objects unrelated to this connector, and bound recursion on bad input.
func unique(d *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := d.Token()
	if err != nil {
		return false
	}
	start, container := token.(json.Delim)
	if !container {
		return true
	}
	seen := make(map[string]bool)
	for d.More() {
		if start == '{' {
			key, err := d.Token()
			k, ok := key.(string)
			if err != nil || !ok || seen[k] {
				return false
			}
			seen[k] = true
		}
		if !unique(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

// field finds an exact member and its offset in the original object. Reject
// near-matches to avoid creating two names a client may treat as identical.
func field(data []byte, key string) (json.RawMessage, int, bool) {
	d := json.NewDecoder(bytes.NewReader(data))
	if first, _ := d.Token(); first != json.Delim('{') {
		return nil, 0, false
	}
	var value json.RawMessage
	var offset int
	for d.More() {
		k, _ := d.Token()
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return nil, 0, false
		}
		if k == key {
			value, offset = raw, int(d.InputOffset())-len(raw)
		} else if strings.EqualFold(strings.TrimSpace(k.(string)), key) {
			return nil, 0, false
		}
	}
	return value, offset, true
}

// plan inserts one new member without reserializing any existing data.
func plan(data []byte, want server) (State, []byte) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if !utf8.Valid(data) || !json.Valid(data) || !unique(d, 0) {
		return Unavailable, nil
	}
	servers, at, ok := field(data, "mcpServers")
	if !ok {
		return Unavailable, nil
	}
	add := map[string]any{name: want}
	if stray, _, ok := field(data, name); !ok || stray != nil {
		return Conflict, nil
	}
	if servers == nil {
		add = map[string]any{"mcpServers": add}
		at = bytes.IndexByte(data, '{')
	} else {
		if servers[0] != '{' {
			return Unavailable, nil
		}
		entry, _, ok := field(servers, name)
		if !ok {
			return Conflict, nil
		}
		if entry != nil {
			if compatible(entry, want) {
				return Ready, nil
			}
			return Conflict, nil
		}
	}
	at++ // Just after the opening brace of the selected object.
	encoded, _ := json.Marshal(add)
	out := append([]byte{}, data[:at]...)
	out = append(out, encoded[1:len(encoded)-1]...)
	if bytes.TrimSpace(data[at:])[0] != '}' {
		out = append(out, ',')
	}
	out = append(out, data[at:]...)
	return Missing, out
}

func compatible(raw []byte, want server) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for k, v := range fields {
		switch k {
		case "type", "command", "args":
		case "enabled":
			if string(v) != "true" {
				return false
			}
		case "disabled":
			if string(v) != "false" {
				return false
			}
		default:
			return false // Never assume unknown settings are safe.
		}
	}
	var got server
	return json.Unmarshal(raw, &got) == nil && got.Type == want.Type &&
		slices.Equal(got.Args, want.Args) && sameCommand(got.Command, want.Command)
}

func sameCommand(got, want string) bool {
	if got == want {
		return true
	}
	// The installer also ships a command-line alias. Do not open an
	// arbitrary command path from the configuration to compare binaries.
	if filepath.Dir(got) != filepath.Dir(want) || filepath.Clean(got) != got {
		return false
	}
	a, b := filepath.Base(got), filepath.Base(want)
	if !(a == "wbproxy.exe" && b == "workbuddy-local-proxy.exe" ||
		b == "wbproxy.exe" && a == "workbuddy-local-proxy.exe") {
		return false
	}
	x, err := os.Lstat(got)
	y, err2 := os.Lstat(want)
	if err != nil || err2 != nil || !x.Mode().IsRegular() || linked(x) || x.Size() != y.Size() {
		return false
	}
	if os.SameFile(x, y) {
		return true
	}
	hash := func(path string) []byte {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil {
			return nil
		}
		return h.Sum(nil)
	}
	sum := hash(want)
	return sum != nil && bytes.Equal(sum, hash(got))
}

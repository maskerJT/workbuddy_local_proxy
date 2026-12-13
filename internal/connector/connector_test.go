package connector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (home, executable, path string) {
	t.Helper()
	home = t.TempDir()
	executable = filepath.Join(home, "WorkBuddy Proxy.exe")
	put(t, executable, "fake desktop")
	return home, executable, filepath.Join(home, Standard.RelativePath())
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRegister(t *testing.T) {
	for _, port := range []int{0, 7890} {
		home, exe, path := fixture(t)
		if Standard.Inspect(home, exe, port) != Missing {
			t.Fatal("not missing")
		}
		if _, err := os.Lstat(filepath.Dir(path)); !os.IsNotExist(err) {
			t.Fatal("Inspect created a directory")
		}
		if Standard.Register(home, exe, port) != Ready || Standard.Inspect(home, exe, port) != Ready {
			t.Fatal("not ready")
		}
		before := readText(t, path)
		var config struct {
			Servers map[string]server `json:"mcpServers"`
		}
		if json.Unmarshal([]byte(before), &config) != nil || len(config.Servers) != 1 {
			t.Fatal("invalid config")
		}
		got := config.Servers[name]
		args := "-image-mcp"
		if port != 0 {
			args += " -proxy-port 7890"
		}
		if got.Type != "stdio" || got.Command != exe || strings.Join(got.Args, " ") != args {
			t.Fatal("wrong command")
		}
		if Standard.Register(home, exe, port) != Ready || Standard.Register(home, exe, 1999) != Conflict ||
			readText(t, path) != before {
			t.Fatal("overwrote existing connector")
		}
	}
}

func TestMerge(t *testing.T) {
	const other = `"other": { "enabled":false, "n":10000000000000000001, "env":{"x":"\\a"} }`
	for _, input := range []string{" \n{ " + other + " }\r\n", "{ \"mcpServers\": {" + other + "}, \"keep\":true }", "{ " + other + ", \"mcpServers\": {} }"} {
		home, exe, path := fixture(t)
		if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, path, input)
		if Standard.Inspect(home, exe, 0) != Missing || readText(t, path) != input ||
			Standard.Register(home, exe, 0) != Ready || Standard.Inspect(home, exe, 0) != Ready {
			t.Fatal("merge failed")
		}
		if !strings.Contains(readText(t, path), other) {
			t.Fatal("modified unrelated data")
		}
		info, err := os.Stat(path)
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
			t.Fatal("lost permissions")
		}
	}
}

func TestRefuseUnsafeInput(t *testing.T) {
	home, exe, path := fixture(t)
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		"", "null", "[]", "{", "{}{}", "{/*comment*/}", "{\"mcpServers\":{},}", "{\"mcpServers\":null}",
		`{"mcpServers":{},"mcp\u0053ervers":{}}`, `{"mcpServers":{"OpenAI-Images":{}}}`,
		`{"mcpServers":{"openai-images":null}}`, `{"mcpServers":{"openai-images":{"type":"http"}}}`,
		`{"other":[{"a":1,"a":2}]}`, "{\"x\":\"\xff\"}",
		strings.Repeat("[", 80) + strings.Repeat("]", 80),
	} {
		put(t, path, data)
		if got := Standard.Register(home, exe, 0); (got != Conflict && got != Unavailable) || readText(t, path) != data {
			t.Fatalf("unsafe input accepted: %q", data)
		}
	}
	for _, opt := range []string{`"disabled":true`, `"enabled":false`, `"args":[]`, `"env":{"x":"a"}`} {
		encoded, _ := json.Marshal(desired(exe, 0))
		data := `{"mcpServers":{"openai-images":{` + opt + "," + string(encoded[1:]) + "}}"
		put(t, path, data)
		if got := Standard.Register(home, exe, 0); (got != Conflict && got != Unavailable) || readText(t, path) != data {
			t.Fatal("ambiguous entry accepted")
		}
	}
	if Standard.Register(home, "x", 0) != Unavailable || Standard.Register(home, exe, -1) != Unavailable || Standard.Register("", exe, 1) != Unavailable {
		t.Fatal("invalid arguments")
	}
}

func TestLegacyAliases(t *testing.T) {
	home, exe, path := fixture(t)
	a := filepath.Join(home, "wbproxy.exe")
	b := filepath.Join(home, "workbuddy-local-proxy.exe")
	put(t, a, "one")
	put(t, b, "one")
	if Standard.Register(home, a, 0) != Ready || Standard.Inspect(home, b, 0) != Ready {
		t.Fatal("matching legacy alias")
	}
	before := readText(t, path)
	put(t, b, "two")
	if Standard.Register(home, b, 0) != Conflict || Standard.Register(home, exe, 0) != Conflict || readText(t, path) != before {
		t.Fatal("different binary accepted")
	}
}

func TestLinks(t *testing.T) {
	for _, kind := range []string{"dir", "file", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			home, exe, path := fixture(t)
			outside := t.TempDir()
			target := filepath.Join(outside, file)
			put(t, target, "{}")
			var err error
			if kind == "dir" {
				err = os.Symlink(outside, filepath.Dir(path))
			} else {
				if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if kind == "hardlink" {
					err = os.Link(target, path)
				} else {
					err = os.Symlink(target, path)
				}
			}
			if err != nil {
				t.Skip("links unavailable")
			}
			if Standard.Register(home, exe, 0) != Unavailable || readText(t, target) != "{}" || readText(t, path) != "{}" {
				t.Fatal("link followed")
			}
		})
	}
}

func TestConcurrentEdit(t *testing.T) {
	home, _, path := fixture(t)
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(home, Standard.directory()))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, exists := range []bool{false, true} {
		if exists {
			put(t, path, "{}")
		}
		before, original, ok := read(root)
		put(t, path, `{"edited":true}`)
		if !ok || publish(root, before, original, []byte("{}")) || readText(t, path) != `{"edited":true}` {
			t.Fatal("concurrent edit overwritten")
		}
	}
}

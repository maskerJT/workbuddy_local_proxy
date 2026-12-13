package connector

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newProfileFixture(t *testing.T, home, directory string) string {
	t.Helper()
	path := filepath.Join(home, directory)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(path, "mcp.json")
}

func assertProfileAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected absent path %s, got %v", path, err)
	}
}

func TestSingleProfile(t *testing.T) {
	for _, tc := range []struct {
		directory, other string
		want             Profile
	}{
		{".workbuddy-ai", ".workbuddy", AI},
		{".workbuddy", ".workbuddy-ai", Standard},
	} {
		t.Run(tc.directory, func(t *testing.T) {
			home, exe, _ := fixture(t)
			path := newProfileFixture(t, home, tc.directory)
			p := Detect(home)
			if p != tc.want || p.RelativePath() != filepath.Join(tc.directory, "mcp.json") || p.Inspect(home, exe, 7890) != Missing {
				t.Fatalf("wrong profile or unexpected state: %v", p)
			}
			assertProfileAbsent(t, path)
			if p.Register(home, exe, 7890) != Ready || p.Inspect(home, exe, 7890) != Ready {
				t.Fatal("registration failed")
			}
			var config struct {
				Servers map[string]server `json:"mcpServers"`
			}
			if json.Unmarshal([]byte(readText(t, path)), &config) != nil {
				t.Fatal("invalid MCP config")
			}
			s := config.Servers["openai-images"]
			if s.Command != exe || s.Type != "stdio" || strings.Join(s.Args, " ") != "-image-mcp -proxy-port 7890" {
				t.Fatal("wrong connector registered")
			}
			assertProfileAbsent(t, filepath.Join(home, tc.other))
		})
	}
}

func TestUnresolvedProfileDoesNotWrite(t *testing.T) {
	home, exe, _ := fixture(t)
	if p := Detect(home); p != Unknown || p.RelativePath() != "" || p.Register(home, exe, 0) == Ready {
		t.Fatal("registered without an existing profile")
	}
	assertProfileAbsent(t, filepath.Join(home, ".workbuddy"))
	assertProfileAbsent(t, filepath.Join(home, ".workbuddy-ai"))
	standard := newProfileFixture(t, home, ".workbuddy")
	ai := newProfileFixture(t, home, ".workbuddy-ai")
	if p := Detect(home); p != Both || p.RelativePath() != "" || p.Register(home, exe, 0) == Ready {
		t.Fatal("selected a profile without an explicit choice")
	}
	assertProfileAbsent(t, standard)
	assertProfileAbsent(t, ai)
}

// A previous release could have written the standard profile even when the
// active client uses the AI profile. Its entry must not hide a missing one.
func TestExplicitAIProfileAfterStandardRegistration(t *testing.T) {
	home, exe, _ := fixture(t)
	standard := newProfileFixture(t, home, ".workbuddy")
	if Standard.Register(home, exe, 0) != Ready {
		t.Fatal("fixture registration failed")
	}
	before := readText(t, standard)
	ai := newProfileFixture(t, home, ".workbuddy-ai")
	const existing = `"sample":{"type":"stdio","command":"fixture"}`
	put(t, ai, `{"mcpServers":{`+existing+`}}`)
	if Detect(home) != Both || Standard.Inspect(home, exe, 0) != Ready || AI.Inspect(home, exe, 0) != Missing {
		t.Fatal("the two profiles were conflated")
	}
	if AI.Register(home, exe, 0) != Ready || AI.Inspect(home, exe, 0) != Ready {
		t.Fatal("could not register the selected AI profile")
	}
	updated := readText(t, ai)
	if readText(t, standard) != before || !strings.Contains(updated, existing) || !strings.Contains(updated, `"openai-images"`) {
		t.Fatal("existing settings were overwritten")
	}
}

func TestUnsafeAIProfileNeverFallsBack(t *testing.T) {
	for _, kind := range []string{"not-directory", "directory-link", "file-link", "conflict"} {
		t.Run(kind, func(t *testing.T) {
			home, exe, _ := fixture(t)
			standard := newProfileFixture(t, home, ".workbuddy")
			ai := filepath.Join(home, ".workbuddy-ai")
			target := ai
			content := "{}"
			want := Unavailable
			switch kind {
			case "not-directory":
				put(t, ai, content)
			case "directory-link", "file-link":
				outside := t.TempDir()
				target = filepath.Join(outside, "mcp.json")
				put(t, target, content)
				source, dest := outside, ai
				if kind == "file-link" {
					source, dest = target, newProfileFixture(t, home, ".workbuddy-ai")
				}
				if err := os.Symlink(source, dest); err != nil {
					t.Skip("symlinks unavailable")
				}
				t.Cleanup(func() {
					if info, err := os.Lstat(dest); err != nil || info.Mode()&os.ModeSymlink == 0 {
						t.Error("symbolic link replaced")
					}
				})
			case "conflict":
				target = newProfileFixture(t, home, ".workbuddy-ai")
				content = `{"mcpServers":{"openai-images":{"type":"stdio","command":"foreign","args":[]}}}`
				put(t, target, content)
				want = Conflict
			}
			if (kind == "not-directory" || kind == "directory-link") && Detect(home) != Unknown {
				t.Fatal("unsafe directory mistaken for a usable profile")
			}
			if AI.Inspect(home, exe, 0) != want || AI.Register(home, exe, 0) != want || readText(t, target) != content {
				t.Fatal("unsafe profile was not preserved")
			}
			assertProfileAbsent(t, standard)
		})
	}
}

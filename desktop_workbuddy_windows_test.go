package main

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

func TestWorkBuddyPath(t *testing.T) {
	for value, want := range map[string]string{
		`"C:\Program Files\WorkBuddy\WorkBuddy.exe"`: `C:\Program Files\WorkBuddy\WorkBuddy.exe`,
		`D:/应用/WORKBUDDY.EXE`:                        `D:\应用\WORKBUDDY.EXE`,
	} {
		if got := workBuddyPath(value, "WorkBuddy.exe"); got != want {
			t.Errorf("workBuddyPath(%q) = %q, want %q", value, got, want)
		}
	}
	for _, value := range []string{
		"", `WorkBuddy.exe`, `.\WorkBuddy.exe`, `\WorkBuddy.exe`, `C:WorkBuddy.exe`,
		`\\server\share\WorkBuddy.exe`, `\\?\C:\WorkBuddy.exe`, `https://example.com/WorkBuddy.exe`,
		`C:\OtherWorkBuddy.exe`, `C:\WorkBuddy.exe.cmd`, `C:\foo\..\WorkBuddy.exe`,
		`C:\WorkBuddy.exe --test`, `"C:\other.exe" "C:\WorkBuddy.exe"`, `C:\foo:bar\WorkBuddy.exe`,
		"C:\\other.exe\x00\\WorkBuddy.exe",
	} {
		if got := workBuddyPath(value, "WorkBuddy.exe"); got != "" {
			t.Errorf("unexpectedly accepted %q as %q", value, got)
		}
	}
}

func TestWorkBuddyAIPath(t *testing.T) {
	const ai = "WorkBuddy AI.exe"
	const path = `C:\Program Files\WorkBuddy AI\WorkBuddy AI.exe`
	if got := workBuddyPath(`"`+path+`"`, ai); got != path {
		t.Fatal(got)
	}
	for _, bad := range []string{
		ai, `C:\WorkBuddy.exe`, `C:\WorkBuddyAI.exe`, `C:\WorkBuddy AI.exe.cmd`,
		path + " -arg", `"C:\cmd.exe" "` + path + `"`, `\\server\share\WorkBuddy AI.exe`,
	} {
		if workBuddyPath(bad, ai) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
	if workBuddyPath(path, "WorkBuddy.exe") != "" || workBuddyPath(`C:\cmd.exe`, "cmd.exe") != "" {
		t.Fatal("wrong executable accepted")
	}
}

func TestWorkBuddyLaunchOrder(t *testing.T) {
	registered := func(hive syscall.Handle, exe string) string {
		if hive == syscall.HKEY_CURRENT_USER {
			return `C:\User\` + exe
		}
		return `C:\Machine\` + exe
	}
	env := func(root string) string { return `C:\` + root }
	for _, preferAI := range []bool{false, true} {
		first, second := "WorkBuddy", "WorkBuddy AI"
		if preferAI {
			first, second = second, first
		}
		suffix := `\` + first + `\` + first + ".exe"
		want := []string{
			`C:\User\` + first + ".exe", `C:\Machine\` + first + ".exe",
			`C:\LOCALAPPDATA\Programs` + suffix, `C:\LOCALAPPDATA` + suffix,
			`C:\ProgramFiles` + suffix, `C:\ProgramFiles(x86)` + suffix,
			`C:\User\` + second + ".exe",
		}
		var got []string
		search := workBuddySearch{
			registered: registered,
			getenv:     env,
			shortcuts:  func(string) []string { return nil },
			start: func(path string) bool {
				got = append(got, path)
				return path == want[len(want)-1]
			},
		}
		ok := search.launch(first) || search.launch(second)
		if !ok || !slices.Equal(got, want) {
			t.Fatalf("preferAI=%t: %q", preferAI, got)
		}
	}
}

func TestWorkBuddySavedAndShortcutTargets(t *testing.T) {
	const target = `D:\Program Files\WorkBuddy\WorkBuddy.exe`
	var attempts []string
	search := workBuddySearch{
		saved:      `C:\old\WorkBuddy.exe`,
		registered: func(syscall.Handle, string) string { return "" },
		getenv:     func(string) string { return "" },
		shortcuts: func(string) []string {
			return []string{`C:\cmd.exe`, target + " --flag", `\\host\WorkBuddy.exe`, `E:\WorkBuddy AI.exe`, target}
		},
		start: func(path string) bool {
			attempts = append(attempts, path)
			return path == target
		},
	}
	if !search.launch("WorkBuddy") || !slices.Equal(attempts, []string{search.saved, target}) {
		t.Fatalf("unexpected launch attempts %q", attempts)
	}
	key := `Software\WorkBuddyLocalProxy-Test-` + rand.Text()
	if !rememberWorkBuddy(key, target) {
		t.Fatal("cannot save selection")
	}
	defer registry.DeleteKey(registry.CURRENT_USER, key)
	search.saved = savedWorkBuddy(key)
	attempts = nil
	search.shortcuts = func(string) []string { t.Fatal("saved path ignored"); return nil }
	if search.saved != target || !search.launch("WorkBuddy") || !slices.Equal(attempts, []string{target}) {
		t.Fatal("user-selected client was not reused")
	}
}

func TestWorkBuddyShellLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "本地 应用")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target, shortcut := filepath.Join(dir, "WorkBuddy.exe"), filepath.Join(dir, "WorkBuddy.lnk")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// Create a real link with arguments. Never execute either file.
	withShellLink(func(link, file *shellInterface) {
		for _, call := range []struct {
			index int
			value string
		}{{20, target}, {11, "--ignore"}} { // SetPath, SetArguments
			hr, _, _ := syscall.SyscallN(link.vtable[call.index], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(wide(call.value))))
			if hr != 0 {
				t.Fatalf("set link field: %#x", hr)
			}
		}
		hr, _, _ := syscall.SyscallN(file.vtable[6], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(wide(shortcut))), 1) // Save
		if hr != 0 {
			t.Fatalf("save shortcut: %#x", hr)
		}
	})
	// The shell can expand an 8.3 TEMP prefix to its long path on save.
	got := shortcutTarget(shortcut)
	actual, gotErr := os.Stat(workBuddyPath(got, "WorkBuddy.exe"))
	expected, wantErr := os.Stat(target)
	if gotErr != nil || wantErr != nil || !os.SameFile(actual, expected) {
		t.Fatalf("shortcut target %q does not identify %q", got, target)
	}
}

func TestWorkBuddyDialogABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(openFileName{}) != 152 {
		t.Fatal("unexpected OPENFILENAMEW size")
	}
}

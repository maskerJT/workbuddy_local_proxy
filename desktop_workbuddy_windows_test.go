package main

import (
	"slices"
	"syscall"
	"testing"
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
		ok := tryWorkBuddy(preferAI, registered, env, func(path string) bool {
			got = append(got, path)
			return path == want[len(want)-1]
		})
		if !ok || !slices.Equal(got, want) {
			t.Fatalf("preferAI=%t: %q", preferAI, got)
		}
	}
}

package main

import "testing"

func TestWorkBuddyPath(t *testing.T) {
	for value, want := range map[string]string{
		`"C:\Program Files\WorkBuddy\WorkBuddy.exe"`: `C:\Program Files\WorkBuddy\WorkBuddy.exe`,
		`D:/应用/WORKBUDDY.EXE`:                        `D:\应用\WORKBUDDY.EXE`,
	} {
		if got := workBuddyPath(value); got != want {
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
		if got := workBuddyPath(value); got != "" {
			t.Errorf("unexpectedly accepted %q as %q", value, got)
		}
	}
}

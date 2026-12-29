// Stand-in for the WorkBuddy executable on an isolated Windows CI runner.
package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	home := os.Getenv("USERPROFILE")
	if filepath.IsAbs(home) && filepath.Dir(home) == os.Getenv("RUNNER_TEMP") {
		if len(os.Args) == 2 && os.Args[1] == "window" {
			title, _ := windows.UTF16PtrFromString("WorkBuddy CI fixture")
			_, _ = windows.MessageBox(0, title, title, 0)
			return
		}
		_ = os.WriteFile(filepath.Join(home, "client-started"), nil, 0600)
	}
}

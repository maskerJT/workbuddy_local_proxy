// Stand-in for the WorkBuddy executable on an isolated Windows CI runner.
package main

import (
	"os"
	"path/filepath"
)

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	home := os.Getenv("USERPROFILE")
	if filepath.IsAbs(home) && filepath.Dir(home) == os.Getenv("RUNNER_TEMP") {
		_ = os.WriteFile(filepath.Join(home, "client-started"), nil, 0600)
	}
}

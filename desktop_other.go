//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func prepareConsole() {}
func pauseOnError()   {}
func openPage(page string) {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	_ = exec.Command(command, page).Run()
}

func systemProxyPort() int { return 0 }

func runDesktop() {}

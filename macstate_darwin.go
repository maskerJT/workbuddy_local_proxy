//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"

	"workbuddy_local_proxy/internal/connector"
)

const macHint = "本机直连 · 关闭窗口后继续运行，按 ⌘Q 退出。"

func macProfile(home, exe string) connector.Profile {
	p := connector.Detect(home)
	if p != connector.Both {
		return p
	}
	// Prefer the matching registration, not the mere presence of an old profile.
	a := connector.AI.Inspect(home, exe, 0) == connector.Ready
	b := connector.Standard.Inspect(home, exe, 0) == connector.Ready
	if a != b {
		if a {
			return connector.AI
		}
		return connector.Standard
	}
	if _, err := os.Stat(filepath.Join("/Applications", "WorkBuddy AI.app")); err == nil {
		return connector.AI
	}
	return connector.Both
}

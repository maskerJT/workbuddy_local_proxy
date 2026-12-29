//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"testing"

	"workbuddy_local_proxy/internal/connector"
)

func TestMacBothProfilesPreferRegisteredExecutable(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".workbuddy-ai", ".workbuddy"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(home, "WorkBuddyProxy")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if connector.Standard.Register(home, exe, 0) != connector.Ready || macProfile(home, exe) != connector.Standard {
		t.Fatal("unexpected profile")
	}
}

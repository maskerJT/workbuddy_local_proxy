package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

func TestMCPDisplaySeparatesHandshakeFromCredential(t *testing.T) {
	for _, tc := range []struct {
		config     connector.State
		seen, live bool
		want       string
	}{
		{connector.Missing, false, false, "待接入"},
		{connector.Ready, false, false, "已配置"},
		{connector.Ready, true, true, "已连接"},
		{connector.Ready, true, false, "已握手"},
		{connector.Conflict, true, false, "请核对配置"},
		{connector.Unavailable, false, false, "请核对配置"},
	} {
		a := desktop{config: tc.config, seen: tc.seen, connected: tc.live, mode: images.Waiting, probeNote: probePassed}
		state, key := a.imageInfo()
		if state != tc.want || !strings.Contains(key, "待复用") || a.imageHint() == "" {
			t.Errorf("waiting: %q %q, want %q", state, key, tc.want)
		}
		a.mode = images.Shared
		if s, k := a.imageInfo(); s != state || !strings.Contains(k, "正在复用") {
			t.Errorf("shared: %q %q", s, k)
		}
	}
}

func TestMissingLegacyMCPExecutableIsNotReady(t *testing.T) {
	home := t.TempDir()
	a := desktop{home: home, exe: filepath.Join(home, appTitle+".exe")}
	if err := os.WriteFile(a.exe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "workbuddy-local-proxy.exe")
	if err := os.WriteFile(alias, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if connector.Standard.Register(home, alias, 0) != connector.Ready || a.inspect(connector.Standard) != connector.Ready {
		t.Fatal("installed CLI connector not recognized")
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if a.inspect(connector.Standard) != connector.Conflict {
		t.Fatal("missing CLI cannot run the configured connector")
	}
}

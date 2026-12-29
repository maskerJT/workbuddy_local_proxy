package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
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
		{connector.Conflict, true, false, "核对配置"},
		{connector.Unavailable, false, false, "核对配置"},
	} {
		a := desktop{config: tc.config, seen: tc.seen, running: true}
		for _, mode := range []images.Mode{images.Waiting, images.Shared} {
			v := dashboard(chat.Status{}, a.config, tc.live, mode, images.Waiting, images.AskEveryTime)
			a.windowsStatus(&v, tc.live)
			if v.MCP != tc.want || !strings.Contains(v.Mode, keyState(mode)) || v.Tip == "" {
				t.Errorf("bad credential or handshake status %+v", v)
			}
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
	if connector.Standard.Register(home, alias, 0) != connector.Ready {
		t.Fatal("CLI registration failed")
	}
	a.config, a.cliConnector = a.inspect(connector.Standard)
	v := dashboardView{}
	a.windowsStatus(&v, false)
	if a.config != connector.Ready || !a.cliConnector || !strings.Contains(v.Tip, "命令行") {
		t.Fatal("CLI connector does not warn about the independently updated Gemini tool")
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if state, cli := a.inspect(connector.Standard); state != connector.Conflict || cli {
		t.Fatal("missing CLI cannot run the configured connector")
	}
}

func TestFitWindowOnScaledScreens(t *testing.T) {
	for _, tc := range []struct {
		dpi           uintptr
		width, height int
	}{
		{96, 1360, 690}, {120, 1354, 666}, {144, 1920, 942}, {192, 2560, 1330},
	} {
		d := fitDPI(tc.dpi, tc.width, tc.height)
		if d > tc.dpi || int(d)*desktopLayout.Window.W > 96*tc.width || int(d)*desktopLayout.Window.H > 96*tc.height {
			t.Fatal(tc, d)
		}
	}
}

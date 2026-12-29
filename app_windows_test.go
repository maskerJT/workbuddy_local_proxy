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
		a := desktop{config: tc.config, seen: tc.seen, connected: tc.live, mode: images.Waiting, geminiMode: images.Waiting, probeNote: probePassed}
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
	if connector.Standard.Register(home, alias, 0) != connector.Ready {
		t.Fatal("CLI registration failed")
	}
	a.config, a.cliConnector = a.inspect(connector.Standard)
	if a.config != connector.Ready || !a.cliConnector || !strings.Contains(a.imageHint(), "命令行") {
		t.Fatal("CLI connector does not warn about the independently updated Gemini tool")
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if state, cli := a.inspect(connector.Standard); state != connector.Conflict || cli {
		t.Fatal("missing CLI cannot run the configured connector")
	}
}

func TestGeminiDesktopStatus(t *testing.T) {
	a := desktop{running: true, connected: true, config: connector.Ready}
	a.status.LastKind, a.status.LastStatus = "gemini", 200
	if _, note := a.chatInfo(); !strings.Contains(note, "Gemini HTTP 200") {
		t.Errorf("last response: %q", note)
	}
	for _, tool := range []string{"openai_generate_image", "gemini_generate_image"} {
		if !strings.Contains(a.imageHint(), tool) {
			t.Errorf("connected state missing %s", tool)
		}
	}
	for _, tc := range []struct {
		openai, google        images.Mode
		action, first, second string
	}{
		{images.Waiting, images.Shared, "关闭复用", "OpenAI 待复用", "Gemini 正在复用"},
		{images.Shared, images.Waiting, "关闭复用", "OpenAI 正在复用", "Gemini 待复用"},
		{images.Shared, images.Changed, "重置复用", "OpenAI 正在复用", "Gemini 密钥已变更"},
		{images.Changed, images.Shared, "重置复用", "OpenAI 密钥已变更", "Gemini 正在复用"},
		{images.Independent, images.Independent, "开启复用", "OpenAI 需独立", "Gemini 生图暂停"},
	} {
		a.mode, a.geminiMode = tc.openai, tc.google
		_, note := a.imageInfo()
		if !strings.Contains(note, tc.first) || !strings.Contains(note, tc.second) || shareAction(tc.openai, tc.google) != tc.action {
			t.Errorf("unexpected session status for %+v: %q", tc, note)
		}
	}
}

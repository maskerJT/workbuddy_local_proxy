//go:build darwin && cgo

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

func TestMacStatusAndActions(t *testing.T) {
	s := chat.Status{Requests: 7, Patched: 6, LastStatus: 200}
	for _, tt := range []struct {
		state                connector.State
		live                 bool
		key                  images.Mode
		label, config, share string
	}{
		{connector.Ready, true, images.Shared, "已连接", "检查配置", "关闭复用"},
		{connector.Ready, false, images.Waiting, "已配置", "检查配置", "关闭复用"},
		{connector.Missing, false, images.Independent, "待接入", "接入生图", "开启复用"},
		{connector.Conflict, false, images.Changed, "核对配置", "检查配置", "重置复用"},
	} {
		v := dashboard(s, tt.state, tt.live, tt.key, tt.key, images.AskEveryTime)
		if v.MCP != tt.label || v.ConfigAction != tt.config || v.ShareAction != tt.share || !v.Healthy || !strings.Contains(v.Summary, "HTTP 200") || v.Choice != images.AskEveryTime {
			t.Fatal(v)
		}
	}
	s.LastIssue = "network"
	s.LastStatus = 502
	d := dashboard(s, connector.Ready, false, images.Shared, images.Waiting, images.SkipThisRun)
	if d.Healthy || !strings.Contains(d.Summary, "网络") || d.Choice != images.SkipThisRun {
		t.Fatal(d)
	}
}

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

func TestMacModelSelection(t *testing.T) {
	newDesktop := func() *macDesktop {
		return &macDesktop{proxy: chat.NewDesktop("127.0.0.1:8765", nil, 0, nil)}
	}
	a := newDesktop()
	check := func(selected, fixed string) {
		t.Helper()
		if macModels[a.modelIndex] != selected || a.proxy.ModelOverride() != fixed {
			t.Fatalf("selection %q, override %q; want %q, %q", macModels[a.modelIndex], a.proxy.ModelOverride(), selected, fixed)
		}
	}
	const sol, astra = "gpt-6.2-sol", "gpt-6.3-astra"
	check(sol, "")
	for _, tc := range []struct {
		index                       int
		fixed, prompt, accept       bool
		wantSelection, wantOverride string
	}{
		{1, false, false, false, astra, ""}, // Copy only.
		{1, true, true, false, astra, ""},   // Cancel pinning.
		{1, true, true, true, astra, astra},
		{0, true, true, false, astra, astra}, // Cancel switching while pinned.
		{0, true, true, true, sol, sol},
		{0, true, false, false, sol, sol},
		{-1, true, false, false, sol, sol},
		{2, true, false, false, sol, sol},
		{0, false, false, false, sol, ""},
		{1, true, true, true, astra, astra},
	} {
		prompted := false
		a.setModel(tc.index, tc.fixed, func(title, detail, action string) bool {
			prompted = true
			if !strings.Contains(title, macModels[tc.index]) || action != "固定使用" ||
				!strings.Contains(detail, sol) || !strings.Contains(detail, astra) ||
				!strings.Contains(detail, "API 费用") || !strings.Contains(detail, "重启") {
				t.Fatalf("unclear model confirmation: %s %s %s", title, detail, action)
			}
			return tc.accept
		})
		if prompted != tc.prompt {
			t.Fatalf("unexpected confirmation for %+v", tc)
		}
		check(tc.wantSelection, tc.wantOverride)
	}
	a = newDesktop()
	check(sol, "")
}

func TestMacGeminiStatusAndActions(t *testing.T) {
	st := chat.Status{LastKind: "gemini", LastStatus: 200, Requests: 1}
	v := dashboard(st, connector.Ready, true, images.Waiting, images.Shared, images.AskEveryTime)
	if !strings.Contains(v.Summary, "Gemini") || !strings.Contains(v.Mode, "Google  ·  正在复用") || !strings.Contains(v.Mode, "OpenAI  ·  等待对话") || v.GeminiAddress != "http://127.0.0.1:8765/gemini/v1" || v.Address == v.GeminiAddress {
		t.Fatal(v)
	}
	v = dashboard(st, connector.Ready, true, images.Shared, images.Changed, images.AskEveryTime)
	if v.ShareAction != "重置复用" || !strings.Contains(geminiInstruction, "gemini_generate_image") || strings.Contains(geminiInstruction, "openai_generate_image") {
		t.Fatal(v)
	}
}

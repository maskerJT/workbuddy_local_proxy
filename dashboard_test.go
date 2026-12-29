package main

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

func TestDashboardStatusAndActions(t *testing.T) {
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

func TestDashboardModelSelection(t *testing.T) {
	newDesktop := func() *dashboardController {
		return &dashboardController{proxy: chat.NewDesktop("127.0.0.1:8765", nil, 0, nil)}
	}
	a := newDesktop()
	check := func(selected, fixed string) {
		t.Helper()
		if desktopModels[a.modelIndex] != selected || a.proxy.ModelOverride() != fixed {
			t.Fatalf("selection %q, override %q; want %q, %q", desktopModels[a.modelIndex], a.proxy.ModelOverride(), selected, fixed)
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
			if !strings.Contains(title, desktopModels[tc.index]) || action != "固定使用" ||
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

func TestDashboardGeminiStatusAndActions(t *testing.T) {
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

func TestNativeActionIDs(t *testing.T) {
	// AppKit's menu and form tags must continue to select the corresponding
	// Go handlers, including the three consent levels in their original order.
	header, err := os.ReadFile("controls_darwin.h")
	if err != nil {
		t.Fatal(err)
	}
	symbols := []string{"WBLaunch", "WBAddress", "WBModel", "WBConnect", "WBConfig", "WBShare", "WBFolder", "WBTest", "WBUpdate", "WBAsk", "WBOnce", "WBAlways", "WBModelPicker", "WBFixModel", "WBGeminiAddress", "WBGeminiModel", "WBPrompt", "WBGeminiPrompt", "WBSources"}
	ids := []int{launchID, addressID, copyModelID, connectID, configID, shareID, folderID, testID, updateID, askID, onceID, alwaysID, modelPickerID, fixModelID, geminiAddressID, copyFlashID, openaiPromptID, geminiPromptID, sourcesID}
	_, raw, _ := strings.Cut(string(header), "enum {")
	enum, _, _ := strings.Cut(raw, "};")
	names := strings.Split(enum, ",")
	if len(names) != len(symbols)+1 {
		t.Fatal("unexpected action count")
	}
	for i, symbol := range symbols {
		if i == 0 {
			symbol += " = " + strconv.Itoa(launchID)
		}
		if strings.TrimSpace(names[i]) != symbol || ids[i] != launchID+i {
			t.Fatal("inconsistent native action", symbol)
		}
	}
}

func TestSharedDashboardLayout(t *testing.T) {
	l := desktopLayout
	controls := map[int]frame{modelPickerID: l.Picker, fixModelID: l.Fix, askID: l.Segments}
	for _, button := range l.Buttons {
		if _, dup := controls[button.ID]; dup || button.Text == "" {
			t.Fatal(button)
		}
		controls[button.ID] = button.Frame
	}
	for id := launchID; id <= sourcesID; id++ {
		if id == onceID || id == alwaysID {
			continue
		}
		box := controls[id]
		if box.X < 0 || box.Y < 0 || box.W <= 0 || box.H <= 0 || box.X+box.W > l.Window.W || box.Y+box.H > l.Window.H {
			t.Fatal("out of frame", id, box)
		}
		for other, r := range controls {
			if id != other && box.X < r.X+r.W && r.X < box.X+box.W && box.Y < r.Y+r.H && r.Y < box.Y+box.H {
				t.Fatalf("controls %d and %d overlap", id, other)
			}
		}
	}
}

func TestSharedModelActions(t *testing.T) {
	a := newDashboard(t.Context())
	a.proxy = chat.New("127.0.0.1:8765", nil, 0)
	allow, prompts := false, 0
	confirm := func(string, string, string) bool { prompts++; return allow }
	copied := ""
	copyText := func(text, note string) { copied = text }
	act := func(id, index int) dashboardView {
		if !a.handleAction(id, index, confirm, copyText) {
			t.Fatal("unhandled action", id)
		}
		return a.snapshot(connector.Ready, false)
	}
	act(modelPickerID, 1)
	v := act(copyModelID, 0)
	if copied != chat.AstraModel || v.ModelFixed || v.ModelHint != "跟随 WorkBuddy" || prompts != 0 {
		t.Fatal(v)
	}
	if v = act(fixModelID, 0); v.ModelFixed || prompts != 1 {
		t.Fatal(v)
	}
	allow = true
	if v = act(fixModelID, 0); !v.ModelFixed || v.ModelHint != "仅本次运行" || prompts != 2 {
		t.Fatal(v)
	}
	allow = false
	if v = act(modelPickerID, 0); !v.ModelFixed || v.ModelIndex != 1 || prompts != 3 {
		t.Fatal(v)
	}
	if v = act(fixModelID, 0); v.ModelFixed || v.ModelIndex != 1 || prompts != 3 {
		t.Fatal(v)
	}
	for id, want := range map[int]string{addressID: endpoint, geminiAddressID: geminiEndpoint, copyFlashID: geminiExample, openaiPromptID: imageInstruction, geminiPromptID: geminiInstruction} {
		v = act(id, 0)
		if copied != want || v.ModelFixed || v.ModelIndex != 1 {
			t.Fatal(id, v)
		}
	}
	for _, id := range []int{onceID, alwaysID} {
		v = act(id, 0)
		if v.Choice != images.AskEveryTime {
			t.Fatal("declined billing preference changed")
		}
	}
	if prompts != 5 {
		t.Fatal("missing billing confirmation")
	}
}

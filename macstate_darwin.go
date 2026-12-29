//go:build darwin && cgo

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

const (
	macEndpoint       = "http://127.0.0.1:8765/v1"
	macGeminiEndpoint = "http://127.0.0.1:8765/gemini/v1"
	macHint           = "本机直连 · 关闭窗口后继续运行，按 ⌘Q 退出。"
)

// Menu order matches the contiguous WBSelectSol and WBSelectAstra actions.
var macModels = [...]string{chat.SolModel, chat.AstraModel}

// Only display-ready values cross the Cocoa boundary. No credential, prompt,
// settings file or HTTP body is part of this status representation.
type macDashboard struct {
	Version, Address, Chat, Summary, MCP, Mode, Tip, Notice string
	GeminiAddress, GeminiExample                            string
	Models                                                  [len(macModels)]string
	ModelIndex                                              int
	ModelFixed                                              bool
	ShareAction, ConfigAction, UpdateAction                 string
	Healthy, Ready, Checking, Updating, PreferAI            bool
	Choice                                                  images.Confirmation
}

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

func dashboard(st chat.Status, state connector.State, connected bool, mode, gemini images.Mode, choice images.Confirmation) macDashboard {
	d := macDashboard{Version: buildinfo.Version, Address: macEndpoint, GeminiAddress: macGeminiEndpoint, GeminiExample: geminiExample, Models: macModels, Chat: "代理运行中", Healthy: st.LastIssue == "", Choice: choice, ShareAction: "关闭复用", ConfigAction: "检查配置", UpdateAction: "检查并更新"}
	last := "等待首条对话"
	if st.LastStatus != 0 {
		last = fmt.Sprintf("HTTP %d", st.LastStatus)
	}
	if !d.Healthy {
		d.Chat = "请检查"
		switch st.LastStatus {
		case 401, 403:
			last += " · 核对密钥与权限"
		case 429:
			last += " · 检查额度或限流"
		case 502:
			last += " · 检查网络或 TUN"
		default:
			last += " · 检查模型配置"
		}
	}
	if st.LastKind == "gemini" {
		last = "Gemini · " + last
	}
	d.Summary = fmt.Sprintf("已转发 %d 次   ·   已修正 %d 次   ·   %s", st.Requests, st.Patched, last)
	switch {
	case connected && state == connector.Ready:
		d.MCP, d.Ready = "已连接", true
		d.Tip = "已握手。升级后若只看到一个工具，请在 WorkBuddy 中重连 openai-images。"
	case state == connector.Ready:
		d.MCP, d.Ready = "已配置", true
		d.Tip = "openai-images 按需连接。首次使用请在 WorkBuddy 中信任并启用。"
	case state == connector.Missing:
		d.MCP, d.ConfigAction = "待接入", "接入生图"
		d.Tip = "点击「接入生图」添加 openai-images，配置中不包含密钥。"
	default:
		d.MCP = "核对配置"
		d.Tip = "请检查 openai-images 的路径和启用状态，现有配置会保留。"
	}
	d.Mode = "OpenAI  ·  " + keyState(mode) + "       Google  ·  " + keyState(gemini)
	switch {
	case mode == images.Changed || gemini == images.Changed:
		d.ShareAction = "重置复用"
		d.Tip = "密钥已更换。核对账号后重置复用，两家都需要重新对话。"
	case mode == images.Independent:
		d.ShareAction = "开启复用"
	default:
		d.Mode += "       密钥仅保留在内存中"
	}
	return d
}

func keyState(mode images.Mode) string {
	switch mode {
	case images.Shared:
		return "正在复用"
	case images.Waiting:
		return "等待对话"
	case images.Changed:
		return "密钥变更"
	default:
		return "已关闭"
	}
}

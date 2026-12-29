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
	macEndpoint      = "http://127.0.0.1:8765/v1"
	imageInstruction = "请只调用 openai-images 的 openai_generate_image 工具生成一张图片。不要使用内置 ImageGen，不要自动重试。工具不可用时请直接告诉我。图片描述："
	macHint          = "本机直连 · 关闭窗口后继续运行，按 ⌘Q 退出。"
)

// Menu order matches the contiguous WBSelectSol and WBSelectAstra actions.
var macModels = [...]string{chat.SolModel, chat.AstraModel}

// Only display-ready values cross the Cocoa boundary. No credential, prompt,
// settings file or HTTP body is part of this status representation.
type macDashboard struct {
	Version, Address, Chat, Summary, MCP, Mode, Tip, Notice string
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

func dashboard(st chat.Status, state connector.State, connected bool, mode images.Mode, choice images.Confirmation) macDashboard {
	d := macDashboard{Version: buildinfo.Version, Address: macEndpoint, Models: macModels, Chat: "代理运行中", Healthy: st.LastIssue == "", Choice: choice, ShareAction: "关闭复用", ConfigAction: "检查配置", UpdateAction: "检查并更新"}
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
	d.Summary = fmt.Sprintf("已转发 %d 次   ·   已修正 %d 次   ·   %s", st.Requests, st.Patched, last)
	switch {
	case connected && state == connector.Ready:
		d.MCP, d.Ready = "已连接", true
		d.Tip = "握手已完成。生图时指定 openai_generate_image。"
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
	switch mode {
	case images.Shared:
		d.Mode = "正在复用本次聊天密钥，生图将使用 OpenAI API 额度。"
	case images.Waiting:
		d.Mode = "密钥复用已开启。请用自定义模型聊一句，密钥仅保留在内存中。"
	case images.Independent:
		d.Mode = "已清除复用密钥。重新开启复用并成功对话后才可生图。"
		d.ShareAction = "开启复用"
	case images.Changed:
		d.Mode = "检测到聊天密钥变更，已暂停复用。请核对账号后重新开启。"
		d.ShareAction = "开启复用"
	}
	return d
}

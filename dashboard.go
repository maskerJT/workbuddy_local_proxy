package main

import (
	"context"
	"fmt"
	"time"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

// The same action IDs are used by AppKit and Win32. Keep the order in
// controls_darwin.h in sync (checked by TestNativeActionIDs).
const (
	launchID = 101 + iota
	addressID
	copyModelID
	connectID
	configID
	shareID
	folderID
	testID
	updateID
	askID
	onceID
	alwaysID
	modelPickerID
	fixModelID
	geminiAddressID
	copyFlashID
	openaiPromptID
	geminiPromptID
	sourcesID
)

const (
	appTitle       = "WorkBuddy Proxy"
	endpoint       = "http://127.0.0.1:8765/v1"
	geminiEndpoint = "http://127.0.0.1:8765/gemini/v1"
)

var desktopModels = [...]string{chat.SolModel, chat.AstraModel}

// UI thread only. The server and MCP see the thread-safe proxy and session,
// never the native controls or the clipboard.
type dashboardController struct {
	ctx        context.Context
	session    images.Session
	proxy      *chat.Proxy
	modelIndex int
	notice     string
	checking   bool
	checks     chan string
}

func newDashboard(ctx context.Context) dashboardController {
	return dashboardController{ctx: ctx, checks: make(chan string, 1)}
}

type confirmAction func(title, details, action string) bool

func (a *dashboardController) snapshot(state connector.State, connected bool) dashboardView {
	d := dashboard(a.proxy.Snapshot(), state, connected, a.session.Mode(), a.session.GeminiMode(), a.session.Confirmation())
	d.ModelIndex, d.ModelFixed = a.modelIndex, a.proxy.ModelOverride() != ""
	if d.ModelFixed {
		d.ModelHint = "仅本次运行"
	}
	d.Notice, d.Checking = a.notice, a.checking
	if d.Checking {
		d.TestAction = "正在检测…"
	}
	return d
}

// Only display-ready values cross the native UI boundary. No credential, prompt,
// settings file or HTTP body is part of this status representation.
type dashboardView struct {
	Version, Address, Chat, Summary, MCP, Mode, Tip, Notice        string
	GeminiAddress, GeminiExample                                   string
	Models                                                         [len(desktopModels)]string
	ModelIndex                                                     int
	ModelFixed                                                     bool
	ShareAction, ConfigAction, UpdateAction, TestAction, ModelHint string
	Healthy, Ready, Checking, Updating, PreferAI                   bool
	Choice                                                         images.Confirmation
}

func dashboard(st chat.Status, state connector.State, connected bool, mode, gemini images.Mode, choice images.Confirmation) dashboardView {
	d := dashboardView{Version: buildinfo.Version, Address: endpoint, GeminiAddress: geminiEndpoint, GeminiExample: geminiExample, Models: desktopModels, Chat: "代理运行中", Healthy: st.LastIssue == "", Choice: choice, ShareAction: "关闭复用", ConfigAction: "检查配置", UpdateAction: "检查并更新", TestAction: "检测网络", ModelHint: "跟随 WorkBuddy"}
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
	switch st.LastKind {
	case "gemini", "gemini_probe", "gemini_models":
		last = "Gemini · " + last
	case "responses", "probe", "models":
		last = "OpenAI · " + last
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
	case mode == images.Unavailable || gemini == images.Unavailable:
		d.Tip = "授权需要更新，请点「密钥来源」重新选择或关闭复用。"
	case mode == images.Changed || gemini == images.Changed:
		d.ShareAction = "重置复用"
		d.Tip = "对话密钥已更换。请核对账号后重置复用，已授权的模型不受影响。"
	case mode == images.Independent:
		d.ShareAction = "开启复用"
	case mode != images.Configured && gemini != images.Configured:
		d.Mode += "       仅内存"
	}
	return d
}

func keyState(mode images.Mode) string {
	switch mode {
	case images.Configured:
		return "已授权模型"
	case images.Unavailable:
		return "需重选"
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

// Keep the previous selection until consent. The next render restores both
// native controls even when AppKit already toggled them before the callback.
func (a *dashboardController) setModel(index int, fixed bool, confirm func(string, string, string) bool) {
	if index < 0 || index >= len(desktopModels) {
		return
	}
	selected := desktopModels[index]
	target := ""
	if fixed {
		target = selected
		if a.proxy.ModelOverride() == target {
			return
		}
		details := "本次运行中，后续发往 " + chat.SolModel + " 和 " + chat.AstraModel + " 的对话请求都将使用 " + target + "。其他模型和生图不受影响。\n\n不同模型的 API 费用可能不同。取消勾选或重启代理后恢复跟随 WorkBuddy。"
		if !confirm("固定使用 "+target+"？", details, "固定使用") {
			a.notice = "已保留原来的模型设置。"
			return
		}
	}
	if !a.proxy.SetModelOverride(target) {
		a.notice = "模型切换失败，已保留原来的设置。"
		return
	}
	a.modelIndex = index
	if fixed {
		a.notice = "本次固定使用 " + selected + "，取消勾选或重启代理可恢复跟随。"
	} else {
		a.notice = "转发跟随 WorkBuddy 的选择。下拉框中的模型名仅供复制。"
	}
}

func (a *dashboardController) setChoice(mode images.Confirmation, confirm confirmAction) {
	if a.session.Confirmation() == mode {
		return
	}
	note := "每次生成图片前都会弹出确认窗口。"
	if mode != images.AskEveryTime {
		question, scope := "本次运行免去生图确认？", "退出或更新后恢复每次确认。"
		note = "本次运行免确认，退出后自动恢复。"
		if mode == images.SkipAlways {
			question, scope = "始终免去生图确认？", "此选择保存在当前系统用户下，重启后仍有效。"
			note = "已开启始终免确认，可选择「每次确认」恢复。"
		}
		if !confirm(question, scope+"\n\n此选择对两个工具都有效。它们可直接向对应的 OpenAI 或 Google 服务发送完整提示词，可能产生多笔 API 费用。请只在信任调用方时开启。", "确认开启") {
			a.notice = "已保留原来的确认方式。"
			return
		}
	}
	if a.session.SetConfirmation(mode) != nil {
		a.notice = "偏好保存失败，本次已恢复每次确认。下次启动时请再次核对。"
		return
	}
	a.notice = note
}

// An unpinned selection only changes the text to copy. Both native widgets
// render again after every action, including declined or failed changes.
func (a *dashboardController) handleAction(id, selection int, confirm confirmAction, copyText func(string, string)) bool {
	switch id {
	case addressID:
		copyText(endpoint, "已复制 GPT 地址。请启用 Responses API，关闭自定义协议。")
	case geminiAddressID:
		copyText(geminiEndpoint, "已复制 Gemini 地址。请在 WorkBuddy 新增自定义模型，填写 Google 密钥，关闭 Responses API 和自定义协议。")
	case copyFlashID:
		copyText(geminiExample, "已复制 Gemini 示例模型名。其他可用的 Gemini 模型也可在 WorkBuddy 里填写。")
	case geminiPromptID:
		copyText(geminiInstruction, "已复制 Nano Banana 指令。先用 Gemini 聊一句，再粘贴并补充图片描述。")
	case copyModelID:
		model := desktopModels[a.modelIndex]
		copyText(model, "已复制 "+model+"，API Key 只需在 WorkBuddy 中填写。")
	case modelPickerID:
		a.setModel(selection, a.proxy.ModelOverride() != "", confirm)
	case fixModelID:
		a.setModel(a.modelIndex, a.proxy.ModelOverride() == "", confirm)
	case openaiPromptID:
		copyText(imageInstruction, "已复制生图指令，请粘贴到 WorkBuddy 并补充图片描述。")

	case configID:
		config, err := images.Config(0)
		if err != nil {
			a.notice = "无法定位当前程序。"
		} else {
			copyText(config, "已复制不含密钥的 MCP 配置，请合并到现有配置中。")
		}

	case shareID:
		switch {
		case a.session.Mode() == images.Independent:
			a.session.Share(true)
			a.notice = "已开启本次对话复用。也可在「密钥来源」选择模型。"
		case a.session.Mode() == images.Unavailable || a.session.GeminiMode() == images.Unavailable:
			a.disableSharing()
		case a.session.Mode() == images.Changed || a.session.GeminiMode() == images.Changed:
			a.session.ResetChanged()
			a.notice = "已重置变更的对话密钥，请用对应服务商重新对话。"
		default:
			a.disableSharing()
		}
	case askID, onceID, alwaysID:
		a.setChoice(images.Confirmation(id-askID), confirm)
	case testID:
		if !a.checking {
			a.checking = true
			a.notice = "正在检测 OpenAI 和 Google，不发送密钥…"
			go func() {
				ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
				defer cancel()
				a.checks <- a.proxy.CheckNetworks(ctx)
			}()
		}
	default:
		return false
	}
	return true
}

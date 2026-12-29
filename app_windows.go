package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	_ "workbuddy_local_proxy/internal/appicon"
	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
	"workbuddy_local_proxy/internal/update"
	"workbuddy_local_proxy/internal/upstream"
)

const (
	appTitle       = "WorkBuddy Proxy"
	windowClass    = "WorkBuddyLocalProxy.Desktop"
	endpoint       = "http://127.0.0.1:8765/v1"
	geminiEndpoint = "http://127.0.0.1:8765/gemini/v1"
)

const (
	launchID = 101 + iota
	addressID
	copySolID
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
	copyAstraID
	geminiAddressID
	copyFlashID
	openaiPromptID
	geminiPromptID
)

const (
	probePassed = "本机自检通过"
	probeFailed = "本机自检失败"
)

var desktopModels = [...]string{"跟随 WorkBuddy", chat.SolModel, chat.AstraModel}

// The GUI and the chat server share typed state in this process. No browser,
// webview, password form or endpoint for reading a key is needed.
type desktop struct {
	window
	desktopUpdate
	activity                     sync.RWMutex
	ctx                          context.Context
	home, exe                    string
	proxy                        *chat.Proxy
	session                      images.Session
	status                       chat.Status
	mode, geminiMode             images.Mode
	modelIndex                   int
	profile                      connector.Profile
	config                       connector.State
	cliConnector                 bool
	handshakes                   images.Handshakes
	seen                         bool
	probe                        chan error
	probeNote                    string
	connected, checking, running bool
	notice                       string
	checks                       chan string
	stopped                      chan struct{}
}

func runDesktop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exe, _ := os.Executable()
	home, _ := os.UserHomeDir()
	if !bridge.AppName(filepath.Base(exe)) {
		alert(0, "请保留程序名 WorkBuddy Proxy.exe，以便生图连接器验证本机应用。")
		return
	}
	restarted := len(os.Args) == 4
	if restarted && !update.WaitForParent(os.Args[2]) {
		alert(0, "旧版尚未正常退出。请退出后重新打开桌面应用。")
		return
	}
	if activateExisting() {
		return
	}
	if !chat.SelfCheck() || !images.SelfCheck() {
		alert(0, "聊天或生图离线自检失败，请重新下载完整发行包。")
		return
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:8765")
	if err != nil {
		if !activateExisting() {
			alert(0, "无法启动聊天代理。请先关闭旧代理窗口或其他占用 8765 的程序，再打开 App。确认前请勿发送密钥。")
		}
		return
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	a := &desktop{ctx: ctx, home: home, exe: exe, running: true, checks: make(chan string, 1), stopped: make(chan struct{})}
	a.updates = make(chan updateResult, 1)
	defer func() { cancel(); a.closeUpdates() }()
	a.session.Share(true)
	prefsErr := a.session.LoadConfirmation()
	defer a.session.Share(false)
	imagesPipe, err := bridge.Listen(ctx, func(ctx context.Context, prompt, shape string) (string, error) {
		if !a.activity.TryRLock() {
			return "", bridge.SafeError(errors.New("应用正在更新，未提交生图请求。"))
		}
		defer a.activity.RUnlock()
		path, err := a.session.Generate(ctx, prompt, shape)
		return path, bridge.SafeError(err)
	})
	if err != nil {
		alert(0, "无法建立本机生图通道。请先退出已有的 WorkBuddy Proxy，再打开 App。")
		return
	}
	defer imagesPipe.Close()
	tr := upstream.Transport(0)
	defer tr.CloseIdleConnections()
	a.proxy = chat.NewDesktop("127.0.0.1:8765", tr, 0, a.session.Begin)
	server := localServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.activity.TryRLock() {
			http.Error(w, "Application restarting", http.StatusServiceUnavailable)
			return
		}
		defer a.activity.RUnlock()
		a.proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	go func() { defer close(a.stopped); _ = server.Serve(ln) }()
	a.profile = connector.Detect(a.home)
	a.config, a.cliConnector = a.inspect(a.profile)
	a.mode, a.geminiMode = a.session.Mode(), a.session.GeminiMode()
	a.status = a.proxy.Snapshot()
	a.handshakes = images.WatchHandshakes(0)
	defer a.handshakes.Close()
	a.connected = images.Connected(0)
	a.seen = a.connected
	a.notice = "本机直连 · 支持系统 TUN。最小化可继续运行，关闭窗口退出。"
	if restarted {
		a.previousDigest = os.Args[3]
		a.notice = "已更新至 " + buildinfo.Version + "。用对应模型聊一句即可复用密钥。"
	}
	if prefsErr != nil {
		a.notice = "读取生图设置失败，已恢复每次确认。"
	}
	if !a.runWindow() {
		alert(0, "无法创建桌面窗口，请在 Windows 桌面会话中重试。")
	}
}

// A registered CLI may still be the previous version after a GUI update.
// Do not execute it for diagnostics or assume it has both image tools.
func (a *desktop) inspect(profile connector.Profile) (state connector.State, cli bool) {
	if profile == connector.Both {
		ai, aiCLI := a.inspect(connector.AI)
		standard, standardCLI := a.inspect(connector.Standard)
		if ai == connector.Ready && standard == connector.Ready {
			return connector.Ready, aiCLI || standardCLI
		}
		return connector.Missing, false
	}
	if profile == connector.Unknown {
		return connector.Missing, false
	}
	state = profile.Inspect(a.home, a.exe, 0)
	if state == connector.Conflict && filepath.Base(a.exe) == appTitle+".exe" {
		// Earlier versions registered the console build from this directory.
		for _, name := range []string{"workbuddy-local-proxy.exe", "wbproxy.exe"} {
			if profile.Inspect(a.home, filepath.Join(filepath.Dir(a.exe), name), 0) == connector.Ready {
				return connector.Ready, true
			}
		}
	}
	return state, false
}

func (a *desktop) connect(manual bool) {
	if a.probe != nil {
		return
	}
	profile := connector.Detect(a.home)
	if profile == connector.Both || profile == connector.Unknown {
		// Never guess based on a stale v0.4.0 registration, or write to both.
		switch question(a.hwnd, "请选择 WorkBuddy 的 MCP 配置目录。请以客户端「添加 MCP 服务器」里的文件路径为准。\n\n是     WorkBuddy AI     "+connector.AI.RelativePath()+"\n否     WorkBuddy          "+connector.Standard.RelativePath()+"\n取消  暂不配置", 0x223) {
		case 6:
			profile = connector.AI
		case 7:
			profile = connector.Standard
		default:
			a.notice = "未更改配置。核对客户端的 MCP 文件路径后可再试。"
			return
		}
	}
	a.probeNote = ""
	a.profile = profile
	a.config, a.cliConnector = a.inspect(profile)
	target := profile.RelativePath()
	switch a.config {
	case connector.Missing:
		if question(a.hwnd, "要给 WorkBuddy 添加本机生图工具吗？\n\n在当前用户的 "+target+" 中新增 openai-images，提供 OpenAI 和 Gemini（Nano Banana）两个工具。配置不含密钥，已有连接器不会被覆盖。\n\nApp 默认在内存中分别复用两家的聊天密钥，可随时关闭。主页的生图确认选项对两家都生效。", 0x24) != 6 {
			a.notice = "未添加连接器。稍后可以点击「接入生图」。"
			return
		}
		a.config = profile.Register(a.home, a.exe, 0)
		if a.config == connector.Ready {
			a.notice = "已写入 " + target + "。若未生效，请重启 WorkBuddy。"
			return
		}
	case connector.Ready:
		if manual {
			a.notice = "正在本机检查 MCP 握手和工具列表，不发送密钥。"
			a.probe = make(chan error, 1)
			go func(result chan<- error) { result <- checkImageMCP(a.ctx) }(a.probe)
		} else {
			a.notice = "已核对 " + target + "，可点「检测 MCP」自检。"
		}
		return
	}
	a.notice = "已保留 " + target + "。请核对同名连接器及文件权限。"
}

func (a *desktop) launch(manual bool) {
	if msg := launchWorkBuddy(a.profile == connector.AI, a.hwnd, manual); msg != "" {
		a.notice = msg
	}
}

// Selecting the first item immediately restores the client's routing. All
// other choices require explicit confirmation, including a change of pin.
func (a *desktop) chooseModel() {
	index := int(user("SendMessageW", a.modelPicker, 0x147, 0, 0)) // CB_GETCURSEL
	if index < 0 || index >= len(desktopModels) || index == a.modelIndex {
		return
	}
	if index == 0 {
		a.proxy.SetModelOverride("")
		a.modelIndex = 0
		a.notice = "GPT 已恢复跟随 WorkBuddy 的模型选择。"
		return
	}
	model := desktopModels[index]
	msg := "本次运行固定使用 " + model + " 吗？\n\n发往 " + chat.SolModel + " 和 " + chat.AstraModel + " 的后续对话请求都将使用所选模型，API 费用可能变化。Gemini、其他模型和生图不受影响。\n\n选择「跟随 WorkBuddy」或重启代理即可恢复。"
	if question(a.hwnd, msg, 0x134) != 6 || !a.proxy.SetModelOverride(model) {
		user("SendMessageW", a.modelPicker, 0x14e, uintptr(a.modelIndex), 0) // CB_SETCURSEL
		a.notice = "已保留原来的模型设置。"
		return
	}
	a.modelIndex = index
	a.notice = "本次固定使用 " + model + "。选「跟随 WorkBuddy」即可恢复。"
}

func (a *desktop) clicked(id int) {
	switch id {
	case askID, onceID, alwaysID:
		a.chooseConfirmation(id)
	case updateID:
		a.checkUpdate()
	case launchID:
		a.launch(true)
	case addressID:
		a.copy(endpoint, "已复制 GPT 地址。开启 Responses API，关闭自定义协议。")
	case geminiAddressID:
		a.copy(geminiEndpoint, "已复制 Gemini 地址。填 Google 密钥和 gemini- 开头的模型名。")
	case copyFlashID:
		a.copy(geminiExample, "已复制 "+geminiExample+"。请在 WorkBuddy 中填写 Google API Key。")
	case openaiPromptID:
		a.copy(imageInstruction, "已复制 OpenAI 生图指令。请粘贴到 WorkBuddy 并补充图片描述。")
	case geminiPromptID:
		a.copy(geminiInstruction, "指令已复制。先用 Gemini 聊一句，再粘贴并补充图片描述。")
	case copySolID, copyAstraID:
		model := chat.SolModel
		if id == copyAstraID {
			model = chat.AstraModel
		}
		a.copy(model, "已复制 "+model+"。API Key 只需在 WorkBuddy 中填写。")
	case modelPickerID:
		a.chooseModel()
	case configID:
		config, err := images.Config(0)
		if err != nil {
			a.notice = "无法定位本机程序。"
			break
		}
		a.copy(config, "已复制 JSON。请在「添加 MCP 服务器」中合并，保留原有配置。")
	case shareID:
		mode, google := a.session.Mode(), a.session.GeminiMode()
		switch {
		case mode == images.Changed || google == images.Changed:
			switch question(a.hwnd, "检测到聊天密钥变更。请核对账号，再决定是否重置两家的密钥复用。\n\n是　清空本次复用的所有密钥，再分别通过对话复用\n否　清空并关闭复用\n取消　保持现状", 0x223) {
			case 6:
				a.session.Share(true)
				a.notice = "已重置复用。请用所需的自定义模型重新对话一次。"
			case 7:
				a.session.Share(false)
				a.notice = "已清除两家的会话密钥，关闭复用。"
			}
		case mode == images.Independent:
			a.session.Share(true)
			a.notice = "已开启复用。请用所需的 GPT 或 Gemini 模型正常对话一次。"
		default:
			a.session.Share(false)
			a.notice = "已清除两家的会话密钥，关闭复用。"
		}
	case connectID:
		a.connect(true)
	case folderID:
		if !openFolder(a.home) {
			a.notice = "尚无图片。首张图片会保存到用户目录的 WorkBuddy Images。"
		}
	case testID:
		if a.checking {
			return
		}
		a.checking = true
		a.notice = "正在检测 OpenAI 和 Google 网络连接，不发送密钥…"
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			a.checks <- a.proxy.CheckNetworks(ctx)
		}()
	}
	a.refresh(true)
}

func (a *desktop) refresh(force bool) {
	// MessageBox runs a nested message loop. Do not start a second dialog.
	if a.updating && user("IsWindowEnabled", a.hwnd) != 0 {
		select {
		case result := <-a.updates:
			if a.handleUpdate(result) {
				return
			}
			force = true
		default:
		}
	}
	select {
	case a.notice = <-a.checks:
		a.checking = false
		force = true
	default:
	}
	select {
	case err := <-a.probe:
		a.probe = nil
		a.config, a.cliConnector = a.inspect(a.profile)
		switch {
		case a.config != connector.Ready:
			a.notice = "配置已变动，请核对 openai-images 的程序路径。"
		case err != nil:
			a.probeNote = probeFailed
			a.notice = err.Error()
		default:
			a.probeNote = probePassed
			if a.cliConnector {
				a.notice = "桌面版自检通过。未验证连接器指向的命令行版本。"
			} else {
				a.notice = "已发现 OpenAI 和 Nano Banana 生图工具，未验证授权或额度。"
			}
		}
		force = true
	default:
	}
	select {
	case <-a.stopped:
		if a.running {
			a.running = false
			a.session.Share(false)
			force = true
		}
	default:
	}
	status, connected := a.proxy.Snapshot(), images.Connected(0)
	mode, google := a.session.Mode(), a.session.GeminiMode()
	if !a.seen && (connected || a.handshakes.Seen()) {
		a.seen = true
		force = true
	}
	if !force && a.status == status && a.mode == mode && a.geminiMode == google && a.connected == connected {
		return
	}
	a.status, a.mode, a.geminiMode, a.connected = status, mode, google, connected
	a.label(shareID, shareAction(mode, google))
	a.syncConfirmation()
	switch {
	case a.probe != nil:
		a.label(connectID, "检测中…")
	case a.probeNote == probePassed:
		a.label(connectID, "再次检测")
	case a.config == connector.Ready:
		a.label(connectID, "检测 MCP")
	case a.config == connector.Missing && !connected:
		a.label(connectID, "接入生图")
	default:
		a.label(connectID, "检查配置")
	}
	a.repaint()
}

func (a *desktop) chatInfo() (string, string) {
	s := a.status
	if !a.running {
		return "已停止", "本机服务已停止，请退出后重新打开。"
	}
	last := "等待对话"
	if s.LastStatus != 0 {
		last = fmt.Sprintf("HTTP %d", s.LastStatus)
		switch s.LastKind {
		case "gemini", "gemini_probe", "gemini_models":
			last = "Gemini " + last
		case "responses", "probe", "models":
			last = "OpenAI " + last
		}
	}
	label := "代理运行中"
	if s.LastIssue != "" {
		label = "请检查"
		switch s.LastStatus {
		case 401, 403:
			last += "  请核对密钥与权限"
		case 429:
			last += "  请检查额度或限流"
		case 502:
			last += "  请检查网络或 TUN"
		default:
			last += "  请检查模型设置"
		}
	}
	return label, fmt.Sprintf("已转发 %d 次    ·    已修正 %d 次    ·    %s", s.Requests, s.Patched, last)
}

func shareAction(openai, gemini images.Mode) string {
	switch {
	case openai == images.Changed || gemini == images.Changed:
		return "重置复用"
	case openai == images.Independent:
		return "开启复用"
	default:
		return "关闭复用"
	}
}

func reuseText(mode images.Mode) string {
	switch mode {
	case images.Shared:
		return "正在复用"
	case images.Changed:
		return "密钥已变更"
	case images.Waiting:
		return "待复用"
	default:
		return "复用关闭"
	}
}

func (a *desktop) imageInfo() (string, string) {
	state := "已配置"
	switch {
	case a.connected:
		state = "已连接"
	case a.config == connector.Unavailable || a.config == connector.Conflict:
		state = "请核对配置"
	case a.config == connector.Missing:
		state = "待接入"
	case a.seen:
		state = "已握手"
	}
	if a.mode == images.Independent && a.geminiMode == images.Independent {
		return state, "已关闭复用。OpenAI 需独立生图凭据，Gemini 生图暂停。"
	}
	hint := "按所选工具消耗对应 API 额度"
	switch {
	case a.mode == images.Changed || a.geminiMode == images.Changed:
		hint = "核对账号后可重置复用"
	case a.mode == images.Waiting || a.geminiMode == images.Waiting:
		hint = "用对应模型聊一句即可复用"
	}
	return state, "OpenAI " + reuseText(a.mode) + "    ·    Gemini " + reuseText(a.geminiMode) + "    ·    " + hint
}

func (a *desktop) imageHint() string {
	switch {
	case a.config == connector.Conflict:
		return "请核对 openai-images 的程序路径、启动参数和启用状态。"
	case a.config == connector.Unavailable:
		return "无法读取 MCP 配置，请检查文件格式和访问权限。"
	case a.probeNote == probeFailed:
		return "本机自检失败，请重新检测并核对 openai-images 的程序路径。"
	case a.cliConnector:
		return "连接器使用命令行版。若缺少 Gemini，请同步更新或复制配置改用桌面版。"
	case a.connected:
		return "openai_generate_image   /   gemini_generate_image（Nano Banana）"
	case a.config == connector.Missing:
		return "请点「接入生图」，在 WorkBuddy 中信任并启用 openai-images。"
	case a.seen:
		return "按需连接 openai_generate_image 或 gemini_generate_image。"
	case a.probeNote == probePassed:
		return "本机自检通过。请在 WorkBuddy 重连 openai-images，启用两个工具。"
	default:
		path := a.profile.RelativePath()
		if path != "" {
			path += "  ·  "
		}
		return path + "在 WorkBuddy 启用 openai-images，升级后请重连。"
	}
}

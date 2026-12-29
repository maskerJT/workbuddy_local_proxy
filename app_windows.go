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
	appTitle    = "WorkBuddy Proxy"
	windowClass = "WorkBuddyLocalProxy.Desktop"
	endpoint    = "http://127.0.0.1:8765/v1"
)

const (
	launchID = 101 + iota
	addressID
	modelID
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
)

var desktopModels = [...]string{chat.SolModel, chat.AstraModel}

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
	mode                         images.Mode
	modelIndex                   int
	profile                      connector.Profile
	config                       connector.State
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
	a.config = a.inspect(a.profile)
	a.mode = a.session.Mode()
	a.status = a.proxy.Snapshot()
	a.connected = images.Connected(0)
	a.notice = "本机直连 · 支持系统 TUN。最小化可继续运行，关闭窗口退出。"
	if restarted {
		a.previousDigest = os.Args[3]
		a.notice = "已更新至 " + buildinfo.Version + "。请重新聊一句以复用密钥。"
	}
	if prefsErr != nil {
		a.notice = "读取生图设置失败，已恢复每次确认。"
	}
	if !a.runWindow() {
		alert(0, "无法创建桌面窗口，请在 Windows 桌面会话中重试。")
	}
}

func (a *desktop) inspect(profile connector.Profile) connector.State {
	if profile == connector.Both {
		if a.inspect(connector.AI) == connector.Ready && a.inspect(connector.Standard) == connector.Ready {
			return connector.Ready
		}
		return connector.Missing
	}
	if profile == connector.Unknown {
		return connector.Missing
	}
	state := profile.Inspect(a.home, a.exe, 0)
	if state == connector.Conflict && filepath.Base(a.exe) == appTitle+".exe" {
		// Earlier versions registered the console build from this directory.
		for _, name := range []string{"workbuddy-local-proxy.exe", "wbproxy.exe"} {
			if profile.Inspect(a.home, filepath.Join(filepath.Dir(a.exe), name), 0) == connector.Ready {
				return connector.Ready
			}
		}
	}
	return state
}

func (a *desktop) connect(choose bool) {
	profile := connector.Detect(a.home)
	if choose || profile == connector.Both || profile == connector.Unknown {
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
	a.profile = profile
	a.config = a.inspect(profile)
	target := profile.RelativePath()
	switch a.config {
	case connector.Missing:
		if question(a.hwnd, "要给 WorkBuddy 添加本机生图工具吗？\n\n在当前用户的 "+target+" 中新增 openai-images，使用此程序。配置不含密钥，已有连接器不会被覆盖。\n\nApp 默认在内存中复用聊天密钥，可随时关闭。付费生图按主页的确认选项执行。", 0x24) != 6 {
			a.notice = "未添加连接器。稍后可以点击「接入生图」。"
			return
		}
		a.config = profile.Register(a.home, a.exe, 0)
		if a.config == connector.Ready {
			a.notice = "已写入 " + target + "。若未生效，请重启 WorkBuddy。"
			return
		}
	case connector.Ready:
		a.notice = "已检查 " + target + "，请在自定义连接器中信任并启用。"
		return
	}
	a.notice = "已保留 " + target + "。请核对同名连接器及文件权限。"
}

func (a *desktop) launch() {
	if !openWorkBuddy(a.profile == connector.AI) {
		a.notice = "未找到 WorkBuddy。请自行打开客户端，选择自定义 GPT 模型。"
	}
}

// Selection is for copying until the user explicitly opts into routing.
// The combo and checkbox always reflect the last confirmed choice.
func (a *desktop) chooseModel(id int) {
	index := int(user("SendMessageW", a.modelPicker, 0x147, 0, 0)) // CB_GETCURSEL
	if index < 0 || index >= len(desktopModels) {
		return
	}
	model := desktopModels[index]
	fixed := a.proxy.ModelOverride() != ""
	switch {
	case id == fixModelID && fixed:
		a.proxy.SetModelOverride("")
		user("SendMessageW", a.buttons[fixModelID], 0xf1, 0, 0) // BM_SETCHECK
		a.notice = "已恢复跟随 WorkBuddy 的模型选择。"
	case id == modelPickerID && index == a.modelIndex:
		return
	case id == modelPickerID && !fixed:
		a.modelIndex = index
		a.notice = "可复制所选模型名。未勾选「固定使用」时跟随 WorkBuddy。"
	default:
		msg := "本次运行固定使用 " + model + " 吗？\n\n发往 " + chat.SolModel + " 和 " + chat.AstraModel + " 的后续对话请求都将使用所选模型，API 费用可能变化。其他模型和生图不受影响。\n\n取消勾选或重启代理后恢复跟随 WorkBuddy。"
		if question(a.hwnd, msg, 0x134) != 6 || !a.proxy.SetModelOverride(model) {
			user("SendMessageW", a.modelPicker, 0x14e, uintptr(a.modelIndex), 0) // CB_SETCURSEL
			a.notice = "已保留原来的模型设置。"
			return
		}
		a.modelIndex = index
		user("SendMessageW", a.buttons[fixModelID], 0xf1, 1, 0)
		a.notice = "本次固定使用 " + model + "。取消勾选或重启代理即可恢复。"
	}
}

func (a *desktop) clicked(id int) {
	switch id {
	case askID, onceID, alwaysID:
		a.chooseConfirmation(id)
	case updateID:
		a.checkUpdate()
	case launchID:
		a.notice = "请在 WorkBuddy 里选择自定义 GPT 模型，开启 Responses API。"
		a.launch()
	case addressID:
		a.copy(endpoint, "已复制聊天地址。请在 WorkBuddy 的自定义模型中开启 Responses API。")
	case modelID:
		model := desktopModels[a.modelIndex]
		a.copy(model, "已复制 "+model+"。API Key 只需在 WorkBuddy 中填写。")
	case modelPickerID, fixModelID:
		a.chooseModel(id)
	case configID:
		config, err := images.Config(0)
		if err != nil {
			a.notice = "无法定位本机程序。"
			break
		}
		a.copy(config, "已复制 JSON。请在「添加 MCP 服务器」中合并，保留原有配置。")
	case shareID:
		switch a.session.Mode() {
		case images.Independent, images.Changed:
			a.session.Share(true)
			a.notice = "已开启本次复用。请用自定义 GPT 模型正常对话一次。"
		default:
			a.session.Share(false)
			a.notice = "已清除本次复用的密钥。独立模式仅使用原先保存的生图凭据。"
		}
	case connectID:
		a.connect(a.config != connector.Missing || a.connected)
	case folderID:
		if !openFolder(a.home) {
			a.notice = "尚无图片。首张图片会保存到用户目录的 WorkBuddy Images。"
		}
	case testID:
		if a.checking {
			return
		}
		a.checking = true
		a.notice = "正在检测 OpenAI 网络连接，不发送密钥…"
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			_, issue := a.proxy.CheckNetwork(ctx)
			msg := "未能验证 OpenAI 网络连接，请检查网络或 TUN。"
			if issue == "reachable" {
				msg = "已到达 OpenAI 认证入口。未发送密钥，未验证账户额度。"
			}
			a.checks <- msg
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
	case <-a.stopped:
		if a.running {
			a.running = false
			a.session.Share(false)
			force = true
		}
	default:
	}
	status, mode, connected := a.proxy.Snapshot(), a.session.Mode(), images.Connected(0)
	if !force && a.status == status && a.mode == mode && a.connected == connected {
		return
	}
	a.status, a.mode, a.connected = status, mode, connected
	action := "关闭复用"
	if mode == images.Independent || mode == images.Changed {
		action = "开启复用"
	}
	a.label(shareID, action)
	a.syncConfirmation()
	if a.config == connector.Missing && !connected {
		a.label(connectID, "接入生图")
	} else {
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

func (a *desktop) imageInfo() (string, string) {
	state := "等待连接"
	if a.config == connector.Missing {
		state = "待接入"
	}
	if a.config == connector.Unavailable || a.config == connector.Conflict {
		state = "请核对配置"
	}
	if a.connected {
		state = "已连接"
	}
	msg := "密钥复用已开启。先用自定义模型聊一句，密钥仅在内存中保留到退出。"
	switch a.mode {
	case images.Shared:
		msg = "正在复用本次聊天密钥。生图将使用 OpenAI API 额度。"
	case images.Independent:
		msg = "复用已关闭。生图将使用单独保存的凭据和对应的 API 额度。"
	case images.Changed:
		msg = "检测到不同的聊天密钥，已暂停复用。请核对账号后重新开启。"
	}
	return state, msg
}

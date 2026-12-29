package main

import (
	"context"
	"errors"

	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	_ "workbuddy_local_proxy/internal/appicon"
	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
	"workbuddy_local_proxy/internal/update"
	"workbuddy_local_proxy/internal/upstream"
)

const windowClass = "WorkBuddyLocalProxy.Desktop"

var probePassedProperty = wide("WBProbePassed")

// The GUI and the chat server share typed state in this process. No browser,
// webview, password form or endpoint for reading a key is needed.
type desktop struct {
	window
	dashboardController
	view dashboardView
	desktopUpdate
	activity     sync.RWMutex
	home, exe    string
	profile      connector.Profile
	config       connector.State
	cliConnector bool
	handshakes   images.Handshakes
	seen         bool
	probe        chan error
	probeFailed  bool
	nextScan     time.Time
	running      bool
	stopped      chan struct{}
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
	a := &desktop{dashboardController: newDashboard(ctx), home: home, exe: exe, running: true, stopped: make(chan struct{})}
	a.updates = make(chan updateResult, 1)
	defer func() { cancel(); a.closeUpdates() }()
	a.session.Share(true)
	prefsErr := a.session.LoadConfirmation()
	sourcesErr := a.session.LoadSources()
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
	a.handshakes = images.WatchHandshakes(0)
	defer a.handshakes.Close()
	a.seen = images.Connected(0)
	a.notice = "本机直连 · 关闭窗口后继续运行，右键托盘图标或按 Ctrl+Q 退出。"
	if restarted {
		a.previousDigest = os.Args[3]
		a.notice = "已更新至 " + buildinfo.Version + "。请重连 openai-images，已有授权仍然有效。"
	}
	if prefsErr != nil {
		a.notice = "读取生图设置失败，已恢复每次确认。"
	}
	if sourcesErr != nil {
		a.notice = sourcesErr.Error()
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

func (a *desktop) connect() {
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
	a.probeFailed = false
	user("RemovePropW", a.hwnd, uintptr(unsafe.Pointer(probePassedProperty)))
	a.profile = profile
	a.config, a.cliConnector = a.inspect(profile)
	target := profile.RelativePath()
	switch a.config {
	case connector.Missing:
		if question(a.hwnd, "要给 WorkBuddy 添加本机生图工具吗？\n\n在当前用户的 "+target+" 中新增 openai-images，提供 OpenAI 和 Gemini（Nano Banana）两个工具。配置不含密钥，已有连接器不会被覆盖。", 0x124) != 6 {
			a.notice = "未添加连接器。稍后可以点击「接入生图」。"
			return
		}
		a.config = profile.Register(a.home, a.exe, 0)
		if a.config == connector.Ready {
			a.notice = "已添加到 " + target + "，请在 WorkBuddy 中信任并启用。"
			return
		}
	case connector.Ready:
		a.notice = "正在本机检查 MCP 握手和工具列表，不发送密钥。"
		a.probe = make(chan error, 1)
		go func(result chan<- error) { result <- checkImageMCP(a.ctx) }(a.probe)
		return
	}
	a.notice = "已保留 " + target + "。请核对同名连接器及文件权限。"
}

func (a *desktop) launch(manual bool) {
	if msg := launchWorkBuddy(a.profile == connector.AI, a.hwnd, manual); msg != "" {
		a.notice = msg
	}
}

func (a *desktop) clicked(id int) {
	if user("IsWindowEnabled", a.hwnd) == 0 {
		return
	}
	confirm := func(title, details, _ string) bool {
		return question(a.hwnd, title+"\n\n"+details, 0x134) == 6
	}
	switch id {
	case sourcesID:
		p := a.profile
		if p == connector.Both {
			switch question(a.hwnd, "请选择模型所在的 WorkBuddy 配置目录。\n\n是     WorkBuddy AI     .workbuddy-ai\n否     WorkBuddy          .workbuddy\n取消  返回", 0x223) {
			case 6:
				p = connector.AI
			case 7:
				p = connector.Standard
			default:
				return
			}
		}
		a.configureSources(a.home, p, confirm, a.chooseSources)
	case updateID:
		a.checkUpdate()
	case launchID:
		a.launch(true)
	case connectID:
		a.connect()
	case folderID:
		if !openFolder(a.home) {
			a.notice = "无法打开 WorkBuddy Images 文件夹。"
		}
	default:
		index := a.modelIndex
		if id == modelPickerID {
			index = int(user("SendMessageW", a.modelPicker, 0x147, 0, 0)) // CB_GETCURSEL
			if index == a.modelIndex {
				return
			}
		}
		a.handleAction(id, index, confirm, a.copy)
	}
	a.refresh(true)
}

func (a *desktop) refresh(force bool) {
	// MessageBox runs a nested message loop. Do not start a second dialog.
	if user("IsWindowEnabled", a.hwnd) == 0 {
		return
	}
	if a.updating {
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
			a.probeFailed = true
			a.notice = err.Error()
		default:
			user("SetPropW", a.hwnd, uintptr(unsafe.Pointer(probePassedProperty)), 1)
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
	if force || time.Now().After(a.nextScan) {
		a.nextScan = time.Now().Add(5 * time.Second)
		state, cli := a.inspect(a.profile)
		if state != a.config || a.cliConnector != cli {
			a.probeFailed = false
			user("RemovePropW", a.hwnd, uintptr(unsafe.Pointer(probePassedProperty)))
		}
		a.config, a.cliConnector = state, cli
	}
	connected := images.Connected(0)
	a.seen = a.seen || connected || a.handshakes.Seen()
	d := a.snapshot(a.config, connected)
	a.windowsStatus(&d, connected)
	if !force && a.view == d {
		return
	}
	a.view = d
	a.label(shareID, d.ShareAction)
	a.label(connectID, d.ConfigAction)
	a.label(testID, d.TestAction)
	user("EnableWindow", a.buttons[testID], boolWord(!d.Checking))
	user("EnableWindow", a.buttons[connectID], boolWord(a.probe == nil))
	a.syncChoices()
	a.repaint()
}

// Keep the short-lived Windows MCP handshake and old CLI registration hints
// without introducing a second dashboard or a different connection button.
func (a *desktop) windowsStatus(d *dashboardView, connected bool) {
	if !a.running {
		d.Healthy = false
		d.Chat = "已停止"
		d.Summary = "本机服务已停止，请退出后重新打开。"
	}
	if a.probe != nil {
		d.ConfigAction = "检测中…"
	}
	if connected {
		d.MCP = "已连接"
	} else if a.config == connector.Ready && a.seen {
		d.MCP = "已握手"
	}
	switch {
	case a.probeFailed:
		d.Tip = "本机自检失败，请检查 openai-images 的程序路径和启动参数。"
	case a.cliConnector:
		d.Tip = "连接器使用命令行版。若缺少 Gemini，请同步更新或复制配置改用桌面版。"
	case a.config == connector.Unavailable:
		d.Tip = "无法读取 MCP 配置，请检查文件格式和访问权限。"
	}
}

func boolWord(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

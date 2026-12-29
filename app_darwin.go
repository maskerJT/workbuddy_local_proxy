//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -fblocks -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include "controls_darwin.h"
*/
import "C"
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
	"workbuddy_local_proxy/internal/update"
	"workbuddy_local_proxy/internal/upstream"
)

func init() { runtime.LockOSThread() }

func cText(s string, f func(*C.char)) {
	p := C.CString(s)
	defer C.free(unsafe.Pointer(p))
	f(p)
}
func warnMac(message string) { cText(message, func(s *C.char) { C.wbAlert(s) }) }
func askMac(title, details, action string) bool {
	t, b, a := C.CString(title), C.CString(details), C.CString(action)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(b))
	defer C.free(unsafe.Pointer(a))
	return C.wbConfirm(t, b, a) != 0
}
func macImageConsent(ctx context.Context, prompt, size string) bool {
	if ctx.Err() != nil {
		return false
	}
	preview := imagePromptPreview(prompt)
	accepted := false
	cText(fmt.Sprintf("将使用对应的生图密钥向以下服务发送完整提示词，可能产生 API 费用。\n\n%s · 1 张 PNG\n\n提示词预览\n「%s」", size, preview), func(p *C.char) { accepted = C.wbApprove(p) != 0 })
	return accepted && ctx.Err() == nil
}

type macResult struct {
	release  *update.Release
	prepared *update.MacPrepared
	err      error
}
type macDesktop struct {
	dashboardController
	home, exe string
	activity  sync.RWMutex

	profile  connector.Profile
	config   connector.State
	nextScan time.Time

	updateAction, afterUpdate string
	busy                      bool

	updates chan macResult
	workers sync.WaitGroup
	last    dashboardView
}

// Only the main thread and its AppKit callbacks access this pointer.
var current *macDesktop

func runDesktop() {
	restarted := len(os.Args) == 4
	startupFailure := func(message string) {
		if restarted {
			message += "\n如需恢复，请保留应用同目录下 .wbproxy- 开头文件夹中的旧版。"
		}
		warnMac(message)
	}
	if !chat.SelfCheck() || !images.SelfCheck() {
		startupFailure("本机自检失败，未启动代理。")
		return
	}

	if restarted && !update.WaitForParent(os.Args[2]) {
		warnMac("旧版尚未退出，请稍后重新打开。")
		return
	}
	const addr = "127.0.0.1:8765"
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		startupFailure("无法监听本机端口 8765。请确认是否已有代理运行，再使用自定义模型。")
		return
	}
	defer ln.Close()
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &macDesktop{dashboardController: newDashboard(ctx), home: home, exe: exe, profile: macProfile(home, exe), updates: make(chan macResult, 1)}
	a.notice = macHint
	images.ConfirmDesktop = macImageConsent
	a.session.Share(true)
	sourcesErr := a.session.LoadSources()
	defer a.session.Share(false)
	listener, err := bridge.Listen(ctx, func(ctx context.Context, prompt, shape string) (string, error) {
		if !a.activity.TryRLock() {
			return "", bridge.SafeError(errors.New("代理正在更新，尚未提交生图请求。"))
		}
		defer a.activity.RUnlock()
		path, err := a.session.Generate(ctx, prompt, shape)
		return path, bridge.SafeError(err)
	})
	if err != nil {
		startupFailure("无法启动本机生图通道，请检查是否已有 WorkBuddy Proxy 在运行。")
		return
	}
	defer listener.Close()
	if restarted {
		a.afterUpdate = os.Args[3]
		a.notice = "已更新，请重连 openai-images。可在「密钥来源」授权直接复用。"
	}
	if a.session.LoadConfirmation() != nil {
		a.notice = "无法读取生图偏好，已恢复为每次确认。"
	}
	if sourcesErr != nil {
		a.notice = sourcesErr.Error()
	}
	transport := upstream.Transport(0)
	defer transport.CloseIdleConnections()
	a.proxy = chat.NewDesktop(addr, transport, 0, a.session.Begin)
	server := localServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.activity.TryRLock() {
			http.Error(w, "Application restarting", http.StatusServiceUnavailable)
			return
		}
		defer a.activity.RUnlock()
		a.proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			C.wbFailure()
		}
	}()
	current = a
	layout, err := json.Marshal(desktopLayout)
	if err != nil {
		warnMac("无法加载窗口布局。")
		return
	}
	cText(string(layout), func(s *C.char) { C.wbRun(s) })
	current = nil
	cancel()
	a.workers.Wait()
	select {
	case r := <-a.updates:
		if r.prepared != nil {
			r.prepared.Discard()
		}
	default:
	}
}

func (a *macDesktop) copy(text, note string) {
	a.notice = "无法写入剪贴板，请重试。"
	cText(text, func(p *C.char) {
		if C.wbCopy(p) != 0 {
			a.notice = note
		}
	})
}
func (a *macDesktop) refresh(force bool) {
	if force || time.Now().After(a.nextScan) {
		a.nextScan = time.Now().Add(5 * time.Second)
		if a.profile == connector.Both || a.profile == connector.Unknown {
			a.config = connector.Missing
		} else {
			a.config = a.profile.Inspect(a.home, a.exe, 0)
		}
	}
	d := a.snapshot(a.config, images.Connected(0))
	d.PreferAI = a.profile != connector.Standard
	if a.updateAction != "" {
		d.Updating = true
		d.UpdateAction = a.updateAction
	}
	if !force && a.last == d {
		return
	}
	a.last = d
	buf, _ := json.Marshal(d)
	cText(string(buf), func(p *C.char) { C.wbRender(p) })
}

func (a *macDesktop) connect() {
	p := connector.Detect(a.home)
	if p == connector.Unknown || p == connector.Both {
		switch C.wbProfile() {
		case 1:
			p = connector.AI
		case 2:
			p = connector.Standard
		default:
			a.notice = "未更改配置。"
			return
		}
	}
	a.profile = p
	target := "~/" + p.RelativePath()
	state := p.Inspect(a.home, a.exe, 0)
	if state == connector.Missing {
		if !askMac("添加 OpenAI 和 Nano Banana 生图工具？", "在 "+target+" 中新增 openai-images。已有的其他连接器会保留，文件中不写入密钥。", "添加工具") {
			a.notice = "未更改配置。"
			return
		}
		state = p.Register(a.home, a.exe, 0)
		if state == connector.Ready {
			a.notice = "已添加到 " + target + "，请在 WorkBuddy 中信任并启用。"
			return
		}
	}
	if state == connector.Ready {
		a.notice = "已确认 " + target + " 指向本应用。"
		return
	}
	a.notice = "未覆盖 " + target + "，请核对同名连接器和文件权限。"
}

//export wbAction
func wbAction(id, selection C.int) {
	a := current
	if a == nil || a.busy {
		return
	}
	a.busy = true
	defer func() { a.busy = false }()
	if a.handleAction(int(id), int(selection), askMac, a.copy) {
		a.refresh(true)
		return
	}
	switch id {
	case C.WBSources:
		p := a.profile
		if p == connector.Both {
			switch C.wbProfile() {
			case 1:
				p = connector.AI
			case 2:
				p = connector.Standard
			default:
				return
			}
		}
		a.configureSources(a.home, p, askMac, a.chooseSources)
	case C.WBLaunch:
		var ai C.int = 1
		if a.profile == connector.Standard {
			ai = 0
		}
		C.wbLaunch(ai, 1)
		a.notice = "在 WorkBuddy 中添加自定义模型。GPT 开启 Responses API，Gemini 关闭。"
	case C.WBFolder:
		C.wbFolder()
	case C.WBConnect:
		a.connect()
	case C.WBUpdate:
		if a.updateAction == "" {
			a.updateAction = "正在检查…"
			a.notice = "正在检查 GitHub 上的 Mac 正式版…"
			a.workers.Go(func() {
				r, err := update.CheckMac(a.ctx, buildinfo.Version, runtime.GOARCH)
				a.updates <- macResult{release: r, err: err}
			})
		}
	}
	a.refresh(true)
}

//export wbTick
func wbTick() {
	a := current
	if a == nil || a.busy {
		return
	}
	a.busy = true
	defer func() { a.busy = false }()
	if a.afterUpdate != "" {
		update.Finish(a.afterUpdate)
		a.afterUpdate = ""
	}
	select {
	case a.notice = <-a.checks:
		a.checking = false
	default:
	}
	select {
	case result := <-a.updates:
		if a.handleUpdate(result) {
			return
		}
	default:
	}
	a.refresh(false)
}

func (a *macDesktop) handleUpdate(r macResult) bool {
	a.updateAction = ""
	switch {
	case r.err != nil:
		a.notice = macUpdateError(r.err)
	case r.release != nil:
		release := r.release
		detail := fmt.Sprintf("当前版本 %s。将从 GitHub 的 maskerJT/workbuddy_local_proxy 下载 %.1f MB，校验后原位安装并重启。\n\nMCP 路径保持不变，内存中的密钥和临时免确认设置会清除。", buildinfo.Version, float64(release.Size)/1e6)
		if !askMac("更新到 "+release.Version+"？", detail, "下载并更新") {
			a.notice = "已取消更新。"
			return false
		}
		a.updateAction = "正在更新…"
		a.notice = "正在下载并校验适用于这台 Mac 的更新包…"
		a.workers.Go(func() { p, err := release.PrepareMac(a.ctx); a.updates <- macResult{prepared: p, err: err} })
	case r.prepared != nil:
		if !a.activity.TryLock() {
			r.prepared.Discard()
			a.notice = "仍有请求正在处理，请在结束后再更新。"
			return false
		}
		if err := r.prepared.Start(); err != nil {
			a.activity.Unlock()
			if errors.Is(err, update.ErrRollback) {
				warnMac("更新未完成，请保留旧版备份。\n" + err.Error())
			}
			a.notice = macUpdateError(err)
			return false
		}
		C.wbClose()
		return true
	default:
		a.notice = "GitHub 暂无更新的 Mac 正式版，当前为 " + buildinfo.Version + "。"
	}
	return false
}

func macUpdateError(err error) string {
	switch {
	case errors.Is(err, update.ErrRateLimited):
		return "GitHub 请求受限，请稍后重试。"
	case errors.Is(err, update.ErrRelease):
		return "未找到适合本机的 macOS 正式包或有效校验值。"
	case errors.Is(err, update.ErrIntegrity):
		return "更新包来源或校验值不符，已停止安装。"
	case errors.Is(err, update.ErrWrite):
		return "更新文件写入失败，请检查目录权限与磁盘空间。"
	case errors.Is(err, update.ErrCheck):
		return "更新包自检未通过，已保留当前版本。"
	case errors.Is(err, update.ErrRollback):
		return "更新未完成，请保留旧版备份。"
	case errors.Is(err, update.ErrReplace):
		return "无法替换应用，已保留当前版本。"
	default:
		return "无法完成 GitHub 请求，请检查网络。"
	}
}

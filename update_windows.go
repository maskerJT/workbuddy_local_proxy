package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/update"
)

// The worker never touches a window or an API key. Win32's UI thread polls
// its single pending result so a slow network doesn't block the message loop.
type desktopUpdate struct {
	previousDigest string
	updating       bool
	updates        chan updateResult
	work           sync.WaitGroup
}
type updateResult struct {
	release  *update.Release
	prepared *update.Prepared
	err      error
}

func (u *desktopUpdate) closeUpdates() {
	u.work.Wait()
	select {
	case r := <-u.updates:
		if r.prepared != nil {
			r.prepared.Discard()
		}
	default:
	}
}

func (a *desktop) checkUpdate() {
	if a.updating {
		return
	}
	a.updating = true
	a.label(updateID, "正在检查…")
	user("EnableWindow", a.buttons[updateID], 0)
	a.notice = "正在检查 GitHub 上的最新正式版…"
	a.work.Go(func() {
		r, err := update.Check(a.ctx, buildinfo.Version, runtime.GOARCH)
		a.updates <- updateResult{release: r, err: err}
	})
}

func (a *desktop) handleUpdate(result updateResult) bool {
	if r := result.release; r != nil && result.err == nil {
		msg := fmt.Sprintf("发现新版 %s，当前为 %s。\n\n从 GitHub 的 maskerJT/workbuddy_local_proxy 下载桌面版（%.1f MB），校验后原位安装并重启。保留 MCP 路径，命令行版不变。\n\n重启会清除本次复用的密钥和临时免确认设置。现在更新吗？", r.Version, buildinfo.Version, float64(r.Size)/1e6)
		if question(a.hwnd, msg, 0x124) == 6 {
			a.label(updateID, "正在更新…")
			a.notice = "正在下载 " + r.Version + " 并校验 SHA-256，退出应用可取消。"
			a.work.Go(func() {
				p, err := r.Prepare(a.ctx)
				a.updates <- updateResult{prepared: p, err: err}
			})
			return false
		}
		a.notice = "已取消更新。"
	} else if result.err != nil {
		a.notice = updateMessage(result.err)
	} else if p := result.prepared; p != nil {
		// Exclude new work only during the swap. Never interrupt an active
		// request or replace the binary while a confirmation is outstanding.
		if !a.activity.TryLock() {
			p.Discard()
			a.notice = "有请求正在处理。请等待完成后再检查更新。"
		} else {
			if err := p.Start(); err == nil {
				user("DestroyWindow", a.hwnd)
				return true
			} else if errors.Is(err, update.ErrRollback) {
				alert(a.hwnd, "更新未完成。请将下方备份恢复到原 EXE 路径。\n"+err.Error())
				a.notice = "更新未完成，请保留旧版备份。"
			} else {
				a.notice = updateMessage(err)
			}
			a.activity.Unlock()
		}
	} else {
		a.notice = "已是最新正式版（" + buildinfo.Version + "）。"
	}
	a.updating = false
	a.label(updateID, a.view.UpdateAction)
	user("EnableWindow", a.buttons[updateID], 1)
	return false
}

func updateMessage(err error) string {
	switch {
	case errors.Is(err, update.ErrRateLimited):
		return "GitHub 暂时限制了请求，请稍后重试。"
	case errors.Is(err, update.ErrRelease):
		return "找不到匹配的正式版或校验值。请查看 GitHub Releases。"
	case errors.Is(err, update.ErrIntegrity):
		return "更新包来源或校验值不符，已停止安装。"
	case errors.Is(err, update.ErrCheck):
		return "新版离线自检未通过，已保留原版。"
	case errors.Is(err, update.ErrWrite):
		return "无法写入或校验更新文件，请检查目录权限与磁盘空间。"
	case errors.Is(err, update.ErrReplace):
		return "替换失败，已保留原版。请退出 WorkBuddy 后再试。"
	default:
		return "无法完成 GitHub 请求，请检查网络后重试。"
	}
}

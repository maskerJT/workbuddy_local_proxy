package main

import (
	"workbuddy_local_proxy/internal/images"
)

var confirmationOptions = []struct {
	id              int
	mode            images.Confirmation
	notice, warning string
}{
	{askID, images.AskEveryTime, "每张图片提交前都会弹窗确认。", ""},
	{onceID, images.SkipThisRun, "本次运行免确认。退出 App 后恢复每次确认。", "本次运行期间免去生图确认？\n\n退出或更新 App 后恢复每次确认。"},
	{alwaysID, images.SkipAlways, "已开启始终免确认。选择「每次确认」可恢复。", "始终免去生图确认？\n\n此设置保存在当前 Windows 用户下，重启后仍有效。可随时改回「每次确认」。"},
}

func (a *desktop) syncConfirmation() {
	mode := a.session.Confirmation()
	for _, option := range confirmationOptions {
		var checked uintptr
		if option.mode == mode {
			checked = 1
		}
		user("SendMessageW", a.buttons[option.id], 0xf1, checked, 0) // BM_SETCHECK
	}
}

func (a *desktop) chooseConfirmation(id int) {
	for _, opt := range confirmationOptions {
		if opt.id != id || a.session.Confirmation() == opt.mode {
			continue
		}
		if opt.warning != "" {
			msg := opt.warning + "\n\n此选项同时适用于 OpenAI 和 Gemini（Nano Banana）。所选工具会把完整提示词直接提交给对应服务商，可能产生多笔 API 费用。仅在信任调用方时开启。"
			if question(a.hwnd, msg, 0x134) != 6 { // Yes / No, default No
				a.notice = "已保留原有生图确认设置。"
				return
			}
		}
		if err := a.session.SetConfirmation(opt.mode); err != nil {
			alert(a.hwnd, "保存失败，本次改为每次确认。请检查设置权限，下次启动时核对。")
			return
		}
		a.notice = opt.notice
		return
	}
}

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	trayCallback = 0x8002 // WM_APP + 2
	desktopQuit  = 0x8003 // WM_APP + 3
	trayIconID   = 1
	trayShow     = 1
	trayExit     = 2
)

const (
	nimAdd = iota
	nimModify
	nimDelete
	nimSetFocus
	nimSetVersion
)

var (
	shellNotifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayReadyProp   = wide("WBTrayReady")
)

// NOTIFYICONDATAW, including the naturally aligned pointer-sized handles.
type trayIconData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloonIcon         uintptr
}

// Touched only on the UI thread. The shell retains only native handles.
type tray struct {
	taskbarCreated      uintptr
	installed, menuOpen bool
}

func (a *desktop) notifyTray(op uintptr) bool {
	data := trayIconData{
		hwnd: a.hwnd, id: trayIconID,
		// NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP
		flags: 0x87, callback: trayCallback, icon: a.icon, version: 4,
	}
	data.size = uint32(unsafe.Sizeof(data))
	label, _ := windows.UTF16FromString(appTitle + " · 单击显示窗口，右键打开菜单")
	copy(data.tip[:], label)
	ok, _, _ := shellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func (a *desktop) installTray() bool {
	if a.taskbarCreated == 0 {
		a.taskbarCreated = user("RegisterWindowMessageW", uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	}
	if a.hwnd == 0 || a.icon == 0 || a.taskbarCreated == 0 {
		return false
	}
	if a.installed {
		if a.notifyTray(nimModify) {
			return true
		}
		a.removeTray()
	}
	if !a.notifyTray(nimAdd) {
		return false
	}
	a.installed = true
	if !a.notifyTray(nimSetVersion) {
		a.removeTray()
		return false
	}
	// An external UI test can distinguish a real notification area from a
	// headless desktop. Never consult this property when deciding to hide.
	user("SetPropW", a.hwnd, uintptr(unsafe.Pointer(trayReadyProp)), 1)
	return true
}

func (a *desktop) removeTray() {
	if a.installed {
		a.installed = false
		user("RemovePropW", a.hwnd, uintptr(unsafe.Pointer(trayReadyProp)))
		a.notifyTray(nimDelete)
	}
}

func (a *desktop) showDesktop() {
	user("ShowWindow", a.hwnd, 9) // SW_RESTORE, including a minimized window
	user("SetForegroundWindow", a.hwnd)
}

func (a *desktop) quitDesktop() {
	if !a.menuOpen && user("IsWindowEnabled", a.hwnd) != 0 {
		user("DestroyWindow", a.hwnd)
	}
}

func (a *desktop) trayMessage(hwnd, msg, _, lp uintptr) bool {
	if a.hwnd == 0 || hwnd != a.hwnd {
		return false
	}
	switch msg {
	case 2: // WM_DESTROY, including in-place updates
		a.removeTray()
		return false
	case 0x10: // WM_CLOSE: hide only if Explorer still owns a working icon.
		if a.menuOpen || user("IsWindowEnabled", hwnd) == 0 {
			return true
		}
		if !a.installed || !a.notifyTray(nimModify) {
			return false // DefWindowProc closes normally if the tray is unavailable.
		}
		user("ShowWindow", hwnd, 0)
	case desktopQuit:
		a.quitDesktop()
	case 0x113: // Avoid presenting an update dialog inside TrackPopupMenu.
		return a.menuOpen
	case trayCallback:
		if !a.installed || a.menuOpen || user("IsWindowEnabled", hwnd) == 0 {
			return true
		}
		// NOTIFYICON_VERSION_4 packs the icon ID and event into lParam.
		if uint16(lp>>16) != trayIconID {
			return true
		}
		switch uint16(lp) {
		case 0x400, 0x401, 0x202: // NIN_SELECT, NIN_KEYSELECT, WM_LBUTTONUP
			a.showDesktop()
		case 0x7b: // WM_CONTEXTMENU
			a.trayMenu()
		}
	default:
		if msg == 0 || msg != a.taskbarCreated {
			return false
		}
		// Explorer can restart while the dashboard is hidden.
		if !a.installTray() && user("IsWindowVisible", hwnd) == 0 {
			a.showDesktop()
		}
	}
	return true
}

func (a *desktop) trayMenu() {
	a.menuOpen = true
	id := a.trackTrayMenu()
	a.menuOpen = false
	if user("IsWindowEnabled", a.hwnd) == 0 {
		return
	}
	switch id {
	case trayShow:
		a.showDesktop()
	case trayExit:
		a.quitDesktop()
	case launchID, openaiPromptID, geminiPromptID, folderID:
		a.clicked(int(id))
	case 0:
		a.notifyTray(nimSetFocus)
	}
}

func (a *desktop) trackTrayMenu() uintptr {
	menu := user("CreatePopupMenu")
	if menu == 0 {
		return trayShow
	}
	defer user("DestroyMenu", menu)
	add := func(id, flags uintptr, title string) {
		user("AppendMenuW", menu, flags, id, uintptr(unsafe.Pointer(wide(title))))
	}
	model := "模型  ·  跟随 WorkBuddy"
	if a.view.ModelFixed {
		model = "GPT 固定  ·  " + a.view.Models[a.view.ModelIndex]
	}
	add(trayShow, 0, "显示 WorkBuddy Proxy")
	add(0, 0x800, "") // MF_SEPARATOR
	for _, text := range []string{a.view.Summary, model, "生图 MCP  ·  " + a.view.MCP, a.view.Mode} {
		add(0, 1, text) // MF_GRAYED
	}
	add(0, 0x800, "")
	add(launchID, 0, "打开 WorkBuddy")
	add(openaiPromptID, 0, "复制 GPT 生图指令")
	add(geminiPromptID, 0, "复制 Nano Banana 指令")
	add(folderID, 0, "打开图片文件夹")
	add(0, 0x800, "")
	add(trayExit, 0, "退出 WorkBuddy Proxy\tCtrl+Q")
	var at point
	if user("GetCursorPos", uintptr(unsafe.Pointer(&at))) == 0 {
		return trayShow
	}
	user("SetForegroundWindow", a.hwnd)
	// TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON. Only the menu's
	// returned command selects a local action; no synthesized WM_COMMANDs.
	id := user("TrackPopupMenu", menu, 0x182, uintptr(at.x), uintptr(at.y), 0, a.hwnd, 0)
	user("PostMessageW", a.hwnd, 0, 0, 0) // Let Explorer dismiss the popup on focus loss.
	return id
}

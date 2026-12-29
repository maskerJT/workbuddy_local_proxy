package main

import (
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/update"
)

// Native Win32 controls and a single UI thread. All UI text is local and no
// window message accepts credentials or image prompts.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
)

//go:uintptrescapes
func user(name string, args ...uintptr) uintptr {
	r, _, _ := user32.NewProc(name).Call(args...)
	return r
}

//go:uintptrescapes
func kernel(name string, args ...uintptr) uintptr {
	r, _, _ := kernel32.NewProc(name).Call(args...)
	return r
}

//go:uintptrescapes
func gdi(name string, args ...uintptr) uintptr {
	r, _, _ := gdi32.NewProc(name).Call(args...)
	return r
}
func wide(s string) *uint16 { v, _ := windows.UTF16PtrFromString(s); return v }

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }
type message struct {
	hwnd    uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}
type windowClassEx struct {
	size, style                         uint32
	proc                                uintptr
	classExtra, windowExtra             int32
	instance, icon, cursor, brush, menu uintptr
	name                                *uint16
	smallIcon                           uintptr
}
type window struct {
	hwnd, dpi, instance, icon uintptr
	fonts                     [4]uintptr
	buttons                   map[int]uintptr
	modelPicker               uintptr
}

func alert(hwnd uintptr, s string) {
	body, title := wide(s), wide(appTitle)
	user("MessageBoxW", hwnd, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x30)
	runtime.KeepAlive(body)
	runtime.KeepAlive(title)
}
func question(hwnd uintptr, s string, flags uintptr) uintptr {
	body, title := wide(s), wide(appTitle)
	choice := user("MessageBoxW", hwnd, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), flags)
	runtime.KeepAlive(body)
	runtime.KeepAlive(title)
	return choice
}
func activateExisting() bool {
	class := wide(windowClass)
	hwnd := user("FindWindowW", uintptr(unsafe.Pointer(class)), 0)
	runtime.KeepAlive(class)
	if hwnd == 0 {
		return false
	}
	user("ShowWindow", hwnd, 9)
	user("SetForegroundWindow", hwnd)
	return true
}
func openFolder(home string) bool {
	if !filepath.IsAbs(home) {
		return false
	}
	path := filepath.Join(home, "WorkBuddy Images")
	if st, err := os.Lstat(path); err != nil || !st.IsDir() {
		return false
	}
	ptr := wide(path)
	r, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, 0, uintptr(unsafe.Pointer(ptr)), 0, 0, 1)
	runtime.KeepAlive(ptr)
	return r > 32
}

// Copy only public settings or predefined, key-free image instructions.
func (w *window) clipboard(s string) bool {
	text, err := windows.UTF16FromString(s)
	if err != nil || user("OpenClipboard", w.hwnd) == 0 {
		return false
	}
	defer user("CloseClipboard")
	h := kernel("GlobalAlloc", 2, uintptr(len(text)*2))
	if h == 0 {
		return false
	}
	ptr := kernel("GlobalLock", h)
	if ptr != 0 {
		kernel("RtlMoveMemory", ptr, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)*2))
		runtime.KeepAlive(text)
		kernel("GlobalUnlock", h)
		if user("EmptyClipboard") != 0 && user("SetClipboardData", 13, h) != 0 {
			return true
		}
	}
	kernel("GlobalFree", h)
	return false
}
func (a *desktop) copy(s, success string) {
	if a.clipboard(s) {
		a.notice = success
	} else {
		a.notice = "剪贴板正忙，请稍后再试。"
	}
}

const (
	clientW, clientH = 646, 565
	gptRow           = 141
	modelRow         = 182
	geminiRow        = 223
	promptRow        = 314
	consentRow       = 396
	imageRow         = 440
)

func (w *window) px(v int) uintptr { return uintptr((v*int(w.dpi) + 48) / 96) }
func (w *window) repaint()         { user("InvalidateRect", w.hwnd, 0, 0) }
func (w *window) label(id int, s string) {
	p := wide(s)
	user("SetWindowTextW", w.buttons[id], uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

func (w *window) createModelPicker() bool {
	// CBS_DROPDOWNLIST, with room for all three choices when expanded.
	class := wide("COMBOBOX")
	w.modelPicker = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), 0, 0x50010003,
		w.px(124), w.px(modelRow+4), w.px(212), w.px(116), w.hwnd, modelPickerID, w.instance, 0)
	runtime.KeepAlive(class)
	if w.modelPicker == 0 {
		return false
	}
	user("SendMessageW", w.modelPicker, 0x30, w.fonts[0], 1) // WM_SETFONT
	for i, model := range desktopModels {
		name := wide(model)
		index := user("SendMessageW", w.modelPicker, 0x143, 0, uintptr(unsafe.Pointer(name))) // CB_ADDSTRING
		runtime.KeepAlive(name)
		if int(index) != i {
			return false
		}
	}
	return user("SendMessageW", w.modelPicker, 0x14e, 0, 0) == 0 // CB_SETCURSEL
}

func (a *desktop) runWindow() bool {
	a.instance = kernel("GetModuleHandleW", 0)
	screen := user("GetDC", 0)
	a.dpi = gdi("GetDeviceCaps", screen, 90)
	user("ReleaseDC", 0, screen)
	if a.dpi < 72 {
		a.dpi = 96
	}
	// Load separate sizes for the title bar, taskbar and 44-DIP dashboard.
	// LR_SHARED would reuse the first size loaded for the same resource ID.
	loadIcon := func(size uintptr) uintptr {
		return user("LoadImageW", a.instance, 1, 1, size, size, 0) // group 1, IMAGE_ICON
	}
	a.icon = loadIcon(a.px(44))
	defer user("DestroyIcon", a.icon)
	cls := windowClassEx{
		instance: a.instance, name: wide(windowClass), proc: windows.NewCallback(a.dispatch),
		icon:      loadIcon(user("GetSystemMetrics", 11)), // SM_CXICON
		smallIcon: loadIcon(user("GetSystemMetrics", 49)), // SM_CXSMICON
		cursor:    user("LoadCursorW", 0, 32512),
	}
	defer user("DestroyIcon", cls.icon)
	defer user("DestroyIcon", cls.smallIcon)
	cls.size = uint32(unsafe.Sizeof(cls))
	if user("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
		return false
	}
	defer user("UnregisterClassW", uintptr(unsafe.Pointer(cls.name)), a.instance)
	const style = 0x02ca0000 // WS_CLIPCHILDREN | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX
	size := rect{right: int32(a.px(clientW)), bottom: int32(a.px(clientH))}
	user("AdjustWindowRect", uintptr(unsafe.Pointer(&size)), style, 0)
	width, height := uintptr(size.right-size.left), uintptr(size.bottom-size.top)
	var work rect
	user("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	x := int(work.left) + max(0, (int(work.right-work.left)-int(width))/2)
	y := int(work.top) + max(0, (int(work.bottom-work.top)-int(height))/2)
	title := wide(appTitle)
	a.hwnd = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(cls.name)), uintptr(unsafe.Pointer(title)), style,
		uintptr(x), uintptr(y), width, height, 0, 0, a.instance, 0)
	runtime.KeepAlive(title)
	runtime.KeepAlive(cls)
	if a.hwnd == 0 {
		return false
	}
	for i, pt := range []int{14, 16, 18, 24} {
		weight := uintptr(400)
		if i >= 2 {
			weight = 600
		}
		face := wide("Microsoft YaHei UI")
		a.fonts[i] = gdi("CreateFontW", -a.px(pt), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
		runtime.KeepAlive(face)
		defer gdi("DeleteObject", a.fonts[i])
	}
	a.buttons = make(map[int]uintptr)
	buttonClass := wide("BUTTON")
	for _, b := range []struct {
		id, x, y, width int
		text            string
	}{
		{updateID, 317, 26, 122, "检查更新"},
		{launchID, 452, 26, 168, "打开 WorkBuddy"},
		{addressID, 491, gptRow, 102, "复制地址"},
		{copySolID, 364, modelRow, 102, "复制 Sol"},
		{copyAstraID, 480, modelRow, 113, "复制 Astra"},
		{geminiAddressID, 364, geminiRow, 102, "复制地址"},
		{copyFlashID, 480, geminiRow, 113, "复制 Flash"},
		{openaiPromptID, 157, promptRow, 132, "复制 OpenAI 指令"},
		{geminiPromptID, 299, promptRow, 167, "复制 Nano Banana 指令"},
		{askID, 164, consentRow, 125, "每次确认"},
		{onceID, 310, consentRow, 131, "本次免确认"},
		{alwaysID, 464, consentRow, 133, "始终免确认"},
		{connectID, 52, imageRow, 116, "接入生图"},
		{configID, 180, imageRow, 116, "复制配置"},
		{shareID, 308, imageRow, 116, "关闭复用"},
		{folderID, 436, imageRow, 157, "打开图片文件夹"},
		{testID, 499, 508, 121, "检测网络"},
	} {
		style := uintptr(0x50010000)
		if b.id == copySolID {
			if !a.createModelPicker() {
				user("DestroyWindow", a.hwnd)
				return false
			}
		}
		if b.id >= askID && b.id <= alwaysID {
			style |= 4
		} // BS_RADIOBUTTON, selected after consent
		if b.id == askID || b.id == connectID {
			style |= 0x20000
		} // WS_GROUP
		str := wide(b.text)
		h := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(buttonClass)), uintptr(unsafe.Pointer(str)),
			style, a.px(b.x), a.px(b.y), a.px(b.width), a.px(34), a.hwnd, uintptr(b.id), a.instance, 0)
		runtime.KeepAlive(str)
		if h == 0 {
			user("DestroyWindow", a.hwnd)
			return false
		}
		a.buttons[b.id] = h
		user("SendMessageW", h, 0x30, a.fonts[0], 1)
	}
	runtime.KeepAlive(buttonClass)
	a.syncConfirmation()
	user("ShowWindow", a.hwnd, 5)
	user("UpdateWindow", a.hwnd)
	if a.previousDigest != "" {
		update.Finish(a.previousDigest)
	}
	user("SetTimer", a.hwnd, 1, 1000, 0)
	user("PostMessageW", a.hwnd, 0x8001, 0, 0)
	var m message
	for {
		result := int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0))
		if result <= 0 {
			return result == 0
		}
		if user("IsDialogMessageW", a.hwnd, uintptr(unsafe.Pointer(&m))) == 0 {
			user("TranslateMessage", uintptr(unsafe.Pointer(&m)))
			user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		}
	}
}

func (a *desktop) dispatch(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x8001: // Start the client only after the one-time registration decision.
		if a.config == connector.Missing && !a.connected {
			a.connect(false)
		}
		a.launch(false)
		a.refresh(true)
	case 0x0111: // WM_COMMAND
		id := int(wp & 0xffff)
		if id == modelPickerID && lp != 0 && lp == a.modelPicker {
			// CBN_CLOSEUP for list selections, CBN_SELCHANGE for arrow keys
			// when the list is closed. Don't confirm an intermediate highlight.
			if wp>>16 == 8 || (wp>>16 == 1 && user("SendMessageW", lp, 0x157, 0, 0) == 0) {
				a.clicked(id)
			}
		} else if wp>>16 == 0 && lp != 0 && a.buttons[id] == lp { // BN_CLICKED
			a.clicked(id)
		}
	case 0x0113:
		a.refresh(false)
	case 0x135, 0x138: // WM_CTLCOLORBTN / WM_CTLCOLORSTATIC
		if lp != 0 && (lp == a.buttons[askID] || lp == a.buttons[onceID] || lp == a.buttons[alwaysID]) {
			gdi("SetBkColor", wp, colorRef(white))
			return gdi("GetStockObject", 0)
		}
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	case 0x0f:
		a.paint(hwnd)
	case 0x14:
		return 1
	case 2:
		user("PostQuitMessage", 0)
	default:
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	}
	return 0
}

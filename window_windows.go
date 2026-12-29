package main

import (
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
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
	tray
	symbolFont                uintptr
	highContrast              bool
	rowBrush                  uintptr
	hwnd, dpi, instance, icon uintptr
	fonts                     [6]uintptr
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
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return false
	}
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

// Use the system DPI unless the desktop (e.g. 1366x768 at 125%) would
// clip the bottom controls. Fit the entire content inside the work area.
func fitDPI(dpi uintptr, workWidth, workHeight int) uintptr {
	size := desktopLayout.Window
	if workWidth <= 0 || workHeight <= 0 {
		return dpi
	}
	return min(dpi, uintptr(max(1, 96*workWidth/size.W)), uintptr(max(1, 96*workHeight/size.H)))
}

func highContrastEnabled() bool {
	type contrast struct {
		size, flags uint32
		scheme      uintptr
	}
	var info contrast
	info.size = uint32(unsafe.Sizeof(info))
	return user("SystemParametersInfoW", 0x42, uintptr(info.size), uintptr(unsafe.Pointer(&info)), 0) != 0 && info.flags&1 != 0
}

func (w *window) px(v int) uintptr { return uintptr((v*int(w.dpi) + 48) / 96) }
func (w *window) repaint()         { user("InvalidateRect", w.hwnd, 0, 0) }
func (w *window) label(id int, s string) {
	p := wide(s)
	user("SetWindowTextW", w.buttons[id], uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

func (w *window) createModelPicker() bool {
	// CBS_DROPDOWNLIST, with room for both choices when expanded.
	f := desktopLayout.Picker
	class := wide("COMBOBOX")
	w.modelPicker = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), 0, 0x50010003,
		w.px(f.X), w.px(f.Y), w.px(f.W), w.px(100), w.hwnd, modelPickerID, w.instance, 0)
	runtime.KeepAlive(class)
	if w.modelPicker == 0 {
		return false
	}
	user("SendMessageW", w.modelPicker, 0x30, w.fonts[4], 1) // WM_SETFONT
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

func (w *window) addButton(id int, f frame, text string, style uintptr) bool {
	class, title := wide("BUTTON"), wide(text)
	h := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		style|0x50010000, w.px(f.X), w.px(f.Y), w.px(f.X+f.W)-w.px(f.X), w.px(f.Y+f.H)-w.px(f.Y), w.hwnd, uintptr(id), w.instance, 0)
	runtime.KeepAlive(class)
	runtime.KeepAlive(title)
	if h == 0 {
		return false
	}
	w.buttons[id] = h
	user("SendMessageW", h, 0x30, w.fonts[0], 1)
	return true
}

func (w *window) createControls() bool {
	l := desktopLayout
	w.buttons = make(map[int]uintptr)
	style := uintptr(11) // BS_OWNERDRAW
	if w.highContrast {
		style = 0
	}
	for _, b := range l.Buttons {
		switch b.ID {
		case copyModelID:
			// Native checkbox state follows explicit consent, never the click itself.
			if !w.createModelPicker() || !w.addButton(fixModelID, l.Fix, l.FixText, 2) {
				return false
			}
		case connectID:
			// Three native radio buttons on one continuous track.
			row := l.Segments
			for i, text := range l.Choices {
				left, right := (row.W*i+1)/3, (row.W*(i+1)+1)/3
				radio := uintptr(4)
				if i == 0 {
					radio |= 0x20000
				} // WS_GROUP
				if !w.addButton(askID+i, frame{row.X + left, row.Y, right - left, row.H}, text, radio) {
					return false
				}
			}
		}
		buttonStyle := style
		if b.ID == connectID {
			buttonStyle |= 0x20000
		}
		if !w.addButton(b.ID, b.Frame, b.Text, buttonStyle) {
			return false
		}
	}
	return true
}

func (a *desktop) runWindow() bool {
	a.instance = kernel("GetModuleHandleW", 0)
	screen := user("GetDC", 0)
	a.dpi = gdi("GetDeviceCaps", screen, 90)
	user("ReleaseDC", 0, screen)
	if a.dpi < 72 {
		a.dpi = 96
	}
	const style = 0x02ca0000 // WS_CLIPCHILDREN | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX
	var borders, work rect
	user("AdjustWindowRect", uintptr(unsafe.Pointer(&borders)), style, 0)
	user("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	a.dpi = fitDPI(a.dpi, int(work.right-work.left-borders.right+borders.left), int(work.bottom-work.top-borders.bottom+borders.top))
	a.highContrast = highContrastEnabled()
	// Load separate sizes for the title bar, taskbar and dashboard.
	// LR_SHARED would reuse the first size loaded for the same resource ID.
	loadIcon := func(size uintptr) uintptr {
		return user("LoadImageW", a.instance, 1, 1, size, size, 0) // group 1, IMAGE_ICON
	}
	a.icon = loadIcon(a.px(desktopLayout.Icon.W))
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
	width := a.px(desktopLayout.Window.W) + uintptr(borders.right-borders.left)
	height := a.px(desktopLayout.Window.H) + uintptr(borders.bottom-borders.top)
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
	for i, pt := range []int{13, 14, 18, 24, 14, 12} {
		weight := uintptr(400)
		if i == 2 || i == 3 {
			weight = 600
		}
		face := wide("Microsoft YaHei UI")
		if i == 4 {
			face = wide("Consolas")
		}
		a.fonts[i] = gdi("CreateFontW", -a.px(pt), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
		runtime.KeepAlive(face)
		defer gdi("DeleteObject", a.fonts[i])
	}
	a.symbolFont = a.makeSymbolFont()
	if a.symbolFont != 0 {
		defer gdi("DeleteObject", a.symbolFont)
	}
	a.rowBrush = gdi("CreateSolidBrush", colorRef(surface))
	defer gdi("DeleteObject", a.rowBrush)
	if !a.createControls() {
		user("DestroyWindow", a.hwnd)
		return false
	}
	if !a.installTray() {
		a.notice = "系统托盘不可用。最小化可继续运行，关闭窗口将退出。"
	}
	a.refresh(true)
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
		if m.id == 0x100 && m.w == 'Q' && user("GetKeyState", 0x11)&0x8000 != 0 {
			a.quitDesktop()
			continue
		}
		if user("IsDialogMessageW", a.hwnd, uintptr(unsafe.Pointer(&m))) == 0 {
			user("TranslateMessage", uintptr(unsafe.Pointer(&m)))
			user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		}
	}
}

func (a *desktop) dispatch(hwnd, msg, wp, lp uintptr) uintptr {
	if a.trayMessage(hwnd, msg, wp, lp) {
		return 0
	}
	switch msg {
	case 0x2b: // WM_DRAWITEM
		if !a.highContrast && a.drawButton(lp) {
			return 1
		}
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	case 0x4e: // WM_NOTIFY
		if !a.highContrast && a.drawSegment(wp, lp) {
			return 4
		}
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	case 0x8001: // Launch independently of the optional MCP registration action.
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
		if !a.highContrast && lp != 0 && lp == a.buttons[fixModelID] {
			gdi("SetBkColor", wp, colorRef(surface))
			gdi("SetTextColor", wp, colorRef(ink))
			return a.rowBrush
		}
		if !a.highContrast && lp != 0 && (lp == a.buttons[askID] || lp == a.buttons[onceID] || lp == a.buttons[alwaysID]) {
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

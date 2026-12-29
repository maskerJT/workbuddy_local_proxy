package main

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestTrayIconWindowsABI(t *testing.T) {
	// Shell_NotifyIconW accepts only recognized structure sizes. Both
	// released Windows architectures use the 64-bit NOTIFYICONDATAW ABI.
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("not a supported desktop architecture")
	}
	var d trayIconData
	if unsafe.Sizeof(d) != 976 || unsafe.Offsetof(d.hwnd) != 8 ||
		unsafe.Offsetof(d.icon) != 32 || unsafe.Offsetof(d.tip) != 40 ||
		unsafe.Offsetof(d.version) != 816 || unsafe.Offsetof(d.balloonIcon) != 968 {
		t.Fatal("incorrect NOTIFYICONDATAW layout")
	}
}

func TestTrayFallbackAndExit(t *testing.T) {
	// A message-only window lets this test run even when there is no
	// Explorer session. No actual notification icon or visible window.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := new(desktop)
	const messageOnlyParent = ^uintptr(2) // HWND_MESSAGE
	a.hwnd = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0,
		0, 0, 0, 0, messageOnlyParent, 0, kernel("GetModuleHandleW", 0), 0)
	if a.hwnd == 0 {
		t.Fatal("could not create message-only owner")
	}
	defer func() {
		if user("IsWindow", a.hwnd) != 0 {
			user("DestroyWindow", a.hwnd)
		}
	}()
	const closeWindow = 0x10
	if a.installTray() || a.trayMessage(a.hwnd, closeWindow, 0, 0) {
		t.Fatal("without a tray icon, WM_CLOSE must reach DefWindowProc")
	}
	user("EnableWindow", a.hwnd, 0)
	if !a.trayMessage(a.hwnd, closeWindow, 0, 0) || !a.trayMessage(a.hwnd, desktopQuit, 0, 0) || user("IsWindow", a.hwnd) == 0 {
		t.Fatal("close or exit should not interrupt a modal dialog")
	}
	user("EnableWindow", a.hwnd, 1)
	a.menuOpen = true
	if !a.trayMessage(a.hwnd, desktopQuit, 0, 0) || user("IsWindow", a.hwnd) == 0 {
		t.Fatal("exit re-entered the popup menu")
	}
	a.menuOpen = false
	if !a.trayMessage(a.hwnd, desktopQuit, 0, 0) || user("IsWindow", a.hwnd) != 0 {
		t.Fatal("explicit exit should destroy the owner")
	}
}

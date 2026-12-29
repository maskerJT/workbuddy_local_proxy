package main

import (
	"testing"
	"unsafe"
)

func TestDrawNotificationLayout(t *testing.T) {
	// Windows amd64 and arm64 both use LLP64, with tail padding on NMHDR.
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("Only the 64-bit Windows packages use this layout")
	}
	var owner drawItem
	var custom customDraw
	if unsafe.Sizeof(owner) != 64 || unsafe.Offsetof(owner.hwnd) != 24 || unsafe.Offsetof(owner.bounds) != 40 {
		t.Fatal("DRAWITEMSTRUCT layout mismatch")
	}
	if unsafe.Sizeof(custom) != 80 || unsafe.Offsetof(custom.stage) != 24 ||
		unsafe.Offsetof(custom.dc) != 32 || unsafe.Offsetof(custom.state) != 64 {
		t.Fatal("NMCUSTOMDRAW layout mismatch")
	}
}

func TestButtonSymbols(t *testing.T) {
	for _, button := range desktopLayout.Buttons {
		if button.Symbol != "" && buttonSymbol(button.ID) == 0 {
			t.Errorf("missing Windows icon for %q", button.Symbol)
		}
	}
	for _, id := range []int{askID, onceID, alwaysID} {
		if buttonSymbol(id) != 0 {
			t.Errorf("unexpected icon in confirmation segment %d", id)
		}
	}
}

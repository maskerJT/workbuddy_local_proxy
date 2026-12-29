package main

import "unsafe"

// Keep the native HWND, caption, focus and click handling. Push buttons send
// WM_DRAWITEM. The three confirmation choices stay real radio buttons, using
// NM_CUSTOMDRAW only for their appearance so BM_GETCHECK remains meaningful.
type drawItem struct {
	kind, id, item, action, state uint32
	hwnd, dc                      uintptr
	bounds                        rect
	data                          uintptr
}

type notifyHeader struct {
	hwnd, id uintptr
	code     int32
}

type customDraw struct {
	header notifyHeader
	stage  uint32
	dc     uintptr
	bounds rect
	item   uintptr
	state  uint32
	param  uintptr
}

func (a *desktop) drawButton(lp uintptr) bool {
	if lp == 0 {
		return false
	}
	var item drawItem
	kernel("RtlMoveMemory", uintptr(unsafe.Pointer(&item)), lp, unsafe.Sizeof(item))
	if item.kind != 4 || item.hwnd == 0 || a.buttons[int(item.id)] != item.hwnd { // ODT_BUTTON
		return false
	}
	return a.paintButton(int(item.id), item.hwnd, item.dc, item.bounds, item.state)
}

func (a *desktop) drawSegment(wp, lp uintptr) bool {
	if lp == 0 || wp < askID || wp > alwaysID {
		return false
	}
	// Other WM_NOTIFY messages can be shorter than NMCUSTOMDRAW.
	var h notifyHeader
	kernel("RtlMoveMemory", uintptr(unsafe.Pointer(&h)), lp, unsafe.Sizeof(h))
	if h.code != -12 || h.id != wp || h.hwnd == 0 || h.hwnd != a.buttons[int(wp)] { // NM_CUSTOMDRAW
		return false
	}
	var item customDraw
	kernel("RtlMoveMemory", uintptr(unsafe.Pointer(&item)), lp, unsafe.Sizeof(item))
	if item.stage != 1 { // CDDS_PREPAINT
		return false
	}
	return a.paintButton(int(wp), h.hwnd, item.dc, item.bounds, item.state)
}

func (w *window) makeSymbolFont() uintptr {
	face := wide("Segoe MDL2 Assets")
	return gdi("CreateFontW", -w.px(14), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
}

// Translate the shared layout's symbols into Segoe MDL2 Assets glyphs.
var windowsSymbols = map[string]uint16{
	"arrow.up.right":              0xe8a7, // OpenInNewWindow
	"arrow.triangle.2.circlepath": 0xe72c, // Refresh
	"checkmark.circle":            0xe930, // Completed
	"key":                         0xe8d7, // Permissions
	"folder":                      0xe8b7, // Folder
	"network":                     0xe774, // Globe
	"doc.on.doc":                  0xe8c8, // Copy
}

func buttonSymbol(id int) uint16 {
	for _, button := range desktopLayout.Buttons {
		if button.ID == id {
			return windowsSymbols[button.Symbol]
		}
	}
	return 0
}

func inset(r rect, d int32) rect {
	return rect{r.left + d, r.top + d, r.right - d, r.bottom - d}
}

func (a *desktop) paintButton(id int, hwnd, dc uintptr, r rect, state uint32) bool {
	// ODS_* and CDIS_* use the same values for pressed, disabled and focused.
	const pressed, disabled, focus = 1, 4, 16
	if dc == 0 || r.left >= r.right || r.top >= r.bottom {
		return false
	}
	saved := gdi("SaveDC", dc)
	if saved == 0 {
		return false
	}
	defer gdi("RestoreDC", dc, saved)
	c := canvas{&a.window, dc}
	gdi("IntersectClipRect", dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom))
	gdi("SelectObject", dc, gdi("GetStockObject", 8))  // NULL_PEN
	gdi("SelectObject", dc, gdi("GetStockObject", 18)) // DC_BRUSH
	gdi("SetBkMode", dc, 1)
	paper := uintptr(white)
	if id == launchID || id == updateID || id == testID {
		paper = surface
	}
	gdi("SetDCBrushColor", dc, colorRef(paper))
	gdi("Rectangle", dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom))
	down := state&pressed != 0 && state&disabled == 0
	inkColor := uintptr(ink)
	if id >= askID && id <= alwaysID {
		// Only a confirmed choice receives the teal highlight. Pressing an
		// unselected segment or cancelling consent never changes the selection.
		selected := int(a.view.Choice) == id-askID
		c.segment(r, id, selected, down)
		if selected {
			inkColor = white
		}
	} else {
		back, edge := uintptr(white), uintptr(0xcddce0)
		if down {
			back = 0xe0eeed
		}
		switch id {
		case launchID:
			inkColor, back, edge = white, teal, teal
			if down {
				back = 0x05564e
			}
		case openaiPromptID, geminiPromptID:
			inkColor, edge = teal, back
		}
		c.roundButton(r, edge)
		c.roundButton(inset(r, 1), back)
	}
	if state&disabled != 0 {
		inkColor = 0x78929a
	}
	gdi("SetTextColor", dc, colorRef(inkColor))
	c.buttonCaption(r, id, hwnd)
	if state&focus != 0 && user("SendMessageW", hwnd, 0x129, 0, 0)&1 == 0 { // WM_QUERYUISTATE, UISF_HIDEFOCUS
		f := inset(r, int32(a.px(4)))
		user("DrawFocusRect", dc, uintptr(unsafe.Pointer(&f)))
	}
	return true
}

// Child bounds already use physical pixels. Keeping the original bounds
// avoids seams from scaling each segment independently at fractional DPI.
func (c canvas) roundButton(r rect, rgb uintptr) {
	diameter := c.px(18)
	gdi("SetDCBrushColor", c.dc, colorRef(rgb))
	gdi("RoundRect", c.dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), diameter, diameter)
}

func (c canvas) segment(r rect, id int, selected, down bool) {
	// Extend the inner corners past the clipping region to form one track.
	track := r
	if id != askID {
		track.left -= int32(c.px(10))
	}
	if id != alwaysID {
		track.right += int32(c.px(10))
	}
	c.roundButton(track, 0xd9e3e6)
	back := uintptr(0xeff3f4)
	if down {
		back = 0xdfecea
	}
	c.roundButton(inset(track, 1), back)
	if selected {
		active := uintptr(teal)
		if down {
			active = 0x05564e
		}
		c.roundButton(inset(r, int32(c.px(2))), active)
	} else if id != askID {
		gdi("SetDCBrushColor", c.dc, colorRef(0xd0dcdf))
		gdi("Rectangle", c.dc, uintptr(r.left), uintptr(r.top)+c.px(8), uintptr(r.left+1), uintptr(r.bottom)-c.px(8))
	}
}

func (c canvas) buttonCaption(r rect, id int, hwnd uintptr) {
	const flags = 0x8825 // DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS | DT_NOPREFIX
	var title [128]uint16
	ptr := &title[0]
	n := user("GetWindowTextW", hwnd, uintptr(unsafe.Pointer(ptr)), uintptr(len(title)))
	if n == 0 {
		return
	}
	gdi("SelectObject", c.dc, c.fonts[0])
	var size struct{ width, height int32 }
	space := int32(c.px(21))
	glyph := buttonSymbol(id)
	if glyph != 0 && c.symbolFont != 0 &&
		gdi("GetTextExtentPoint32W", c.dc, uintptr(unsafe.Pointer(ptr)), n, uintptr(unsafe.Pointer(&size))) != 0 &&
		size.width+space+int32(c.px(6)) <= r.right-r.left {
		gdi("SelectObject", c.dc, c.symbolFont)
		var index uint16
		// Some Server installations omit the icon font. Keep the label centered if the glyph is missing.
		if gdi("GetGlyphIndicesW", c.dc, uintptr(unsafe.Pointer(&glyph)), 1, uintptr(unsafe.Pointer(&index)), 1) == 1 && index != 0xffff && index != 0 {
			icon := r
			icon.left += (r.right - r.left - size.width - space) / 2
			icon.right = icon.left + int32(c.px(16))
			user("DrawTextW", c.dc, uintptr(unsafe.Pointer(&glyph)), 1, uintptr(unsafe.Pointer(&icon)), flags)
			r.left += space
		}
		gdi("SelectObject", c.dc, c.fonts[0])
	}
	user("DrawTextW", c.dc, uintptr(unsafe.Pointer(ptr)), n, uintptr(unsafe.Pointer(&r)), flags)
}

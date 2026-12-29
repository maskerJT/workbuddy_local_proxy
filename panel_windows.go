package main

import (
	"runtime"
	"unsafe"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/connector"
)

// Coordinates below are logical pixels at 96 DPI. Render one frame offscreen;
// real button controls retain native keyboard focus and high-contrast styles.
type canvas struct {
	*window
	dc uintptr
}

const (
	ink     = 0x172f3d
	muted   = 0x4b6371
	teal    = 0x086d63
	surface = 0xf2f6f7
	white   = 0xffffff
)

func colorRef(rgb uintptr) uintptr { return rgb>>16 | rgb&0xff00 | (rgb&255)<<16 }
func (c canvas) box(x, y, w, h, r int, color uintptr) {
	old := gdi("SelectObject", c.dc, gdi("GetStockObject", 18)) // DC_BRUSH
	gdi("SetDCBrushColor", c.dc, colorRef(color))
	gdi("RoundRect", c.dc, c.px(x), c.px(y), c.px(x+w), c.px(y+h), c.px(r*2), c.px(r*2))
	gdi("SelectObject", c.dc, old)
}
func (c canvas) text(x, y, w, h, style int, color uintptr, text string) {
	bounds := rect{int32(c.px(x)), int32(c.px(y)), int32(c.px(x + w)), int32(c.px(y + h))}
	ptr := wide(text)
	gdi("SelectObject", c.dc, c.fonts[style])
	gdi("SetTextColor", c.dc, colorRef(color))
	// DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS | DT_NOPREFIX
	user("DrawTextW", c.dc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&bounds)), 0x8824)
	runtime.KeepAlive(ptr)
}
func (c canvas) pill(y int, s string, ok bool) {
	bg, fg := uintptr(0xffefd6), uintptr(0x85520f)
	if ok {
		bg, fg = 0xe0f5ef, teal
	}
	c.box(480, y, 113, 28, 14, bg)
	c.box(493, y+10, 8, 8, 4, fg)
	c.text(508, y, 82, 28, 0, fg, s)
}

func (a *desktop) paint(hwnd uintptr) {
	var ps struct {
		dc              uintptr
		erase           int32
		area            rect
		restore, update int32
		reserved        [32]byte
	}
	dc := user("BeginPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user("EndPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
	w, h := a.px(clientW), a.px(clientH)
	c := canvas{&a.window, gdi("CreateCompatibleDC", dc)}
	bitmap := gdi("CreateCompatibleBitmap", dc, w, h)
	original := gdi("SelectObject", c.dc, bitmap)
	gdi("SetBkMode", c.dc, 1)
	gdi("SelectObject", c.dc, gdi("GetStockObject", 8)) // NULL_PEN
	c.box(0, 0, clientW+1, clientH+1, 0, surface)
	user("DrawIconEx", c.dc, c.px(27), c.px(21), a.icon, c.px(44), c.px(44), 0, 0, 3)
	c.text(84, 14, 228, 32, 3, ink, appTitle)
	c.text(85, 46, 227, 22, 0, muted, "本地工作台     /     "+buildinfo.Version)
	chatLabel, chatNote := a.chatInfo()
	c.box(25, 84, 596, 181, 16, white)
	c.text(52, 101, 380, 28, 2, ink, "GPT 对话")
	if fixed := a.proxy.ModelOverride(); fixed != "" {
		c.text(154, 101, 310, 28, 0, teal, "已固定 · "+fixed)
	} else {
		c.text(154, 101, 310, 28, 0, muted, "跟随 WorkBuddy")
	}
	c.pill(101, chatLabel, a.running && a.status.LastIssue == "")
	c.text(52, 132, 542, 22, 0, muted, chatNote)
	c.box(52, 163, 425, 34, 6, 0xf3f7f8)
	c.text(65, 163, 60, 34, 0, muted, "地址")
	c.text(127, 163, 342, 34, 1, ink, endpoint)
	c.box(52, 210, 293, 34, 6, 0xf3f7f8)
	c.text(65, 210, 58, 34, 0, muted, "模型")
	imageState, mode := a.imageInfo()
	c.box(25, 280, 596, 207, 16, white)
	c.text(52, 297, 110, 28, 2, ink, "生图 MCP")
	subtitle, color := a.profile.RelativePath(), uintptr(muted)
	switch a.probeNote {
	case probePassed:
		subtitle, color = a.probeNote, teal
	case probeFailed:
		subtitle, color = a.probeNote, 0x9b3718
	}
	c.text(174, 297, 300, 28, 0, color, subtitle)
	c.pill(297, imageState, a.connected || a.config == connector.Ready)
	c.text(52, 329, 540, 24, 0, muted, mode)
	c.text(52, 352, 540, 24, 0, teal, a.imageHint())
	c.text(52, 384, 104, 34, 0, ink, "生图确认")
	c.text(27, 505, 455, 40, 0, muted, a.notice)
	gdi("BitBlt", dc, 0, 0, w, h, c.dc, 0, 0, 0xcc0020)
	gdi("SelectObject", c.dc, original)
	gdi("DeleteObject", bitmap)
	gdi("DeleteDC", c.dc)
}

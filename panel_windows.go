package main

import (
	"runtime"
	"unsafe"
)

// Coordinates below are logical pixels at 96 DPI. Render one frame offscreen;
// real button controls retain native keyboard focus and high-contrast styles.
type canvas struct {
	*window
	dc uintptr
}

const (
	ink     = 0x152f3e
	muted   = 0x526a79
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
func (c canvas) label(f frame, style int, color uintptr, text string) {
	c.drawText(f, style, color, text, 0x8824) // single line, vertically centered, ellipsis, no accelerators
}

func (c canvas) drawText(f frame, style int, color uintptr, text string, flags uintptr) {
	bounds := rect{int32(c.px(f.X)), int32(c.px(f.Y)), int32(c.px(f.X + f.W)), int32(c.px(f.Y + f.H))}
	ptr := wide(text)
	gdi("SelectObject", c.dc, c.fonts[style])
	gdi("SetTextColor", c.dc, colorRef(color))
	user("DrawTextW", c.dc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&bounds)), flags)
	runtime.KeepAlive(ptr)
}

func (c canvas) fill(f frame, r int, color uintptr) {
	c.box(f.X, f.Y, f.W, f.H, r, color)
}
func (c canvas) pill(f frame, s string, ok bool) {
	bg, fg := uintptr(0xfff1da), uintptr(0x85520f)
	if ok {
		bg, fg = 0xdff5ee, teal
	}
	c.fill(f, 14, bg)
	c.drawText(f, 0, fg, "●  "+s, 0x8825)
}

func (c canvas) row(f frame, title, value string) {
	c.fill(f, 8, surface)
	c.label(frame{f.X + 14, f.Y, 62, f.H}, 0, muted, title)
	if value != "" {
		c.label(frame{f.X + 81, f.Y, f.W - 88, f.H}, 4, ink, value)
	}
}

func (a *desktop) drawPanel(c canvas) {
	l, d := desktopLayout, a.view
	c.box(0, 0, l.Window.W+1, l.Window.H+1, 0, surface)
	user("DrawIconEx", c.dc, c.px(l.Icon.X), c.px(l.Icon.Y), a.icon, c.px(l.Icon.W), c.px(l.Icon.H), 0, 0, 3)
	c.label(l.Title, 3, ink, appTitle)
	c.label(l.Version, 0, muted, "本地工作台    /    "+d.Version)
	c.fill(l.Chat, 17, white)
	c.label(l.ChatTitle, 2, ink, l.ChatText)
	c.pill(l.ChatBadge, d.Chat, d.Healthy)
	c.label(l.Summary, 1, muted, d.Summary)
	c.row(l.GPT, l.RowLabels[0], d.Address)
	c.row(l.Model, l.RowLabels[1], "")
	color := uintptr(muted)
	if d.ModelFixed {
		color = teal
	}
	c.drawText(l.ModelHint, 5, color, d.ModelHint, 0x8826) // right aligned
	c.row(l.Gemini, l.RowLabels[2], d.GeminiAddress)
	c.label(l.Protocol, 0, muted, l.ProtocolText)
	c.fill(l.Images, 17, white)
	c.label(l.ImageTitle, 2, ink, l.ImageText)
	c.pill(l.ImageBadge, d.MCP, d.Ready)
	c.label(l.Mode, 1, muted, d.Mode)
	color = teal
	if a.probeFailed {
		color = 0x9b3718
	}
	c.label(l.Tip, 1, color, d.Tip)
	c.label(l.Consent, 1, ink, l.ConsentText)
	// Measure with the same font and wrapping as the visible two-line footer.
	r := rect{right: int32(c.px(l.Notice.W))}
	ptr := wide(d.Notice)
	gdi("SelectObject", c.dc, c.fonts[0])
	user("DrawTextW", c.dc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0xc10)
	runtime.KeepAlive(ptr)
	note := l.Notice
	if r.bottom > 0 {
		note.Y += max(0, (note.H-int(r.bottom)*96/int(c.dpi))/2)
	}
	c.drawText(note, 0, muted, d.Notice, 0x8810)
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
	w, h := a.px(desktopLayout.Window.W), a.px(desktopLayout.Window.H)
	c := canvas{&a.window, gdi("CreateCompatibleDC", dc)}
	bitmap := gdi("CreateCompatibleBitmap", dc, w, h)
	original := gdi("SelectObject", c.dc, bitmap)
	gdi("SetBkMode", c.dc, 1)
	gdi("SelectObject", c.dc, gdi("GetStockObject", 8)) // NULL_PEN
	a.drawPanel(c)
	gdi("BitBlt", dc, 0, 0, w, h, c.dc, 0, 0, 0xcc0020)
	gdi("SelectObject", c.dc, original)
	gdi("DeleteObject", bitmap)
	gdi("DeleteDC", c.dc)
}

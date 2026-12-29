package main

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	openAICombo = 201
	googleCombo = 202
)

// Use a standard DLGTEMPLATE. The dialog manager scales dialog units with
// the font, owns the modal loop and handles Tab, arrows, Enter and Escape.
func sourceDialogTemplate(o sourceOptions) []uint16 {
	// WS_POPUP | WS_CAPTION | WS_SYSMENU | DS_CENTER | DS_MODALFRAME | DS_SETFONT
	const style = 0x80c808c0
	data := []uint16{style & 0xffff, style >> 16, 0, 0, 0, 0, 0, 340, 178, 0, 0}
	valid := true
	text := func(s string) {
		w, err := windows.UTF16FromString(s)
		if err != nil {
			valid = false
		}
		data = append(data, w...)
	}
	text(o.Title)
	data = append(data, 9)
	text("Microsoft YaHei UI")
	control := func(class, id uint16, flags uint32, x, y, width, height uint16, label string) {
		if len(data)%2 != 0 { // DLGITEMTEMPLATE must start on a DWORD boundary.
			data = append(data, 0)
		}
		data[4]++
		flags |= 0x50000000 // WS_CHILD | WS_VISIBLE
		data = append(data, uint16(flags), uint16(flags>>16), 0, 0, x, y, width, height, id, 0xffff, class)
		text(label)
		data = append(data, 0) // No creation data.
	}
	const (
		static   = 0x82
		combo    = 0x85
		button   = 0x80
		noPrefix = 0x80 // SS_NOPREFIX
		tabStop  = 0x10000
		list     = tabStop | 0x200000 | 3 // WS_VSCROLL | CBS_DROPDOWNLIST
	)
	control(static, 0xffff, noPrefix, 12, 10, 316, 52, o.Detail)
	control(static, 0xffff, noPrefix, 12, 66, 316, 12, o.OpenAILabel)
	control(combo, openAICombo, list, 12, 80, 316, 94, "")
	control(static, 0xffff, noPrefix, 12, 104, 316, 12, o.GoogleLabel)
	control(combo, googleCombo, list, 12, 118, 316, 94, "")
	control(button, 1, tabStop, 178, 147, 72, 20, o.Save)
	control(button, 2, tabStop|1, 256, 147, 72, 20, o.Cancel) // Safe default
	if !valid {
		return nil
	}
	return data
}

func fillSourceCombo(dlg, id uintptr, choices []string, selected int) bool {
	h := user("GetDlgItem", dlg, id)
	if h == 0 || selected < 0 || selected >= len(choices) {
		return false
	}
	for i, s := range choices {
		name := wide(s)
		if name == nil || user("SendMessageW", h, 0x143, 0, uintptr(unsafe.Pointer(name))) != uintptr(i) { // CB_ADDSTRING
			return false
		}
		runtime.KeepAlive(name)
	}
	return user("SendMessageW", h, 0x14e, uintptr(selected), 0) == uintptr(selected) // CB_SETCURSEL
}

// UI thread only. Register one callback for the process; Windows callbacks
// cannot be freed. During the modal call we mutate only a local copy of the
// public labels and indices, never the user's settings.
var activeSources *sourceOptions
var sourceDialogProc = windows.NewCallback(func(dlg, msg, wp, lp uintptr) uintptr {
	o := activeSources
	if o == nil {
		return 0
	}
	switch msg {
	case 0x110: // WM_INITDIALOG
		if !fillSourceCombo(dlg, openAICombo, o.OpenAI, o.OpenAIIndex) ||
			!fillSourceCombo(dlg, googleCombo, o.Google, o.GoogleIndex) {
			user("EndDialog", dlg, 2)
		}
	case 0x111: // WM_COMMAND
		switch wp {
		case 1: // IDOK
			a := user("SendDlgItemMessageW", dlg, openAICombo, 0x147, 0, 0) // CB_GETCURSEL
			g := user("SendDlgItemMessageW", dlg, googleCombo, 0x147, 0, 0)
			if a < uintptr(len(o.OpenAI)) && g < uintptr(len(o.Google)) {
				o.OpenAIIndex, o.GoogleIndex = int(a), int(g)
				user("EndDialog", dlg, 1)
			}
		case 2: // IDCANCEL
			user("EndDialog", dlg, 2)
		default:
			return 0
		}
	case 0x10: // WM_CLOSE
		user("EndDialog", dlg, 2)
	default:
		return 0
	}
	return 1
})

func (a *desktop) chooseSources(options sourceOptions) (openAIIndex, googleIndex int, ok bool) {
	template := sourceDialogTemplate(options)
	if len(template) == 0 || activeSources != nil {
		return 0, 0, false
	}
	activeSources = &options
	defer func() { activeSources = nil }()
	result := user("DialogBoxIndirectParamW", a.instance, uintptr(unsafe.Pointer(&template[0])), a.hwnd, sourceDialogProc, 0)
	runtime.KeepAlive(template)
	return options.OpenAIIndex, options.GoogleIndex, result == 1
}

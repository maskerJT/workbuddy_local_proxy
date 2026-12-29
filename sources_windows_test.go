package main

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestSourceDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	o := sourceOptions{
		Title: "生图密钥来源", Detail: "仅使用本地选择。",
		OpenAILabel: "OpenAI", GoogleLabel: "Google",
		OpenAI: []string{"对话", "测试一", "测试二"}, OpenAIIndex: 2,
		Google: []string{"对话", "测试三"}, GoogleIndex: 1,
		Save: "保存", Cancel: "取消",
	}
	template := sourceDialogTemplate(o)
	if len(template) == 0 {
		t.Fatal("missing template")
	}
	// Let Windows parse the real template in a hidden, modeless dialog.
	// No UI loop, no access to local profiles, and no saved preferences.
	activeSources = &o
	defer func() { activeSources = nil }()
	dlg := user("CreateDialogIndirectParamW", kernel("GetModuleHandleW", 0), uintptr(unsafe.Pointer(&template[0])), 0, sourceDialogProc, 0)
	runtime.KeepAlive(template)
	if dlg == 0 {
		t.Fatal("Windows rejected source picker")
	}
	defer user("DestroyWindow", dlg)
	for _, id := range []uintptr{1, 2, openAICombo, googleCombo} {
		if user("GetDlgItem", dlg, id) == 0 {
			t.Fatalf("missing control %d", id)
		}
	}
	for id, index := range map[uintptr]uintptr{openAICombo: 2, googleCombo: 1} {
		if user("SendDlgItemMessageW", dlg, id, 0x147, 0, 0) != index ||
			user("SendDlgItemMessageW", dlg, id, 0x146, 0, 0) != index+1 {
			t.Fatalf("incorrect selection or options on control %d", id)
		}
	}
	if fillSourceCombo(dlg, googleCombo, o.Google, -1) || fillSourceCombo(dlg, googleCombo, o.Google, len(o.Google)) {
		t.Fatal("accepted invalid selection")
	}
	o.Detail = "invalid\x00text"
	if sourceDialogTemplate(o) != nil {
		t.Fatal("embedded NUL would misalign later controls")
	}
}

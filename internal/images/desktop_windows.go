package images

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf16"
	"unsafe"
)

// Use the OS clipboard helper by absolute system path. Only a freshly
// generated, non-secret JSON snippet is passed via stdin, never the key.
func copyImageConfig(text string) bool {
	var dir [syscall.MAX_PATH + 1]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&dir[0])), uintptr(len(dir)))
	if n == 0 || n >= uintptr(len(dir)) {
		return false
	}
	cmd := exec.Command(filepath.Join(syscall.UTF16ToString(dir[:]), "clip.exe"))
	// Plain ASCII survives any active Windows console code page.
	var buf bytes.Buffer
	for _, ch := range text {
		if ch < 128 {
			buf.WriteByte(byte(ch))
			continue
		}
		for _, word := range utf16.Encode([]rune{ch}) {
			fmt.Fprintf(&buf, "\\u%04x", word)
		}
	}
	cmd.Stdin = &buf
	return cmd.Run() == nil
}

// Keep the paid action opt-in even if WorkBuddy was given broad tool permissions.
// The confirmation shows a bounded, single-line preview of untrusted model text.
func confirmImage(ctx context.Context, a imageArgs) bool {
	if ctx.Err() != nil {
		return false
	}
	preview := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || unicode.IsSpace(c) {
			return ' '
		}
		return c
	}, a.Prompt))
	if len(preview) > 220 {
		preview = append(preview[:220], '…')
	}
	caption, _ := syscall.UTF16PtrFromString("WorkBuddy Local Proxy · 确认 " + a.provider() + " 生图")
	message, _ := syscall.UTF16PtrFromString(fmt.Sprintf("是否向 %s 提交一次付费生图请求？\n\n%s · 1 张 PNG\n\n提示词预览\n「%s」\n\n将发送完整提示词，使用你的 %s API 额度。\n只有你发起了这次生图时才选择“是”。", a.provider(), a.details(), string(preview), a.provider()))
	// MB_YESNO | MB_ICONQUESTION | MB_DEFBUTTON2 | MB_SETFOREGROUND | MB_TOPMOST.
	result, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(caption)), 0x4|0x20|0x100|0x10000|0x40000)
	return result == 6 && ctx.Err() == nil
}

// Windows MoveFileW refuses to replace an existing destination. It also
// works on non-NTFS volumes without hard-link support.
func publishImage(temp, name string) error {
	return syscall.Rename(temp, name)
}

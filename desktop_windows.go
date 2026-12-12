package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

func prepareConsole() {
	// UTF-8 for Chinese output in the Windows console.
	syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleOutputCP").Call(65001)
}

func pauseOnError() {
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Println("按 Enter 关闭窗口。")
		_, _ = fmt.Scanln()
	}
}

func openPage(page string) {
	// Only a program-generated loopback URL is passed to the system browser.
	url, err := syscall.UTF16PtrFromString(page)
	if err != nil {
		return
	}
	shell := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	result, _, _ := shell.Call(0, 0, uintptr(unsafe.Pointer(url)), 0, 0, 1)
	if result <= 32 {
		fmt.Println("浏览器未打开，请手动访问", page)
	}
}

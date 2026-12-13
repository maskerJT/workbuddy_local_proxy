package images

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	createEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateEventW")
	openEvent   = syscall.NewLazyDLL("kernel32.dll").NewProc("OpenEventW")
)

// Both executable aliases in the same directory share a status indicator.
// Keep the installation path out of the session's kernel object namespace.
func imageEventName(port int) *uint16 {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	dir := strings.ToLower(filepath.Dir(exe))
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", dir, port)))
	name, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`Local\WorkBuddyLocalProxy.Images.%x`, hash))
	return name
}

// Each initialized stdio session holds its own handle. Windows removes the
// event when the last handle closes, even if the process exits abruptly.
func signalConnected(port int) func() {
	name := imageEventName(port)
	if name == nil {
		return nil
	}
	handle, _, _ := createEvent.Call(0, 1, 1, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return nil
	}
	return func() { _ = syscall.CloseHandle(syscall.Handle(handle)) }
}

// Connected is informational only. A local event cannot authenticate a client
// or prove that credentials, permissions or API quota are available.
func Connected(port int) bool {
	name := imageEventName(port)
	if name == nil {
		return false
	}
	handle, _, _ := openEvent.Call(syscall.SYNCHRONIZE, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return false
	}
	_ = syscall.CloseHandle(syscall.Handle(handle))
	return true
}

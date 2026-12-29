package images

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Both executable aliases in the same directory share a status indicator.
// Keep the installation path out of the session's kernel object namespace.
func imageEventName(port int, suffix string) *uint16 {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	dir := strings.ToLower(filepath.Dir(exe))
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", dir, port)))
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf(`Local\WorkBuddyLocalProxy.Images.%x%s`, hash, suffix))
	return name
}

// Handshakes remembers a completed handshake for this desktop run, including
// short sessions that start and finish between two UI timer ticks. The desktop
// owns this second event so it never keeps a live session handle open.
type Handshakes struct{ event windows.Handle }

func WatchHandshakes(port int) Handshakes {
	name := imageEventName(port, ".seen")
	if name == nil {
		return Handshakes{}
	}
	h, _ := windows.CreateEvent(nil, 1, 0, name)
	return Handshakes{h}
}

func (w Handshakes) Seen() bool {
	if w.event == 0 {
		return false
	}
	result, err := windows.WaitForSingleObject(w.event, 0)
	return err == nil && result == windows.WAIT_OBJECT_0
}

func (w Handshakes) Close() {
	if w.event != 0 {
		_ = windows.CloseHandle(w.event)
	}
}

// Each initialized stdio session holds its own handle. Windows removes the
// event when the last handle closes, even if the process exits abruptly.
func signalConnected(port int) func() {
	name := imageEventName(port, "")
	if name == nil {
		return nil
	}
	h, _ := windows.CreateEvent(nil, 1, 1, name)
	if h == 0 {
		return nil
	}
	if seen, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, imageEventName(port, ".seen")); err == nil {
		_ = windows.SetEvent(seen)
		_ = windows.CloseHandle(seen)
	}
	return func() { _ = windows.CloseHandle(h) }
}

// Connected is informational only. A local event cannot authenticate a client
// or prove that credentials, permissions or API quota are available.
func Connected(port int) bool {
	name := imageEventName(port, "")
	if name == nil {
		return false
	}
	h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}

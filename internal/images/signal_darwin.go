package images

import (
	"os"
	"syscall"
)

// The local executable is opened read-only. A shared advisory lock follows
// the lifetime of initialized stdio connectors, even across a GUI restart.
// This indicator is informational only, never used to authorize requests.
func signalConnected(port int) func() {
	if port != 0 {
		return nil
	}
	path, err := os.Executable()
	if err != nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		f.Close()
		return nil
	}
	return func() { f.Close() }
}

func Connected(port int) bool {
	if port != 0 {
		return false
	}
	path, err := os.Executable()
	if err != nil {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == syscall.EWOULDBLOCK
}

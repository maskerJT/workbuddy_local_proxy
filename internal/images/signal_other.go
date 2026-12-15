//go:build !windows && !darwin

package images

func signalConnected(port int) func() { return nil }

// Connected reports no Windows session signal on other platforms.
func Connected(port int) bool { return false }

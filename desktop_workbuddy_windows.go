package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// A second launch lets the desktop client activate an existing instance.
// Success means Windows started the executable, not that the UI is ready.
func openWorkBuddy() bool {
	const exe = "WorkBuddy.exe"
	for _, hive := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		if startWorkBuddy(registeredWorkBuddy(hive)) {
			return true
		}
	}
	for _, root := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		dir := os.Getenv(root)
		if !filepath.IsAbs(dir) {
			continue
		}
		if root == "LOCALAPPDATA" && startWorkBuddy(filepath.Join(dir, "Programs", "WorkBuddy", exe)) {
			return true
		}
		if startWorkBuddy(filepath.Join(dir, "WorkBuddy", exe)) {
			return true
		}
	}
	return false
}

// Read only the default value of this exact App Paths registration.
func registeredWorkBuddy(hive syscall.Handle) string {
	path, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\App Paths\WorkBuddy.exe`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(hive, path, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	var raw [32768]uint16
	var kind uint32
	size := uint32(len(raw) * 2)
	if syscall.RegQueryValueEx(key, nil, nil, &kind, (*byte)(unsafe.Pointer(&raw[0])), &size) != nil ||
		(kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ) || size%2 != 0 || size > uint32(len(raw)*2) {
		return ""
	}
	data := raw[:size/2]
	for i, unit := range data {
		if unit == 0 && i != len(data)-1 {
			return ""
		}
	}
	return syscall.UTF16ToString(data)
}

// Only accept a single local drive path, never a command line, URL or UNC path.
func workBuddyPath(value string) string {
	path := strings.TrimSpace(value)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 ||
		!strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", rune(path[0])) ||
		strings.ContainsAny(path[2:], "\x00\r\n\"<>:|?*%") || filepath.Clean(path) != path ||
		!strings.EqualFold(filepath.Base(path), "WorkBuddy.exe") {
		return ""
	}
	return path
}

func startWorkBuddy(value string) bool {
	path := workBuddyPath(value)
	if path == "" {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	if cmd.Start() != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}

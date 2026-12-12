package main

import (
	"encoding/binary"
	"syscall"
)

// Read only the current user's manual proxy settings, on explicit opt-in.
func systemProxyPort() int {
	path, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return 0
	}
	defer syscall.RegCloseKey(key)
	value := func(name string, kind uint32) []byte {
		n, _ := syscall.UTF16PtrFromString(name)
		var b [4096]byte
		var typ uint32
		size := uint32(len(b))
		if syscall.RegQueryValueEx(key, n, nil, &typ, &b[0], &size) != nil || typ != kind || size > uint32(len(b)) {
			return nil
		}
		return b[:size]
	}
	enabled := value("ProxyEnable", syscall.REG_DWORD)
	if len(enabled) != 4 || binary.LittleEndian.Uint32(enabled) != 1 {
		return 0
	}
	raw := value("ProxyServer", syscall.REG_SZ)
	if len(raw) == 0 || len(raw)%2 != 0 {
		return 0
	}
	words := make([]uint16, len(raw)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	return localHTTPPort(syscall.UTF16ToString(words))
}

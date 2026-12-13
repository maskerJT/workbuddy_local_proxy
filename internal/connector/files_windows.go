package connector

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	replaceFile   = syscall.NewLazyDLL("kernel32.dll").NewProc("ReplaceFileW")
	parseSecurity = syscall.NewLazyDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

func linked(info os.FileInfo) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func singleLink(f *os.File, _ os.FileInfo) bool {
	var info syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info) == nil &&
		info.NumberOfLinks == 1 && info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

// os.OpenFile ignores Unix permissions on Windows. Stage potentially private
// data with an owner-only ACL, including when the directory grants more access.
func createTemp(root *os.Root, tmp string, _ os.FileInfo) (*os.File, error) {
	path := filepath.Join(root.Name(), tmp)
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sddl, _ := syscall.UTF16PtrFromString("D:P(A;;FA;;;OW)")
	var sa syscall.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	ok, _, err := parseSecurity.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&sa.SecurityDescriptor)), 0)
	if ok == 0 {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(sa.SecurityDescriptor))
	h, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, &sa, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

func install(root *os.Root, tmp string, replace bool) bool {
	src, e1 := syscall.UTF16PtrFromString(filepath.Join(root.Name(), tmp))
	dst, e2 := syscall.UTF16PtrFromString(filepath.Join(root.Name(), file))
	if e1 != nil || e2 != nil {
		return false
	}
	if !replace {
		return syscall.MoveFile(src, dst) == nil
	}
	// ReplaceFileW carries over the original DACL. Never ignore ACL merge
	// failures or fall back to truncating the existing configuration.
	ok, _, _ := replaceFile.Call(uintptr(unsafe.Pointer(dst)), uintptr(unsafe.Pointer(src)), 0, 0, 0, 0)
	return ok != 0
}

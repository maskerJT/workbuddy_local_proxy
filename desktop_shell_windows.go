package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Check the conventional shortcuts only, including redirected local desktops.
// Never search a drive, invoke a shortcut, or inherit its arguments.
func workBuddyShortcuts(name string) []string {
	var paths []string
	for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_PublicDesktop, windows.FOLDERID_Programs, windows.FOLDERID_CommonPrograms} {
		dir, err := windows.KnownFolderPath(folder, windows.KF_FLAG_DONT_VERIFY)
		if err != nil || !localWorkBuddyDrive(dir) {
			continue
		}
		dirs := []string{dir}
		if folder == windows.FOLDERID_Programs || folder == windows.FOLDERID_CommonPrograms {
			dirs = append(dirs, filepath.Join(dir, name))
		}
		for _, parent := range dirs {
			if path := shortcutTarget(filepath.Join(parent, name+".lnk")); path != "" {
				paths = append(paths, path)
			}
		}
	}
	return paths
}

// IShellLinkW and IPersistFile share the IUnknown prefix. Only use
// IPersistFile.Load and IShellLinkW.GetPath(SLGP_RAWPATH), never Resolve.
type shellInterface struct{ vtable *[21]uintptr }

func (s *shellInterface) release() {
	syscall.SyscallN(s.vtable[2], uintptr(unsafe.Pointer(s)))
}

func withShellLink(use func(link, file *shellInterface)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) { // S_FALSE is success
		return
	}
	defer windows.CoUninitialize()
	class, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")  // CLSID_ShellLink
	linkID, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}") // IID_IShellLinkW
	fileID, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}") // IID_IPersistFile
	var link, file *shellInterface
	create := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&linkID)), uintptr(unsafe.Pointer(&link)))
	if hr != 0 || link == nil {
		return
	}
	defer link.release()
	hr, _, _ = syscall.SyscallN(link.vtable[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&fileID)), uintptr(unsafe.Pointer(&file)))
	if hr != 0 || file == nil {
		return
	}
	defer file.release()
	use(link, file)
}

func shortcutTarget(path string) string {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	var result string
	withShellLink(func(link, file *shellInterface) {
		hr, _, _ := syscall.SyscallN(file.vtable[5], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(wide(path))), 0)
		if hr != 0 {
			return
		}
		var buf [32768]uint16
		hr, _, _ = syscall.SyscallN(link.vtable[3], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 4)
		if hr == 0 {
			result = windows.UTF16ToString(buf[:])
		}
	})
	return result
}

// OPENFILENAMEW. The dialog may browse folders but cannot change our working directory.
type openFileName struct {
	size                           uint32
	owner, instance                uintptr
	filter, custom                 *uint16
	maxCustom, filterIndex         uint32
	file                           *uint16
	maxFile                        uint32
	fileTitle                      *uint16
	maxTitle                       uint32
	initial, title                 *uint16
	flags                          uint32
	offset, extension              uint16
	defaultExtension               *uint16
	data, hook, template, reserved uintptr
	reserved32, flagsEx            uint32
}

func chooseWorkBuddy(owner uintptr) string {
	var buf [32768]uint16
	filter := utf16.Encode([]rune("WorkBuddy\x00WorkBuddy.exe;WorkBuddy AI.exe\x00\x00"))
	dialog := openFileName{
		owner: owner, filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)),
		title: wide("选择已安装的 WorkBuddy.exe 或 WorkBuddy AI.exe"),
		// EXPLORER | FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR | HIDEREADONLY
		flags: 0x80000 | 0x1000 | 0x800 | 0x8 | 0x4,
	}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	ok, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&dialog)))
	runtime.KeepAlive(dialog)
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

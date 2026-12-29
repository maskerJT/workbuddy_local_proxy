package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const workBuddySettings = `Software\WorkBuddyLocalProxy`

// Start-up is noninteractive. Only an explicit button click may open a picker.
func launchWorkBuddy(preferAI bool, owner uintptr, interactive bool) string {
	names := [2]string{"WorkBuddy", "WorkBuddy AI"}
	if preferAI {
		names[0], names[1] = names[1], names[0]
	}
	var running workBuddyWindows
	_ = windows.EnumWindows(findWorkBuddyWindow, unsafe.Pointer(&running))
	search := workBuddySearch{savedWorkBuddy(workBuddySettings), registeredWorkBuddy, os.Getenv, workBuddyShortcuts, startWorkBuddy}
	for _, name := range names {
		hwnd := running.standard
		if name == "WorkBuddy AI" {
			hwnd = running.ai
		}
		if hwnd != 0 {
			if user("IsIconic", hwnd) != 0 {
				user("ShowWindowAsync", hwnd, 9) // SW_RESTORE
			}
			if user("SetForegroundWindow", hwnd) == 0 && interactive {
				return name + " 已在运行，请点击任务栏图标。"
			}
		} else if !search.launch(name) {
			continue
		}
		if interactive {
			return "已请求打开 " + name + "。"
		}
		return ""
	}
	if !interactive {
		return "未找到客户端，点击「打开 WorkBuddy」选择程序。"
	}
	file := chooseWorkBuddy(owner)
	if file == "" {
		return "未选择 WorkBuddy 程序。"
	}
	for _, name := range names {
		if path := workBuddyPath(file, name+".exe"); path != "" {
			if !startWorkBuddy(path) {
				return "无法启动所选程序，请检查路径和文件权限。"
			}
			if !rememberWorkBuddy(workBuddySettings, path) {
				return "已请求打开客户端，但未能保存路径。"
			}
			return "已记住 " + name + " 路径。"
		}
	}
	return "请选择本机的 WorkBuddy.exe 或 WorkBuddy AI.exe。"
}

type workBuddySearch struct {
	saved      string
	registered func(syscall.Handle, string) string
	getenv     func(string) string
	shortcuts  func(string) []string
	start      func(string) bool
}

func (s workBuddySearch) launch(name string) bool {
	exe := name + ".exe"
	launch := func(value string) bool {
		path := workBuddyPath(value, exe)
		return path != "" && s.start(path)
	}
	if launch(s.saved) {
		return true
	}
	for _, hive := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		if launch(s.registered(hive, exe)) {
			return true
		}
	}
	for _, root := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		dir := s.getenv(root)
		if !filepath.IsAbs(dir) {
			continue
		}
		if root == "LOCALAPPDATA" && launch(filepath.Join(dir, "Programs", name, exe)) {
			return true
		}
		if launch(filepath.Join(dir, name, exe)) {
			return true
		}
	}
	for _, path := range s.shortcuts(name) {
		if launch(path) {
			return true
		}
	}
	return false
}

func savedWorkBuddy(settings string) string {
	key, err := registry.OpenKey(registry.CURRENT_USER, settings, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	path, kind, err := key.GetStringValue("ClientPath")
	if err != nil || kind != registry.SZ {
		return ""
	}
	return path
}

func rememberWorkBuddy(settings, path string) bool {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, settings, registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	return key.SetStringValue("ClientPath", path) == nil
}

// A window title alone is not evidence that its owner is WorkBuddy.
type workBuddyWindows struct{ standard, ai uintptr }

var findWorkBuddyWindow = windows.NewCallback(func(hwnd uintptr, found *workBuddyWindows) uintptr {
	if user("IsWindowVisible", hwnd) == 0 || user("GetWindow", hwnd, 4) != 0 || user("GetWindowTextLengthW", hwnd) == 0 {
		return 1
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil {
		return 1
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 1
	}
	defer windows.CloseHandle(proc)
	var buf [1024]uint16
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) == nil {
		path := windows.UTF16ToString(buf[:n])
		if found.standard == 0 && workBuddyPath(path, "WorkBuddy.exe") != "" {
			found.standard = hwnd
		}
		if found.ai == 0 && workBuddyPath(path, "WorkBuddy AI.exe") != "" {
			found.ai = hwnd
		}
	}
	return 1
})

// Read only the default value of this exact App Paths registration.
func registeredWorkBuddy(hive syscall.Handle, exe string) string {
	path, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\App Paths\` + exe)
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
func workBuddyPath(value, exe string) string {
	if exe != "WorkBuddy.exe" && exe != "WorkBuddy AI.exe" {
		return ""
	}
	path := strings.TrimSpace(value)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 ||
		!strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", rune(path[0])) ||
		strings.ContainsAny(path[2:], "\x00\r\n\"<>:|?*%") || filepath.Clean(path) != path ||
		!strings.EqualFold(filepath.Base(path), exe) {
		return ""
	}
	return path
}

func localWorkBuddyDrive(path string) bool {
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || !filepath.IsAbs(path) {
		return false
	}
	drive := windows.GetDriveType(wide(volume + `\`))
	return drive == windows.DRIVE_FIXED || drive == windows.DRIVE_REMOVABLE
}

func startWorkBuddy(path string) bool {
	if !localWorkBuddyDrive(path) {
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

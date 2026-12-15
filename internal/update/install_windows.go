package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

var (
	ErrCheck    = errors.New("new executable failed offline checks")
	ErrReplace  = errors.New("could not replace running desktop app")
	ErrRollback = errors.New("old executable retained in backup")
)

// Prepared is private to the desktop process. The HTTP/MCP interfaces cannot
// supply a path or install a file. Never extract an archive or run a script.
type Prepared struct {
	target, temp, digest string
	original             os.FileInfo
}

func (p *Prepared) Discard() {
	if p.temp != "" {
		_ = os.Remove(p.temp)
		p.temp = ""
	}
}

// Keep the managed installer's bin directory free of extra files, even if an
// old stdio subprocess still has the previous executable mapped.
func stageDir(target string) string {
	dir := filepath.Dir(target)
	if filepath.Base(dir) == "bin" && filepath.Base(filepath.Dir(dir)) == "WorkBuddyLocalProxy" {
		return filepath.Dir(dir)
	}
	return dir
}

func (r *Release) Prepare(ctx context.Context) (*Prepared, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, ErrWrite
	}
	return r.prepare(ctx, exe, r.Download)
}

func (r *Release) prepare(ctx context.Context, target string, download func(context.Context, io.Writer) error) (*Prepared, error) {
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(target) {
		return nil, ErrWrite
	}
	// Windows path-based Stat may resolve the file ID lazily. Snapshot it
	// from an actual handle before another installer can replace the path.
	current, err := os.Open(target)
	if err != nil {
		return nil, ErrWrite
	}
	info, err = current.Stat()
	current.Close()
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrWrite
	}
	f, err := os.CreateTemp(stageDir(target), ".wbproxy-*.exe")
	if err != nil {
		return nil, ErrWrite
	}
	p := &Prepared{target: target, temp: f.Name(), digest: r.SHA256, original: info}
	err = download(ctx, f)
	if err == nil && f.Sync() != nil {
		err = ErrWrite
	}
	if f.Close() != nil && err == nil {
		err = ErrWrite
	}
	if err == nil {
		err = p.preflight(ctx, r.Version)
	}
	if err != nil {
		p.Discard()
		return nil, err
	}
	return p, nil
}

// Pin the checked file against writes and renames until CreateProcess has
// opened it. Recheck the bytes after staging and again at the final path.
func verified(path, digest string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrIntegrity
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrIntegrity
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, ErrWrite
	}
	f := os.NewFile(uintptr(h), path)
	if actual, err := f.Stat(); err == nil && os.SameFile(info, actual) && fileDigest(f) == digest && digest != "" {
		return f, nil
	}
	f.Close()
	return nil, ErrIntegrity
}

func fileDigest(f *os.File) string {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxBinary+1))
	if err != nil || n == 0 || n > maxBinary {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (p *Prepared) preflight(ctx context.Context, version string) error {
	f, err := verified(p.temp, p.digest)
	if err != nil {
		return err
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for _, arg := range []string{"-version", "-check"} {
		cmd := exec.CommandContext(ctx, p.temp, arg)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.Output()
		if err != nil || (arg == "-version" && strings.TrimSpace(string(out)) != "WorkBuddy Local Proxy "+version) {
			return ErrCheck
		}
	}
	return nil
}

// MoveFile, unlike os.Rename on Windows, will never replace another file.
func move(from, to string) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(a, b)
}

func backupPath(exe, hash string) string {
	return filepath.Join(stageDir(exe), "."+filepath.Base(exe)+"."+hash+".previous")
}

// Start replaces only this GUI executable. The child waits for this process
// to exit before taking the port. The caller exits only on success.
func (p *Prepared) Start() error {
	return p.replace(func(exe, hash string) error {
		cmd := exec.Command(exe, "--after-update", strconv.Itoa(os.Getpid()), hash)
		cmd.Dir = filepath.Dir(exe)
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
		return nil
	})
}

func (p *Prepared) replace(start func(string, string) error) error {
	defer p.Discard()
	f, err := os.Open(p.target)
	if err != nil {
		return ErrReplace
	}
	info, err := f.Stat()
	hash := fileDigest(f)
	f.Close()
	if err != nil || !os.SameFile(info, p.original) || hash == "" {
		return ErrReplace
	}
	backup := backupPath(p.target, hash)
	if move(p.target, backup) != nil {
		return ErrReplace
	}
	restore := func() error {
		if move(backup, p.target) != nil {
			return fmt.Errorf("%w\n%s", ErrRollback, backup)
		}
		return ErrReplace
	}
	if move(p.temp, p.target) != nil {
		return restore()
	}
	pin, err := verified(p.target, p.digest)
	if err == nil {
		err = start(p.target, hash)
		pin.Close()
		if err == nil {
			p.temp = ""
			return nil
		}
	}
	if move(p.target, p.temp) != nil {
		return fmt.Errorf("%w\n%s", ErrRollback, backup)
	}
	return restore()
}

// WaitForParent lets the old GUI release its window, pipe and HTTP port.
func WaitForParent(pid string) bool {
	parent, err := strconv.Atoi(pid)
	if err != nil || parent <= 0 || parent != os.Getppid() {
		return false
	}
	if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(parent)); err == nil {
		result, err := windows.WaitForSingleObject(h, 15000)
		windows.CloseHandle(h)
		if err != nil || result != windows.WAIT_OBJECT_0 {
			return false
		}
	}
	return true
}

// Finish uses no caller-provided paths. Only the exact previous binary, at
// the expected sibling path and with matching contents, can be cleaned up.
// The new process calls this after its listeners and window are ready.
func Finish(hash string) {
	if len(hash) != 64 {
		return
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return
	}
	if exe, err := os.Executable(); err == nil {
		cleanup(backupPath(exe, hash), hash)
	}
}

func cleanup(path, hash string) {
	if f, err := verified(path, hash); err == nil {
		f.Close()
		_ = os.Remove(path)
	}
}

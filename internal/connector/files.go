package connector

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const (
	file    = "mcp.json"
	maxSize = 4 << 20
)

// Inspect reads without creating files or directories.
func (p Profile) Inspect(home, executable string, proxyPort int) State {
	return p.check(home, executable, proxyPort, false)
}

// Register adds a missing connector only. Re-running it never replaces an
// existing connector, even one that is disabled or points to an older path.
func (p Profile) Register(home, executable string, proxyPort int) State {
	return p.check(home, executable, proxyPort, true)
}

func (p Profile) check(home, executable string, port int, register bool) State {
	dir := p.directory()
	if dir == "" || !filepath.IsAbs(home) || filepath.Clean(home) != home || !filepath.IsAbs(executable) || !utf8.ValidString(executable) ||
		port < 0 || port > 65535 || filepath.Clean(executable) != executable {
		return Unavailable
	}
	exe, err := os.Lstat(executable)
	if err != nil || !exe.Mode().IsRegular() || linked(exe) {
		return Unavailable
	}
	base, err := os.Lstat(home)
	if err != nil || !base.IsDir() || linked(base) {
		return Unavailable
	}
	user, err := os.OpenRoot(home)
	if err != nil {
		return Unavailable
	}
	defer user.Close()
	info, err := user.Lstat(dir)
	if os.IsNotExist(err) {
		if !register {
			return Missing
		}
		if err := user.Mkdir(dir, 0700); err != nil {
			return Unavailable
		}
		info, err = user.Lstat(dir)
	}
	if err != nil || !info.IsDir() || linked(info) {
		return Unavailable
	}
	root, err := user.OpenRoot(dir)
	if err != nil {
		return Unavailable
	}
	defer root.Close()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return Unavailable
	}
	data, original, ok := read(root)
	if !ok {
		return Unavailable
	}
	state, updated := plan(data, desired(executable, port))
	if !register || state != Missing {
		return state
	}
	if len(updated) > maxSize || !publish(root, data, original, updated) {
		return Unavailable
	}
	return Ready
}

func read(root *os.Root) ([]byte, os.FileInfo, bool) {
	info, err := root.Lstat(file)
	if os.IsNotExist(err) {
		return []byte("{}\n"), nil, true
	}
	if err != nil || linked(info) || !info.Mode().IsRegular() || info.Size() > maxSize {
		return nil, nil, false
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !singleLink(f, opened) {
		return nil, nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	return data, opened, err == nil && len(data) <= maxSize
}

func publish(root *os.Root, before []byte, original os.FileInfo, updated []byte) bool {
	// Exclusive creation serializes concurrent registrations. A stale file
	// after a crash causes a safe failure instead of being overwritten.
	const tmp = ".wbproxy-mcp.tmp"
	f, err := createTemp(root, tmp, original)
	if err != nil {
		return false
	}
	defer root.Remove(tmp)
	if _, err = f.Write(updated); err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		return false
	}
	// Recheck the file identity and contents immediately before replacement.
	// New files are always installed with a no-overwrite operation.
	if original != nil {
		now, current, ok := read(root)
		if !ok || current == nil || !os.SameFile(original, current) ||
			original.Mode() != current.Mode() || !bytes.Equal(before, now) {
			return false
		}
	}
	return install(root, tmp, original != nil)
}

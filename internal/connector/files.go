package connector

import (
	"bytes"
	"encoding/json"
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
	root, err := p.openDirectory(home, register)
	if os.IsNotExist(err) && !register {
		return Missing
	}
	if err != nil {
		return Unavailable
	}
	defer root.Close()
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

// Only a specific WorkBuddy profile under the user's home is a valid source.
func (p Profile) openDirectory(home string, create bool) (*os.Root, error) {
	dir := p.directory()
	if dir == "" || !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return nil, os.ErrInvalid
	}
	base, err := os.Lstat(home)
	if err != nil || !base.IsDir() || linked(base) {
		return nil, os.ErrPermission
	}
	user, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer user.Close()
	if opened, err := user.Stat("."); err != nil || !os.SameFile(base, opened) {
		return nil, os.ErrPermission
	}
	info, err := user.Lstat(dir)
	if os.IsNotExist(err) && create {
		if err := user.Mkdir(dir, 0700); err != nil {
			return nil, err
		}
		info, err = user.Lstat(dir)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || linked(info) {
		return nil, os.ErrPermission
	}
	root, err := user.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, os.ErrPermission
	}
	return root, nil
}

// VisitModels reads only the selected profile, never arbitrary paths or project
// files. The caller must not retain the records or expose them to the UI.
func (p Profile) VisitModels(home string, visit func(id, name, address, key string)) error {
	root, err := p.openDirectory(home, false)
	if err != nil {
		return os.ErrInvalid
	}
	defer root.Close()
	data, info, ok := readRegular(root, "models.json")
	defer clear(data)
	if !ok || info == nil {
		return os.ErrInvalid
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) || !json.Valid(data) || !unique(json.NewDecoder(bytes.NewReader(data)), 0) {
		return os.ErrInvalid
	}
	rows := json.NewDecoder(bytes.NewReader(data))
	if first, _ := rows.Token(); first != json.Delim('[') {
		return os.ErrInvalid
	}
	for i := 0; rows.More(); i++ {
		var fields map[string]any
		if i >= 1024 || rows.Decode(&fields) != nil {
			return os.ErrInvalid
		}
		id, _ := fields["id"].(string)
		name, _ := fields["name"].(string)
		address, _ := fields["url"].(string)
		key, _ := fields["apiKey"].(string)
		if id != "" && len(id) <= 256 && name != "" && address != "" && key != "" {
			visit(id, name, address, key)
		}
	}
	return nil
}

func read(root *os.Root) ([]byte, os.FileInfo, bool) {
	data, info, ok := readRegular(root, file)
	if ok && info == nil {
		return []byte("{}\n"), nil, true
	}
	return data, info, ok
}

func readRegular(root *os.Root, name string) ([]byte, os.FileInfo, bool) {
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil, true
	}
	if err != nil || linked(info) || !info.Mode().IsRegular() || info.Size() > maxSize {
		return nil, nil, false
	}
	f, err := root.Open(name)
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

package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/macho"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

var (
	ErrCheck    = errors.New("new app failed offline checks")
	ErrReplace  = errors.New("could not replace running app")
	ErrRollback = errors.New("old app retained in backup")
)

const (
	macBundle = "WorkBuddy Proxy.app"
	macBinary = "Contents/MacOS/WorkBuddyProxy"
	macID     = "local.maskerjt.WorkBuddyProxy"
)

// Fixed paths only. Never restore permissions, links, scripts or extended
// attributes supplied by an archive.
var macFiles = map[string]os.FileMode{
	"Contents/Info.plist":                   0644,
	macBinary:                               0755,
	"Contents/Resources/Proxy.icns":         0644,
	"Contents/Resources/source.tar.gz":      0644,
	"Contents/Resources/LICENSE":            0644,
	"Contents/_CodeSignature/CodeResources": 0644,
}

func macDir(name string) bool {
	switch name {
	case ".", "Contents", "Contents/MacOS", "Contents/Resources", "Contents/_CodeSignature":
		return true
	}
	return false
}

func unpackMac(data []byte, app string) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > len(macFiles)+5 {
		return ErrIntegrity
	}
	seen := map[string]bool{}
	left := uint64(maxBinary)
	for _, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, macBundle+"/")
		if !ok || seen[name] || f.Mode()&os.ModeSymlink != 0 {
			return ErrIntegrity
		}
		seen[name] = true
		if f.Mode().IsDir() {
			dir, slash := strings.CutSuffix(name, "/")
			if f.UncompressedSize64 != 0 || (name != "" && (!slash || dir == "." || !macDir(dir))) {
				return ErrIntegrity
			}
			continue
		}
		mode, ok := macFiles[name]
		if !ok || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > left || (name == macBinary && f.Mode()&0111 == 0) {
			return ErrIntegrity
		}
		left -= f.UncompressedSize64
		path := filepath.Join(app, name)
		if os.MkdirAll(filepath.Dir(path), 0755) != nil {
			return ErrWrite
		}
		r, err := f.Open()
		if err != nil {
			return ErrIntegrity
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			r.Close()
			return ErrWrite
		}
		n, err := io.Copy(stageWriter{dst}, io.LimitReader(r, int64(f.UncompressedSize64)+1))
		r.Close()
		if dst.Close() != nil || errors.Is(err, ErrWrite) {
			return ErrWrite
		}
		if err != nil || uint64(n) != f.UncompressedSize64 {
			return ErrIntegrity
		}
	}
	for _, name := range []string{macBinary, "Contents/Info.plist", "Contents/_CodeSignature/CodeResources"} {
		if !seen[name] {
			return ErrIntegrity
		}
	}
	return nil
}

// Include the complete tree in the handoff. Reject extra files or links so
// the next process can only clean up an unchanged previous bundle.
func macDigest(app string) string {
	h := sha256.New()
	left := int64(maxBinary)
	executable := false
	err := filepath.WalkDir(app, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(app, path)
		if err != nil {
			return err
		}
		if d.IsDir() && macDir(name) {
			return nil
		}
		st, err := d.Info()
		if err != nil || macFiles[name] == 0 || !st.Mode().IsRegular() || st.Size() > left {
			return ErrIntegrity
		}
		if name == macBinary {
			executable = st.Mode()&0111 != 0
		}
		fmt.Fprintf(h, "%s:%d:%d:", name, st.Mode(), st.Size())
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		n, err := io.Copy(h, io.LimitReader(f, st.Size()+1))
		f.Close()
		if err != nil || n != st.Size() {
			return ErrIntegrity
		}
		left -= n
		return nil
	})
	if err != nil || !executable {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func checkMacApp(ctx context.Context, app, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	exe := filepath.Join(app, macBinary)
	m, err := macho.Open(exe)
	if err != nil {
		return ErrCheck
	}
	cpu, typ := m.Cpu, m.Type
	m.Close()
	if typ != macho.TypeExec || (runtime.GOARCH == "arm64" && cpu != macho.CpuArm64) || (runtime.GOARCH == "amd64" && cpu != macho.CpuAmd64) {
		return ErrCheck
	}
	for k, v := range map[string]string{
		"CFBundleExecutable":         "WorkBuddyProxy",
		"CFBundleIdentifier":         macID,
		"CFBundleShortVersionString": strings.TrimPrefix(version, "v"),
	} {
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", k, "raw", "-o", "-", filepath.Join(app, "Contents/Info.plist")).Output()
		if err != nil || strings.TrimSpace(string(out)) != v {
			return ErrCheck
		}
	}
	// Local ad-hoc signing verifies bundle consistency. The trusted release
	// channel and pinned GitHub SHA-256 authenticate the downloaded bytes.
	if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "--deep", app).Run() != nil {
		return ErrCheck
	}
	for _, arg := range []string{"-version", "-check"} {
		cmd := exec.CommandContext(ctx, exe, arg)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Dir(app)}
		out, err := cmd.Output()
		if err != nil || (arg == "-version" && strings.TrimSpace(string(out)) != "WorkBuddy Local Proxy "+version) {
			return ErrCheck
		}
	}
	return nil
}

func runningApp() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, err = filepath.EvalSymlinks(exe)
	app, ok := strings.CutSuffix(exe, "/"+macBinary)
	if err != nil || !ok || !filepath.IsAbs(app) || filepath.Ext(app) != ".app" || strings.Contains(app, "/AppTranslocation/") {
		return ""
	}
	return app
}

type MacPrepared struct {
	target, staged, oldHash, newHash string
	original, stageDir               os.FileInfo
}

func macStage(target, hash string) string {
	return filepath.Join(filepath.Dir(target), ".wbproxy-"+hash, macBundle)
}

func (r *Release) PrepareMac(ctx context.Context) (*MacPrepared, error) {
	if !r.valid() || !r.mac || r.arch != runtime.GOARCH {
		return nil, ErrRelease
	}
	return r.prepareMac(ctx, runningApp(), r.Download)
}

func (r *Release) prepareMac(ctx context.Context, target string, download func(context.Context, io.Writer) error) (*MacPrepared, error) {
	info, err := os.Lstat(target)
	if err != nil || !info.IsDir() {
		return nil, ErrWrite
	}
	hash := macDigest(target)
	if hash == "" {
		return nil, ErrWrite
	}
	p := &MacPrepared{target: target, staged: macStage(target, hash), original: info, oldHash: hash}
	if os.Mkdir(filepath.Dir(p.staged), 0700) != nil {
		return nil, ErrWrite
	}
	p.stageDir, err = os.Lstat(filepath.Dir(p.staged))
	if err != nil || !p.stageDir.IsDir() {
		return nil, ErrWrite
	}
	var buf bytes.Buffer
	if err = download(ctx, &buf); err == nil {
		if !p.ownsStage() {
			return nil, ErrWrite
		}
		err = unpackMac(buf.Bytes(), p.staged)
	}
	if err == nil {
		p.newHash = macDigest(p.staged)
		if p.newHash == "" {
			err = ErrIntegrity
		} else {
			err = checkMacApp(ctx, p.staged, r.Version)
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		p.Discard()
		return nil, err
	}
	return p, nil
}

func (p *MacPrepared) ownsStage() bool {
	if p.staged == "" || p.stageDir == nil {
		return false
	}
	info, err := os.Lstat(filepath.Dir(p.staged))
	return err == nil && os.SameFile(info, p.stageDir)
}

func (p *MacPrepared) Discard() {
	if p.ownsStage() {
		_ = os.RemoveAll(p.staged)
		_ = os.Remove(filepath.Dir(p.staged))
		p.staged = ""
	}
}

// Swap atomically on the same volume. The old app stays at the staging
// path until the new GUI confirms it has opened its listeners and window.
func (p *MacPrepared) Start() error { return p.replace(startMac) }

func (p *MacPrepared) replace(start func(string, string) error) error {
	defer p.Discard()
	info, err := os.Lstat(p.target)
	if err != nil || !os.SameFile(p.original, info) || !p.ownsStage() ||
		p.oldHash == "" || p.newHash == "" ||
		macDigest(p.target) != p.oldHash || macDigest(p.staged) != p.newHash {
		return ErrReplace
	}
	if unix.RenamexNp(p.target, p.staged, unix.RENAME_SWAP) != nil {
		return ErrReplace
	}
	if macDigest(p.staged) == p.oldHash && macDigest(p.target) == p.newHash && start(filepath.Join(p.target, macBinary), p.oldHash) == nil {
		p.staged = ""
		return nil
	}
	if !p.ownsStage() || unix.RenamexNp(p.target, p.staged, unix.RENAME_SWAP) != nil {
		backup := p.staged
		p.staged = ""
		return fmt.Errorf("%w\n%s", ErrRollback, backup)
	}
	return ErrReplace
}

// Launch directly, without a script, shell, privileged helper or daemon.
// Require an acknowledgement from the new desktop before the old one quits.
func startMac(exe, hash string) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	cmd := exec.Command(exe, "--after-update", strconv.Itoa(os.Getpid()), hash)
	cmd.Dir = filepath.Dir(exe)
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return err
	}
	var reply [1]byte
	if r.SetReadDeadline(time.Now().Add(5*time.Second)) == nil {
		if _, err := io.ReadFull(r, reply[:]); err == nil && reply[0] == 1 {
			_ = cmd.Process.Release()
			return nil
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return ErrReplace
}

func WaitForParent(pid string) bool {
	parent, err := strconv.Atoi(pid)
	var st unix.Stat_t
	if err != nil || parent <= 1 || parent != os.Getppid() || unix.Fstat(3, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
		return false
	}
	_, err = unix.Write(3, []byte{1})
	unix.Close(3)
	if err != nil {
		return false
	}
	deadline := time.Now().Add(15 * time.Second)
	for os.Getppid() == parent {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}

func Finish(hash string) {
	target := runningApp()
	if target == "" || len(hash) != 64 {
		return
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return
	}
	backup := macStage(target, hash)
	parent, err := os.Lstat(filepath.Dir(backup))
	if err == nil && parent.IsDir() && macDigest(backup) == hash {
		_ = os.RemoveAll(backup)
		_ = os.Remove(filepath.Dir(backup))
	}
}

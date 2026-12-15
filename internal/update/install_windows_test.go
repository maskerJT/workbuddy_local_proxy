package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func checksum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Only the temporary child copies of this test binary act as desktop
// executables. No browser, real profile, app, or network is used.
func TestMain(m *testing.M) {
	if dest := os.Getenv("WBPROXY_TEST_COPY"); dest != "" && len(os.Args) >= 2 {
		switch os.Args[1] {
		case "-version":
			fmt.Println("WorkBuddy Local Proxy v9.1.0")
			return
		case "-check":
			return
		case "--after-update":
			if len(os.Args) == 4 && WaitForParent(os.Args[2]) {
				Finish(os.Args[3])
				_ = os.WriteFile(dest+".restarted", []byte("ok"), 0600)
			}
			return
		}
	}
	os.Exit(m.Run())
}

func TestRealWindowsSwap(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if dest := os.Getenv("WBPROXY_TEST_COPY"); dest == exe && filepath.Base(dest) == "WorkBuddy Proxy.exe" {
		// An overlay gives the replacement a different SHA while keeping
		// the PE executable. Windows is actively running the old image.
		payload := append(src, []byte("test upgrade")...)
		release := Release{Version: "v9.1.0", Size: int64(len(payload)), SHA256: checksum(payload)}
		p, err := release.prepare(t.Context(), dest, func(_ context.Context, w io.Writer) error {
			_, err := w.Write(payload)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err = p.Start(); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "中文 路径", "WorkBuddyLocalProxy", "bin")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "WorkBuddy Proxy.exe")
	if err = os.WriteFile(dest, src, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), dest, "-test.run=^TestRealWindowsSwap$")
	cmd.Env = append(os.Environ(), "WBPROXY_TEST_COPY="+dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("old copy: %v %s", err, out)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(dest + ".restarted"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("replacement did not restart")
		}
		time.Sleep(100 * time.Millisecond)
	}
	data, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(data, append(src, []byte("test upgrade")...)) {
		t.Fatal("unexpected replacement contents")
	}
	if _, err := os.Stat(backupPath(dest, checksum(src))); !os.IsNotExist(err) {
		t.Error("old image not cleaned up")
	}
}

func TestRejectAndRestore(t *testing.T) {
	for _, test := range []string{"failed launch", "invalid digest", "collision", "missing staged file", "failed download", "not executable"} {
		t.Run(test, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "WorkBuddy-Proxy-x64.exe")
			temp := filepath.Join(dir, "stage.exe")
			original := []byte("original")
			if err := os.WriteFile(target, original, 0600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			fake := []byte("not executable")
			p := Prepared{target: target, temp: temp, digest: checksum(fake), original: info}
			if test == "failed download" || test == "not executable" {
				r := Release{SHA256: p.digest}
				want := ErrCheck
				_, err := r.prepare(t.Context(), target, func(_ context.Context, w io.Writer) error {
					if test == "failed download" {
						want = ErrNetwork
						return ErrNetwork
					}
					_, err := w.Write(fake)
					return err
				})
				if !errors.Is(err, want) {
					t.Fatalf("got %v want %v", err, want)
				}
			} else {
				if test != "missing staged file" {
					if err := os.WriteFile(temp, fake, 0600); err != nil {
						t.Fatal(err)
					}
				}
				if test == "invalid digest" {
					p.digest = checksum(original)
				}
				backup := backupPath(target, checksum(original))
				if test == "collision" {
					if err := os.WriteFile(backup, []byte("other"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				started := false
				err := p.replace(func(string, string) error { started = true; return errors.New("test") })
				if !errors.Is(err, ErrReplace) || started != (test == "failed launch") {
					t.Fatalf("got %v started %v", err, started)
				}
				if test == "collision" {
					cleanup(backup, checksum(original))
					if data, err := os.ReadFile(backup); err != nil || string(data) != "other" {
						t.Fatal("unrelated backup overwritten")
					}
				}
			}
			if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, original) {
				t.Fatal("lost original")
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 && test != "collision" {
				t.Fatal("unexpected staging file")
			}
		})
	}
}

func TestAnotherInstallerWon(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "app.exe")
	temp := filepath.Join(dir, "new.exe")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	original, err := f.Stat()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := move(target, target+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	p := Prepared{target: target, temp: temp, digest: checksum([]byte("new")), original: original}
	if err := p.replace(func(string, string) error { t.Fatal("replaced unexpected file"); return nil }); !errors.Is(err, ErrReplace) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "other" {
		t.Fatal("lost replacement")
	}
}

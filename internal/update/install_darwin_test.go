package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMacAssets(t *testing.T) {
	for arch, label := range map[string]string{"amd64": "x64", "arm64": "arm64"} {
		filename := "WorkBuddy-Proxy-macOS-" + label + ".zip"
		want := assetBase + "macos-v1.0.0/" + filename
		meta := fmt.Sprintf(`{"tag_name":"macos-v1.0.0","draft":false,"prerelease":false,"assets":[{"name":%q,"browser_download_url":%q,"state":"uploaded","size":3,"digest":"sha256:%x"}]}`, filename, want, sha256.Sum256([]byte("zip")))
		tr := stub(func(q *http.Request) *http.Response {
			switch q.URL.String() {
			case macPage(1):
				return reply(200, "["+meta+"]")
			case latestAPI:
				return reply(200, meta)
			case want:
				return reply(200, "zip")
			default:
				t.Fatal("unexpected request", q.URL)
				return nil
			}
		})
		r, err := checkMac(t.Context(), "v0.9.0", arch, tr)
		if err != nil || r == nil || r.Version != "v1.0.0" || r.download(t.Context(), io.Discard, tr) != nil {
			t.Fatal(err)
		}
		if _, err := check(t.Context(), "v0.9.0", arch, tr); !errors.Is(err, ErrRelease) {
			t.Fatal("Mac archive accepted by Windows")
		}
	}
}

func TestUnsafeMacArchives(t *testing.T) {
	for _, tt := range []struct {
		name string
		mode os.FileMode
	}{
		{"../escape", 0644}, {"/absolute", 0644}, {"Contents/Resources/install.sh", 0755},
		{"Contents/Resources/Proxy.icns", os.ModeSymlink | 0777}, {macBinary, 0755},
		{"Contents/Resources/LICENSE", os.ModeNamedPipe | 0600}, {"Contents/../bad", 0644},
	} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, name := range []string{macBinary, "Contents/Info.plist", "Contents/_CodeSignature/CodeResources", tt.name} {
			h := zip.FileHeader{Name: macBundle + "/" + name}
			h.SetMode(0755)
			if name == tt.name {
				h.SetMode(tt.mode)
			}
			f, err := z.CreateHeader(&h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte("dummy")); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := unpackMac(b.Bytes(), filepath.Join(t.TempDir(), macBundle)); !errors.Is(err, ErrIntegrity) {
			t.Fatal("accepted unsafe archive", tt.name, err)
		}
	}
}

// The two app bundles below contain copies of the test binary. They exercise
// the real macOS signing, atomic swap and restart handshake entirely in TempDir.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "WorkBuddyProxy" && len(os.Args) > 1 {
		switch os.Args[1] {
		case "-version":
			fmt.Println("WorkBuddy Local Proxy v9.1.0")
			return
		case "-check":
			return
		case "--test-handoff":
			data, err := os.ReadFile(os.Args[2])
			if err != nil {
				panic(err)
			}
			r := Release{Version: "v9.1.0"}
			p, err := r.prepareMac(context.Background(), runningApp(), func(_ context.Context, w io.Writer) error { _, err := w.Write(data); return err })
			if err != nil {
				panic(err)
			}
			if err = p.Start(); err != nil {
				panic(err)
			}
			return
		case "--after-update":
			if len(os.Args) == 4 && WaitForParent(os.Args[2]) {
				Finish(os.Args[3])
				_ = os.WriteFile(filepath.Join(filepath.Dir(runningApp()), "restarted"), []byte("ok"), 0600)
			}
			return
		}
	}
	os.Exit(m.Run())
}

func TestMacBundleUpdate(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, macBundle)
	staged := filepath.Join(dir, "中文 路径", macBundle)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for path, ver := range map[string]string{target: "9.0.0", staged: "9.1.0"} {
		if err := os.MkdirAll(filepath.Join(path, "Contents/MacOS"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, macBinary), data, 0755); err != nil {
			t.Fatal(err)
		}
		plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>local.maskerjt.WorkBuddyProxy</string>
<key>CFBundleExecutable</key><string>WorkBuddyProxy</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>` + ver + `</string></dict></plist>`
		if err := os.WriteFile(filepath.Join(path, "Contents/Info.plist"), []byte(plist), 0644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", path).CombinedOutput(); err != nil {
			t.Fatalf("sign: %v %s", err, out)
		}
	}
	archive := filepath.Join(dir, "release.zip")
	cmd := exec.Command("/usr/bin/zip", "-X", "-q", "-r", archive, macBundle)
	cmd.Dir = filepath.Dir(staged)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("archive: %v %s", err, out)
	}
	old, newHash := macDigest(target), macDigest(staged)
	if old == "" || old == newHash {
		t.Fatal("invalid fixture")
	}
	download := func(_ context.Context, w io.Writer) error {
		data, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	r := Release{Version: "v9.1.1"}
	if _, err := r.prepareMac(t.Context(), target, func(context.Context, io.Writer) error {
		return context.Canceled
	}); !errors.Is(err, context.Canceled) {
		t.Fatal("download cancellation", err)
	}
	if _, err := r.prepareMac(t.Context(), target, download); !errors.Is(err, ErrCheck) {
		t.Fatal("accepted version mismatch", err)
	}
	r.Version = "v9.1.0"
	p, err := r.prepareMac(t.Context(), target, download)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.prepareMac(t.Context(), target, download); !errors.Is(err, ErrWrite) {
		t.Fatal("overwrote existing staging folder", err)
	}
	if macDigest(p.staged) != newHash {
		t.Fatal("pending install changed")
	}
	p.Discard()
	for _, tamper := range []bool{false, true} {
		p, err := r.prepareMac(t.Context(), target, download)
		if err != nil {
			t.Fatal(err)
		}
		if tamper {
			if err := os.WriteFile(filepath.Join(p.staged, "Contents/Info.plist"), []byte("changed"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		called := false
		err = p.replace(func(string, string) error { called = true; return errors.New("launch failed") })
		if !errors.Is(err, ErrReplace) || called == tamper || macDigest(target) != old {
			t.Fatal("old bundle not restored", err)
		}
	}
	if out, err := exec.CommandContext(t.Context(), filepath.Join(target, macBinary), "--test-handoff", archive).CombinedOutput(); err != nil {
		t.Fatalf("handoff: %v %s", err, out)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "restarted")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("replacement failed to acknowledge restart")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if macDigest(target) != newHash {
		t.Fatal("replacement mismatch")
	}
	if _, err := os.Stat(filepath.Dir(macStage(target, old))); !os.IsNotExist(err) {
		t.Fatal("backup left after restart")
	}
}

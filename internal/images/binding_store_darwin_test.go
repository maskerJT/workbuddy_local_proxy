package images

import (
	"os"
	"path/filepath"
	"testing"

	"workbuddy_local_proxy/internal/connector"
)

func TestMacBindingStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := userConfirmation.write(true); err != nil {
		t.Fatal(err)
	}
	checkBindingStore(t, userBindingStore)
	if allowed, err := userConfirmation.read(); err != nil || !allowed {
		t.Fatal("changing bindings affected the confirmation setting")
	}

	path := filepath.Join(home, confirmationDir, string(userBindingStore))
	if err := saveBindingData([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode() != 0600 {
		t.Fatal("binding file is not private")
	}
	for _, size := range []int{0, maxBindingData + 1} {
		if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
		if data, err := loadBindingData(); err == nil || data != nil {
			t.Fatal("invalid size accepted")
		}
	}
	if err := saveBindingData(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(string(userConfirmation), path); err != nil {
		t.Fatal(err)
	}
	if data, err := loadBindingData(); err == nil || data != nil {
		t.Fatal("followed symlink")
	}
	if saveBindingData([]byte{1}) == nil || saveBindingData(nil) == nil {
		t.Fatal("replaced or removed symlink")
	}
}

func TestRestartAndRevokeModelAccess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeModels(t, home, modelRows)
	var first, next Session
	first.Share(true)
	o, g, err := first.Sources(home, connector.AI)
	if err != nil || len(g) != 2 {
		t.Fatal("fixture")
	}
	if err := first.SetSources(home, o[0], g[1]); err != nil {
		t.Fatal(err)
	}
	first.Share(false)
	next.Share(true)
	if err := next.LoadSources(); err != nil || next.Mode() != Waiting || next.GeminiMode() != Configured {
		t.Fatal("wrong selection on restart")
	}
	if err := next.DisableSharing(); err != nil {
		t.Fatal(err)
	}
	if b, err := currentBindings(); err != nil || b != (bindings{}) {
		t.Fatal("persistent access not revoked")
	}
}

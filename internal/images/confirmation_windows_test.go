package images

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestConfirmationRegistry(t *testing.T) {
	// Never touch the actual desktop preference, even on a developer machine.
	path := confirmationKey(`Software\WorkBuddyLocalProxy-Test-` + rand.Text())
	if allowed, err := path.read(); err != nil || allowed {
		t.Fatal("missing key should require confirmation")
	}
	key, existed, err := registry.CreateKey(registry.CURRENT_USER, string(path), registry.SET_VALUE)
	if err != nil || existed {
		t.Fatal("cannot create isolated registry key")
	}
	defer registry.DeleteKey(registry.CURRENT_USER, string(path))
	defer key.Close()
	if err := key.SetDWordValue("SkipImageConfirmation", 1); err != nil {
		t.Fatal(err)
	}
	if allowed, err := path.read(); err != nil || allowed {
		t.Fatal("previous consent must not cover a new billing provider")
	}
	for _, write := range []func() error{
		func() error { return key.SetStringValue(skipValue, "1") },
		func() error { return key.SetQWordValue(skipValue, 1) },
		func() error { return key.SetDWordValue(skipValue, 2) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
		if allowed, err := path.read(); err == nil || allowed {
			t.Fatal("malformed value should not count as opt-in")
		}
	}
	for _, want := range []bool{true, false, false} {
		if err := path.write(want); err != nil {
			t.Fatal(err)
		}
		if got, err := path.read(); err != nil || got != want {
			t.Fatalf("read %t, wanted %t: %v", got, want, err)
		}
	}
}

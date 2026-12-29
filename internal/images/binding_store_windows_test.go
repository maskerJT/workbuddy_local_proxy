package images

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsBindingStore(t *testing.T) {
	s := bindingStore(`Software\WorkBuddyLocalProxy-Test-` + rand.Text())
	if data, err := s.read(); err != nil || data != nil {
		t.Fatal("absent registry key should have no bindings")
	}
	key, existed, err := registry.CreateKey(registry.CURRENT_USER, string(s), registry.SET_VALUE)
	if err != nil || existed {
		t.Fatal("cannot create isolated registry key")
	}
	defer registry.DeleteKey(registry.CURRENT_USER, string(s))
	defer key.Close()
	if err := key.SetDWordValue(skipValue, 1); err != nil {
		t.Fatal(err)
	}
	checkBindingStore(t, s)
	if allowed, err := confirmationKey(s).read(); err != nil || !allowed {
		t.Fatal("changing bindings affected the confirmation setting")
	}
	for _, write := range []func() error{
		func() error { return key.SetStringValue(bindingValue, "binding") },
		func() error { return key.SetDWordValue(bindingValue, 1) },
		func() error { return key.SetBinaryValue(bindingValue, nil) },
		func() error { return key.SetBinaryValue(bindingValue, make([]byte, maxBindingData+1)) },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
		if data, err := s.read(); err == nil || data != nil {
			t.Fatal("invalid registry record accepted")
		}
	}
}

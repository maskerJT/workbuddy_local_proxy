//go:build darwin || windows

package images

import (
	"bytes"
	"testing"
)

// Call only with a temporary home or a test-only registry key.
func checkBindingStore(t *testing.T, s bindingStore) {
	t.Helper()
	check := func(want []byte) {
		t.Helper()
		got, err := s.read()
		if err != nil || !bytes.Equal(got, want) || (want == nil && got != nil) {
			t.Fatalf("unexpected binding data, size %d, want %d: %v", len(got), len(want), err)
		}
	}
	check(nil)
	if err := s.save(nil); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{{1}, bytes.Repeat([]byte{0xff, 0}, maxBindingData/2), {3, 0, 7}} {
		if err := s.save(data); err != nil {
			t.Fatal(err)
		}
		check(data)
		if err := s.save(make([]byte, maxBindingData+1)); err == nil {
			t.Fatal("oversized binding record accepted")
		}
		check(data)
	}
	for _, empty := range [][]byte{{}, nil} {
		if err := s.save(empty); err != nil {
			t.Fatal(err)
		}
		check(nil)
	}
}

//go:build !windows && (!darwin || !cgo)

package bridge

import (
	"errors"
	"testing"
)

func TestNoPipe(t *testing.T) {
	if _, err := Listen(t.Context(), nil); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	if _, err := Generate(t.Context(), "sample", "", false); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
}

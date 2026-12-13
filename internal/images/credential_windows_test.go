package images

import (
	"io"
	"strings"
	"testing"
	"unsafe"
)

// No test invokes a credential manager function or changes the console.
func TestImageCredentialLayout(t *testing.T) {
	var c imageWinCredential
	size, blobOffset := uintptr(80), uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		size, blobOffset = 48, 28
	}
	if unsafe.Sizeof(c) != size || unsafe.Offsetof(c.blob) != blobOffset {
		t.Fatal("CREDENTIALW field alignment is incorrect")
	}
}

func TestImageKeyConsoleLine(t *testing.T) {
	for _, tc := range []struct {
		input, want, rest string
		fail              bool
	}{
		{"fake-key\rnext\r", "fake-key", "next\r", false},
		{"\babc\bd\n!", "abd", "!", false},
		{"\r", "", "", false},
		{"abc\x03", "", "", true},
		{"abc", "", "", true},
		{"abc\x00def\r", "", "", true},
		{strings.Repeat("x", maxKeyUnits+1) + "\rnext", "", "next", true},
	} {
		input := tc.input
		got, err := readImageKeyLine(func() (uint16, error) {
			if input == "" {
				return 0, io.EOF
			}
			c := input[0]
			input = input[1:]
			return uint16(c), nil
		})
		if got != tc.want || input != tc.rest || (err != nil) != tc.fail {
			t.Fatal("unexpected hidden input handling")
		}
	}
}

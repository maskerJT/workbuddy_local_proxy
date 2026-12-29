package upstream

import (
	"strings"
	"testing"
)

func TestGoogleKeyBoundary(t *testing.T) {
	for _, k := range []string{"AQ.test-only_123.456", "AIza-unit-test-only"} {
		if !LooksLikeGoogleKey(k) || !ValidGeminiKey(k) {
			t.Fatal("recognize AI Studio key families")
		}
		for _, input := range []string{k + " ", " " + k, k + "\n", "'" + k + "'", k + ",other"} {
			if ValidGeminiKey(input) || !LooksLikeGoogleKey(input) {
				t.Fatal("misdirected keys should be rejected, including pasted whitespace")
			}
		}
	}
	for _, k := range []string{"", "sk-local-fixture", "Bearer AQ.some-test", "AQ.", "AIza" + strings.Repeat("x", 4096)} {
		if ValidGeminiKey(k) {
			t.Fatal("accepted invalid key")
		}
	}
}

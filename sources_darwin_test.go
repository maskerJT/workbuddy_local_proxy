//go:build darwin && cgo

package main

import (
	"context"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/images"
)

func TestMacImagePromptPreview(t *testing.T) {
	for prompt, want := range map[string]string{
		" 横图\n\r雪山\x00\u202e\u2069\t 日出 ": "横图 雪山 日出",
		strings.Repeat("雪", 220):          strings.Repeat("雪", 220),
		strings.Repeat("海", 225):          strings.Repeat("海", 220) + "…",
	} {
		if imagePromptPreview(prompt) != want {
			t.Error("unsafe or truncated image preview")
		}
	}
}

func TestStandaloneConsentAlreadyCancelled(t *testing.T) {
	previous := images.ConfirmDesktop
	t.Cleanup(func() { images.ConfirmDesktop = previous })
	enableStandaloneConsent()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if images.ConfirmDesktop == nil || images.ConfirmDesktop(ctx, "dry run", "Google Gemini") {
		t.Fatal("cancelled image request must not be approved")
	}
}

//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>

int wbSelectSources(const char *, int *, int *);
CFUserNotificationRef wbCreateImageApproval(const char *);
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"workbuddy_local_proxy/internal/images"
)

func (a *macDesktop) chooseSources(options sourceOptions) (int, int, bool) {
	data, err := json.Marshal(options)
	if err != nil {
		return 0, 0, false
	}
	var openAI, google C.int
	var saved bool
	cText(string(data), func(p *C.char) { saved = C.wbSelectSources(p, &openAI, &google) != 0 })
	return int(openAI), int(google), saved
}

// Bound the untrusted text and keep it separate from the consent instructions.
func imagePromptPreview(prompt string) string {
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, prompt)
	preview := []rune(strings.Join(strings.Fields(text), " "))
	if len(preview) > 220 {
		preview = append(preview[:220], '…')
	}
	return string(preview)
}

func enableStandaloneConsent() {
	images.ConfirmDesktop = standaloneImageConsent
}

// The stdio subprocess has no AppKit event loop. A system notification can
// wait on the tool worker without blocking MCP pings and cancellation.
func standaloneImageConsent(ctx context.Context, prompt, details string) bool {
	if ctx.Err() != nil {
		return false
	}
	message := fmt.Sprintf("%s · 1 张 PNG\n将向对应服务发送完整提示词，可能产生 API 费用。\n\n提示词预览\n「%s」", details, imagePromptPreview(prompt))
	var alert C.CFUserNotificationRef
	cText(message, func(p *C.char) { alert = C.wbCreateImageApproval(p) })
	if alert == 0 {
		return false
	}
	defer C.CFRelease(C.CFTypeRef(alert))
	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		C.CFUserNotificationCancel(alert)
		close(cancelled)
	})
	var choice C.CFOptionFlags = C.kCFUserNotificationCancelResponse
	err := C.CFUserNotificationReceiveResponse(alert, 90, &choice)
	if !stop() {
		// Don't release the notification while CoreFoundation is cancelling it.
		<-cancelled
	}
	return err == 0 && choice == C.kCFUserNotificationAlternateResponse && ctx.Err() == nil
}

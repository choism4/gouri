//go:build darwin

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// NSRequestUserAttentionType values.
const (
	nsCriticalRequest      = uintptr(0)
	nsInformationalRequest = uintptr(10)
)

// pendingAttentionRequest is the id NSApp returned for the last request, or
// 0. Read and written on the main thread only.
var pendingAttentionRequest uintptr

// RequestWindowAttention implements plugin.WindowAttentionController. On
// macOS attention is drawn to the application (the dock icon bounces once
// for "informational", until activated for "critical"), as tao does; AppKit
// ignores the request while the app is active. An empty kind cancels the
// pending request.
func (a *App) RequestWindowAttention(label, kind string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	var reqType uintptr
	switch kind {
	case "":
	case "critical":
		reqType = nsCriticalRequest
	case "informational":
		reqType = nsInformationalRequest
	default:
		return fmt.Errorf("darwin: unknown user attention kind %q", kind)
	}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		nsApp := sharedApplication()
		if pendingAttentionRequest != 0 {
			nsApp.Send(objc.Sel("cancelUserAttentionRequest:"), pendingAttentionRequest)
			pendingAttentionRequest = 0
		}
		if kind != "" {
			pendingAttentionRequest = uintptr(nsApp.Send(objc.Sel("requestUserAttention:"), reqType))
		}
	})
}

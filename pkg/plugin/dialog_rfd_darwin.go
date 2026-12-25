//go:build gouri_port && !ios

package plugin

import (
	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

// rfdParent names a window by a view in it, as raw-window-handle does.
func rfdParent(window uintptr) *rfd.RawWindowHandle {
	if window == 0 {
		return nil
	}
	return &rfd.RawWindowHandle{NSView: objc.SendUintptr(pureobjc.ID(window), objc.Sel("contentView"))}
}

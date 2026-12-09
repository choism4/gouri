//go:build linux

package linux

import (
	"errors"
	"fmt"
)

// RequestWindowAttention implements plugin.WindowAttentionController. Like
// tao, both kinds set the window's urgency hint (X11 WM_HINTS urgency /
// _NET_WM_STATE_DEMANDS_ATTENTION) and an empty kind clears it.
func (a *App) RequestWindowAttention(label, kind string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	switch kind {
	case "", "critical", "informational":
	default:
		return fmt.Errorf("linux: unknown user attention kind %q", kind)
	}
	syms := w.libs.behaviour()
	if syms.gtkWindowSetUrgencyHint == nil {
		return errors.New("linux: gtk_window_set_urgency_hint is unavailable")
	}
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		err = nil
		syms.gtkWindowSetUrgencyHint(gtkWin, gbool(kind != ""))
	})
	return err
}

// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"maps"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc"
)

// tellPage sends an event of a window to its page as a DOM event, with the names and payloads of the
// current backends. The port has told the listeners of Tauri's own commands by then. The end of a
// window is not here, see forget.
func (a *App) tellPage(window *tauri.Window, e tauri.WindowEvent) {
	name, payload := pageEvent(e)
	if name == "" {
		return
	}
	w := a.adopt(window)
	if w == nil || w.live() == nil {
		return
	}
	// Step 9 of port/ADOPTION.md asks the application, once, and keeps the answer for this event.
	if asked, ok := any(w).(interface{ CloseBlocked() bool }); ok && name == "close-requested" && asked.CloseBlocked() {
		payload = map[string]any{"blocked": true}
	}
	script, err := ipc.FormatEmitJS("tauri://"+name, payload)
	if err == nil {
		err = w.tell(script)
	}
	w.report("window_event_failed", err)
}

// pageEvent is the event for a page, or an empty name if the page does not hear of it.
func pageEvent(e tauri.WindowEvent) (name string, payload any) {
	switch e := e.(type) {
	case tauriruntime.WindowEventResized:
		if e.Size.Width == 0 || e.Size.Height == 0 { // minimized
			return "", nil
		}
		return "resize", e.Size
	case tauriruntime.WindowEventMoved:
		return "move", e.Position
	case tauriruntime.WindowEventFocused:
		if e.Focused {
			return "focus", e.Focused
		}
		return "blur", e.Focused
	case tauriruntime.WindowEventScaleFactorChanged:
		return "scale-change", map[string]any{"scaleFactor": e.ScaleFactor, "size": e.NewInnerSize}
	case tauriruntime.WindowEventThemeChanged:
		return "theme-changed", e.Theme
	case tauriruntime.WindowEventCloseRequested:
		return "close-requested", nil
	case tauriruntime.WindowEventDragDrop:
		switch e := e.Event.(type) {
		case tauriruntime.DragDropEventEnter:
			return "drag-enter", map[string]any{"paths": e.Paths, "position": e.Position}
		case tauriruntime.DragDropEventOver:
			return "drag-over", map[string]any{"position": e.Position}
		case tauriruntime.DragDropEventDrop:
			return "drag-drop", map[string]any{"paths": e.Paths, "position": e.Position}
		case tauriruntime.DragDropEventLeave:
			return "drag-leave", nil
		}
	}
	return "", nil
}

// tellPages sends a DOM event to the pages of the window with this label, or of all windows if it is
// empty. It says whether there is such a window, and gives the first error.
func (a *App) tellPages(label, name string, payload any) (found bool, err error) {
	script, err := ipc.FormatEmitJS(name, payload)
	if err != nil {
		return true, err
	}
	a.adoptAll()
	a.mu.Lock()
	var targets []*NativeWindow
	for _, w := range a.windows {
		if !w.closed && w.window != nil && (label == "" || w.label == label) {
			targets = append(targets, w)
		}
	}
	a.mu.Unlock()
	for _, w := range targets {
		if e := w.tell(script); err == nil {
			err = e
		}
	}
	return len(targets) > 0, err
}

// tell runs a script in every webview of the window whose committed page may
// receive application events (own pages, or remote pages with
// core:event:allow-listen). One that goes meanwhile is no error.
func (w *NativeWindow) tell(script string) (err error) {
	window := w.live()
	if window == nil {
		return nil
	}
	guard := w.app.ipcGuard(w.label)
	views := window.Webviews() // of the application
	for _, label := range slices.Sorted(maps.Keys(views)) {
		v := views[label]
		if v.Window() != window {
			continue
		}
		page := w.app.shownPage(label)
		if !guard.MayReceiveEvents(page) {
			if w.app.shouldWarnEvents(label, page) {
				w.app.opts.Logger.Warn("events_not_sent", "window", w.label, "webview", label, "origin", page.Origin,
					"error", "the page is not the application's own; a capability with \"remote\" and core:event:allow-listen lets it receive events")
			}
			continue
		}
		if e := v.Eval(script); e != nil && err == nil && v.IsRegistered() && w.live() != nil {
			err = e
		}
	}
	return err
}

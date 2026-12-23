//go:build darwin || windows

package main

import "github.com/choism4/gouri/pkg/core"

// hooks forwards native window events. Rust queues each one and answers through
// operations, so none of these needs a synchronous decision from the app.
func (h *host) hooks(innerSize func(label string) (int, int, error)) core.WindowLifecycleHooks {
	event := func(kind, label string, extra ...any) {
		e := map[string]any{"type": kind, "label": label}
		for i := 0; i+1 < len(extra); i += 2 {
			e[extra[i].(string)] = extra[i+1]
		}
		h.emit(e)
	}
	return core.WindowLifecycleHooks{
		OnResized: func(label string, width, height int) {
			event("resized", label, "width", width, "height", height)
		},
		OnFocused: func(label string, focused bool) { event("focused", label, "focused", focused) },
		OnDPIChanged: func(label string, scale float64) {
			width, height, err := innerSize(label)
			if err == nil {
				event("scale_factor", label, "scale", scale, "width", width, "height", height)
			}
		},
		// Rust runs the app's CloseRequested handlers, then asks for "destroy".
		OnCloseRequested: func(label string) bool {
			event("close_requested", label)
			return false
		},
		OnDestroyed: func(label string) { event("destroyed", label) },
		OnExitRequested: func() bool {
			h.emit(map[string]any{"type": "terminate"})
			return false
		},
		OnReopen: func(visible bool) bool {
			h.emit(map[string]any{"type": "reopen", "visible": visible})
			return true
		},
	}
}

func (h *host) onPageLoad(ev core.PageLoadEvent) {
	if ev.Event == core.PageLoadFailed {
		return
	}
	h.emit(map[string]any{
		"type": "page_load", "label": ev.WindowLabel, "url": ev.URL,
		"finished": ev.Event == core.PageLoadFinished,
	})
}

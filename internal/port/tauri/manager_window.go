// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/window.rs.

package tauri

import (
	"os"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri/event"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

func (m *AppManager) PrepareWindow(p *rt.PendingWindow) error {
	if m.GetWindow(p.Label) != nil {
		return &Error{Kind: ErrKindWindowLabelAlreadyExists, Arg0: p.Label}
	}
	p.Multiwebview = m.context.Unstable
	p.FixedWebviews = p.Multiwebview && coreAtLeast13(m.context.TauriCrateVersion)
	if icon := m.context.DefaultIcon; icon != nil && !p.WindowBuilder.HasIcon() {
		v := *icon
		v.RGBA = slices.Clone(v.RGBA)
		b, e := p.WindowBuilder.Icon(v)
		p.WindowBuilder = b
		return e
	}
	return nil
}

func (m *AppManager) AttachWindow(h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
	w, e := newWindow(h, d, menu)
	if e != nil {
		return nil, e
	}
	m.publishWindow(w)
	return w, nil
}

func (m *AppManager) publishWindow(w *Window) {
	w.Dispatcher().OnWindowEvent(func(e WindowEvent) {
		if _, destroyed := e.(rt.WindowEventDestroyed); destroyed {
			// The run callback has already detached the label. Release the owned
			// resources after both the event listeners and the window hooks.
			defer w.table.CloseAll()
			defer m.listeners.RemoveWindowListeners(w.Label())
		}
		_ = m.windowEvent(w, e)
		for _, f := range m.hooks.windows {
			f(w, e)
		}
	})
	m.mu.Lock()
	m.windows[w.Label()] = w
	m.mu.Unlock()
	_ = w.Dispatcher().RunOnMainThread(func() {
		for _, p := range m.plugins.snapshot() {
			if !m.plugins.registered(p) {
				continue
			}
			if p.WindowCreated != nil {
				p.WindowCreated(w)
			}
		}
	})
}

func (m *AppManager) windowEvent(w *Window, e WindowEvent) error {
	label := w.Label()
	filter := func(t event.EventTarget) bool {
		return t.Label == label && (t.Kind == event.TargetWindow || t.Kind == event.TargetWebviewWindow)
	}
	var name string
	var data any
	switch v := e.(type) {
	case rt.WindowEventResized:
		name = "resize"
		data = v.Size
	case rt.WindowEventMoved:
		name = "move"
		data = v.Position
	case rt.WindowEventCloseRequested:
		name = "close-requested"
		if f := m.hooks.closing; f != nil {
			decision := f(w)
			if decision != CloseAllowed {
				_ = v.SignalTx.Send(true)
			}
			if decision == CloseRefused {
				data = map[string]any{"blocked": true}
			}
		}
		if m.listeners.HasJSListener(event.EventNameFromStatic("tauri://close-requested"), filter) {
			_ = v.SignalTx.Send(true)
		}
		// Gouri forwards the same close decision to the DOM.
		if notify := m.hooks.closeEvent; notify != nil {
			defer notify(w, data)
		}
	case rt.WindowEventDestroyed:
		name = "destroyed"
	case rt.WindowEventFocused:
		name = "blur"
		if v.Focused {
			name = "focus"
		}
	case rt.WindowEventScaleFactorChanged:
		name = "scale-change"
		data = map[string]any{"scaleFactor": v.ScaleFactor, "size": v.NewInnerSize}
	case rt.WindowEventThemeChanged:
		name = "theme-changed"
		data = v.Theme
	case rt.WindowEventSuspended:
		name = "suspended"
	case rt.WindowEventResumed:
		name = "resumed"
	case rt.WindowEventDragDrop:
		name, data = m.dragPayload(v.Event, true)
		single := true
		for k, view := range m.Webviews() {
			if view.Window() == w && k != label {
				single = false
				break
			}
		}
		if single {
			filter = w.targetFilter(event.TargetOfLabeled(label))
		}
	default:
		return nil
	}
	args, err := event.NewEmitArgs(event.EventNameFromStatic("tauri://"+name), data)
	if err != nil {
		return err
	}
	return m.emitWindowEvent(w, e, args, filter)
}

func (m *AppManager) dragPayload(e rt.DragDropEvent, window bool) (string, any) {
	switch v := e.(type) {
	case rt.DragDropEventEnter:
		return "drag-enter", map[string]any{"paths": v.Paths, "position": v.Position}
	case rt.DragDropEventOver:
		return "drag-over", map[string]any{"position": v.Position}
	case rt.DragDropEventDrop:
		for _, path := range v.Paths {
			allow := m.context.AllowDrop
			if allow == nil {
				panic(MissingSliceError{"scope drop handler"})
			}
			// Rust Path::is_file follows links and returns false on a stat error.
			info, err := os.Stat(path)
			dir := err != nil || !info.Mode().IsRegular()
			allow(path, dir, dir && window)
		}
		return "drag-drop", map[string]any{"paths": v.Paths, "position": v.Position}
	default:
		return "drag-leave", nil
	}
}

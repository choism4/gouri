// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: handle_event_loop, the event handlers of run and
// run_iteration, and the part of WindowEventWrapper that needs a window.

package tauriruntimewry

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// EventLoopIterationContext is what a turn of the loop works with.
type EventLoopIterationContext struct {
	Callback    func(tauriruntime.RunEvent)
	WindowIDMap *WindowIDStore
	windows     *windowsStore
}

// eventHandler is make_event_handler and, with iteration, the handler of run_iteration.
func (c *Context) eventHandler(callback func(tauriruntime.RunEvent), iteration bool) tao.EventHandler {
	context := EventLoopIterationContext{callback, c.WindowIDMap, c.mainThread.windows}
	return func(event tao.Event, eventLoop *tao.EventLoopWindowTarget, controlFlow *tao.ControlFlow) {
		switch e := event.(type) {
		case tao.EventUser:
			queued, ok := e.Event.(*envelope)
			if !ok {
				return
			}
			message, ok := c.Proxy.queue.claim(queued)
			if !ok {
				return
			}
			defer dropMessage(message)
			event = tao.EventUser{Event: message}
		case tao.EventLoopDestroyed:
			if !iteration {
				defer c.close()
			}
		}
		if iteration {
			*controlFlow = tao.ControlFlowWait{}
			if _, ok := event.(tao.EventMainEventsCleared); ok {
				*controlFlow = tao.ControlFlowExit
			}
		}
		// Without the lock, so that a plugin can add another one, which upstream deadlocks on. The new
		// one gets the next event.
		c.pluginsMu.Lock()
		plugins := c.plugins
		c.pluginsMu.Unlock()
		for _, p := range plugins {
			if p.OnEvent(event, eventLoop, c.Proxy, controlFlow, context, c.mainThread.WebContext) {
				return
			}
		}
		c.handleEventLoop(event, eventLoop, controlFlow, context)
	}
}

// handleEventLoop is handle_event_loop.
func (c *Context) handleEventLoop(event tao.Event, eventLoop *tao.EventLoopWindowTarget, controlFlow *tao.ControlFlow, context EventLoopIterationContext) {
	callback, windows, os := context.Callback, context.windows, c.system.OS()
	if *controlFlow == nil || !(*controlFlow).Equal(tao.ControlFlowExit) {
		*controlFlow = tao.ControlFlowWait{}
	}

	switch event := event.(type) {
	case tao.EventNewEvents:
		switch event.Cause.(type) {
		case tao.StartCauseInit:
			callback(tauriruntime.RunEventReady{})
		case tao.StartCausePoll:
			callback(tauriruntime.RunEventResumed{})
		}
	case tao.EventMainEventsCleared:
		callback(tauriruntime.RunEventMainEventsCleared{})
	case tao.EventLoopDestroyed:
		callback(tauriruntime.RunEventExit{})
	case tao.EventRedrawRequested:
		if os != OSWindows {
			return
		}
		if id, ok := context.WindowIDMap.Get(event.WindowId); ok {
			if w := windows.get(id); w != nil && w.isWindowTransparent && w.surface != nil && w.inner != nil {
				w.surface.surface.Draw(w.inner.Window, w.backgroundColor)
			}
		}
	case tao.EventWindow:
		if id, ok := context.WindowIDMap.Get(event.WindowId); ok {
			c.handleWindowEvent(id, event.Event, controlFlow, context)
		}
	case tao.EventUser:
		if message, ok := event.Event.(Message); ok {
			c.handleQueuedMessage(message, eventLoop, controlFlow, context)
		}
	case tao.EventSceneRequested:
		if os == OSIOS {
			callback(tauriruntime.RunEventSceneRequested{Scene: event.Scene(), Options: event.Options()})
		}
	case tao.EventOpened:
		if os != OSMacOS && os != OSIOS && os != OSAndroid {
			return
		}
		callback(tauriruntime.RunEventOpened{URLs: event.URLs})
	case tao.EventReopen:
		if os == OSMacOS {
			callback(tauriruntime.RunEventReopen{HasVisibleWindows: event.HasVisibleWindows})
		}
	}
}

// handleQueuedMessage is what handle_event_loop does with Event::UserEvent.
func (c *Context) handleQueuedMessage(message Message, eventLoop *tao.EventLoopWindowTarget, controlFlow *tao.ControlFlow, context EventLoopIterationContext) {
	callback, windows := context.Callback, context.windows
	switch m := message.(type) {
	case MessageWebview:
		switch part := m.Message.(type) {
		case WebviewMessageWebviewEvent:
			if w := windows.get(m.WindowID); w != nil {
				if webview := w.webview(m.WebviewID); webview != nil {
					callback(tauriruntime.RunEventWebviewEvent{Label: webview.label, Event: part.Event})
					for _, listener := range webview.webviewEventListeners.snapshot() {
						listener(part.Event)
					}
				}
			}
			return
		case WebviewMessageSynthesizedWindowEvent:
			if event, ok := synthesizedWindowEvent(part.Event); ok {
				if w := windows.get(m.WindowID); w != nil {
					emitWindowEvent(callback, w, event)
				}
			}
			return
		}
	case MessageRequestExit:
		if exitPrevented(callback, &m.Code) {
			return
		}
		// In 2.11.4 and earlier only the callback receives the requested
		// code. It can still prevent an exit or recognize a restart.
		if c.zeroExitStatus {
			*controlFlow = tao.ControlFlowExit
		} else {
			*controlFlow = tao.ControlFlowExitWithCode{Code: m.Code}
		}
		return
	case MessageWindow:
		switch m.Message.(type) {
		case WindowMessageClose:
			onCloseRequested(callback, m.WindowID, windows)
			return
		case WindowMessageDestroy:
			onWindowClose(m.WindowID, windows)
			return
		}
	case MessageUserEvent:
		callback(tauriruntime.RunEventUserEvent{Event: m.Event})
		return
	}
	c.handleUserMessage(*eventLoop, message)
}

// emitWindowEvent gives event to the callback and then to the listeners of the window, which may be gone
// by then.
func emitWindowEvent(callback func(tauriruntime.RunEvent), w *windowWrapper, event tauriruntime.WindowEvent) {
	callback(tauriruntime.RunEventWindowEvent{Label: w.label, Event: event})
	for _, listener := range w.windowEventListeners.snapshot() {
		listener(event)
	}
}

// exitPrevented asks the application whether to stay.
func exitPrevented(callback func(tauriruntime.RunEvent), code *int32) bool {
	tx, rx := tauriruntime.NewChannel[tauriruntime.ExitRequestedEventAction]()
	defer rx.Close()
	callback(tauriruntime.RunEventExitRequested{Code: code, Tx: tx})
	action, ok := rx.TryRecv()
	return ok && action == tauriruntime.ExitRequestedEventActionPrevent
}

func (c *Context) handleWindowEvent(id tauriruntime.WindowID, event tao.WindowEvent, controlFlow *tao.ControlFlow, context EventLoopIterationContext) {
	callback, windows := context.Callback, context.windows
	if w := windows.get(id); w != nil {
		if event, ok := c.parseWindowEvent(w, event); ok {
			emitWindowEvent(callback, w, event)
		}
	}

	switch event := event.(type) {
	case tao.WindowEventThemeChanged:
		if c.system.OS() != OSWindows {
			return
		}
		if w := windows.get(id); w != nil {
			webviews := w.cloneWebviews()
			defer dropWebviews(webviews)
			for _, webview := range webviews {
				if err := c.system.SetWebviewTheme(webview.WebView, wryTheme(event.Theme)); err != nil {
					slog.Error("failed to set theme", "err", err)
				}
			}
		}
	case tao.WindowEventCloseRequested:
		onCloseRequested(callback, id, windows)
	case tao.WindowEventDestroyed:
		w := windows.remove(id)
		if w == nil {
			return
		}
		w.drop()
		if len(windows.windows) == 0 && !exitPrevented(callback, nil) {
			*controlFlow = tao.ControlFlowExit
		}
	case tao.WindowEventResized:
		w := windows.get(id)
		if w == nil || w.inner == nil {
			return
		}
		if w.inner.gtkRoom == nil {
			w.sizeToRoom(orZero(event.Size.ToLogicalF32(w.inner.ScaleFactor())))
		}
	}
}

// A fixed GTK container can change size even when its window does not.
func (w *windowWrapper) sizeToRoom(size dpi.LogicalSizeF32) {
	webviews := w.cloneWebviews()
	defer dropWebviews(webviews)
	for _, webview := range webviews {
		b := webview.bounds
		if b == nil {
			continue
		}
		err := webview.SetBounds(rectToWry(tauriruntime.Rect{
			Position: dpi.LogicalPosition{X: float64(size.Width * b.xRate), Y: float64(size.Height * b.yRate)},
			Size:     dpi.LogicalSize{Width: float64(size.Width * b.widthRate), Height: float64(size.Height * b.heightRate)},
		}))
		if err != nil {
			slog.Error("failed to autoresize webview", "err", err)
		}
	}
}

// parseWindowEvent is WindowEventWrapper::parse. The size in the event is not reliable on macOS, because
// wry replaces the NSView.
func (c *Context) parseWindowEvent(w *windowWrapper, event tao.WindowEvent) (tauriruntime.WindowEvent, bool) {
	if _, ok := event.(tao.WindowEventResized); ok {
		if w.inner == nil {
			return nil, false
		}
		return tauriruntime.WindowEventResized{Size: c.innerSize(w.inner, w.webviews, w.hasChildren)}, true
	}
	return c.mapWindowEvent(w, event)
}

// mapWindowEvent is WindowEventWrapper::map_from_tao.
func (c *Context) mapWindowEvent(w *windowWrapper, event tao.WindowEvent) (tauriruntime.WindowEvent, bool) {
	os := c.system.OS()
	switch event := event.(type) {
	case tao.WindowEventResized:
		return tauriruntime.WindowEventResized{Size: event.Size}, true
	case tao.WindowEventMoved:
		return tauriruntime.WindowEventMoved{Position: event.Position}, true
	case tao.WindowEventDestroyed:
		return tauriruntime.WindowEventDestroyed{}, true
	case tao.WindowEventScaleFactorChanged:
		e := tauriruntime.WindowEventScaleFactorChanged{ScaleFactor: event.ScaleFactor}
		if event.NewInnerSize != nil {
			e.NewInnerSize = *event.NewInnerSize
		}
		return e, true
	case tao.WindowEventFocused:
		if os != OSWindows || !w.hasChildren && len(w.webviews) == 0 {
			return tauriruntime.WindowEventFocused{Focused: event.Focused}, true
		}
		// wry gives the focus to the only webview, whose listeners then report it; the same for the
		// loss of the focus, always.
		if !w.hasChildren || !event.Focused {
			return nil, false
		}
		// With several webviews none of them reports it if the window gets the focus itself, for
		// example from the taskbar.
		if w.focusedWebview.state.kind != focusBlured {
			return nil, false
		}
		last := w.focusedWebview.state
		w.focusedWebview.state = focusState{kind: focusWindowFocused}
		if last.has {
			for _, webview := range w.webviews {
				if webview.label == last.label {
					webview.clone()
					_ = webview.Focus()
					webview.drop()
					break
				}
			}
		}
		return tauriruntime.WindowEventFocused{Focused: true}, true
	case tao.WindowEventThemeChanged:
		return tauriruntime.WindowEventThemeChanged{Theme: mapTheme(event.Theme)}, true
	case tao.WindowEventSuspended:
		return tauriruntime.WindowEventSuspended{}, !os.desktop()
	case tao.WindowEventResumed:
		return tauriruntime.WindowEventResumed{}, !os.desktop()
	default:
		return nil, false
	}
}

// onCloseRequested is on_close_requested. Unlike other events, the listeners get it before the callback.
func onCloseRequested(callback func(tauriruntime.RunEvent), id tauriruntime.WindowID, windows *windowsStore) {
	w := windows.get(id)
	if w == nil {
		return
	}
	tx, rx := tauriruntime.NewChannel[bool]()
	defer rx.Close()
	event := tauriruntime.WindowEventCloseRequested{SignalTx: tx}
	for _, listener := range w.windowEventListeners.snapshot() {
		listener(event)
	}
	callback(tauriruntime.RunEventWindowEvent{Label: w.label, Event: event})
	if prevented, _ := rx.TryRecv(); !prevented {
		onWindowClose(id, windows)
	}
}

// onWindowClose is on_window_close: it lets go of the window, which then reports that it is destroyed.
func onWindowClose(id tauriruntime.WindowID, windows *windowsStore) {
	if w := windows.get(id); w != nil {
		inner, surface := w.inner, w.surface
		w.inner, w.surface = nil, nil
		inner.drop()
		surface.drop()
	}
}

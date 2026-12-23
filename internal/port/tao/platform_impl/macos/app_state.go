// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/event.rs: EventWrapper and
// EventProxy. What app_state.rs does with them comes with the event loop (slice M2); until
// then it is behind the AppState interface.

package macos

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// EventWrapper is an event on its way to the application: StaticEvent or
// *DpiChangedProxy. Whoever gets one closes it.
type EventWrapper interface{ Close() }

// StaticEvent is EventWrapper::StaticEvent.
type StaticEvent struct{ Event tao.Event }

// Close does nothing: the event owns nothing.
func (StaticEvent) Close() {}

// DpiChangedProxy is EventProxy::DpiChangedProxy. It is not an event yet, as the
// application may answer it with another size.
type DpiChangedProxy struct {
	NsWindow      ID // owned
	SuggestedSize dpi.LogicalSize
	ScaleFactor   float64
}

// Close releases the window. It is for the main thread.
func (p *DpiChangedProxy) Close() {
	window := p.NsWindow
	p.NsWindow = 0
	if window != 0 {
		sys.Release(window)
	}
}

// AppState is what this package needs from app_state.rs. All methods are called on the
// main thread, from inside native callbacks and window methods. An implementation may
// call the application at once, which may then close the window.
type AppState interface {
	// QueueEvent takes over wrapper and closes it.
	QueueEvent(wrapper EventWrapper)
	QueueRedraw(id tao.WindowId)
	HandleRedraw(id tao.WindowId)
}

type noAppState struct{}

func (noAppState) QueueEvent(w EventWrapper) { w.Close() }
func (noAppState) QueueRedraw(tao.WindowId)  {}
func (noAppState) HandleRedraw(tao.WindowId) {}

var appState AppState = noAppState{}

// SetAppState sets who gets the events. It is called once, on the main thread, before the
// first window is created.
func SetAppState(s AppState) { appState = s }

// SetProgressIndicator is set_progress_indicator of progress_bar.rs, which draws in the
// Dock and is not translated yet. It is set like AppState.
var SetProgressIndicator = func(tao.ProgressBarState) {}

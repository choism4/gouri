//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

// WebviewEvent reports events on a single view, including drag and drop.
type (
	WebviewEvent         = rt.WebviewEvent
	WebviewEventDragDrop = rt.WebviewEventDragDrop
)

// WindowEvent is a Tauri window event. Switch on its concrete type in the
// callback. Only a WindowEventCloseRequested can prevent a close, and only
// while the request is being delivered.
type (
	WindowEvent                   = rt.WindowEvent
	WindowEventResized            = rt.WindowEventResized
	WindowEventMoved              = rt.WindowEventMoved
	WindowEventCloseRequested     = rt.WindowEventCloseRequested
	WindowEventDestroyed          = rt.WindowEventDestroyed
	WindowEventFocused            = rt.WindowEventFocused
	WindowEventScaleFactorChanged = rt.WindowEventScaleFactorChanged
	WindowEventDragDrop           = rt.WindowEventDragDrop
	WindowEventThemeChanged       = rt.WindowEventThemeChanged
	WindowEventSuspended          = rt.WindowEventSuspended
	WindowEventResumed            = rt.WindowEventResumed
	DragDropEventEnter            = rt.DragDropEventEnter
	DragDropEventOver             = rt.DragDropEventOver
	DragDropEventDrop             = rt.DragDropEventDrop
	DragDropEventLeave            = rt.DragDropEventLeave
)

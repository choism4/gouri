// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/window.rs.
//
// Changed in form, not in behaviour:
//   - WindowBuilder::new and with_config are in RuntimeType.
//   - DetachedWindow has no hash: use Label as the key of a map, which is what upstream hashes.
//   - PendingWindow has Take and Close, for the move and the drop.

package tauriruntime

import (
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// WindowEvent is an event from a window. A listener gets it for the call; keeping a copy is Clone.
type WindowEvent interface{ windowEvent() }

// WindowEventResized says that the client area has a new size.
type WindowEventResized struct{ Size dpi.PhysicalSize }

// WindowEventMoved says that the window has a new position.
type WindowEventMoved struct{ Position dpi.PhysicalPosition }

// WindowEventCloseRequested says that the window has been requested to close.
type WindowEventCloseRequested struct {
	// SignalTx keeps the window open if the first value it takes is true. Listeners are called in no
	// particular order, so of two that send different values either may win.
	SignalTx Sender[bool]
}

// PreventClose signals the current request, as in Tauri's CloseRequestApi.
// After dispatch it returns SendError and cannot affect another request.
func (e WindowEventCloseRequested) PreventClose() error {
	return e.SignalTx.Send(true)
}

// WindowEventDestroyed says that the window has been destroyed. It is the last event of a window, and
// the window can already no longer be used: a getter fails in its handlers.
type WindowEventDestroyed struct{}

// WindowEventFocused says that the window gained (true) or lost focus.
type WindowEventFocused struct{ Focused bool }

// WindowEventScaleFactorChanged says that the scale factor has changed: that of the display, or the
// window went to another display.
type WindowEventScaleFactorChanged struct {
	// ScaleFactor is the new scale factor.
	ScaleFactor float64
	// NewInnerSize is the window inner size.
	NewInnerSize dpi.PhysicalSize
}

// WindowEventDragDrop is associated with the drag and drop action.
type WindowEventDragDrop struct{ Event DragDropEvent }

// WindowEventThemeChanged says that the system window theme has changed.
type WindowEventThemeChanged struct{ Theme tauriutils.Theme }

// WindowEventSuspended says that the application has been suspended (iOS and Android).
type WindowEventSuspended struct{}

// WindowEventResumed says that the application has been resumed (iOS and Android). The first resume
// of an Android activity is not reported.
type WindowEventResumed struct{}

func (WindowEventResized) windowEvent()            {}
func (WindowEventMoved) windowEvent()              {}
func (WindowEventCloseRequested) windowEvent()     {}
func (WindowEventDestroyed) windowEvent()          {}
func (WindowEventFocused) windowEvent()            {}
func (WindowEventScaleFactorChanged) windowEvent() {}
func (WindowEventDragDrop) windowEvent()           {}
func (WindowEventThemeChanged) windowEvent()       {}
func (WindowEventSuspended) windowEvent()          {}
func (WindowEventResumed) windowEvent()            {}

// WebviewEvent is an event from a webview.
type WebviewEvent interface{ webviewEvent() }

// WebviewEventDragDrop is associated with the drag and drop action.
type WebviewEventDragDrop struct{ Event DragDropEvent }

func (WebviewEventDragDrop) webviewEvent() {}

// DragDropEvent is the drag drop event payload. Upstream may add variants.
type DragDropEvent interface{ dragDropEvent() }

// DragDropEventEnter says that a drag operation has entered the webview.
type DragDropEventEnter struct {
	// Paths are being dragged onto the webview.
	Paths []string
	// Position is that of the mouse cursor.
	Position dpi.PhysicalPositionF64
}

// DragDropEventOver says that a drag operation is moving over the webview.
type DragDropEventOver struct {
	// Position is that of the mouse cursor.
	Position dpi.PhysicalPositionF64
}

// DragDropEventDrop says that the files have been dropped onto the webview.
type DragDropEventDrop struct {
	// Paths are being dropped onto the window.
	Paths []string
	// Position is that of the mouse cursor.
	Position dpi.PhysicalPositionF64
}

// DragDropEventLeave says that the drag operation has been cancelled or left the window.
type DragDropEventLeave struct{}

func (DragDropEventEnter) dragDropEvent() {}
func (DragDropEventOver) dragDropEvent()  {}
func (DragDropEventDrop) dragDropEvent()  {}
func (DragDropEventLeave) dragDropEvent() {}

// CursorIcon describes the appearance of the mouse cursor. Its zero value is upstream's default.
type CursorIcon int

// The cursors, in upstream order.
const (
	// CursorIconDefault is the platform-dependent default cursor.
	CursorIconDefault CursorIcon = iota
	// CursorIconCrosshair is a simple crosshair.
	CursorIconCrosshair
	// CursorIconHand is a hand, often used to indicate links in web browsers.
	CursorIconHand
	// CursorIconArrow is self explanatory.
	CursorIconArrow
	// CursorIconMove indicates something is to be moved.
	CursorIconMove
	// CursorIconText indicates text that may be selected or edited.
	CursorIconText
	// CursorIconWait is the program busy indicator.
	CursorIconWait
	// CursorIconHelp is often rendered as a "?".
	CursorIconHelp
	// CursorIconProgress shows that processing is being done, but the user may still interact.
	CursorIconProgress
	// CursorIconNotAllowed shows that something cannot be done.
	CursorIconNotAllowed
	CursorIconContextMenu
	CursorIconCell
	CursorIconVerticalText
	CursorIconAlias
	CursorIconCopy
	CursorIconNoDrop
	// CursorIconGrab indicates something can be grabbed.
	CursorIconGrab
	// CursorIconGrabbing indicates something is grabbed.
	CursorIconGrabbing
	CursorIconAllScroll
	CursorIconZoomIn
	CursorIconZoomOut
	// CursorIconEResize and the next ones indicate that some edge is to be moved.
	CursorIconEResize
	CursorIconNResize
	CursorIconNeResize
	CursorIconNwResize
	CursorIconSResize
	CursorIconSeResize
	CursorIconSwResize
	CursorIconWResize
	CursorIconEwResize
	CursorIconNsResize
	CursorIconNeswResize
	CursorIconNwseResize
	CursorIconColResize
	CursorIconRowResize
)

var cursorVariants = [...]string{
	"Default", "Crosshair", "Hand", "Arrow", "Move", "Text",
	"Wait", "Help", "Progress", "NotAllowed", "ContextMenu", "Cell",
	"VerticalText", "Alias", "Copy", "NoDrop", "Grab", "Grabbing",
	"AllScroll", "ZoomIn", "ZoomOut", "EResize", "NResize", "NeResize",
	"NwResize", "SResize", "SeResize", "SwResize", "WResize", "EwResize",
	"NsResize", "NeswResize", "NwseResize", "ColResize", "RowResize",
}

// ParseCursorIcon uses the same spelling as Tauri's CursorIcon visitor.
func ParseCursorIcon(text string) CursorIcon {
	input := rustLowercase(text)
	for i, name := range cursorIconNames {
		if name == input {
			return CursorIcon(i)
		}
	}
	return CursorIconDefault
}

// Variant returns the Rust variant name, for example NotAllowed.
func (c CursorIcon) Variant() string {
	if c < 0 || int(c) >= len(cursorVariants) {
		return cursorVariants[CursorIconDefault]
	}
	return cursorVariants[c]
}

var cursorIconNames = func() [len(cursorVariants)]string {
	var names [len(cursorVariants)]string
	for i, name := range cursorVariants {
		names[i] = rustLowercase(name)
	}
	return names
}()

// UnmarshalJSON is the Deserialize implementation: the case does not matter, and an unknown name is
// the default cursor.
func (c *CursorIcon) UnmarshalJSON(data []byte) error {
	s, err := decodeString(data)
	if err != nil {
		return err
	}
	*c = ParseCursorIcon(s)
	return nil
}

// WindowSizeConstraints are window size constraints. A nil field is no constraint, so the zero value
// is upstream's default.
type WindowSizeConstraints struct {
	MinWidth  dpi.PixelUnit
	MinHeight dpi.PixelUnit
	MaxWidth  dpi.PixelUnit
	MaxHeight dpi.PixelUnit
}

// MarshalJSON writes what the derived Serialize writes.
func (c WindowSizeConstraints) MarshalJSON() ([]byte, error) {
	b := []byte{'{'}
	for i, f := range []struct {
		name string
		unit dpi.PixelUnit
	}{{"minWidth", c.MinWidth}, {"minHeight", c.MinHeight}, {"maxWidth", c.MaxWidth}, {"maxHeight", c.MaxHeight}} {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, `"`+f.name+`":`...)
		var err error
		if b, err = appendPixelUnit(b, f.unit); err != nil {
			return nil, err
		}
	}
	return append(b, '}'), nil
}

// UnmarshalJSON is the derived Deserialize.
func (c *WindowSizeConstraints) UnmarshalJSON(data []byte) error {
	var out WindowSizeConstraints
	err := decodeStruct(data,
		structField{"minWidth", pixelUnit(&out.MinWidth)},
		structField{"minHeight", pixelUnit(&out.MinHeight)},
		structField{"maxWidth", pixelUnit(&out.MaxWidth)},
		structField{"maxHeight", pixelUnit(&out.MaxHeight)})
	if err == nil {
		*c = out
	}
	return err
}

// WindowBuilderBase is what every window builder has. Only a runtime implements it.
type WindowBuilderBase interface {
	// Clone makes a builder of its own, with its own references to native objects.
	Clone() WindowBuilder
	// Close is the drop of a builder that no window was made of. It may be called again, and does
	// nothing once the builder was used.
	Close()
}

// WindowBuilder is a builder for all attributes related to a single window. Only a runtime
// implements it, and it accepts only its own.
//
// Every setter uses up the receiver, as self does upstream: go on with the result only. It does not
// matter whether the implementation changes the receiver or a copy.
type WindowBuilder interface {
	WindowBuilderBase

	// Center shows the window in the center of the screen.
	Center() WindowBuilder
	// Position is the initial position of the window in logical pixels.
	Position(x, y float64) WindowBuilder
	// InnerSize is the window size in logical pixels.
	InnerSize(width, height float64) WindowBuilder
	// MinInnerSize is the window min inner size in logical pixels.
	MinInnerSize(minWidth, minHeight float64) WindowBuilder
	// MaxInnerSize is the window max inner size in logical pixels.
	MaxInnerSize(maxWidth, maxHeight float64) WindowBuilder
	// InnerSizeConstraints are the window inner size constraints.
	InnerSizeConstraints(constraints WindowSizeConstraints) WindowBuilder
	// PreventOverflow prevents the window from overflowing the working area (monitor size - taskbar
	// size) on creation. Unsupported on iOS and Android.
	PreventOverflow() WindowBuilder
	// PreventOverflowWithMargin is PreventOverflow with a margin.
	PreventOverflowWithMargin(margin dpi.Size) WindowBuilder
	// Resizable says whether the window is resizable. If not, the maximize button is disabled too.
	Resizable(resizable bool) WindowBuilder
	// Maximizable says whether the native maximize button is enabled. It is ignored if the window is
	// not resizable. Unsupported on Linux, iOS and Android.
	Maximizable(maximizable bool) WindowBuilder
	// Minimizable says whether the native minimize button is enabled. Unsupported on Linux, iOS and
	// Android.
	Minimizable(minimizable bool) WindowBuilder
	// Closable says whether the native close button is enabled. Unsupported on iOS and Android.
	Closable(closable bool) WindowBuilder
	// Title is the title of the window in the title bar.
	Title(title string) WindowBuilder
	// Fullscreen says whether to start the window in fullscreen.
	Fullscreen(fullscreen bool) WindowBuilder
	// Focused says whether the window will be initially focused.
	Focused(focused bool) WindowBuilder
	// Focusable says whether the window will be focusable.
	Focusable(focusable bool) WindowBuilder
	// Maximized says whether the window should be maximized upon creation.
	Maximized(maximized bool) WindowBuilder
	// Visible says whether the window should be immediately visible upon creation.
	Visible(visible bool) WindowBuilder
	// Transparent says whether the window should be transparent. On Windows NoRedirectionBitmap can
	// help avoid a white flash.
	Transparent(transparent bool) WindowBuilder
	// Decorations says whether the window should have borders and bars.
	Decorations(decorations bool) WindowBuilder
	// AlwaysOnBottom says whether the window should always be below other windows.
	AlwaysOnBottom(alwaysOnBottom bool) WindowBuilder
	// AlwaysOnTop says whether the window should always be on top of other windows.
	AlwaysOnTop(alwaysOnTop bool) WindowBuilder
	// VisibleOnAllWorkspaces says whether the window should be visible on all virtual desktops.
	VisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) WindowBuilder
	// ContentProtected prevents the window contents from being captured by other apps.
	ContentProtected(protected bool) WindowBuilder
	// Icon sets the window icon. On an error the receiver is closed and the result is nil.
	Icon(icon Icon) (WindowBuilder, error)
	// SkipTaskbar sets whether the window icon is kept out of the taskbar.
	SkipTaskbar(skip bool) WindowBuilder
	// BackgroundColor sets the window background color.
	BackgroundColor(color tauriutils.Color) WindowBuilder
	// Shadow sets whether the window has a shadow. On Windows false has no effect on a decorated
	// window, and true gives an undecorated one a white border of 1 px and, on Windows 11, rounded
	// corners. Unsupported on Linux.
	Shadow(enable bool) WindowBuilder
	// Owner sets an owner, an HWND, to the window (Windows): it is always below the window, destroys
	// the window with itself and hides it when minimized.
	Owner(owner uintptr) WindowBuilder
	// Parent sets a parent to the window: an HWND, which confines the window to its client area
	// (Windows), or an NSWindow (macOS).
	Parent(parent uintptr) WindowBuilder
	// TransientFor sets the gtk::Window that the window is transient for (Linux and the BSDs). It is
	// borrowed for the call; the builder takes a reference of its own.
	TransientFor(parent any) WindowBuilder
	// DragAndDrop enables or disables drag and drop support (Windows).
	DragAndDrop(enabled bool) WindowBuilder
	// TitleBarStyle hides the title bar, but not its buttons (macOS).
	TitleBarStyle(style tauriutils.TitleBarStyle) WindowBuilder
	// TrafficLightPosition changes the position of the window controls (macOS). It requires the title
	// bar style Overlay and decorations.
	TrafficLightPosition(position dpi.Position) WindowBuilder
	// HiddenTitle hides the window title (macOS).
	HiddenTitle(hidden bool) WindowBuilder
	// TabbingIdentifier groups windows with the same identifier (macOS). Without one automatic
	// tabbing is disabled.
	TabbingIdentifier(identifier string) WindowBuilder
	// Theme forces a theme, or uses the system settings if nil.
	Theme(theme *tauriutils.Theme) WindowBuilder
	// HasIcon says whether the icon was set. It does not use up the receiver.
	HasIcon() bool
	// GetTheme returns the forced theme. It does not use up the receiver.
	GetTheme() *tauriutils.Theme
	// WindowClassname sets a custom name for the window class (Windows).
	WindowClassname(windowClassname string) WindowBuilder
	// NoRedirectionBitmap sets WS_EX_NOREDIRECTIONBITMAP (Windows).
	NoRedirectionBitmap(enable bool) WindowBuilder
	// ActivityName is the name of the activity to create for this webview window (Android).
	ActivityName(className string) WindowBuilder
	// CreatedByActivityName sets the name of the activity that is creating this webview window, which
	// decides the stack it belongs to (Android).
	CreatedByActivityName(className string) WindowBuilder
	// RequestedBySceneIdentifier sets the identifier of the UIScene that is requesting the new scene
	// (iOS). By default the system uses the foreground scene.
	RequestedBySceneIdentifier(identifier string) WindowBuilder
}

// PendingWindow is a window that has yet to be built. Make it with NewPendingWindow.
//
// It owns the window builder and the webview until a runtime takes them. Whoever does not give it to
// a runtime calls Close.
type PendingWindow struct {
	// Multiwebview is the source application's tauri/unstable feature.
	// FixedWebviews selects the GTK child layout introduced in Tauri 2.13.
	Multiwebview, FixedWebviews bool
	// Label is the label that the window will be named.
	Label string
	// WindowBuilder is what the window will be created with.
	WindowBuilder WindowBuilder
	// Webview gets added to the window. It is nil for child webviews or other window content.
	Webview *PendingWebview

	used atomic.Bool
}

// IsLabelValid says whether label has only alphanumeric characters, -, /, : and _. The empty label
// is valid, as upstream.
func IsLabelValid(label string) bool {
	for _, c := range label {
		if !isRustAlphanumeric(c) && c != '-' && c != '/' && c != ':' && c != '_' {
			return false
		}
	}
	return true
}

// AssertLabelIsValid fails where upstream panics.
func AssertLabelIsValid(label string) error {
	if !IsLabelValid(label) {
		return InvalidArgumentError{"Window label must include only alphanumeric characters, `-`, `/`, `:` and `_`."}
	}
	return nil
}

// NewPendingWindow creates a PendingWindow with a label from the given WindowBuilder. It takes the
// builder, also when it fails.
func NewPendingWindow(windowBuilder WindowBuilder, label string) (*PendingWindow, error) {
	if windowBuilder == nil {
		return nil, InvalidArgumentError{"the window builder is nil"}
	}
	if !IsLabelValid(label) {
		windowBuilder.Close()
		return nil, InvalidWindowLabelError{}
	}
	return &PendingWindow{Label: label, WindowBuilder: windowBuilder}, nil
}

// SetWebview sets a webview to be created on the window. One that was set before is closed.
func (p *PendingWindow) SetWebview(webview *PendingWebview) *PendingWindow {
	if p.Webview != nil && p.Webview != webview {
		p.Webview.Close()
	}
	p.Webview = webview
	return p
}

// Take moves the content out, so that p owns nothing any more. A runtime calls it first when it is
// given a pending window, and from then on closes what it does not use. It works once, and takes the
// webview too: if that was used already, it fails and closes the rest.
func (p *PendingWindow) Take() (*PendingWindow, error) {
	if p == nil {
		return nil, InvalidArgumentError{"the pending window is nil"}
	}
	if p.used.Swap(true) {
		return nil, AlreadyUsedError{"pending window"}
	}
	out := &PendingWindow{Label: p.Label, WindowBuilder: p.WindowBuilder, Multiwebview: p.Multiwebview, FixedWebviews: p.FixedWebviews}
	webview := p.Webview
	p.WindowBuilder, p.Webview = nil, nil
	if webview != nil {
		var err error
		if out.Webview, err = webview.Take(); err != nil {
			out.Close()
			return nil, err
		}
	}
	return out, nil
}

// Close is the drop. It does nothing if the content was taken, or after another Close.
func (p *PendingWindow) Close() {
	if p == nil || p.used.Swap(true) {
		return
	}
	if p.WindowBuilder != nil {
		p.WindowBuilder.Close()
	}
	p.Webview.Close()
	p.WindowBuilder, p.Webview = nil, nil
}

// WindowID identifies a window. The runtime gives them out; the zero value is one like any other.
type WindowID uint32

// WindowIDFrom is From<u32>.
func WindowIDFrom(value uint32) WindowID { return WindowID(value) }

// DetachedWindow is a window that is not yet managed by Tauri. It is a value that owns nothing.
type DetachedWindow struct {
	// ID is the identifier of the window.
	ID WindowID
	// Label is the name of the window.
	Label string
	// Dispatcher is the handle to the window.
	Dispatcher WindowDispatch
	// Webview is the webview in case this window has an attached one, else nil.
	Webview *DetachedWindowWebview
}

// DetachedWindowWebview is a detached webview associated with a window.
type DetachedWindowWebview struct {
	// Webview has the label of the window, as in tauri-runtime-wry, also if the webview was given another.
	// The events of the webview have its own label.
	Webview        DetachedWebview
	UseHTTPSScheme bool
}

// Clone copies the value.
func (w DetachedWindowWebview) Clone() DetachedWindowWebview { return w }

// Clone copies the value, with a webview of its own.
func (w DetachedWindow) Clone() DetachedWindow {
	if w.Webview != nil {
		webview := w.Webview.Clone()
		w.Webview = &webview
	}
	return w
}

// Equal compares the labels only.
func (w DetachedWindow) Equal(other DetachedWindow) bool { return w.Label == other.Label }

// RawWindow gives access to the native window. All of it is borrowed for the call.
type RawWindow struct {
	// HWND is the window handle (Windows).
	HWND uintptr
	// GTKWindow is the gtk::ApplicationWindow (Linux and the BSDs).
	GTKWindow any
	// DefaultVBox is the gtk::Box in it, or nil (Linux and the BSDs).
	DefaultVBox any
}

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/window.rs.
//
// Duplicate note: internal/port/tao/platform_impl/windows/window.go already
// defines its own Fullscreen struct for slice 0. Slice 3 leaves it untouched;
// W1 removes it.
//
// Missing / deferred items:
// - raw-window-handle (rwh_04, rwh_05, rwh_06) trait impls are Rust crate
//   interop and not translated.
// - Drop::drop is represented as Close() per port/ARCHITECTURE.md.
// - Platform-specific cfg guards on set_progress_bar, set_theme,
//   set_content_protection and set_visible_on_all_workspaces are interface
//   methods on PlatformWindow; unsupported platforms must implement them as
//   no-ops.
//
// Thread affinity: Window operations delegate to the platform window, which
// must run or dispatch onto the owning event-loop thread per
// port/ARCHITECTURE.md. Close must be called once on the owning thread.

package tao

import (
	"fmt"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
)

// ProgressState represents the taskbar/dock progress bar state.
type ProgressState int

// ProgressState variants in upstream order.
const (
	ProgressStateNone ProgressState = iota
	ProgressStateNormal
	// ProgressStateIndeterminate is treated as Normal on Linux and macOS.
	ProgressStateIndeterminate
	// ProgressStatePaused is treated as Normal on Linux.
	ProgressStatePaused
	// ProgressStateError is treated as Normal on Linux.
	ProgressStateError
)

// ProgressBarState describes the progress bar state and value.
type ProgressBarState struct {
	// State is the progress bar state.
	State *ProgressState
	// Progress ranges from 0 to 100.
	Progress *uint64
	// DesktopFilename is the .desktop filename for Unity desktop (Linux only).
	DesktopFilename *string
}

// PlatformWindowId is the platform_impl::WindowId interface consumed by
// WindowId.
type PlatformWindowId interface {
	Equal(other PlatformWindowId) bool
	Compare(other PlatformWindowId) int
	String() string
}

// PlatformSpecificWindowBuilderAttributes is
// platform_impl::PlatformSpecificWindowBuilderAttributes.
type PlatformSpecificWindowBuilderAttributes any

// PlatformWindowBackend constructs a platform window.
type PlatformWindowBackend interface {
	NewWindow(
		target PlatformEventLoopWindowTarget,
		attrs WindowAttributes,
		platformSpecific PlatformSpecificWindowBuilderAttributes,
	) (PlatformWindow, error)
}

// PlatformWindow is the platform_impl::Window interface consumed by Window.
// Methods must run on or dispatch to the owning event-loop thread.
type PlatformWindow interface {
	Id() PlatformWindowId
	ScaleFactor() float64
	RequestRedraw()

	InnerPosition() (dpi.PhysicalPosition, error)
	OuterPosition() (dpi.PhysicalPosition, error)
	SetOuterPosition(position dpi.Position)
	InnerSize() dpi.PhysicalSize
	SetInnerSize(size dpi.Size)
	OuterSize() dpi.PhysicalSize
	SetMinInnerSize(minSize dpi.Size)
	SetMaxInnerSize(maxSize dpi.Size)
	SetInnerSizeConstraints(constraints WindowSizeConstraints)

	SetTitle(title string)
	Title() string
	SetVisible(visible bool)
	SetFocus()
	SetFocusable(focusable bool)
	IsFocused() bool
	IsAlwaysOnTop() bool
	SetResizable(resizable bool)
	SetMinimizable(minimizable bool)
	SetMaximizable(maximizable bool)
	SetClosable(closable bool)
	SetMinimized(minimized bool)
	SetMaximized(maximized bool)
	IsMaximized() bool
	IsMinimized() bool
	IsVisible() bool
	IsResizable() bool
	IsMinimizable() bool
	IsMaximizable() bool
	IsClosable() bool
	IsDecorated() bool
	// SetFullscreen enters, changes or leaves (nil) fullscreen. The caller
	// retains ownership of fullscreen (and any Exclusive VideoMode); if the
	// platform stores it, it must call Clone() to take its own reference.
	// Returns an error where upstream panics (e.g. missing monitor, failed mode
	// switch, or dead window thread).
	SetFullscreen(fullscreen *Fullscreen) error
	// Fullscreen returns a retained copy of the current fullscreen mode
	// (matching upstream). If Exclusive is non-nil, the caller owns that
	// VideoMode reference and must call Exclusive.Close() when done.
	Fullscreen() *Fullscreen
	SetDecorations(decorations bool)
	SetAlwaysOnBottom(alwaysOnBottom bool)
	SetAlwaysOnTop(alwaysOnTop bool)
	// SetWindowIcon sets the window icon. The caller retains ownership of
	// windowIcon; if the platform keeps it, it must call Clone().
	SetWindowIcon(windowIcon *Icon)
	SetImePosition(position dpi.Position)
	SetProgressBar(progress ProgressBarState)
	RequestUserAttention(requestType *UserAttentionType)
	Theme() Theme
	SetTheme(theme *Theme)
	SetContentProtection(enabled bool)
	SetVisibleOnAllWorkspaces(visible bool)
	SetBackgroundColor(color *RGBA)

	SetCursorIcon(cursor CursorIcon)
	SetCursorPosition(position dpi.Position) ExternalError
	SetCursorGrab(grab bool) ExternalError
	SetCursorVisible(visible bool)
	DragWindow() ExternalError
	DragResizeWindow(direction ResizeDirection) ExternalError
	SetIgnoreCursorEvents(ignore bool) ExternalError
	CursorPosition() (dpi.PhysicalPositionF64, ExternalError)

	CurrentMonitor() (MonitorHandle, bool)
	MonitorFromPoint(x, y float64) (MonitorHandle, bool)
	AvailableMonitors() []PlatformMonitorHandle
	PrimaryMonitor() (MonitorHandle, bool)

	// Close destroys the native window and releases platform resources
	// (matching platform_impl::Window Drop). Must be called once on the owning
	// thread.
	Close()
}

// Window represents a window.
type Window struct {
	window PlatformWindow
	closed atomic.Bool
}

// WrapWindow wraps an existing platform window.
func WrapWindow(platform PlatformWindow) *Window {
	return &Window{window: platform}
}

// Inner returns the underlying platform window for platform extension methods.
func (w *Window) Inner() PlatformWindow {
	return w.window
}

func (*Window) String() string {
	return "Window { .. }"
}

// Close matches Window's Drop implementation followed by dropping the inner
// platform_impl::Window: if the window is in exclusive fullscreen, it calls
// SetFullscreen(nil) first, releases the retained VideoMode returned by
// Fullscreen(), then calls window.Close() unconditionally.
// Guarded by closed (set before SetFullscreen) so a second call or a reentrant
// Close from inside SetFullscreen cannot close the window twice.
func (w *Window) Close() error {
	if w == nil || w.window == nil || w.closed.Swap(true) {
		return nil
	}
	var fsErr error
	if fs := w.Fullscreen(); fs != nil && fs.IsExclusive() {
		fsErr = w.SetFullscreen(nil)
		fs.Exclusive.Close()
	} else if fs != nil && fs.Monitor != nil {
		fs.Monitor.Close()
	}
	w.window.Close()
	return fsErr
}

// RGBA is a color in RGBA format with each component in 0..255 inclusive.
type RGBA struct {
	R, G, B, A uint8
}

// WindowId is a unique identifier for a window.
type WindowId struct {
	inner PlatformWindowId
}

// NewWindowId wraps a platform window ID.
func NewWindowId(inner PlatformWindowId) WindowId {
	return WindowId{inner: inner}
}

// WindowIdDummy returns a dummy WindowId produced by dummyFn.
func WindowIdDummy(dummyFn func() PlatformWindowId) WindowId {
	return WindowId{inner: dummyFn()}
}

// Inner returns the underlying platform window ID.
func (id WindowId) Inner() PlatformWindowId {
	return id.inner
}

// Equal reports whether id and other identify the same window.
func (id WindowId) Equal(other WindowId) bool {
	if id.inner == nil || other.inner == nil {
		return id.inner == other.inner
	}
	return id.inner.Equal(other.inner)
}

// Compare orders two WindowIds using the platform ordering.
func (id WindowId) Compare(other WindowId) int {
	if id.inner == nil && other.inner == nil {
		return 0
	}
	if id.inner == nil {
		return -1
	}
	if other.inner == nil {
		return 1
	}
	return id.inner.Compare(other.inner)
}

func (id WindowId) String() string {
	if id.inner == nil {
		return "<nil>"
	}
	return id.inner.String()
}

// WindowBuilder allows building windows.
type WindowBuilder struct {
	// Window holds the attributes to use to create the window.
	Window WindowAttributes

	// PlatformSpecific holds platform-specific window builder configuration.
	PlatformSpecific PlatformSpecificWindowBuilderAttributes
}

// String returns a debug representation of WindowBuilder (omitting
// PlatformSpecific, as upstream Debug does). The exact formatting follows Go
// %+v rather than Rust's fmt::Debug.
func (b WindowBuilder) String() string {
	return fmt.Sprintf("WindowBuilder { window: %+v }", b.Window)
}

// WindowAttributes holds the attributes used when creating a window.
type WindowAttributes struct {
	InnerSize              dpi.Size
	InnerSizeConstraints   WindowSizeConstraints
	Position               dpi.Position
	Resizable              bool
	Minimizable            bool
	Maximizable            bool
	Closable               bool
	Fullscreen             *Fullscreen
	Title                  string
	Maximized              bool
	Visible                bool
	Transparent            bool
	Decorations            bool
	AlwaysOnTop            bool
	AlwaysOnBottom         bool
	WindowIcon             *Icon
	PreferredTheme         *Theme
	Focused                bool
	Focusable              bool
	ContentProtection      bool
	VisibleOnAllWorkspaces bool
	BackgroundColor        *RGBA
}

// DefaultWindowAttributes returns WindowAttributes::default().
func DefaultWindowAttributes() WindowAttributes {
	return WindowAttributes{
		InnerSize:              nil,
		InnerSizeConstraints:   WindowSizeConstraints{},
		Position:               nil,
		Resizable:              true,
		Minimizable:            true,
		Maximizable:            true,
		Closable:               true,
		Title:                  "tao window",
		Maximized:              false,
		Fullscreen:             nil,
		Visible:                true,
		Transparent:            false,
		Decorations:            true,
		AlwaysOnTop:            false,
		AlwaysOnBottom:         false,
		WindowIcon:             nil,
		PreferredTheme:         nil,
		Focused:                true,
		Focusable:              true,
		ContentProtection:      false,
		VisibleOnAllWorkspaces: false,
		BackgroundColor:        nil,
	}
}

// NewWindowBuilder initializes a new WindowBuilder with default values.
func NewWindowBuilder() WindowBuilder {
	return WindowBuilder{
		Window: DefaultWindowAttributes(),
	}
}

// WithInnerSize requests the window to be of specific dimensions.
func (b WindowBuilder) WithInnerSize(size dpi.Size) WindowBuilder {
	b.Window.InnerSize = size
	return b
}

// WithMinInnerSize sets a minimum dimension size for the window.
func (b WindowBuilder) WithMinInnerSize(minSize dpi.Size) WindowBuilder {
	width, height := ExtractWidthHeight(minSize)
	b.Window.InnerSizeConstraints.MinWidth = width
	b.Window.InnerSizeConstraints.MinHeight = height
	return b
}

// WithMaxInnerSize sets a maximum dimension size for the window.
func (b WindowBuilder) WithMaxInnerSize(maxSize dpi.Size) WindowBuilder {
	width, height := ExtractWidthHeight(maxSize)
	b.Window.InnerSizeConstraints.MaxWidth = width
	b.Window.InnerSizeConstraints.MaxHeight = height
	return b
}

// WithInnerSizeConstraints sets inner size constraints for the window.
func (b WindowBuilder) WithInnerSizeConstraints(constraints WindowSizeConstraints) WindowBuilder {
	b.Window.InnerSizeConstraints = constraints
	return b
}

// WithPosition sets a desired initial position for the window.
func (b WindowBuilder) WithPosition(position dpi.Position) WindowBuilder {
	b.Window.Position = position
	return b
}

// WithResizable sets whether the window is resizable or not.
func (b WindowBuilder) WithResizable(resizable bool) WindowBuilder {
	b.Window.Resizable = resizable
	return b
}

// WithMinimizable sets whether the window is minimizable or not.
func (b WindowBuilder) WithMinimizable(minimizable bool) WindowBuilder {
	b.Window.Minimizable = minimizable
	return b
}

// WithMaximizable sets whether the window is maximizable or not.
func (b WindowBuilder) WithMaximizable(maximizable bool) WindowBuilder {
	b.Window.Maximizable = maximizable
	return b
}

// WithClosable sets whether the window is closable or not.
func (b WindowBuilder) WithClosable(closable bool) WindowBuilder {
	b.Window.Closable = closable
	return b
}

// WithTitle requests a specific title for the window.
func (b WindowBuilder) WithTitle(title string) WindowBuilder {
	b.Window.Title = title
	return b
}

// WithFullscreen sets the window fullscreen state. For Exclusive fullscreen,
// the caller must keep the VideoMode open until Build returns; if the backend
// stores it, it must call Clone().
func (b WindowBuilder) WithFullscreen(fullscreen *Fullscreen) WindowBuilder {
	b.Window.Fullscreen = fullscreen
	return b
}

// WithMaximized requests maximized mode.
func (b WindowBuilder) WithMaximized(maximized bool) WindowBuilder {
	b.Window.Maximized = maximized
	return b
}

// WithVisible sets whether the window will be initially hidden or visible.
func (b WindowBuilder) WithVisible(visible bool) WindowBuilder {
	b.Window.Visible = visible
	return b
}

// WithTransparent sets whether the background of the window should be
// transparent.
func (b WindowBuilder) WithTransparent(transparent bool) WindowBuilder {
	b.Window.Transparent = transparent
	return b
}

// WithDecorations sets whether the window should have a border, title bar, etc.
func (b WindowBuilder) WithDecorations(decorations bool) WindowBuilder {
	b.Window.Decorations = decorations
	return b
}

// WithAlwaysOnBottom sets whether the window will always be below other
// windows. Upstream unconditionally clears AlwaysOnTop.
func (b WindowBuilder) WithAlwaysOnBottom(alwaysOnBottom bool) WindowBuilder {
	b.Window.AlwaysOnTop = false
	b.Window.AlwaysOnBottom = alwaysOnBottom
	return b
}

// WithAlwaysOnTop sets whether the window will always be on top of other
// windows. Upstream unconditionally clears AlwaysOnBottom.
func (b WindowBuilder) WithAlwaysOnTop(alwaysOnTop bool) WindowBuilder {
	b.Window.AlwaysOnBottom = false
	b.Window.AlwaysOnTop = alwaysOnTop
	return b
}

// WithWindowIcon sets the window icon. The caller retains ownership and must
// keep windowIcon open until Build returns; if the backend keeps it after
// Build, it must call Clone().
func (b WindowBuilder) WithWindowIcon(windowIcon *Icon) WindowBuilder {
	b.Window.WindowIcon = windowIcon
	return b
}

// WithTheme forces a theme or uses system settings if nil.
func (b WindowBuilder) WithTheme(theme *Theme) WindowBuilder {
	b.Window.PreferredTheme = theme
	return b
}

// WithFocused sets whether the window will be initially focused or not.
func (b WindowBuilder) WithFocused(focused bool) WindowBuilder {
	b.Window.Focused = focused
	return b
}

// WithFocusable sets whether the window will be focusable or not.
func (b WindowBuilder) WithFocusable(focusable bool) WindowBuilder {
	b.Window.Focusable = focusable
	return b
}

// WithContentProtection prevents the window contents from being captured by
// other apps.
func (b WindowBuilder) WithContentProtection(protected bool) WindowBuilder {
	b.Window.ContentProtection = protected
	return b
}

// WithVisibleOnAllWorkspaces sets whether the window should be visible on all
// workspaces.
func (b WindowBuilder) WithVisibleOnAllWorkspaces(visible bool) WindowBuilder {
	b.Window.VisibleOnAllWorkspaces = visible
	return b
}

// WithBackgroundColor sets the window background color.
func (b WindowBuilder) WithBackgroundColor(color RGBA) WindowBuilder {
	c := color
	b.Window.BackgroundColor = &c
	return b
}

// Build builds the window via backend and requests an initial redraw on
// success.
func (b WindowBuilder) Build(backend PlatformWindowBackend, windowTarget *EventLoopWindowTarget) (*Window, error) {
	window, err := backend.NewWindow(windowTarget.p, b.Window, b.PlatformSpecific)
	if err != nil {
		return nil, err
	}
	window.RequestRedraw()
	return &Window{window: window}, nil
}

// Base Window functions.

// NewWindow is equivalent to NewWindowBuilder().Build(backend, eventLoop).
func NewWindow(backend PlatformWindowBackend, eventLoop *EventLoopWindowTarget) (*Window, error) {
	builder := NewWindowBuilder()
	return builder.Build(backend, eventLoop)
}

// Id returns an identifier unique to the window.
func (w *Window) Id() WindowId {
	return WindowId{inner: w.window.Id()}
}

// ScaleFactor returns the scale factor mapping logical pixels to physical pixels.
func (w *Window) ScaleFactor() float64 {
	return w.window.ScaleFactor()
}

// RequestRedraw emits a RedrawRequested event in the associated event loop.
func (w *Window) RequestRedraw() {
	w.window.RequestRedraw()
}

// Position and size functions.

// InnerPosition returns the position of the top-left corner of the client area.
func (w *Window) InnerPosition() (dpi.PhysicalPosition, error) {
	return w.window.InnerPosition()
}

// OuterPosition returns the position of the top-left corner of the window.
func (w *Window) OuterPosition() (dpi.PhysicalPosition, error) {
	return w.window.OuterPosition()
}

// SetOuterPosition modifies the position of the window.
func (w *Window) SetOuterPosition(position dpi.Position) {
	w.window.SetOuterPosition(position)
}

// InnerSize returns the physical size of the window's client area.
func (w *Window) InnerSize() dpi.PhysicalSize {
	return w.window.InnerSize()
}

// SetInnerSize modifies the inner size of the window.
func (w *Window) SetInnerSize(size dpi.Size) {
	w.window.SetInnerSize(size)
}

// OuterSize returns the physical size of the entire window.
func (w *Window) OuterSize() dpi.PhysicalSize {
	return w.window.OuterSize()
}

// SetMinInnerSize sets a minimum dimension size for the window.
func (w *Window) SetMinInnerSize(minSize dpi.Size) {
	w.window.SetMinInnerSize(minSize)
}

// SetMaxInnerSize sets a maximum dimension size for the window.
func (w *Window) SetMaxInnerSize(maxSize dpi.Size) {
	w.window.SetMaxInnerSize(maxSize)
}

// SetInnerSizeConstraints sets inner size constraints for the window.
func (w *Window) SetInnerSizeConstraints(constraints WindowSizeConstraints) {
	w.window.SetInnerSizeConstraints(constraints)
}

// Misc. attribute functions.

func (w *Window) SetTitle(title string)           { w.window.SetTitle(title) }
func (w *Window) Title() string                   { return w.window.Title() }
func (w *Window) SetVisible(visible bool)         { w.window.SetVisible(visible) }
func (w *Window) SetFocus()                       { w.window.SetFocus() }
func (w *Window) SetFocusable(focusable bool)     { w.window.SetFocusable(focusable) }
func (w *Window) IsFocused() bool                 { return w.window.IsFocused() }
func (w *Window) IsAlwaysOnTop() bool             { return w.window.IsAlwaysOnTop() }
func (w *Window) SetResizable(resizable bool)     { w.window.SetResizable(resizable) }
func (w *Window) SetMinimizable(minimizable bool) { w.window.SetMinimizable(minimizable) }
func (w *Window) SetMaximizable(maximizable bool) { w.window.SetMaximizable(maximizable) }
func (w *Window) SetClosable(closable bool)       { w.window.SetClosable(closable) }
func (w *Window) SetMinimized(minimized bool)     { w.window.SetMinimized(minimized) }
func (w *Window) SetMaximized(maximized bool)     { w.window.SetMaximized(maximized) }
func (w *Window) IsMaximized() bool               { return w.window.IsMaximized() }
func (w *Window) IsMinimized() bool               { return w.window.IsMinimized() }
func (w *Window) IsVisible() bool                 { return w.window.IsVisible() }
func (w *Window) IsResizable() bool               { return w.window.IsResizable() }
func (w *Window) IsMinimizable() bool             { return w.window.IsMinimizable() }
func (w *Window) IsMaximizable() bool             { return w.window.IsMaximizable() }
func (w *Window) IsClosable() bool                { return w.window.IsClosable() }
func (w *Window) IsDecorated() bool               { return w.window.IsDecorated() }
func (w *Window) SetFullscreen(fullscreen *Fullscreen) error {
	return w.window.SetFullscreen(fullscreen)
}
func (w *Window) Fullscreen() *Fullscreen                   { return w.window.Fullscreen() }
func (w *Window) SetDecorations(decorations bool)           { w.window.SetDecorations(decorations) }
func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool)     { w.window.SetAlwaysOnBottom(alwaysOnBottom) }
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool)           { w.window.SetAlwaysOnTop(alwaysOnTop) }
func (w *Window) SetWindowIcon(windowIcon *Icon)            { w.window.SetWindowIcon(windowIcon) }
func (w *Window) SetImePosition(position dpi.Position)      { w.window.SetImePosition(position) }
func (w *Window) SetProgressBar(progress ProgressBarState)  { w.window.SetProgressBar(progress) }
func (w *Window) RequestUserAttention(t *UserAttentionType) { w.window.RequestUserAttention(t) }
func (w *Window) Theme() Theme                              { return w.window.Theme() }
func (w *Window) SetTheme(theme *Theme)                     { w.window.SetTheme(theme) }
func (w *Window) SetContentProtection(enabled bool)         { w.window.SetContentProtection(enabled) }
func (w *Window) SetVisibleOnAllWorkspaces(visible bool)    { w.window.SetVisibleOnAllWorkspaces(visible) }
func (w *Window) SetBackgroundColor(color *RGBA)            { w.window.SetBackgroundColor(color) }

// Cursor functions.

func (w *Window) SetCursorIcon(cursor CursorIcon) { w.window.SetCursorIcon(cursor) }
func (w *Window) SetCursorPosition(position dpi.Position) ExternalError {
	return w.window.SetCursorPosition(position)
}
func (w *Window) SetCursorGrab(grab bool) ExternalError { return w.window.SetCursorGrab(grab) }
func (w *Window) SetCursorVisible(visible bool)         { w.window.SetCursorVisible(visible) }
func (w *Window) DragWindow() ExternalError             { return w.window.DragWindow() }
func (w *Window) DragResizeWindow(dir ResizeDirection) ExternalError {
	return w.window.DragResizeWindow(dir)
}
func (w *Window) SetIgnoreCursorEvents(ignore bool) ExternalError {
	return w.window.SetIgnoreCursorEvents(ignore)
}
func (w *Window) CursorPosition() (dpi.PhysicalPositionF64, ExternalError) {
	return w.window.CursorPosition()
}

// Monitor info functions.

func (w *Window) CurrentMonitor() (MonitorHandle, bool) { return w.window.CurrentMonitor() }
func (w *Window) MonitorFromPoint(x, y float64) (MonitorHandle, bool) {
	return w.window.MonitorFromPoint(x, y)
}

func (w *Window) AvailableMonitors() []MonitorHandle {
	handles := w.window.AvailableMonitors()
	out := make([]MonitorHandle, len(handles))
	for i, inner := range handles {
		out[i] = MonitorHandle{inner: inner}
	}
	return out
}

func (w *Window) PrimaryMonitor() (MonitorHandle, bool) { return w.window.PrimaryMonitor() }

// CursorIcon describes the appearance of the mouse cursor.
type CursorIcon int

// CursorIcon variants in upstream order.
const (
	CursorIconDefault CursorIcon = iota
	CursorIconCrosshair
	CursorIconHand
	CursorIconArrow
	CursorIconMove
	CursorIconText
	CursorIconWait
	CursorIconHelp
	CursorIconProgress
	CursorIconNotAllowed
	CursorIconContextMenu
	CursorIconCell
	CursorIconVerticalText
	CursorIconAlias
	CursorIconCopy
	CursorIconNoDrop
	CursorIconGrab
	CursorIconGrabbing
	CursorIconAllScroll
	CursorIconZoomIn
	CursorIconZoomOut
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

// Fullscreen represents tao::window::Fullscreen.
// If Exclusive is non-nil it is Fullscreen::Exclusive; otherwise it is
// Fullscreen::Borderless(Monitor) where a nil Monitor means the current monitor.
type Fullscreen struct {
	Exclusive *VideoMode
	Monitor   *MonitorHandle
}

// IsExclusive reports whether f represents Fullscreen::Exclusive.
func (f *Fullscreen) IsExclusive() bool { return f != nil && f.Exclusive != nil }

// IsBorderless reports whether f represents Fullscreen::Borderless.
func (f *Fullscreen) IsBorderless() bool { return f != nil && f.Exclusive == nil }

// Equal reports whether f and o represent the same fullscreen mode.
func (f *Fullscreen) Equal(o *Fullscreen) bool {
	if f == nil || o == nil {
		return f == o
	}
	if f.IsExclusive() || o.IsExclusive() {
		return f.IsExclusive() && o.IsExclusive() && f.Exclusive.Equal(*o.Exclusive)
	}
	if f.Monitor == nil || o.Monitor == nil {
		return f.Monitor == o.Monitor
	}
	return f.Monitor.Equal(*o.Monitor)
}

// Theme represents tao::window::Theme.
type Theme int

// Theme variants in upstream order.
const (
	ThemeLight Theme = iota
	ThemeDark
)

// DefaultTheme returns Theme::default() (Light).
func DefaultTheme() Theme { return ThemeLight }

// UserAttentionType represents tao::window::UserAttentionType.
type UserAttentionType int

// UserAttentionType variants in upstream order.
const (
	UserAttentionTypeCritical UserAttentionType = iota
	UserAttentionTypeInformational
)

// DefaultUserAttentionType returns UserAttentionType::default() (Informational).
func DefaultUserAttentionType() UserAttentionType { return UserAttentionTypeInformational }

// WindowSizeConstraints holds optional min/max width and height constraints.
type WindowSizeConstraints struct {
	MinWidth  dpi.PixelUnit
	MinHeight dpi.PixelUnit
	MaxWidth  dpi.PixelUnit
	MaxHeight dpi.PixelUnit
}

// NewWindowSizeConstraints constructs a WindowSizeConstraints value.
func NewWindowSizeConstraints(minWidth, minHeight, maxWidth, maxHeight dpi.PixelUnit) WindowSizeConstraints {
	return WindowSizeConstraints{
		MinWidth:  minWidth,
		MinHeight: minHeight,
		MaxWidth:  maxWidth,
		MaxHeight: maxHeight,
	}
}

// HasMin reports whether MinWidth or MinHeight is set.
func (c WindowSizeConstraints) HasMin() bool {
	return c.MinWidth != nil || c.MinHeight != nil
}

// HasMax reports whether MaxWidth or MaxHeight is set.
func (c WindowSizeConstraints) HasMax() bool {
	return c.MaxWidth != nil || c.MaxHeight != nil
}

func unitOrDefault(u, fallback dpi.PixelUnit) dpi.PixelUnit {
	if u != nil {
		return u
	}
	return fallback
}

// MinSizePhysical returns a physical size representing the minimum constraints,
// falling back to PixelUnitMin() for unset values.
func (c WindowSizeConstraints) MinSizePhysical(scaleFactor float64) (dpi.PhysicalSize, error) {
	w, err := unitOrDefault(c.MinWidth, dpi.PixelUnitMin()).ToPhysicalU32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	h, err := unitOrDefault(c.MinHeight, dpi.PixelUnitMin()).ToPhysicalU32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{Width: w.Value, Height: h.Value}, nil
}

// MinSizePhysicalI32 returns a PhysicalSize<i32> representing the minimum
// constraints, falling back to PixelUnitMin() for unset values.
func (c WindowSizeConstraints) MinSizePhysicalI32(scaleFactor float64) (dpi.PhysicalSizeI32, error) {
	w, err := unitOrDefault(c.MinWidth, dpi.PixelUnitMin()).ToPhysicalI32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeI32{}, err
	}
	h, err := unitOrDefault(c.MinHeight, dpi.PixelUnitMin()).ToPhysicalI32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeI32{}, err
	}
	return dpi.PhysicalSizeI32{Width: w.Value, Height: h.Value}, nil
}

// MinSizePhysicalF64 returns a PhysicalSize<f64> representing the minimum
// constraints, falling back to PixelUnitMin() for unset values.
func (c WindowSizeConstraints) MinSizePhysicalF64(scaleFactor float64) (dpi.PhysicalSizeF64, error) {
	w, err := unitOrDefault(c.MinWidth, dpi.PixelUnitMin()).ToPhysicalF64(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeF64{}, err
	}
	h, err := unitOrDefault(c.MinHeight, dpi.PixelUnitMin()).ToPhysicalF64(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeF64{}, err
	}
	return dpi.PhysicalSizeF64{Width: w.Value, Height: h.Value}, nil
}

// MinSizeLogical returns a logical size representing the minimum constraints,
// falling back to PixelUnitMin() for unset values.
func (c WindowSizeConstraints) MinSizeLogical(scaleFactor float64) (dpi.LogicalSize, error) {
	w, err := unitOrDefault(c.MinWidth, dpi.PixelUnitMin()).ToLogicalF64(scaleFactor)
	if err != nil {
		return dpi.LogicalSize{}, err
	}
	h, err := unitOrDefault(c.MinHeight, dpi.PixelUnitMin()).ToLogicalF64(scaleFactor)
	if err != nil {
		return dpi.LogicalSize{}, err
	}
	return dpi.LogicalSize{Width: w.Value, Height: h.Value}, nil
}

// MaxSizePhysical returns a physical size representing the maximum constraints,
// falling back to PixelUnitMax() for unset values.
func (c WindowSizeConstraints) MaxSizePhysical(scaleFactor float64) (dpi.PhysicalSize, error) {
	w, err := unitOrDefault(c.MaxWidth, dpi.PixelUnitMax()).ToPhysicalU32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, dpi.PixelUnitMax()).ToPhysicalU32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{Width: w.Value, Height: h.Value}, nil
}

// MaxSizePhysicalI32 returns a PhysicalSize<i32> representing the maximum
// constraints, falling back to PixelUnitMax() for unset values.
func (c WindowSizeConstraints) MaxSizePhysicalI32(scaleFactor float64) (dpi.PhysicalSizeI32, error) {
	w, err := unitOrDefault(c.MaxWidth, dpi.PixelUnitMax()).ToPhysicalI32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeI32{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, dpi.PixelUnitMax()).ToPhysicalI32(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeI32{}, err
	}
	return dpi.PhysicalSizeI32{Width: w.Value, Height: h.Value}, nil
}

// MaxSizePhysicalF64 returns a PhysicalSize<f64> representing the maximum
// constraints, falling back to PixelUnitMax() for unset values.
func (c WindowSizeConstraints) MaxSizePhysicalF64(scaleFactor float64) (dpi.PhysicalSizeF64, error) {
	w, err := unitOrDefault(c.MaxWidth, dpi.PixelUnitMax()).ToPhysicalF64(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeF64{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, dpi.PixelUnitMax()).ToPhysicalF64(scaleFactor)
	if err != nil {
		return dpi.PhysicalSizeF64{}, err
	}
	return dpi.PhysicalSizeF64{Width: w.Value, Height: h.Value}, nil
}

// MaxSizeLogical returns a logical size representing the maximum constraints,
// falling back to PixelUnitMax() for unset values.
func (c WindowSizeConstraints) MaxSizeLogical(scaleFactor float64) (dpi.LogicalSize, error) {
	w, err := unitOrDefault(c.MaxWidth, dpi.PixelUnitMax()).ToLogicalF64(scaleFactor)
	if err != nil {
		return dpi.LogicalSize{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, dpi.PixelUnitMax()).ToLogicalF64(scaleFactor)
	if err != nil {
		return dpi.LogicalSize{}, err
	}
	return dpi.LogicalSize{Width: w.Value, Height: h.Value}, nil
}

// Clamp clamps desiredSize based on the constraints set.
func (c WindowSizeConstraints) Clamp(desiredSize dpi.Size, scaleFactor float64) (dpi.Size, error) {
	minSize, err := c.MinSizePhysicalF64(scaleFactor)
	if err != nil {
		return nil, err
	}
	maxSize, err := c.MaxSizePhysicalF64(scaleFactor)
	if err != nil {
		return nil, err
	}
	// Upstream converts PhysicalSize<f64> into Size::Physical(PhysicalSize<u32>)
	// before calling Size::clamp, which rounds and saturates each bound.
	minU32 := dpi.PhysicalSize{Width: dpi.PixelU32(minSize.Width), Height: dpi.PixelU32(minSize.Height)}
	maxU32 := dpi.PhysicalSize{Width: dpi.PixelU32(maxSize.Width), Height: dpi.PixelU32(maxSize.Height)}
	return dpi.SizeClamp(desiredSize, minU32, maxU32, scaleFactor)
}

// ResizeDirection defines the orientation that a window resize will be performed.
type ResizeDirection int

// ResizeDirection variants in upstream order.
const (
	ResizeDirectionEast ResizeDirection = iota
	ResizeDirectionNorth
	ResizeDirectionNorthEast
	ResizeDirectionNorthWest
	ResizeDirectionSouth
	ResizeDirectionSouthEast
	ResizeDirectionSouthWest
	ResizeDirectionWest
)

// HitTest is tao::window::hit_test (upstream: windows, linux).
// A point outside the window still hits the nearest edge, and overlapping
// opposite edges return (_, false).
func HitTest(left, top, right, bottom, cx, cy, borderX, borderY int32) (ResizeDirection, bool) {
	const (
		bitLeft        = 0b0001
		bitRight       = 0b0010
		bitTop         = 0b0100
		bitBottom      = 0b1000
		bitTopLeft     = bitTop | bitLeft
		bitTopRight    = bitTop | bitRight
		bitBottomLeft  = bitBottom | bitLeft
		bitBottomRight = bitBottom | bitRight
	)

	var result int
	if cx < left+borderX {
		result |= bitLeft
	}
	if cx >= right-borderX {
		result |= bitRight
	}
	if cy < top+borderY {
		result |= bitTop
	}
	if cy >= bottom-borderY {
		result |= bitBottom
	}

	switch result {
	case bitLeft:
		return ResizeDirectionWest, true
	case bitRight:
		return ResizeDirectionEast, true
	case bitTop:
		return ResizeDirectionNorth, true
	case bitBottom:
		return ResizeDirectionSouth, true
	case bitTopLeft:
		return ResizeDirectionNorthWest, true
	case bitTopRight:
		return ResizeDirectionNorthEast, true
	case bitBottomLeft:
		return ResizeDirectionSouthWest, true
	case bitBottomRight:
		return ResizeDirectionSouthEast, true
	default:
		return 0, false
	}
}

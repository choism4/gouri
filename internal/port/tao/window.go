// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/window.rs.
//
// Duplicate note: internal/port/tao/platform_impl/windows/window.go already
// defines its own Fullscreen struct for slice 0. Slice 3 leaves it untouched.
//
// Missing / deferred items:
// - raw-window-handle (rwh_04, rwh_05, rwh_06) trait impls are Rust crate
//   interop and not translated.
// - Drop::drop is represented as Close() per port/ARCHITECTURE.md.

package tao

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
	isPlatformWindowId()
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
type PlatformWindow interface {
	Id() PlatformWindowId
	ScaleFactor() float64
	RequestRedraw()

	InnerPosition() (PhysicalPosition, error)
	OuterPosition() (PhysicalPosition, error)
	SetOuterPosition(position Position)
	InnerSize() PhysicalSize
	SetInnerSize(size Size)
	OuterSize() PhysicalSize
	SetMinInnerSize(minSize Size)
	SetMaxInnerSize(maxSize Size)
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
	SetFullscreen(fullscreen *Fullscreen)
	Fullscreen() *Fullscreen
	SetDecorations(decorations bool)
	SetAlwaysOnBottom(alwaysOnBottom bool)
	SetAlwaysOnTop(alwaysOnTop bool)
	SetWindowIcon(windowIcon *Icon)
	SetImePosition(position Position)
	SetProgressBar(progress ProgressBarState)
	RequestUserAttention(requestType *UserAttentionType)
	Theme() Theme
	SetTheme(theme *Theme)
	SetContentProtection(enabled bool)
	SetVisibleOnAllWorkspaces(visible bool)
	SetBackgroundColor(color *RGBA)

	SetCursorIcon(cursor CursorIcon)
	SetCursorPosition(position Position) ExternalError
	SetCursorGrab(grab bool) ExternalError
	SetCursorVisible(visible bool)
	DragWindow() ExternalError
	DragResizeWindow(direction ResizeDirection) ExternalError
	SetIgnoreCursorEvents(ignore bool) ExternalError
	CursorPosition() (PhysicalPositionF64, ExternalError)

	CurrentMonitor() (MonitorHandle, bool)
	MonitorFromPoint(x, y float64) (MonitorHandle, bool)
	AvailableMonitors() []PlatformMonitorHandle
	PrimaryMonitor() (MonitorHandle, bool)
}

// Window represents a window.
type Window struct {
	window PlatformWindow
}

func (Window) String() string {
	return "Window { .. }"
}

// Close matches Window's Drop implementation: if the window is in exclusive
// fullscreen, it restores the desktop video mode by calling SetFullscreen(nil).
func (w *Window) Close() {
	if w == nil || w.window == nil {
		return
	}
	if fs := w.Fullscreen(); fs != nil && fs.IsExclusive() {
		w.SetFullscreen(nil)
	}
}

// RGBA is a color in RGBA format with each component in 0..255 inclusive.
type RGBA struct {
	R, G, B, A uint8
}

// WindowId is a unique identifier for a window.
type WindowId struct {
	inner PlatformWindowId
}

// WindowIdDummy returns a dummy WindowId produced by dummyFn.
func WindowIdDummy(dummyFn func() PlatformWindowId) WindowId {
	return WindowId{inner: dummyFn()}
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

	platformSpecific PlatformSpecificWindowBuilderAttributes
}

// WindowAttributes holds the attributes used when creating a window.
type WindowAttributes struct {
	InnerSize              Size
	InnerSizeConstraints   WindowSizeConstraints
	Position               Position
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
func (b WindowBuilder) WithInnerSize(size Size) WindowBuilder {
	b.Window.InnerSize = size
	return b
}

// WithMinInnerSize sets a minimum dimension size for the window.
func (b WindowBuilder) WithMinInnerSize(minSize Size) WindowBuilder {
	width, height := extractWidthHeight(minSize)
	b.Window.InnerSizeConstraints.MinWidth = width
	b.Window.InnerSizeConstraints.MinHeight = height
	return b
}

// WithMaxInnerSize sets a maximum dimension size for the window.
func (b WindowBuilder) WithMaxInnerSize(maxSize Size) WindowBuilder {
	width, height := extractWidthHeight(maxSize)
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
func (b WindowBuilder) WithPosition(position Position) WindowBuilder {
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

// WithFullscreen sets the window fullscreen state.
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

// WithWindowIcon sets the window icon.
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
	window, err := backend.NewWindow(windowTarget.p, b.Window, b.platformSpecific)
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
func (w *Window) InnerPosition() (PhysicalPosition, error) {
	return w.window.InnerPosition()
}

// OuterPosition returns the position of the top-left corner of the window.
func (w *Window) OuterPosition() (PhysicalPosition, error) {
	return w.window.OuterPosition()
}

// SetOuterPosition modifies the position of the window.
func (w *Window) SetOuterPosition(position Position) {
	w.window.SetOuterPosition(position)
}

// InnerSize returns the physical size of the window's client area.
func (w *Window) InnerSize() PhysicalSize {
	return w.window.InnerSize()
}

// SetInnerSize modifies the inner size of the window.
func (w *Window) SetInnerSize(size Size) {
	w.window.SetInnerSize(size)
}

// OuterSize returns the physical size of the entire window.
func (w *Window) OuterSize() PhysicalSize {
	return w.window.OuterSize()
}

// SetMinInnerSize sets a minimum dimension size for the window.
func (w *Window) SetMinInnerSize(minSize Size) {
	w.window.SetMinInnerSize(minSize)
}

// SetMaxInnerSize sets a maximum dimension size for the window.
func (w *Window) SetMaxInnerSize(maxSize Size) {
	w.window.SetMaxInnerSize(maxSize)
}

// SetInnerSizeConstraints sets inner size constraints for the window.
func (w *Window) SetInnerSizeConstraints(constraints WindowSizeConstraints) {
	w.window.SetInnerSizeConstraints(constraints)
}

// Misc. attribute functions.

func (w *Window) SetTitle(title string)                     { w.window.SetTitle(title) }
func (w *Window) Title() string                             { return w.window.Title() }
func (w *Window) SetVisible(visible bool)                   { w.window.SetVisible(visible) }
func (w *Window) SetFocus()                                 { w.window.SetFocus() }
func (w *Window) SetFocusable(focusable bool)               { w.window.SetFocusable(focusable) }
func (w *Window) IsFocused() bool                           { return w.window.IsFocused() }
func (w *Window) IsAlwaysOnTop() bool                       { return w.window.IsAlwaysOnTop() }
func (w *Window) SetResizable(resizable bool)               { w.window.SetResizable(resizable) }
func (w *Window) SetMinimizable(minimizable bool)           { w.window.SetMinimizable(minimizable) }
func (w *Window) SetMaximizable(maximizable bool)           { w.window.SetMaximizable(maximizable) }
func (w *Window) SetClosable(closable bool)                 { w.window.SetClosable(closable) }
func (w *Window) SetMinimized(minimized bool)               { w.window.SetMinimized(minimized) }
func (w *Window) SetMaximized(maximized bool)               { w.window.SetMaximized(maximized) }
func (w *Window) IsMaximized() bool                         { return w.window.IsMaximized() }
func (w *Window) IsMinimized() bool                         { return w.window.IsMinimized() }
func (w *Window) IsVisible() bool                           { return w.window.IsVisible() }
func (w *Window) IsResizable() bool                         { return w.window.IsResizable() }
func (w *Window) IsMinimizable() bool                       { return w.window.IsMinimizable() }
func (w *Window) IsMaximizable() bool                       { return w.window.IsMaximizable() }
func (w *Window) IsClosable() bool                          { return w.window.IsClosable() }
func (w *Window) IsDecorated() bool                         { return w.window.IsDecorated() }
func (w *Window) SetFullscreen(fullscreen *Fullscreen)      { w.window.SetFullscreen(fullscreen) }
func (w *Window) Fullscreen() *Fullscreen                   { return w.window.Fullscreen() }
func (w *Window) SetDecorations(decorations bool)           { w.window.SetDecorations(decorations) }
func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool)     { w.window.SetAlwaysOnBottom(alwaysOnBottom) }
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool)           { w.window.SetAlwaysOnTop(alwaysOnTop) }
func (w *Window) SetWindowIcon(windowIcon *Icon)            { w.window.SetWindowIcon(windowIcon) }
func (w *Window) SetImePosition(position Position)          { w.window.SetImePosition(position) }
func (w *Window) SetProgressBar(progress ProgressBarState)  { w.window.SetProgressBar(progress) }
func (w *Window) RequestUserAttention(t *UserAttentionType) { w.window.RequestUserAttention(t) }
func (w *Window) Theme() Theme                              { return w.window.Theme() }
func (w *Window) SetTheme(theme *Theme)                     { w.window.SetTheme(theme) }
func (w *Window) SetContentProtection(enabled bool)         { w.window.SetContentProtection(enabled) }
func (w *Window) SetVisibleOnAllWorkspaces(visible bool)    { w.window.SetVisibleOnAllWorkspaces(visible) }
func (w *Window) SetBackgroundColor(color *RGBA)            { w.window.SetBackgroundColor(color) }

// Cursor functions.

func (w *Window) SetCursorIcon(cursor CursorIcon) { w.window.SetCursorIcon(cursor) }
func (w *Window) SetCursorPosition(position Position) ExternalError {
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
func (w *Window) CursorPosition() (PhysicalPositionF64, ExternalError) {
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
	MinWidth  PixelUnit
	MinHeight PixelUnit
	MaxWidth  PixelUnit
	MaxHeight PixelUnit
}

// NewWindowSizeConstraints constructs a WindowSizeConstraints value.
func NewWindowSizeConstraints(minWidth, minHeight, maxWidth, maxHeight PixelUnit) WindowSizeConstraints {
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

func unitOrDefault(u, fallback PixelUnit) PixelUnit {
	if u != nil {
		return u
	}
	return fallback
}

// MinSizePhysical returns a physical size representing the minimum constraints,
// falling back to PixelUnitMin for unset values.
func (c WindowSizeConstraints) MinSizePhysical(scaleFactor float64) (PhysicalSize, error) {
	w, err := unitOrDefault(c.MinWidth, PixelUnitMin).ToPhysicalU32(scaleFactor)
	if err != nil {
		return PhysicalSize{}, err
	}
	h, err := unitOrDefault(c.MinHeight, PixelUnitMin).ToPhysicalU32(scaleFactor)
	if err != nil {
		return PhysicalSize{}, err
	}
	return PhysicalSize{Width: w.Value, Height: h.Value}, nil
}

// MinSizePhysicalF64 returns a PhysicalSize<f64> representing the minimum
// constraints, falling back to PixelUnitMin for unset values.
func (c WindowSizeConstraints) MinSizePhysicalF64(scaleFactor float64) (PhysicalSizeF64, error) {
	w, err := unitOrDefault(c.MinWidth, PixelUnitMin).ToPhysicalF64(scaleFactor)
	if err != nil {
		return PhysicalSizeF64{}, err
	}
	h, err := unitOrDefault(c.MinHeight, PixelUnitMin).ToPhysicalF64(scaleFactor)
	if err != nil {
		return PhysicalSizeF64{}, err
	}
	return PhysicalSizeF64{Width: w.Value, Height: h.Value}, nil
}

// MinSizeLogical returns a logical size representing the minimum constraints,
// falling back to PixelUnitMin for unset values.
func (c WindowSizeConstraints) MinSizeLogical(scaleFactor float64) (LogicalSize, error) {
	w, err := unitOrDefault(c.MinWidth, PixelUnitMin).ToLogicalF64(scaleFactor)
	if err != nil {
		return LogicalSize{}, err
	}
	h, err := unitOrDefault(c.MinHeight, PixelUnitMin).ToLogicalF64(scaleFactor)
	if err != nil {
		return LogicalSize{}, err
	}
	return LogicalSize{Width: w.Value, Height: h.Value}, nil
}

// MaxSizePhysical returns a physical size representing the maximum constraints,
// falling back to PixelUnitMax for unset values.
func (c WindowSizeConstraints) MaxSizePhysical(scaleFactor float64) (PhysicalSize, error) {
	w, err := unitOrDefault(c.MaxWidth, PixelUnitMax).ToPhysicalU32(scaleFactor)
	if err != nil {
		return PhysicalSize{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, PixelUnitMax).ToPhysicalU32(scaleFactor)
	if err != nil {
		return PhysicalSize{}, err
	}
	return PhysicalSize{Width: w.Value, Height: h.Value}, nil
}

// MaxSizePhysicalF64 returns a PhysicalSize<f64> representing the maximum
// constraints, falling back to PixelUnitMax for unset values.
func (c WindowSizeConstraints) MaxSizePhysicalF64(scaleFactor float64) (PhysicalSizeF64, error) {
	w, err := unitOrDefault(c.MaxWidth, PixelUnitMax).ToPhysicalF64(scaleFactor)
	if err != nil {
		return PhysicalSizeF64{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, PixelUnitMax).ToPhysicalF64(scaleFactor)
	if err != nil {
		return PhysicalSizeF64{}, err
	}
	return PhysicalSizeF64{Width: w.Value, Height: h.Value}, nil
}

// MaxSizeLogical returns a logical size representing the maximum constraints,
// falling back to PixelUnitMax for unset values.
func (c WindowSizeConstraints) MaxSizeLogical(scaleFactor float64) (LogicalSize, error) {
	w, err := unitOrDefault(c.MaxWidth, PixelUnitMax).ToLogicalF64(scaleFactor)
	if err != nil {
		return LogicalSize{}, err
	}
	h, err := unitOrDefault(c.MaxHeight, PixelUnitMax).ToLogicalF64(scaleFactor)
	if err != nil {
		return LogicalSize{}, err
	}
	return LogicalSize{Width: w.Value, Height: h.Value}, nil
}

// Clamp clamps desiredSize based on the constraints set.
func (c WindowSizeConstraints) Clamp(desiredSize Size, scaleFactor float64) (Size, error) {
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
	minU32 := PhysicalSize{Width: pixelU32(minSize.Width), Height: pixelU32(minSize.Height)}
	maxU32 := PhysicalSize{Width: pixelU32(maxSize.Width), Height: pixelU32(maxSize.Height)}
	return SizeClamp(desiredSize, minU32, maxU32, scaleFactor)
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

// hitTest is tao::window::hit_test (upstream: windows, linux).
// A point outside the window still hits the nearest edge, and overlapping
// opposite edges return (_, false).
func hitTest(left, top, right, bottom, cx, cy, borderX, borderY int32) (ResizeDirection, bool) {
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

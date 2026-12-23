// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/window_delegate.rs: creation and
// the application's theme. The rest of the file is in window_delegate.go.

package macos

import (
	"errors"
	"log/slog"
	"math"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// PlatformSpecificWindowBuilderAttributes are the options only macOS has.
type PlatformSpecificWindowBuilderAttributes struct {
	Parent                    ID // an NSWindow that outlives the call, 0 for none
	MovableByWindowBackground bool
	TitlebarTransparent       bool
	TitleHidden               bool
	TitlebarHidden            bool
	TitlebarButtonsHidden     bool
	FullsizeContentView       bool
	ResizeIncrements          *dpi.LogicalSize
	DisallowHidpi             bool
	HasShadow                 bool
	TrafficLightInset         dpi.Position
	AutomaticTabbing          bool
	TabbingIdentifier         *string
}

// DefaultPlatformSpecificWindowBuilderAttributes is Default for
// PlatformSpecificWindowBuilderAttributes.
func DefaultPlatformSpecificWindowBuilderAttributes() PlatformSpecificWindowBuilderAttributes {
	return PlatformSpecificWindowBuilderAttributes{HasShadow: true, AutomaticTabbing: true}
}

// createView returns an owned view.
func createView(nsWindow ID, plAttribs *PlatformSpecificWindowBuilderAttributes) (ID, error) {
	nsView := newView(nsWindow)
	if nsView == 0 {
		return 0, errors.New("the view cannot be created")
	}
	if !plAttribs.DisallowHidpi {
		sys.ViewSetWantsBestResolutionOpenGLSurface(nsView, true)
	}

	if plAttribs.TrafficLightInset != nil {
		scaleFactor := sys.WindowBackingScaleFactor(nsWindow)
		position := orZero(plAttribs.TrafficLightInset.ToLogicalF64(scaleFactor))
		views[nsView].trafficLightInset = &position
	}

	// On Mojave, views automatically become layer-backed shortly after being added to
	// a window. Changing the layer-backedness of a view breaks the association between
	// the view and its associated OpenGL context. To work around this, on Mojave we
	// explicitly make the view layer-backed up front so that AppKit doesn't do it
	// itself and break the association with its context.
	if math.Floor(sys.AppKitVersionNumber()) > NSAppKitVersionNumber10_12 {
		sys.ViewSetWantsLayer(nsView, true)
	}

	return nsView, nil
}

// mainScreen returns an owned screen. Upstream panics if there is none.
func mainScreen() (ID, error) {
	if screen := sys.MainScreen(); screen != 0 {
		return screen, nil
	}
	return 0, errNoScreen
}

// screenForPosition is the screen at position, or the main one.
func screenForPosition(position dpi.Position) (ID, error) {
	if position != nil {
		if screen := screenFromPosition(position); screen != 0 {
			return screen, nil
		}
	}
	return mainScreen()
}

// initialFrame is the content rectangle of the new window, and whether it is that of a
// screen because the window starts in fullscreen.
func initialFrame(attrs *tao.WindowAttributes) (frame NSRect, fullscreen bool, err error) {
	if attrs.Fullscreen != nil {
		monitor, onCurrent, err := fullscreenMonitor(attrs.Fullscreen)
		if err != nil {
			return NSRect{}, false, err
		}
		var screen ID
		if onCurrent {
			screen, err = screenForPosition(attrs.Position)
		} else if screen = monitor.nsScreen(); screen == 0 {
			screen, err = mainScreen()
		}
		if err != nil {
			return NSRect{}, false, err
		}
		defer sys.Release(screen)
		return sys.ScreenFrame(screen), true, nil
	}

	screen, err := screenForPosition(attrs.Position)
	if err != nil {
		return NSRect{}, false, err
	}
	scaleFactor := sys.ScreenBackingScaleFactor(screen)
	sys.Release(screen)

	var desiredSize dpi.Size = dpi.PhysicalSize{Width: 800, Height: 600}
	if attrs.InnerSize != nil {
		desiredSize = attrs.InnerSize
	}
	clamped, err := attrs.InnerSizeConstraints.Clamp(desiredSize, scaleFactor)
	if err != nil {
		return NSRect{}, false, err
	}
	size, err := clamped.ToLogicalF64(scaleFactor)
	if err != nil {
		return NSRect{}, false, err
	}
	var origin NSPoint // This value is ignored by calling win.center() below
	if attrs.Position != nil {
		position, err := attrs.Position.ToLogicalF64(scaleFactor)
		if err != nil {
			return NSRect{}, false, err
		}
		// macOS wants the position of the bottom left corner,
		// but caller is setting the position of top left corner
		origin = windowPosition(position)
		origin.Y -= size.Height
	}
	return NSRect{Origin: origin, Size: NSSize{Width: size.Width, Height: size.Height}}, false, nil
}

// createWindow returns an owned window.
func createWindow(attrs *tao.WindowAttributes, plAttrs *PlatformSpecificWindowBuilderAttributes) (ID, error) {
	frame, fullscreen, err := initialFrame(attrs)
	if err != nil {
		return 0, err
	}

	var masks NSWindowStyleMask
	if !attrs.Decorations && !fullscreen || plAttrs.TitlebarHidden {
		// Resizable window without a titlebar or borders
		// if decorations is set to false, ignore pl_attrs
		masks = NSWindowStyleMaskBorderless |
			NSWindowStyleMaskResizable |
			NSWindowStyleMaskMiniaturizable
	} else {
		// default case, resizable window with titlebar and titlebar buttons
		masks = NSWindowStyleMaskClosable |
			NSWindowStyleMaskMiniaturizable |
			NSWindowStyleMaskResizable |
			NSWindowStyleMaskTitled
	}

	if !attrs.Resizable {
		masks &^= NSWindowStyleMaskResizable
	}

	if !attrs.Minimizable {
		masks &^= NSWindowStyleMaskMiniaturizable
	}

	if !attrs.Closable {
		masks &^= NSWindowStyleMaskClosable
	}

	if plAttrs.FullsizeContentView {
		masks |= NSWindowStyleMaskFullSizeContentView
	}

	// The state has to be there before init, which already calls the methods.
	allocated := sys.AllocTaoWindow()
	if allocated == 0 {
		return 0, errors.New("the window cannot be allocated")
	}
	windows[allocated] = &WindowState{
		self:        allocated,
		focusable:   attrs.Focusable,
		maximizable: attrs.Maximizable,
	}
	nsWindow := sys.InitTaoWindow(allocated, frame, masks)
	if nsWindow != allocated {
		moveState(windows, allocated, nsWindow, func(s *WindowState) { s.self = nsWindow })
	}
	if nsWindow == 0 {
		return 0, errors.New("the window cannot be created")
	}

	sys.WindowSetReleasedWhenClosed(nsWindow, false)
	sys.WindowSetTitle(nsWindow, attrs.Title)
	sys.WindowSetAcceptsMouseMovedEvents(nsWindow, true)

	if plAttrs.TitlebarTransparent {
		sys.WindowSetTitlebarAppearsTransparent(nsWindow, true)
	}
	if plAttrs.TitleHidden {
		sys.WindowSetTitleVisibility(nsWindow, NSWindowTitleHidden)
	}
	if plAttrs.TitlebarButtonsHidden {
		for _, titlebarButton := range []NSWindowButton{
			NSWindowFullScreenButton,
			NSWindowMiniaturizeButton,
			NSWindowCloseButton,
			NSWindowZoomButton,
		} {
			if button := sys.WindowStandardWindowButton(nsWindow, titlebarButton); button != 0 {
				sys.ViewSetHidden(button, true)
				sys.Release(button)
			}
		}
	}
	if plAttrs.MovableByWindowBackground {
		sys.WindowSetMovableByWindowBackground(nsWindow, true)
	}

	if attrs.AlwaysOnTop {
		sys.WindowSetLevel(nsWindow, int(NSFloatingWindowLevel))
	}

	if attrs.AlwaysOnBottom {
		sys.WindowSetLevel(nsWindow, int(BelowNormalWindowLevel))
	}

	if attrs.ContentProtection {
		sys.WindowSetSharingType(nsWindow, NSWindowSharingNone)
	}

	if !attrs.Maximizable {
		if button := sys.WindowStandardWindowButton(nsWindow, NSWindowZoomButton); button != 0 {
			sys.ControlSetEnabled(button, false)
			sys.Release(button)
		}
	}

	if increments := plAttrs.ResizeIncrements; increments != nil {
		if increments.Width >= 1 && increments.Height >= 1 {
			sys.WindowSetResizeIncrements(nsWindow, NSSize{Width: increments.Width, Height: increments.Height})
		}
	}

	if plAttrs.Parent != 0 && !windows[nsWindow].closed {
		sys.WindowAddChildWindow(plAttrs.Parent, nsWindow, NSWindowAbove)
	}

	if !plAttrs.AutomaticTabbing {
		sys.SetAllowsAutomaticWindowTabbing(false)
	}

	if plAttrs.TabbingIdentifier != nil {
		sys.WindowSetTabbingIdentifier(nsWindow, *plAttrs.TabbingIdentifier)
	}

	if !plAttrs.HasShadow {
		sys.WindowSetHasShadow(nsWindow, false)
	}
	if attrs.Position == nil {
		sys.WindowCenter(nsWindow)
	}

	return nsWindow, nil
}

// screenFromPosition returns the screen that contains position, owned by the caller, or 0.
func screenFromPosition(position dpi.Position) ID {
	for _, m := range availableMonitors() {
		monitorPos := m.Position()
		monitorSize := m.Size()

		windowPosition := orZero(position.ToPhysicalI32(m.ScaleFactor()))

		isInMonitor := monitorPos.X <= windowPosition.X &&
			windowPosition.X < monitorPos.X+int32(monitorSize.Width) &&
			monitorPos.Y <= windowPosition.Y &&
			windowPosition.Y < monitorPos.Y+int32(monitorSize.Height)
		if isInMonitor {
			return m.nsScreen()
		}
	}
	return 0
}

const (
	appearanceAqua     = "NSAppearanceNameAqua"
	appearanceDarkAqua = "NSAppearanceNameDarkAqua"
)

func getNSTheme() tao.Theme {
	if !sys.AppRespondsToEffectiveAppearance() {
		return tao.ThemeLight
	}
	if sys.AppBestMatchForEffectiveAppearance([]string{appearanceAqua, appearanceDarkAqua}) == appearanceDarkAqua {
		return tao.ThemeDark
	}
	return tao.ThemeLight
}

// setNSTheme sets the appearance of the whole application, nil for that of the system.
func setNSTheme(theme *tao.Theme) {
	if !sys.AppRespondsToEffectiveAppearance() {
		return
	}
	name := ""
	if theme != nil {
		name = appearanceAqua
		if *theme == tao.ThemeDark {
			name = appearanceDarkAqua
		}
	}
	sys.AppSetAppearanceNamed(name)
}

// closeWindow closes a window that has no delegate, unless it is closed already.
func closeWindow(nsWindow ID) {
	if !windows[nsWindow].closed {
		sys.WindowClose(nsWindow)
	}
}

// newWindowDelegate is WindowDelegate::new. It returns an owned delegate with a window that
// is open, or an error and nothing.
func newWindowDelegate(winAttribs tao.WindowAttributes, plAttribs PlatformSpecificWindowBuilderAttributes) (ID, error) {
	// Fullscreen state is set
	// indirectly by us calling `set_fullscreen` below, causing handlers in
	// `WindowDelegate` to update the state.
	fullscreen, err := cloneFullscreen(winAttribs.Fullscreen)
	if err != nil {
		return 0, err
	}
	fullscreenOwned := true
	defer func() {
		if fullscreenOwned {
			closeFullscreen(fullscreen)
		}
	}()

	nsWindow, err := createWindow(&winAttribs, &plAttribs)
	if err != nil {
		return 0, err
	}
	defer sys.Release(nsWindow)
	nsView, err := createView(nsWindow, &plAttribs)
	if err != nil {
		closeWindow(nsWindow)
		return 0, err
	}

	// Configure the new view as the "key view" for the window
	sys.WindowSetContentView(nsWindow, nsView)
	sys.WindowSetInitialFirstResponder(nsWindow, nsView)

	inputContext := createInputContext(nsView)

	scaleFactor := sys.WindowBackingScaleFactor(nsWindow)

	if winAttribs.Transparent {
		sys.WindowSetOpaque(nsWindow, false)
	}

	if winAttribs.Transparent || winAttribs.BackgroundColor != nil {
		color := nsColor(winAttribs.BackgroundColor, true)
		sys.WindowSetBackgroundColor(nsWindow, color)
		sys.Release(color)
	}

	if winAttribs.InnerSizeConstraints.HasMin() {
		setMinInnerSize(nsWindow, orZero(winAttribs.InnerSizeConstraints.MinSizeLogical(scaleFactor)), never)
	}
	if winAttribs.InnerSizeConstraints.HasMax() {
		setMaxInnerSize(nsWindow, orZero(winAttribs.InnerSizeConstraints.MaxSizeLogical(scaleFactor)), never)
	}

	// register for drag and drop operations.
	sys.WindowRegisterForDraggedFilenames(nsWindow)

	d := &WindowDelegate{State: State{
		nsView:       nsView, // moved
		nsWindow:     sys.Retain(nsWindow),
		window:       windows[nsWindow],
		inputContext: inputContext, // moved
		resizable:    winAttribs.Resizable,
		// The window has not entered fullscreen yet. Initial fullscreen is applied below.
		fullscreen:          nil,
		maximized:           winAttribs.Maximized,
		currentTheme:        tao.DefaultTheme(),
		decorations:         winAttribs.Decorations,
		transparent:         winAttribs.Transparent,
		initialFullscreen:   fullscreen != nil,
		previousScaleFactor: scaleFactor,
	}}
	allocated := sys.AllocTaoWindowDelegate()
	if allocated != 0 {
		delegates[allocated] = d
		d.self = sys.InitTaoWindowDelegate(allocated)
		if d.self != allocated {
			moveState(delegates, allocated, d.self, func(*WindowDelegate) {})
		}
	}
	if d.self == 0 {
		closeWindow(nsWindow)
		d.drop()
		return 0, errors.New("the window delegate cannot be created")
	}

	// Not in upstream: AppKit knows the window since it was created, and can have closed it.
	abandon := func() (ID, error) {
		slog.Debug("tao: window closed while it was being created")
		sys.Release(d.self)
		return 0, ErrWindowClosed
	}
	if d.closed() {
		return abandon()
	}

	if winAttribs.PreferredTheme != nil {
		setNSTheme(winAttribs.PreferredTheme)
		d.currentTheme = *winAttribs.PreferredTheme
	} else {
		d.currentTheme = getNSTheme()
	}

	if d.closed() {
		return abandon()
	}
	sys.WindowSetDelegate(nsWindow, d.self)
	sys.ObserveThemeChanges(d.self)
	if math.Abs(scaleFactor-1) > epsilon {
		d.emitStaticScaleFactorChangedEvent()
	}

	// Set fullscreen mode after we setup everything
	fullscreenOwned = false
	if err := d.setFullscreen(fullscreen); err != nil {
		d.close()
		sys.Release(d.self)
		return 0, err
	}
	d.setVisibleOnAllWorkspaces(winAttribs.VisibleOnAllWorkspaces)

	// Setting the window as key has to happen *after* we set the fullscreen
	// state, since otherwise we'll briefly see the window at normal size
	// before it transitions.
	if winAttribs.Visible && !d.closed() {
		if winAttribs.Focused {
			// Tightly linked with `app_state::window_activation_hack`
			sys.WindowMakeKeyAndOrderFront(nsWindow)
		} else {
			sys.WindowOrderFront(nsWindow)
		}
	}

	if winAttribs.Maximized && !d.closed() {
		d.setMaximized(true)
	}

	if d.closed() {
		return abandon()
	}
	return d.self, nil
}

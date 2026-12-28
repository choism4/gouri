// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/window_delegate.rs. Creation is in
// window_create.go. The trace messages are left out, and raw_window_handle_rwh_06.

package macos

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

const epsilon = 0x1p-52 // f64::EPSILON

var defaultStandardFrame = NSRect{Origin: NSPoint{X: 50, Y: 50}, Size: NSSize{Width: 800, Height: 600}}

// State is the state of a window. Main thread only.
type State struct {
	pendingDestroy *closedWindow
	nsWindow       ID           // retained, never changes
	window         *WindowState // of nsWindow
	nsView         ID           // retained, never changes
	inputContext   ID           // retained, never changes
	resizable      bool
	fullscreen     *tao.Fullscreen // owned, like the one in targetFullscreen
	// This is true between windowWillEnterFullScreen and windowDidEnterFullScreen
	// or windowWillExitFullScreen and windowDidExitFullScreen.
	// We must not toggle fullscreen when this is true.
	inFullscreenTransition bool
	// If it is attempted to toggle fullscreen when in_fullscreen_transition is true,
	// Set target_fullscreen and do after fullscreen transition is end.
	targetFullscreen *targetFullscreen
	maximized        bool
	standardFrame    *NSRect
	// Whether set_simple_fullscreen is on.
	isSimpleFullscreen bool
	savedStyleMask     *NSWindowStyleMask
	// Presentation options saved before entering `set_simple_fullscreen`, and
	// restored upon exiting it. Also used when transitioning from Borderless to
	// Exclusive fullscreen in `set_fullscreen` because we need to disable the menu
	// bar in exclusive fullscreen but want to restore the original options when
	// transitioning back to borderless fullscreen.
	savePresentationOpts *NSApplicationPresentationOptions
	currentTheme         tao.Theme
	decorations          bool
	transparent          bool
	// This is set when WindowBuilder::with_fullscreen was set,
	// see comments of `window_did_fail_to_enter_fullscreen`
	initialFullscreen bool

	// During `windowDidResize`, we use this to only send Moved if the position changed.
	previousPosition *[2]float64

	// Used to prevent redundant events.
	previousScaleFactor float64

	// Used to prevent resized events from being fired
	// when we are using our workaround in the `is_zoomed` function.
	isCheckingZoomedIn bool

	// The rest is not in upstream, where the application cannot run inside an operation.

	// applyingFullscreen is true while setFullscreen runs. A call from inside waits in
	// targetFullscreen.
	applyingFullscreen bool
	// limitChanges are the calls that wait while applyingLimits is true, which is while one of
	// them runs.
	limitChanges   []limitChange
	applyingLimits bool
	// These count the calls that the application made, so that an operation notices a newer one
	// that ran inside it, and does not finish over it.
	simpleFullscreenChanges int
	sizeRequests            int
	positionRequests        int
}

// closed tells whether the window has been closed, by the application or by AppKit.
func (d *WindowDelegate) closed() bool { return d.window.closed }

// targetFullscreen is Option<Option<Fullscreen>>: a nil value asks to leave fullscreen.
type targetFullscreen struct{ value *tao.Fullscreen }

// WindowDelegate is a TaoWindowDelegate and its state. In every method that a Window method
// or a callback has called, the caller holds a reference to self.
type WindowDelegate struct {
	self ID // not retained: the state belongs to it
	State
}

// drop releases what the state owns, in upstream's order.
func (d *WindowDelegate) drop() {
	d.endPresentation()
	if d.nsWindow != 0 && d.closed() {
		// Tao's own view can leave with the delegate. A host such as Wry
		// replaces it with its own view. Detaching that view while its
		// handlers are still live can send an extra resize on macOS 26.
		// Let the queued Destroyed release it after the runtime callback.
		deferContent := false
		if pending := d.pendingDestroy; pending != nil && pending.ref.get() != 0 {
			content := d.contentView()
			deferContent = content != 0 && content != d.nsView
			pending.detachContent = deferContent
			sys.Release(content)
		}
		if !deferContent {
			sys.WindowSetContentView(d.nsWindow, 0)
		}
	}
	for _, id := range []*ID{&d.nsWindow, &d.nsView, &d.inputContext} {
		sys.Release(*id)
		*id = 0
	}
	d.replaceFullscreen(nil)
	d.replaceTargetFullscreen(nil)
}

// cloneFullscreen returns a copy with a reference to the video mode of its own.
func cloneFullscreen(f *tao.Fullscreen) (*tao.Fullscreen, error) {
	if f == nil {
		return nil, nil
	}
	clone := *f
	if f.Exclusive != nil {
		mode := f.Exclusive.Clone()
		if mode.Inner() == nil {
			return nil, ErrVideoModeClosed
		}
		clone.Exclusive = &mode
	}
	return &clone, nil
}

func closeFullscreen(f *tao.Fullscreen) {
	if f != nil && f.Exclusive != nil {
		f.Exclusive.Close()
	}
}

// replaceFullscreen takes over f and drops the previous value.
func (d *WindowDelegate) replaceFullscreen(f *tao.Fullscreen) {
	old := d.fullscreen
	d.fullscreen = f
	closeFullscreen(old)
}

// replaceTargetFullscreen takes over t and drops the previous value.
func (d *WindowDelegate) replaceTargetFullscreen(t *targetFullscreen) {
	old := d.targetFullscreen
	d.targetFullscreen = t
	if old != nil {
		closeFullscreen(old.value)
	}
}

// applyTargetFullscreen does what was asked for while a transition ran.
func (d *WindowDelegate) applyTargetFullscreen() {
	target := d.targetFullscreen
	d.targetFullscreen = nil
	if target == nil {
		return
	}
	if err := d.setFullscreen(target.value); err != nil {
		slog.Error("tao: fullscreen not changed after a transition", "err", err)
	}
}

func (d *WindowDelegate) close() {
	if !d.closed() {
		sys.WindowClose(d.nsWindow)
	}
}

func (d *WindowDelegate) setStyleMask(mask NSWindowStyleMask) {
	sys.WindowSetStyleMask(d.nsWindow, mask)
	if d.closed() {
		return
	}
	// Restore keyboard handling after changing the window style.
	sys.WindowMakeFirstResponder(d.nsWindow, d.nsView)
}

func (d *WindowDelegate) id() Id { return getWindowId(d.nsWindow) }

func (d *WindowDelegate) setTitle(title string) {
	sys.WindowSetTitle(d.nsWindow, title)
	// Setting the title resets the traffic light buttons to their default position.
	reapplyTrafficLightInset(d.nsWindow, d.nsView)
}

func (d *WindowDelegate) title() string { return sys.WindowTitle(d.nsWindow) }

func (d *WindowDelegate) setVisible(visible bool) {
	if visible {
		sys.WindowMakeKeyAndOrderFront(d.nsWindow)
	} else {
		sys.WindowOrderOut(d.nsWindow)
	}
}

func (d *WindowDelegate) setFocus() {
	isMinimized := sys.WindowIsMiniaturized(d.nsWindow)
	isVisible := sys.WindowIsVisible(d.nsWindow)
	if !isMinimized && isVisible && !d.closed() {
		sys.WindowMakeKeyAndOrderFront(d.nsWindow)
		if d.closed() {
			return
		}
		sys.AppActivateIgnoringOtherApps(true)
	}
}

func (d *WindowDelegate) setFocusable(focusable bool) { windows[d.nsWindow].focusable = focusable }

func (d *WindowDelegate) isFocused() bool { return sys.WindowIsKeyWindow(d.nsWindow) }

func (d *WindowDelegate) requestRedraw() { appState.QueueRedraw(tao.NewWindowId(d.id())) }

// physicalPosition is the top left corner of a rectangle on the screen.
func (d *WindowDelegate) physicalPosition(rect NSRect) (dpi.PhysicalPosition, error) {
	position := dpi.LogicalPosition{X: rect.Origin.X, Y: bottomLeftToTopLeft(rect)}
	return position.ToPhysicalI32(d.scaleFactor())
}

func (d *WindowDelegate) outerPosition() (dpi.PhysicalPosition, error) {
	return d.physicalPosition(sys.WindowFrame(d.nsWindow))
}

func (d *WindowDelegate) innerPosition() (dpi.PhysicalPosition, error) {
	return d.physicalPosition(sys.WindowContentRectForFrameRect(d.nsWindow, sys.WindowFrame(d.nsWindow)))
}

func (d *WindowDelegate) setOuterPosition(position dpi.Position) {
	d.positionRequests++
	logical := orZero(position.ToLogicalF64(d.scaleFactor()))
	sys.WindowSetFrameTopLeftPoint(d.nsWindow, windowPosition(logical))
}

func (d *WindowDelegate) innerSize() dpi.PhysicalSize {
	size := sys.ViewFrame(d.nsView).Size
	return orZero(dpi.LogicalSize{Width: size.Width, Height: size.Height}.ToPhysicalU32(d.scaleFactor()))
}

func (d *WindowDelegate) outerSize() dpi.PhysicalSize {
	size := sys.WindowFrame(d.nsWindow).Size
	return orZero(dpi.LogicalSize{Width: size.Width, Height: size.Height}.ToPhysicalU32(d.scaleFactor()))
}

func (d *WindowDelegate) setInnerSize(size dpi.Size) {
	d.sizeRequests++
	logical := orZero(size.ToLogicalF64(d.scaleFactor()))
	sys.WindowSetContentSize(d.nsWindow, NSSize{Width: logical.Width, Height: logical.Height})
}

func (d *WindowDelegate) setMinInnerSize(dimensions dpi.Size) {
	if dimensions == nil {
		dimensions = dpi.LogicalSize{}
	}
	logical := orZero(dimensions.ToLogicalF64(d.scaleFactor()))
	d.changeLimits(limitChange{min: &logical})
}

func (d *WindowDelegate) setMaxInnerSize(dimensions dpi.Size) {
	if dimensions == nil {
		dimensions = dpi.LogicalSize{Width: math.MaxFloat32, Height: math.MaxFloat32}
	}
	logical := orZero(dimensions.ToLogicalF64(d.scaleFactor()))
	d.changeLimits(limitChange{max: &logical})
}

func (d *WindowDelegate) setInnerSizeConstraints(constraints tao.WindowSizeConstraints) {
	scaleFactor := d.scaleFactor()
	minSize := orZero(constraints.MinSizeLogical(scaleFactor))
	maxSize := orZero(constraints.MaxSizeLogical(scaleFactor))
	d.changeLimits(limitChange{min: &minSize, max: &maxSize})
}

// limitChange is a call that sets the minimum, the maximum or both.
type limitChange struct {
	min, max *dpi.LogicalSize
	size     int // State.sizeRequests when it was made
}

// changeLimits sets the limits and makes the window fit. Upstream runs the application after
// that. Here it can run inside, and the outcome is the same:
//   - a limit it sets waits until this one is done,
//   - a size it sets stays, though both limits are still set.
func (d *WindowDelegate) changeLimits(change limitChange) {
	change.size = d.sizeRequests
	d.limitChanges = append(d.limitChanges, change)
	if d.applyingLimits {
		return
	}
	d.applyingLimits = true
	defer func() { d.applyingLimits, d.limitChanges = false, nil }()
	for len(d.limitChanges) > 0 {
		change := d.limitChanges[0]
		d.limitChanges = d.limitChanges[1:]
		superseded := func() bool { return d.closed() || d.sizeRequests != change.size }
		if change.min != nil && !d.closed() {
			setMinInnerSize(d.nsWindow, *change.min, superseded)
		}
		if change.max != nil && !d.closed() {
			setMaxInnerSize(d.nsWindow, *change.max, superseded)
		}
	}
}

// withStyleMask returns the style mask of the window with mask on or off.
func (d *WindowDelegate) withStyleMask(mask NSWindowStyleMask, on bool) NSWindowStyleMask {
	current := sys.WindowStyleMask(d.nsWindow)
	if on {
		return current | mask
	}
	return current &^ mask
}

func (d *WindowDelegate) setResizable(resizable bool) {
	d.resizable = resizable
	if d.fullscreen == nil {
		d.setStyleMask(d.withStyleMask(NSWindowStyleMaskResizable, resizable))
	} // Otherwise, we don't change the mask until we exit fullscreen.
}

func (d *WindowDelegate) setMinimizable(minimizable bool) {
	d.setStyleMask(d.withStyleMask(NSWindowStyleMaskMiniaturizable, minimizable))
}

func (d *WindowDelegate) setMaximizable(maximizable bool) {
	windows[d.nsWindow].maximizable = maximizable
	if button := sys.WindowStandardWindowButton(d.nsWindow, NSWindowZoomButton); button != 0 {
		sys.ControlSetEnabled(button, maximizable)
		sys.Release(button)
	}
}

func (d *WindowDelegate) setClosable(closable bool) {
	d.setStyleMask(d.withStyleMask(NSWindowStyleMaskClosable, closable))
}

func (d *WindowDelegate) setCursorIcon(icon tao.CursorIcon) {
	cursor := cursorFrom(icon)
	if view, ok := views[d.nsView]; ok {
		view.cursorState.cursor = cursor
	}
	sys.WindowInvalidateCursorRectsForView(d.nsWindow, d.nsView)
}

func (d *WindowDelegate) setCursorGrab(grab bool) tao.ExternalError {
	// TODO: Do this for real https://stackoverflow.com/a/40922095/5435443
	return cgResult(sys.DisplayAssociateMouseAndCursorPosition(!grab))
}

func (d *WindowDelegate) setCursorVisible(visible bool) {
	if view, ok := views[d.nsView]; ok && visible != view.cursorState.visible {
		view.cursorState.visible = visible
		sys.WindowInvalidateCursorRectsForView(d.nsWindow, d.nsView)
	}
}

func (d *WindowDelegate) cursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return cursorPosition()
}

func (d *WindowDelegate) scaleFactor() float64 { return sys.WindowBackingScaleFactor(d.nsWindow) }

func (d *WindowDelegate) setCursorPosition(position dpi.Position) tao.ExternalError {
	physicalWindowPosition := orZero(d.innerPosition())
	scaleFactor := d.scaleFactor()
	windowPosition := orZero(physicalWindowPosition.ToLogicalF64(scaleFactor))
	logicalCursorPosition := orZero(position.ToLogicalF64(scaleFactor))
	point := NSPoint{
		X: logicalCursorPosition.X + windowPosition.X,
		Y: logicalCursorPosition.Y + windowPosition.Y,
	}
	if err := cgResult(sys.DisplayWarpMouseCursorPosition(point)); err != nil {
		return err
	}
	return cgResult(sys.DisplayAssociateMouseAndCursorPosition(true))
}

// nsColor returns an owned colour. For no colour that is a clear one if the window is
// transparent, and else 0.
func nsColor(color *tao.RGBA, transparent bool) ID {
	switch {
	case color != nil:
		return sys.ColorWithRGBA(float64(color.R)/255, float64(color.G)/255, float64(color.B)/255, float64(color.A)/255)
	case transparent:
		return sys.ColorClear()
	}
	return 0
}

func (d *WindowDelegate) setBackgroundColor(color *tao.RGBA) {
	native := nsColor(color, d.transparent)
	defer sys.Release(native)
	sys.WindowSetBackgroundColor(d.nsWindow, native)
}

func (d *WindowDelegate) dragWindow() tao.ExternalError {
	event := sys.AppCurrentEvent()
	if event == 0 {
		// `currentEvent` is nil when no event is being dispatched, e.g. when the
		// drag is requested asynchronously after the mouse-down was handled.
		slog.Warn("tao: Cannot drag the window: there is no current event")
		return nil
	}
	defer func() { sys.Release(event) }()

	if sys.EventType(event) == nsEventTypeCustom {
		mouseDown := sys.EventLeftMouseDownFrom(event)
		if mouseDown == 0 {
			return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(errors.New("no mouse event to drag with"))}
		}
		sys.Release(event)
		event = mouseDown
	}

	sys.WindowPerformWindowDrag(d.nsWindow, event)
	return nil
}

func (d *WindowDelegate) dragResizeWindow(tao.ResizeDirection) tao.ExternalError {
	return tao.ExternalErrorNotSupported{Err: tao.NewNotSupportedError()}
}

func (d *WindowDelegate) setIgnoreCursorEvents(ignore bool) tao.ExternalError {
	sys.WindowSetIgnoresMouseEvents(d.nsWindow, ignore)
	return nil
}

func (d *WindowDelegate) isZoomed() bool {
	// Previously, is_zoomed temporarily mutated the window's styleMask(or resizable)
	// to force macOS to return a valid result for borderless windows.
	// This synchronous mutation could trigger unnecessary layout passes or state inconsistencies.
	// Related issue: https://github.com/rust-windowing/winit/issues/4071 and https://github.com/tauri-apps/plugins-workspace/issues/3240
	currMask := sys.WindowStyleMask(d.nsWindow)

	required := NSWindowStyleMaskTitled | NSWindowStyleMaskResizable
	if currMask.Contains(required) {
		return sys.WindowIsZoomed(d.nsWindow)
	}

	if screen := sys.WindowScreen(d.nsWindow); screen != 0 {
		defer sys.Release(screen)
		frame := sys.WindowFrame(d.nsWindow)
		visibleFrame := sys.ScreenVisibleFrame(screen)

		return math.Abs(frame.Size.Width-visibleFrame.Size.Width) < 1 &&
			math.Abs(frame.Size.Height-visibleFrame.Size.Height) < 1
	}

	// Fallback to original `isZoomed` check
	return sys.WindowIsZoomed(d.nsWindow)
}

// savedStyle takes the saved style mask, or else that of the window, with the current
// resizable flag.
func (d *WindowDelegate) savedStyle() NSWindowStyleMask {
	var baseMask NSWindowStyleMask
	if d.savedStyleMask != nil {
		baseMask = *d.savedStyleMask
		d.savedStyleMask = nil
	} else {
		baseMask = sys.WindowStyleMask(d.nsWindow)
	}
	if d.resizable {
		return baseMask | NSWindowStyleMaskResizable
	}
	return baseMask &^ NSWindowStyleMaskResizable
}

// restoreStateFromFullscreen is called when the window is exiting fullscreen, whether by
// the user clicking on the green fullscreen button or programmatically by
// `toggleFullScreen:`
func (d *WindowDelegate) restoreStateFromFullscreen() {
	d.replaceFullscreen(nil)

	maximized := d.maximized
	mask := d.savedStyle()

	d.setStyleMask(mask)
	if d.closed() {
		return
	}
	d.setMaximized(maximized)
}

func (d *WindowDelegate) setMinimized(minimized bool) {
	isMinimized := sys.WindowIsMiniaturized(d.nsWindow)
	if isMinimized == minimized || d.closed() {
		return
	}

	if minimized {
		sys.WindowMiniaturize(d.nsWindow, d.nsWindow)
	} else {
		sys.WindowDeminiaturize(d.nsWindow, d.nsWindow)
	}
}

func (d *WindowDelegate) setMaximized(maximized bool) {
	isZoomed := d.isZoomed()
	if isZoomed == maximized {
		return
	}

	if err := setMaximizedAsync(d, isZoomed, maximized); err != nil {
		slog.Error("tao: window not maximized", "err", err)
	}
}

// currentFullscreen returns the mode with a video mode the caller has to close.
func (d *WindowDelegate) currentFullscreen() *tao.Fullscreen {
	return orZero(cloneFullscreen(d.fullscreen))
}

func (d *WindowDelegate) isVisible() bool { return sys.WindowIsVisible(d.nsWindow) }

func (d *WindowDelegate) isAlwaysOnTop() bool {
	return sys.WindowLevel(d.nsWindow) == kCGFloatingWindowLevelKey
}

func (d *WindowDelegate) isMaximized() bool   { return d.isZoomed() }
func (d *WindowDelegate) isMinimized() bool   { return sys.WindowIsMiniaturized(d.nsWindow) }
func (d *WindowDelegate) isResizable() bool   { return sys.WindowIsResizable(d.nsWindow) }
func (d *WindowDelegate) isMinimizable() bool { return sys.WindowIsMiniaturizable(d.nsWindow) }

func (d *WindowDelegate) isMaximizable() bool {
	if button := sys.WindowStandardWindowButton(d.nsWindow, NSWindowZoomButton); button != 0 {
		defer sys.Release(button)
		return sys.ControlIsEnabled(button)
	}
	return windows[d.nsWindow].maximizable
}

func (d *WindowDelegate) isClosable() bool  { return sys.WindowHasCloseBox(d.nsWindow) }
func (d *WindowDelegate) isDecorated() bool { return d.decorations }

// fullscreenMonitor returns the monitor f names, or true for the one the window is on.
func fullscreenMonitor(f *tao.Fullscreen) (monitor MonitorHandle, onCurrent bool, err error) {
	var inner tao.PlatformMonitorHandle
	switch {
	case f.Exclusive != nil:
		mode, ok := f.Exclusive.Inner().(*VideoMode)
		if !ok {
			return MonitorHandle{}, false, fmt.Errorf("video mode of another platform: %T", f.Exclusive.Inner())
		}
		return mode.monitor, false, nil
	case f.Monitor == nil:
		return MonitorHandle{}, true, nil
	default:
		inner = f.Monitor.Inner()
	}
	monitor, ok := inner.(MonitorHandle)
	if !ok {
		return MonitorHandle{}, false, fmt.Errorf("monitor of another platform: %T", inner)
	}
	return monitor, false, nil
}

// setFullscreen takes over fullscreen.
//
// Moving the window, changing the display mode and changing the presentation options can
// call the application. If it calls setFullscreen again, that is done after this one, as
// upstream does by running the application later. If it closes the window, this one stops,
// gives back what it has taken and returns ErrWindowClosed.
func (d *WindowDelegate) setFullscreen(fullscreen *tao.Fullscreen) error {
	if d.closed() {
		closeFullscreen(fullscreen)
		return ErrWindowClosed
	}
	if d.isSimpleFullscreen {
		closeFullscreen(fullscreen)
		return nil
	}
	if d.inFullscreenTransition || d.applyingFullscreen {
		// We can't set fullscreen here.
		// Set fullscreen after transition.
		d.replaceTargetFullscreen(&targetFullscreen{fullscreen})
		return nil
	}

	d.applyingFullscreen = true
	err := d.applyFullscreen(fullscreen)
	d.applyingFullscreen = false

	if d.closed() {
		d.replaceTargetFullscreen(nil)
	} else if !d.inFullscreenTransition {
		d.applyTargetFullscreen()
	}
	return err
}

// applyFullscreen is the part of set_fullscreen that changes something. It takes over
// fullscreen. With an error, everything it has changed is as before.
func (d *WindowDelegate) applyFullscreen(fullscreen *tao.Fullscreen) (err error) {
	defer closeFullscreen(fullscreen)
	oldFullscreen := d.currentFullscreen()
	defer closeFullscreen(oldFullscreen)
	if fullscreen.Equal(oldFullscreen) {
		return nil
	}

	oldPresentationOpts := d.savePresentationOpts
	var undo []func() error
	defer func() {
		if err == nil {
			return
		}
		d.savePresentationOpts = oldPresentationOpts
		for _, fn := range slices.Backward(undo) {
			err = errors.Join(err, fn())
		}
	}()

	// If the fullscreen is on a different monitor, we must move the window
	// to that monitor before we toggle fullscreen (as `toggleFullScreen`
	// does not take a screen parameter, but uses the current screen)
	if fullscreen != nil {
		monitor, onCurrent, err := fullscreenMonitor(fullscreen)
		if err != nil {
			return err
		}
		if onCurrent {
			current, ok := d.currentMonitorInner()
			if !ok {
				return nil
			}
			monitor = current
		}
		moveBack, err := d.moveToMonitor(monitor)
		if err != nil {
			return err
		}
		undo = append(undo, moveBack)
		if d.closed() {
			return ErrWindowClosed
		}
	}

	if fullscreen.IsExclusive() {
		if oldFullscreen.IsBorderless() {
			options := sys.AppPresentationOptions()
			d.savePresentationOpts = &options
		}
		display := displayOf(fullscreen)
		captured := oldFullscreen.IsExclusive() && displayOf(oldFullscreen) == display
		if err := d.captureDisplay(fullscreen.Exclusive.Inner().(*VideoMode), captured); err != nil {
			return err
		}
		if !captured {
			undo = append(undo, func() error { return restoreDisplayMode(display) })
		}
		if d.closed() {
			return ErrWindowClosed
		}
	}

	// Upstream toggles last. The block does not run before the main loop goes on, so it can be
	// queued first, while nothing has changed that a refusal would have to bring back.
	cancelToggle := func() {}
	if (oldFullscreen == nil) != (fullscreen == nil) {
		if cancelToggle, err = toggleFullScreenAsync(d, fullscreen != nil); err != nil {
			return err
		}
	}

	d.replaceFullscreen(orZero(cloneFullscreen(fullscreen)))
	restoreState := func() { d.replaceFullscreen(orZero(cloneFullscreen(oldFullscreen))) }

	switch {
	case oldFullscreen.IsBorderless() && fullscreen == nil:
		// State is restored by `window_did_exit_fullscreen`
	case oldFullscreen.IsExclusive() && fullscreen == nil:
		if err := restoreDisplayMode(displayOf(oldFullscreen)); err != nil {
			cancelToggle()
			restoreState()
			return err
		}
		d.endPresentation()
		// Rest of the state is restored by `window_did_exit_fullscreen`
	case oldFullscreen.IsBorderless() && fullscreen.IsExclusive():
		// If we're already in fullscreen mode, calling
		// `CGDisplayCapture` will place the shielding window on top of
		// our window, which results in a black display and is not what
		// we want. So, we must place our window on top of the shielding
		// window. Unfortunately, this also makes our window be on top
		// of the menu bar, and this looks broken, so we must make sure
		// that the menu bar is disabled. This is done in the window
		// delegate in `window:willUseFullScreenPresentationOptions:`.
		change := d.beginPresentation()
		undo = append(undo, func() error { change.undo(); return nil })
		if d.closed() {
			return ErrWindowClosed
		}
		options := change.before
		d.savePresentationOpts = &options

		sys.AppSetPresentationOptions(NSApplicationPresentationFullScreen |
			NSApplicationPresentationHideDock |
			NSApplicationPresentationHideMenuBar)
		if d.closed() {
			return ErrWindowClosed
		}

		sys.WindowSetLevel(d.nsWindow, int(sys.DisplayShieldingWindowLevel())+1)
	case oldFullscreen.IsExclusive() && fullscreen.IsBorderless():
		change := d.beginPresentation()
		options := NSApplicationPresentationFullScreen |
			NSApplicationPresentationAutoHideDock |
			NSApplicationPresentationAutoHideMenuBar
		if d.savePresentationOpts != nil {
			options = *d.savePresentationOpts
		}
		d.passOnPresentation(options)
		sys.AppSetPresentationOptions(options)

		if err := restoreDisplayMode(displayOf(oldFullscreen)); err != nil {
			change.undo()
			restoreState()
			return err
		}

		d.endPresentation()

		// Restore the normal window level following the Borderless fullscreen
		// `CGShieldingWindowLevel() + 1` hack.
		sys.WindowSetLevel(d.nsWindow, int(NSNormalWindowLevel))
	}
	if d.closed() {
		return ErrWindowClosed
	}
	return nil
}

// displayOf is the display of an exclusive fullscreen mode.
func displayOf(f *tao.Fullscreen) uint32 { return f.Exclusive.Inner().(*VideoMode).monitor.id }

// moveToMonitor moves the window to the screen of monitor if it is on another one. Upstream
// panics if the monitor is gone. moveBack moves it back, unless it is closed or the
// application has moved it since.
func (d *WindowDelegate) moveToMonitor(monitor MonitorHandle) (moveBack func() error, err error) {
	moveBack = func() error { return nil }
	newScreen := monitor.nsScreen()
	if newScreen == 0 {
		return nil, ErrMonitorGone
	}
	defer sys.Release(newScreen)
	oldScreen := sys.WindowScreen(d.nsWindow)
	defer sys.Release(oldScreen)
	if oldScreen == 0 || !sys.IsEqual(oldScreen, newScreen) {
		oldFrame := sys.WindowFrame(d.nsWindow)
		screenFrame := sys.ScreenFrame(newScreen)
		// The coordinate system here has its origin at bottom-left
		// and Y goes up
		screenFrame.Origin.Y += screenFrame.Size.Height
		if d.closed() {
			return nil, ErrWindowClosed
		}
		d.positionRequests++
		request := d.positionRequests
		moveBack = func() error {
			if !d.closed() && d.positionRequests == request {
				topLeft := NSPoint{X: oldFrame.Origin.X, Y: oldFrame.Origin.Y + oldFrame.Size.Height}
				sys.WindowSetFrameTopLeftPoint(d.nsWindow, topLeft)
			}
			return nil
		}
		sys.WindowSetFrameTopLeftPoint(d.nsWindow, screenFrame.Origin)
	}
	return moveBack, nil
}

// captureDisplay captures the display of mode and switches it to that mode. Upstream panics
// if either fails; here the display is then given back, unless the window had captured it
// before, and the same if the window is closed before the mode is set. The fade at the end can
// still close it, which the caller checks.
func (d *WindowDelegate) captureDisplay(mode *VideoMode, captured bool) error {
	// Note: `enterFullScreenMode:withOptions:` seems to do the exact
	// same thing as we're doing here (captures the display, sets the
	// video mode, and hides the menu bar and dock), with the exception
	// of that I couldn't figure out how to set the display mode with
	// it. I think `enterFullScreenMode:withOptions:` is still using the
	// older display mode API where display modes were of the type
	// `CFDictionary`, but this has changed, so we can't obtain the
	// correct parameter for this any longer. Apple's code samples for
	// this function seem to just pass in "YES" for the display mode
	// parameter, which is not consistent with the docs saying that it
	// takes a `NSDictionary`..
	displayID := mode.monitor.NativeIdentifier()

	// Fade to black (and wait for the fade to complete) to hide the
	// flicker from capturing the display and switching display mode
	fadeToken, code := sys.DisplayAcquireFadeReservation(5)
	if code != kCGErrorSuccess {
		fadeToken = kCGDisplayFadeReservationInvalidToken
	} else {
		sys.DisplayFade(fadeToken, 0.3, kCGDisplayBlendNormal, kCGDisplayBlendSolidColor, true)
	}
	// After the display has been configured, fade back in
	// asynchronously
	defer func() {
		if fadeToken != kCGDisplayFadeReservationInvalidToken {
			sys.DisplayFade(fadeToken, 0.6, kCGDisplayBlendSolidColor, kCGDisplayBlendNormal, false)
			sys.DisplayReleaseFadeReservation(fadeToken)
		}
	}()

	if d.closed() {
		return ErrWindowClosed
	}
	if code := sys.DisplayCapture(displayID); code != kCGErrorSuccess {
		return fmt.Errorf("capture display %d: %w", displayID, OsError{CGError: code})
	}
	err := ErrWindowClosed
	if !d.closed() {
		err = nil
		if code := sys.DisplaySetMode(displayID, mode.nativeMode); code != kCGErrorSuccess {
			err = fmt.Errorf("failed to set video mode of display %d: %w", displayID, OsError{CGError: code})
		} else if d.closed() {
			err = ErrWindowClosed
		}
	}
	if err != nil && !captured {
		err = errors.Join(err, restoreDisplayMode(displayID))
	}
	return err
}

func (d *WindowDelegate) setDecorations(decorations bool) {
	if decorations != d.decorations {
		d.decorations = decorations

		// If we're in fullscreen mode, we wait to apply decoration changes
		// until we're in `window_did_exit_fullscreen`.
		if d.fullscreen != nil {
			return
		}

		var newMask NSWindowStyleMask
		if decorations {
			newMask = NSWindowStyleMaskClosable |
				NSWindowStyleMaskMiniaturizable |
				NSWindowStyleMaskResizable |
				NSWindowStyleMaskTitled
		} else {
			newMask = NSWindowStyleMaskBorderless | NSWindowStyleMaskResizable
		}
		if !d.resizable {
			newMask &^= NSWindowStyleMaskResizable
		}
		d.setStyleMask(newMask)
	}
}

func (d *WindowDelegate) setAlwaysOnBottom(alwaysOnBottom bool) {
	level := NSNormalWindowLevel
	if alwaysOnBottom {
		level = BelowNormalWindowLevel
	}
	sys.WindowSetLevel(d.nsWindow, int(level))
}

func (d *WindowDelegate) setAlwaysOnTop(alwaysOnTop bool) {
	level := NSNormalWindowLevel
	if alwaysOnTop {
		level = NSFloatingWindowLevel
	}
	sys.WindowSetLevel(d.nsWindow, int(level))
}

func (d *WindowDelegate) setWindowIcon(*tao.Icon) {
	// macOS doesn't have window icons. Though, there is
	// `setRepresentedFilename`, but that's semantically distinct and should
	// only be used when the window is in some way representing a specific
	// file/directory. For instance, Terminal.app uses this for the CWD.
	// Anyway, that should eventually be implemented as
	// `WindowBuilderExt::with_represented_file` or something, and doesn't
	// have anything to do with `set_window_icon`.
	// https://developer.apple.com/library/content/documentation/Cocoa/Conceptual/WinPanel/Tasks/SettingWindowTitle.html
}

func (d *WindowDelegate) setImePosition(spot dpi.Position) {
	logicalSpot := orZero(spot.ToLogicalF64(d.scaleFactor()))
	if view, ok := views[d.nsView]; ok {
		view.setImePosition(d.inputContext, logicalSpot.X, logicalSpot.Y)
	}
}

func (d *WindowDelegate) requestUserAttention(requestType *tao.UserAttentionType) {
	if requestType == nil {
		return
	}
	if *requestType == tao.UserAttentionTypeCritical {
		sys.AppRequestUserAttention(NSRequestUserAttentionCritical)
	} else {
		sys.AppRequestUserAttention(NSRequestUserAttentionInformational)
	}
}

// currentMonitorInner is the monitor the window is on, if it is on one. Upstream panics if
// the screen does not tell its number.
func (d *WindowDelegate) currentMonitorInner() (MonitorHandle, bool) {
	screen := sys.WindowScreen(d.nsWindow)
	if screen == 0 {
		return MonitorHandle{}, false
	}
	defer sys.Release(screen)
	displayID, ok := sys.ScreenNumber(screen)
	if !ok {
		slog.Error("tao: the screen of the window has no number")
	}
	return MonitorHandle{displayID}, ok
}

func (d *WindowDelegate) currentMonitor() (tao.MonitorHandle, bool) {
	monitor, ok := d.currentMonitorInner()
	return tao.NewMonitorHandle(monitor), ok
}

func (d *WindowDelegate) monitorFromPoint(x, y float64) (tao.MonitorHandle, bool) {
	monitor, ok := monitorFromPoint(x, y)
	return tao.NewMonitorHandle(monitor), ok
}

func (d *WindowDelegate) availableMonitors() []tao.PlatformMonitorHandle {
	monitors := availableMonitors()
	handles := make([]tao.PlatformMonitorHandle, len(monitors))
	for i, monitor := range monitors {
		handles[i] = monitor
	}
	return handles
}

func (d *WindowDelegate) primaryMonitor() (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(primaryMonitor()), true
}

func (d *WindowDelegate) theme() tao.Theme { return d.currentTheme }

func (d *WindowDelegate) setTheme(theme *tao.Theme) {
	setNSTheme(theme)

	if theme != nil {
		d.currentTheme = *theme
	} else {
		d.currentTheme = getNSTheme()
	}
}

func (d *WindowDelegate) setContentProtection(enabled bool) {
	if enabled {
		sys.WindowSetSharingType(d.nsWindow, NSWindowSharingNone)
	} else {
		sys.WindowSetSharingType(d.nsWindow, NSWindowSharingReadOnly)
	}
}

func (d *WindowDelegate) setVisibleOnAllWorkspaces(visible bool) {
	collectionBehavior := sys.WindowCollectionBehavior(d.nsWindow)
	if visible {
		collectionBehavior |= NSWindowCollectionBehaviorCanJoinAllSpaces
	} else {
		collectionBehavior &^= NSWindowCollectionBehaviorCanJoinAllSpaces
	}
	sys.WindowSetCollectionBehavior(d.nsWindow, collectionBehavior)
}

func (d *WindowDelegate) setProgressBar(progress tao.ProgressBarState) {
	SetProgressIndicator(progress)
}

func (d *WindowDelegate) setBadgeLabel(label *string) { setBadgeLabel(label) }

func (d *WindowDelegate) nsWindowPtr() ID { return d.nsWindow }

func (d *WindowDelegate) nsViewPtr() ID {
	view := d.contentView()
	defer sys.Release(view)
	return view
}

func (d *WindowDelegate) simpleFullscreen() bool { return d.isSimpleFullscreen }

// setSimpleFullscreen covers the screen without a space of its own. It returns whether it
// did anything.
func (d *WindowDelegate) setSimpleFullscreen(fullscreen bool) bool {
	// While setFullscreen runs, native fullscreen counts as active: it was asked for first.
	isNativeFullscreen := d.fullscreen != nil || d.applyingFullscreen

	// Do nothing if native fullscreen is active.
	if isNativeFullscreen || fullscreen == d.isSimpleFullscreen {
		return false
	}

	// Upstream panics if the window is on no screen.
	screen := sys.WindowScreen(d.nsWindow)
	defer func() { sys.Release(screen) }()
	if fullscreen && screen == 0 {
		slog.Error("tao: the window is on no screen to cover")
		return false
	}

	// Each step below can call the application. If it closed the window or changed simple
	// fullscreen again, the rest of the steps is not for this call anymore.
	d.simpleFullscreenChanges++
	change := d.simpleFullscreenChanges
	d.sizeRequests++
	size := d.sizeRequests
	run := func(steps ...func()) {
		for _, step := range steps {
			if d.closed() || d.simpleFullscreenChanges != change {
				return
			}
			step()
		}
	}

	if fullscreen {
		// Remember the original window's settings
		// Exclude title bar
		standardFrame := sys.WindowContentRectForFrameRect(d.nsWindow, sys.WindowFrame(d.nsWindow))
		d.standardFrame = &standardFrame
		savedStyle := sys.WindowStyleMask(d.nsWindow)
		d.savedStyleMask = &savedStyle
		presentation := d.beginPresentation()
		presentationOpts := presentation.before
		d.savePresentationOpts = &presentationOpts

		// Tell our window's state that we're in fullscreen
		d.isSimpleFullscreen = true

		run(func() {
			// Simulate pre-Lion fullscreen by hiding the dock and menu bar
			sys.AppSetPresentationOptions(NSApplicationPresentationAutoHideDock |
				NSApplicationPresentationAutoHideMenuBar)
		}, func() {
			// Hide the titlebar
			toggleStyleMask(d.nsWindow, d.nsView, NSWindowStyleMaskTitled, false)
		}, func() {
			// Set the window frame to the screen frame size
			if current := sys.WindowScreen(d.nsWindow); current != 0 {
				sys.Release(screen)
				screen = current
			}
			screenFrame := sys.ScreenFrame(screen)
			if d.sizeRequests == size {
				sys.WindowSetFrameDisplay(d.nsWindow, screenFrame, true)
			}
		}, func() {
			// Fullscreen windows can't be resized, minimized, or moved
			toggleStyleMask(d.nsWindow, d.nsView, NSWindowStyleMaskMiniaturizable, false)
		}, func() {
			toggleStyleMask(d.nsWindow, d.nsView, NSWindowStyleMaskResizable, false)
		}, func() {
			sys.WindowSetMovable(d.nsWindow, false)
		})
		if d.closed() && d.simpleFullscreenChanges == change {
			// Closed on the way in. Only an established session leaves the screen as it is.
			presentation.undo()
		}

		return true
	}

	newMask := d.savedStyle()
	d.isSimpleFullscreen = false

	presentationOpts := d.savePresentationOpts
	if presentationOpts != nil {
		d.passOnPresentation(*presentationOpts)
	}
	d.endPresentation()
	frame := defaultStandardFrame
	if d.standardFrame != nil {
		frame = *d.standardFrame
	}

	run(func() {
		if presentationOpts != nil {
			sys.AppSetPresentationOptions(*presentationOpts)
		}
	}, func() {
		if d.sizeRequests == size {
			sys.WindowSetFrameDisplay(d.nsWindow, frame, true)
		}
	}, func() {
		sys.WindowSetMovable(d.nsWindow, true)
	}, func() {
		d.setStyleMask(newMask)
	})

	return true
}

func (d *WindowDelegate) hasShadow() bool          { return sys.WindowHasShadow(d.nsWindow) }
func (d *WindowDelegate) setHasShadow(shadow bool) { sys.WindowSetHasShadow(d.nsWindow, shadow) }

// setTrafficLightInset takes effect when the view is drawn again, as upstream.
func (d *WindowDelegate) setTrafficLightInset(position dpi.Position) {
	logical := orZero(position.ToLogicalF64(d.scaleFactor()))
	if view, ok := views[d.nsView]; ok {
		view.trafficLightInset = &logical
	}
}

func (d *WindowDelegate) setIsDocumentEdited(edited bool) {
	sys.WindowSetDocumentEdited(d.nsWindow, edited)
}

func (d *WindowDelegate) isDocumentEdited() bool { return sys.WindowIsDocumentEdited(d.nsWindow) }

func (d *WindowDelegate) setAllowsAutomaticWindowTabbing(enabled bool) {
	sys.SetAllowsAutomaticWindowTabbing(enabled)
}

func (d *WindowDelegate) allowsAutomaticWindowTabbing() bool {
	return sys.AllowsAutomaticWindowTabbing()
}

func (d *WindowDelegate) setTabbingIdentifier(identifier string) {
	sys.WindowSetTabbingIdentifier(d.nsWindow, identifier)
}

func (d *WindowDelegate) tabbingIdentifier() string { return sys.WindowTabbingIdentifier(d.nsWindow) }

func (d *WindowDelegate) setFullsizeContentView(fullsize bool) {
	d.setStyleMask(d.withStyleMask(NSWindowStyleMaskFullSizeContentView, fullsize))
}

func (d *WindowDelegate) setTitlebarTransparent(transparent bool) {
	sys.WindowSetTitlebarAppearsTransparent(d.nsWindow, transparent)
}

// contentView returns an owned view. It can be another one than ours, or 0.
func (d *WindowDelegate) contentView() ID { return sys.WindowContentView(d.nsWindow) }

// contentViewFrame is the frame of the content view, zero if there is none. Upstream panics
// then.
func (d *WindowDelegate) contentViewFrame() NSRect {
	view := d.contentView()
	if view == 0 {
		return NSRect{}
	}
	defer sys.Release(view)
	return sys.ViewFrame(view)
}

// emitEvent passes on an event of the window. Upstream collects them, so that Destroyed is
// the last one; here an event that comes after it, from a callback the application closed
// the window in, is dropped.
func (d *WindowDelegate) emitEvent(event tao.WindowEvent) {
	if !d.closed() {
		appState.QueueEvent(d.windowEvent(event))
	}
}

func (d *WindowDelegate) windowEvent(event tao.WindowEvent) StaticEvent {
	return StaticEvent{Event: tao.EventWindow{WindowId: tao.NewWindowId(d.id()), Event: event}}
}

func (d *WindowDelegate) emitStaticScaleFactorChangedEvent() {
	scaleFactor := d.scaleFactor()
	if math.Abs(scaleFactor-d.previousScaleFactor) < epsilon {
		return
	}

	d.previousScaleFactor = scaleFactor
	suggestedSize := d.viewSize()
	if d.closed() {
		return
	}
	appState.QueueEvent(&DpiChangedProxy{
		window:        &ownedRef{sys.Retain(d.nsWindow)},
		SuggestedSize: suggestedSize,
		ScaleFactor:   scaleFactor,
	})
}

func (d *WindowDelegate) emitResizeEvent() {
	size := orZero(d.viewSize().ToPhysicalU32(d.scaleFactor()))
	d.emitEvent(tao.WindowEventResized{Size: size})
}

func (d *WindowDelegate) emitMoveEvent() {
	rect := sys.WindowFrame(d.nsWindow)
	x := rect.Origin.X
	y := bottomLeftToTopLeft(rect)
	moved := d.previousPosition == nil || *d.previousPosition != [2]float64{x, y}
	if moved {
		d.previousPosition = &[2]float64{x, y}
		physicalPos := orZero(dpi.LogicalPosition{X: x, Y: y}.ToPhysicalI32(d.scaleFactor()))
		d.emitEvent(tao.WindowEventMoved{Position: physicalPos})
	}
}

func (d *WindowDelegate) viewSize() dpi.LogicalSize {
	size := d.contentViewFrame().Size
	return dpi.LogicalSize{Width: size.Width, Height: size.Height}
}

// collectPaths collects the file paths of a dragging pasteboard, empty if it carries none.
func collectPaths(sender ID) []string { return sys.DraggingFilenames(sender) }

// The methods of the delegate that AppKit calls. Each is entered once, from the class.

// delegateWindowShouldClose handles windowShouldClose:.
func delegateWindowShouldClose(self ID) bool {
	enterDelegate(self, "windowShouldClose:", func(d *WindowDelegate) {
		d.emitEvent(tao.WindowEventCloseRequested{})
	})
	return false
}

// delegateWindowWillClose handles windowWillClose:.
func delegateWindowWillClose(self ID) {
	enterDelegate(self, "windowWillClose:", func(d *WindowDelegate) {
		d.window.closed = true
		// Not in upstream, whose second try to enter fullscreen can come after the window has
		// been closed.
		sys.WindowCancelToggleFullScreen(d.nsWindow)
		// `setDelegate:` retains the previous value and then autoreleases it.
		// Since El Capitan, prevent delegate callbacks after the window closes.
		sys.AutoreleasePool(func() { sys.WindowSetDelegate(d.nsWindow, 0) })
		destroyed := d.windowEvent(tao.WindowEventDestroyed{})
		destroyed.window = &closedWindow{ref: ownedRef{sys.Retain(d.nsWindow)}}
		d.pendingDestroy = destroyed.window
		appState.QueueEvent(destroyed)
	})
}

// delegateWindowDidResize handles windowDidResize:.
func delegateWindowDidResize(self ID) {
	enterDelegate(self, "windowDidResize:", func(d *WindowDelegate) {
		if !d.isCheckingZoomedIn {
			d.emitResizeEvent()
			d.emitMoveEvent()
		}
	})
}

// delegateWindowDidMove handles windowDidMove:.
// This won't be triggered if the move was part of a resize.
func delegateWindowDidMove(self ID) {
	enterDelegate(self, "windowDidMove:", (*WindowDelegate).emitMoveEvent)
}

// delegateWindowDidChangeBackingProperties handles windowDidChangeBackingProperties:.
func delegateWindowDidChangeBackingProperties(self ID) {
	enterDelegate(self, "windowDidChangeBackingProperties:", (*WindowDelegate).emitStaticScaleFactorChangedEvent)
}

// delegateWindowDidBecomeKey handles windowDidBecomeKey:.
func delegateWindowDidBecomeKey(self ID) {
	enterDelegate(self, "windowDidBecomeKey:", func(d *WindowDelegate) {
		// TODO: center the cursor if the window had mouse grab when it
		// lost focus
		d.emitEvent(tao.WindowEventFocused{Focused: true})
	})
}

// delegateWindowDidResignKey handles windowDidResignKey:.
func delegateWindowDidResignKey(self ID) {
	enterDelegate(self, "windowDidResignKey:", func(d *WindowDelegate) {
		// It happens rather often, e.g. when the user is Cmd+Tabbing, that the
		// NSWindowDelegate will receive a didResignKey event despite no event
		// being received when the modifiers are released.  This is because
		// flagsChanged events are received by the NSView instead of the
		// NSWindowDelegate, and as a result a tracked modifiers state can quite
		// easily fall out of synchrony with reality.  This requires us to emit
		// a synthetic ModifiersChanged event when we lose focus.

		// Both update the state and emit a ModifiersChanged event.
		if view, ok := views[d.nsView]; ok && view.modifiers != 0 {
			view.modifiers = 0
			d.emitEvent(tao.WindowEventModifiersChanged{Modifiers: view.modifiers})
		}

		d.emitEvent(tao.WindowEventFocused{Focused: false})
	})
}

// delegateWindowWillEnterFullScreen handles windowWillEnterFullScreen:, invoked before
// entering fullscreen.
func delegateWindowWillEnterFullScreen(self ID) {
	enterDelegate(self, "windowWillEnterFullScreen:", func(d *WindowDelegate) {
		d.maximized = d.isZoomed()
		// Exclusive mode sets the state in `set_fullscreen` as the user
		// can't enter exclusive mode by other means (like the
		// fullscreen button on the window decorations). With borderless,
		// we're already in fullscreen, so we must've reached here by
		// `set_fullscreen` as it updates the state.
		// Otherwise, we must've reached fullscreen by the user clicking
		// on the green fullscreen button. Update state!
		if d.fullscreen == nil {
			fullscreen := &tao.Fullscreen{}
			if current, ok := d.currentMonitor(); ok {
				fullscreen.Monitor = &current
			}
			d.replaceFullscreen(fullscreen)
		}
		d.inFullscreenTransition = true
	})
}

// delegateWindowWillExitFullScreen handles windowWillExitFullScreen:, invoked before
// exiting fullscreen.
func delegateWindowWillExitFullScreen(self ID) {
	enterDelegate(self, "windowWillExitFullScreen:", func(d *WindowDelegate) {
		d.inFullscreenTransition = true
	})
}

// delegateWindowWillUseFullScreenPresentationOptions handles
// window:willUseFullScreenPresentationOptions:.
func delegateWindowWillUseFullScreenPresentationOptions(self ID, proposedOptions NSApplicationPresentationOptions) NSApplicationPresentationOptions {
	// Generally, games will want to disable the menu bar and the dock. Ideally,
	// this would be configurable by the user. Unfortunately because of our
	// `CGShieldingWindowLevel() + 1` hack (see `set_fullscreen`), our window is
	// placed on top of the menu bar in exclusive fullscreen mode. This looks
	// broken so we always disable the menu bar in exclusive fullscreen. We may
	// still want to make this configurable for borderless fullscreen. Right now
	// we don't, for consistency. If we do, it should be documented that the
	// user-provided options are ignored in exclusive fullscreen.
	options := proposedOptions
	enterDelegate(self, "window:willUseFullScreenPresentationOptions:", func(d *WindowDelegate) {
		if d.fullscreen.IsExclusive() {
			options = NSApplicationPresentationFullScreen |
				NSApplicationPresentationHideDock |
				NSApplicationPresentationHideMenuBar
		}
	})
	return options
}

// delegateWindowDidEnterFullScreen handles windowDidEnterFullScreen:, invoked after
// entering fullscreen.
func delegateWindowDidEnterFullScreen(self ID) {
	enterDelegate(self, "windowDidEnterFullScreen:", func(d *WindowDelegate) {
		d.initialFullscreen = false
		d.inFullscreenTransition = false
		d.applyTargetFullscreen()
		d.emitResizeEvent()
		d.emitMoveEvent()
	})
}

// delegateWindowDidExitFullScreen handles windowDidExitFullScreen:, invoked after exiting
// fullscreen.
func delegateWindowDidExitFullScreen(self ID) {
	enterDelegate(self, "windowDidExitFullScreen:", func(d *WindowDelegate) {
		d.restoreStateFromFullscreen()

		d.inFullscreenTransition = false
		d.applyTargetFullscreen()
		// Leaving fullscreen resets the traffic light buttons to their default
		// position without a `drawRect:`, so re-apply the custom inset (#15451).
		reapplyTrafficLightInset(d.nsWindow, d.nsView)
		d.emitResizeEvent()
		d.emitMoveEvent()
	})
}

// delegateWindowDidFailToEnterFullScreen handles windowDidFailToEnterFullScreen:, invoked
// when entering fullscreen fails.
//
// When this window launch from a fullscreen app (e.g. launch from VS Code
// terminal), it creates a new virtual destkop and a transition animation.
// This animation takes one second and cannot be disable without
// elevated privileges. In this animation time, all toggleFullscreen events
// will be failed. In this implementation, we will try again by using
// performSelector:withObject:afterDelay: until window_did_enter_fullscreen.
// It should be fine as we only do this at initialzation (i.e with_fullscreen
// was set).
//
// From Apple doc:
// In some cases, the transition to enter full-screen mode can fail,
// due to being in the midst of handling some other animation or user gesture.
// This method indicates that there was an error, and you should clean up any
// work you may have done to prepare to enter full-screen mode.
func delegateWindowDidFailToEnterFullScreen(self ID) {
	enterDelegate(self, "windowDidFailToEnterFullScreen:", func(d *WindowDelegate) {
		d.inFullscreenTransition = false
		d.replaceTargetFullscreen(nil)
		if d.initialFullscreen {
			sys.WindowToggleFullScreenAfterDelay(d.nsWindow, 0.5)
		} else {
			d.restoreStateFromFullscreen()
		}
	})
}

// The methods of NSDraggingDestination, which the window passes on to its delegate.

// delegateDraggingEntered handles draggingEntered:, invoked when the dragged image enters
// destination bounds or frame.
func delegateDraggingEntered(self, sender ID) uint {
	enterDelegate(self, "draggingEntered:", func(d *WindowDelegate) {
		for _, path := range collectPaths(sender) {
			d.emitEvent(tao.WindowEventHoveredFile{Path: path})
		}
	})
	return NSDragOperationCopy
}

// delegatePrepareForDragOperation handles prepareForDragOperation:, invoked when the image
// is released.
func delegatePrepareForDragOperation(ID) bool { return true }

// delegatePerformDragOperation handles performDragOperation:, invoked after the released
// image has been removed from the screen.
func delegatePerformDragOperation(self, sender ID) bool {
	enterDelegate(self, "performDragOperation:", func(d *WindowDelegate) {
		for _, path := range collectPaths(sender) {
			d.emitEvent(tao.WindowEventDroppedFile{Path: path})
		}
	})
	return true
}

// delegateConcludeDragOperation handles concludeDragOperation:, invoked when the dragging
// operation is complete.
func delegateConcludeDragOperation(ID) {}

// delegateDraggingExited handles draggingExited:, invoked when the dragging operation is
// cancelled.
func delegateDraggingExited(self ID) {
	enterDelegate(self, "draggingExited:", func(d *WindowDelegate) {
		d.emitEvent(tao.WindowEventHoveredFileCancelled{})
	})
}

// delegateMarkIsCheckingZoomedIn handles markIsCheckingZoomedIn. Nothing in upstream sends
// it anymore, nor the one below.
func delegateMarkIsCheckingZoomedIn(self ID) {
	enterDelegate(self, "markIsCheckingZoomedIn", func(d *WindowDelegate) { d.isCheckingZoomedIn = true })
}

// delegateClearIsCheckingZoomedIn handles clearIsCheckingZoomedIn.
func delegateClearIsCheckingZoomedIn(self ID) {
	enterDelegate(self, "clearIsCheckingZoomedIn", func(d *WindowDelegate) { d.isCheckingZoomedIn = false })
}

// delegateEffectiveAppearanceDidChange handles effectiveAppearanceDidChange:, a
// notification that may come on any thread. So it does not touch the state.
func delegateEffectiveAppearanceDidChange(self ID) { sys.PerformThemeChangeOnMainThread(self) }

// delegateEffectiveAppearanceDidChangedOnMainThread handles
// effectiveAppearanceDidChangedOnMainThread:.
func delegateEffectiveAppearanceDidChangedOnMainThread(self ID) {
	enterDelegate(self, "effectiveAppearanceDidChangedOnMainThread:", func(d *WindowDelegate) {
		theme := getNSTheme()
		currentTheme := d.currentTheme
		d.currentTheme = theme
		if currentTheme != theme {
			d.emitEvent(tao.WindowEventThemeChanged{Theme: theme})
		}
	})
}

// never is for a window that the application does not know yet.
func never() bool { return false }

// titleBarSize is what the window is larger than its content.
func titleBarSize(window ID) NSSize {
	currentRect := sys.WindowFrame(window)
	contentRect := sys.WindowContentRectForFrameRect(window, currentRect)
	return NSSize{
		Width:  currentRect.Size.Width - contentRect.Size.Width, // this tends to be 0
		Height: currentRect.Size.Height - contentRect.Size.Height,
	}
}

// setMinInnerSize sets the minimum and enlarges the window to it, first the width and then
// the height. superseded tells whether the application has closed the window or asked for
// another size since.
func setMinInnerSize(window ID, minSize dpi.LogicalSize, superseded func() bool) {
	// Convert from client area size to window size
	titleBar := titleBarSize(window)
	size := NSSize{Width: minSize.Width + titleBar.Width, Height: minSize.Height + titleBar.Height}
	sys.WindowSetMinSize(window, size)
	// If necessary, resize the window to match constraint
	fitFrame(window, superseded, func(current NSSize) NSSize {
		return NSSize{Width: max(current.Width, size.Width), Height: current.Height}
	})
	fitFrame(window, superseded, func(current NSSize) NSSize {
		return NSSize{Width: current.Width, Height: max(current.Height, size.Height)}
	})
}

// setMaxInnerSize sets the maximum and shrinks the window to it. See setMinInnerSize.
func setMaxInnerSize(window ID, maxSize dpi.LogicalSize, superseded func() bool) {
	// Convert from client area size to window size
	titleBar := titleBarSize(window)
	size := NSSize{Width: maxSize.Width + titleBar.Width, Height: maxSize.Height + titleBar.Height}
	sys.WindowSetMaxSize(window, size)
	// If necessary, resize the window to match constraint
	fitFrame(window, superseded, func(current NSSize) NSSize {
		return NSSize{Width: min(current.Width, size.Width), Height: current.Height}
	})
	fitFrame(window, superseded, func(current NSSize) NSSize {
		return NSSize{Width: current.Width, Height: min(current.Height, size.Height)}
	})
}

// fitFrame resizes the window if its size does not fit. It reads the frame anew: upstream
// keeps that from before the limit was set, but here the application can have moved the
// window since.
func fitFrame(window ID, superseded func() bool, fit func(NSSize) NSSize) {
	frame := sys.WindowFrame(window)
	size := fit(frame.Size)
	if size == frame.Size || superseded() {
		return
	}
	// The origin point of a rectangle is at its bottom left in Cocoa.
	// To ensure the window's top-left point remains the same:
	frame.Origin.Y += frame.Size.Height - size.Height
	frame.Size = size
	sys.WindowSetFrameDisplay(window, frame, false)
}

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window.rs (InitData,
// init, register_window_class, force_window_active) and mod.rs (Parent,
// PlatformSpecificWindowBuilderAttributes).
//
// CreateWindow is Window::new for the windows of an event loop. InitWindow is also for
// an owner with a window procedure of its own, which supplies through InitOptions what
// the event loop is for CreateWindow.
//
// Departures from upstream:
// - Failed Win32 calls that make upstream panic return errors, see window.go.
// - A panic in OnCreate goes on in InitWindow, like one in OnNCCreate. Upstream catches
//   only the latter and aborts the process on the former.
// - A window can be closed by a handler while it is being created. Then InitWindow
//   returns ErrWindowClosed.

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// ParentKind discriminates tao::platform_impl::windows::Parent.
type ParentKind int

// Parent variants in upstream order.
const (
	ParentNone ParentKind = iota
	ParentChildOf
	ParentOwnedBy
)

// Parent is tao::platform_impl::windows::Parent.
type Parent struct {
	Kind ParentKind
	HWND HWND
}

// PlatformSpecificWindowBuilderAttributes is
// tao::platform_impl::windows::PlatformSpecificWindowBuilderAttributes.
type PlatformSpecificWindowBuilderAttributes struct {
	Parent              Parent
	Menu                HMENU
	TaskbarIcon         *tao.Icon
	SkipTaskbar         bool
	WindowClassname     string
	NoRedirectionBitmap bool
	DragAndDrop         bool
	DecorationShadow    bool
	RTL                 bool
}

// DefaultPlatformSpecificWindowBuilderAttributes returns upstream's Default impl.
func DefaultPlatformSpecificWindowBuilderAttributes() PlatformSpecificWindowBuilderAttributes {
	return PlatformSpecificWindowBuilderAttributes{
		Parent:              Parent{Kind: ParentNone},
		Menu:                0,
		TaskbarIcon:         nil,
		NoRedirectionBitmap: false,
		DragAndDrop:         true,
		SkipTaskbar:         false,
		WindowClassname:     "Window Class",
		DecorationShadow:    true,
		RTL:                 false,
	}
}

// WithParentWindow is WindowBuilderExtWindows::with_parent_window.
func (a PlatformSpecificWindowBuilderAttributes) WithParentWindow(parent HWND) PlatformSpecificWindowBuilderAttributes {
	a.Parent = Parent{Kind: ParentChildOf, HWND: parent}
	return a
}

// WithOwnerWindow is WindowBuilderExtWindows::with_owner_window.
func (a PlatformSpecificWindowBuilderAttributes) WithOwnerWindow(parent HWND) PlatformSpecificWindowBuilderAttributes {
	a.Parent = Parent{Kind: ParentOwnedBy, HWND: parent}
	return a
}

// WithMenu is WindowBuilderExtWindows::with_menu.
func (a PlatformSpecificWindowBuilderAttributes) WithMenu(menu HMENU) PlatformSpecificWindowBuilderAttributes {
	a.Menu = menu
	return a
}

// WithTaskbarIcon is WindowBuilderExtWindows::with_taskbar_icon.
func (a PlatformSpecificWindowBuilderAttributes) WithTaskbarIcon(icon *tao.Icon) PlatformSpecificWindowBuilderAttributes {
	a.TaskbarIcon = icon
	return a
}

// WithNoRedirectionBitmap is WindowBuilderExtWindows::with_no_redirection_bitmap.
func (a PlatformSpecificWindowBuilderAttributes) WithNoRedirectionBitmap(flag bool) PlatformSpecificWindowBuilderAttributes {
	a.NoRedirectionBitmap = flag
	return a
}

// WithDragAndDrop is WindowBuilderExtWindows::with_drag_and_drop.
func (a PlatformSpecificWindowBuilderAttributes) WithDragAndDrop(flag bool) PlatformSpecificWindowBuilderAttributes {
	a.DragAndDrop = flag
	return a
}

// WithSkipTaskbar is WindowBuilderExtWindows::with_skip_taskbar.
func (a PlatformSpecificWindowBuilderAttributes) WithSkipTaskbar(skip bool) PlatformSpecificWindowBuilderAttributes {
	a.SkipTaskbar = skip
	return a
}

// WithWindowClassname is WindowBuilderExtWindows::with_window_classname.
func (a PlatformSpecificWindowBuilderAttributes) WithWindowClassname(classname string) PlatformSpecificWindowBuilderAttributes {
	a.WindowClassname = classname
	return a
}

// WithUndecoratedShadow is WindowBuilderExtWindows::with_undecorated_shadow.
func (a PlatformSpecificWindowBuilderAttributes) WithUndecoratedShadow(shadow bool) PlatformSpecificWindowBuilderAttributes {
	a.DecorationShadow = shadow
	return a
}

// WithRTL is WindowBuilderExtWindows::with_rtl.
func (a PlatformSpecificWindowBuilderAttributes) WithRTL(rtl bool) PlatformSpecificWindowBuilderAttributes {
	a.RTL = rtl
	return a
}

// InitOptions is what InitWindow needs from the owner of the window. CreateWindow fills
// it in from the event loop.
type InitOptions struct {
	// WndProc is public_window_callback. It is required, because only
	// a window procedure can carry out the destruction a Window asks for. It has to
	//   - hand WM_NCCREATE and WM_CREATE to InitData.OnNCCreate and OnCreate, and make
	//     the creation fail when they return an error;
	//   - from Attach on, run the handling of every message in Window.Dispatch, with
	//     OnDestroyMsg for DestroyMsgID and OnNCDestroy for WM_NCDESTROY.
	WndProc uintptr
	// ExtraStyle holds owner-required style bits kept across ApplyDiff.
	ExtraStyle uint32
	// Attach connects the *Window to the owner's message router before the first
	// native call that sends it messages. The router keeps it until WM_NCDESTROY, also
	// when InitWindow returns an error: the window may exist until then.
	Attach func(*Window)
	// EventLoopPreferredTheme returns the event loop's preferred_theme.
	EventLoopPreferredTheme func() *tao.Theme
	// OnRegisterWindow is runner_shared.register_window. WM_DESTROY undoes it.
	OnRegisterWindow func(HWND)
	// OnCreateWindowData is create_window_data up to OnRegisterWindow: the drop target.
	OnCreateWindowData func(*Window) error
	// TakePanicError is runner_shared.take_panic_error.
	TakePanicError func() any
	// AllowDarkModeForWindow is dark_mode::allow_dark_mode_for_window.
	AllowDarkModeForWindow func(hwnd HWND, isDarkMode bool)

	// target is InitData::event_loop. PublicWindowCallback needs it.
	target *EventLoopWindowTarget
}

// InitData carries inputs and outputs across CreateWindowExW's WM_NCCREATE and
// WM_CREATE messages.
type InitData struct {
	Attributes  tao.WindowAttributes
	PlAttribs   PlatformSpecificWindowBuilderAttributes
	WindowFlags WindowFlags
	Hooks       Hooks
	Options     InitOptions

	Window *Window
	// userdata is what on_nccreate returns, for windows of an event loop.
	userdata *windowData

	// ended reports that the window ended during its WM_NCCREATE. See endCreation.
	ended bool
	// created is the Window createWindow has made, also when a later step failed.
	created *Window
	// err is the first error of OnNCCreate and OnCreate. CreateWindowExW can only say
	// that the creation failed.
	err error
	// panicked is the value of a panic in OnNCCreate or OnCreate.
	panicked any
}

// errCreationPanicked tells the window procedure to make the creation fail. InitWindow
// panics with the original value, so its caller does not see this error.
var errCreationPanicked = errors.New("panic while the window was created")

// catch is EventLoopRunner::catch_unwind for the creation: no panic may cross
// CreateWindowExW.
func (d *InitData) catch(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if d.panicked == nil {
				d.panicked = r
			}
			err = errCreationPanicked
		}
		if err != nil && d.err == nil {
			d.err = err
		}
	}()
	return f()
}

// createWindow implements InitData::create_window.
func (d *InitData) createWindow(hwnd HWND) (*Window, error) {
	// Register for touch events if applicable.
	digitizer := uint32(sys.GetSystemMetrics(SM_DIGITIZER))
	if digitizer&NID_READY != 0 {
		sys.RegisterTouchWindow(hwnd, TWF_WANTPALM)
	}

	dpiVal, err := HwndDPI(hwnd)
	if err != nil {
		return nil, err
	}
	scaleFactor := dpiToScaleFactor(dpiVal)

	// If the system theme is dark, we need to set the window theme now before we
	// update the window flags (and possibly show the window for the first time).
	preferredTheme := d.Attributes.PreferredTheme
	themeQuery := preferredTheme
	if themeQuery == nil && d.Options.EventLoopPreferredTheme != nil {
		themeQuery = d.Options.EventLoopPreferredTheme()
	}
	currentTheme := tao.ThemeLight
	if d.Hooks.TryWindowTheme != nil {
		currentTheme = d.Hooks.TryWindowTheme(hwnd, themeQuery, false)
	}

	windowIcon, windowIconHandle, err := cloneIcon(d.Attributes.WindowIcon)
	if err != nil {
		return nil, err
	}

	w := newWindow(hwnd, d.Hooks)
	// This operation lasts until InitWindow returns: the message for the destruction
	// is not posted, and nothing the window owns released, while it is being created.
	w.life.begin()
	d.created = w
	if d.ended {
		w.life.finishDestroy()
		return nil, ErrWindowClosed
	}
	w.state.sizeConstraints = d.Attributes.InnerSizeConstraints
	// Upstream gives WindowState::new no taskbar icon; on_create sets it.
	w.state.windowIcon.icon, w.state.windowIcon.handle = windowIcon, windowIconHandle
	w.state.scaleFactor = scaleFactor
	w.state.currentTheme = currentTheme
	w.state.preferredTheme = preferredTheme
	w.state.backgroundColor = d.Attributes.BackgroundColor
	w.state.extraStyle = d.Options.ExtraStyle
	if d.Options.Attach != nil {
		d.Options.Attach(w)
	}
	w.state.SetWindowFlags(hwnd, func(f *WindowFlags) { *f = d.WindowFlags })
	if w.isClosed() {
		return nil, ErrWindowClosed
	}

	EnableNonClientDpiScaling(hwnd)
	return w, nil
}

// createWindowData implements InitData::create_window_data.
func (d *InitData) createWindowData(win *Window) error {
	if d.Options.OnCreateWindowData != nil {
		if err := d.Options.OnCreateWindowData(win); err != nil {
			return err
		}
		if win.isClosed() {
			return ErrWindowClosed
		}
	}
	if d.Options.OnRegisterWindow != nil {
		d.Options.OnRegisterWindow(win.hwnd)
	}
	if d.Options.target != nil {
		return d.createLoopWindowData(d.Options.target, win)
	}
	return nil
}

// createLoopWindowData is create_window_data for a window of an event loop. On an error
// PublicWindowCallback undoes what it has done.
func (d *InitData) createLoopWindowData(target *EventLoopWindowTarget, win *Window) error {
	d.userdata = &windowData{
		window:          win,
		runner:          target.runner,
		keyEventBuilder: NewKeyEventBuilder(),
		preferredTheme:  target.preferredTheme,
	}
	if d.PlAttribs.DragAndDrop {
		// It is ok if the initialize result is S_FALSE because it might happen that
		// multiple windows are created on the same thread.
		switch hr := sys.OleInitialize(); hr {
		case OLE_E_WRONGCOMPOBJ:
			return errors.New("OleInitialize failed! Result was: `OLE_E_WRONGCOMPOBJ`")
		case RPC_E_CHANGED_MODE:
			return errors.New("OleInitialize failed! Result was: `RPC_E_CHANGED_MODE`. " +
				"Make sure other crates are not using multithreaded COM library " +
				"on the same thread or disable drag and drop support.")
		default:
			if int32(hr) >= 0 {
				target.oleInitialized++
			}
		}
		// Both of these let Windows send messages, in which the window can end.
		if win.life.isDestroyed() {
			return ErrWindowClosed
		}
		open := func() bool { return !win.life.isDestroyed() }
		d.userdata.fileDropHandler = NewFileDropHandler(win.hwnd, open, target.runner.sendEvent)
		hr := sys.RegisterDragDrop(win.hwnd, d.userdata.fileDropHandler)
		if win.life.isDestroyed() {
			// OLE keeps its reference in a property of the window. There is nothing to
			// revoke anymore, and the handle can belong to another window.
			return ErrWindowClosed
		}
		if int32(hr) < 0 {
			return fmt.Errorf("RegisterDragDrop failed: HRESULT %#08x", hr)
		}
	}
	if win.life.isDestroyed() {
		return ErrWindowClosed
	}
	target.runner.registerWindow(win.hwnd, win)
	return nil
}

// OnNCCreate implements InitData::on_nccreate. On an error the window procedure must
// make the creation fail.
func (d *InitData) OnNCCreate(hwnd HWND) (bool, error) {
	err := d.catch(func() error {
		win, err := d.createWindow(hwnd)
		if err != nil {
			return err
		}
		if err := d.createWindowData(win); err != nil {
			return err
		}
		// A window closed by OnRegisterWindow fails in OnCreate instead. Only a window
		// that has got past WM_NCCREATE is sent WM_DESTROY, which undoes the
		// registration.
		d.Window = win
		return nil
	})
	return err == nil, err
}

// OnCreate implements InitData::on_create. On an error the window procedure must make
// the creation fail.
func (d *InitData) OnCreate() error { return d.catch(d.onCreate) }

func (d *InitData) onCreate() error {
	win := d.Window
	if win == nil {
		return errors.New("failed window creation")
	}
	if win.isClosed() {
		return ErrWindowClosed
	}

	// Making the window transparent.
	if d.Attributes.Transparent && !d.PlAttribs.NoRedirectionBitmap {
		// Empty region for the blur effect, so the window is fully transparent.
		region := sys.CreateRectRgn(0, 0, -1, -1)
		bb := DWM_BLURBEHIND{
			DwFlags:                DWM_BB_ENABLE | DWM_BB_BLURREGION,
			FEnable:                1,
			HRgnBlur:               region,
			FTransitionOnMaximized: 0,
		}
		sys.DwmEnableBlurBehindWindow(win.hwnd, &bb)
		sys.DeleteObject(region)
	}

	// Each of these does nothing once a handler has closed the window.
	if d.PlAttribs.SkipTaskbar {
		_ = win.SetSkipTaskbar(true)
	}
	// Upstream sets the window icon again although createWindow has stored it: that did
	// not tell Windows.
	if err := win.SetWindowIcon(d.Attributes.WindowIcon); err != nil {
		return err
	}
	if err := win.SetTaskbarIcon(d.PlAttribs.TaskbarIcon); err != nil {
		return err
	}
	if d.Attributes.ContentProtection {
		win.SetContentProtection(true)
	}
	win.SetVisible(d.Attributes.Visible)
	win.SetClosable(d.Attributes.Closable)
	if win.isClosed() {
		return ErrWindowClosed
	}
	return nil
}

// ownInputs replaces the pointers in attrs and plAttrs by copies, which upstream gets
// by value. A callback during the creation may close or change what the caller passed.
// release drops the copies.
func ownInputs(attrs *tao.WindowAttributes, plAttrs *PlatformSpecificWindowBuilderAttributes) (release func(), err error) {
	windowIcon, _, err := cloneIcon(attrs.WindowIcon)
	if err != nil {
		return nil, err
	}
	taskbarIcon, _, err := cloneIcon(plAttrs.TaskbarIcon)
	if err != nil {
		windowIcon.Close()
		return nil, err
	}
	var mode tao.VideoMode
	if attrs.Fullscreen != nil {
		fullscreen := *attrs.Fullscreen
		if fullscreen.IsExclusive() {
			mode = fullscreen.Exclusive.Clone()
			if mode.Inner() == nil {
				windowIcon.Close()
				taskbarIcon.Close()
				return nil, ErrEmptyHandle
			}
			fullscreen.Exclusive = &mode
		}
		if fullscreen.Monitor != nil {
			monitor := *fullscreen.Monitor
			fullscreen.Monitor = &monitor
		}
		attrs.Fullscreen = &fullscreen
	}
	if attrs.WindowIcon != nil {
		attrs.WindowIcon = &windowIcon
	}
	if plAttrs.TaskbarIcon != nil {
		plAttrs.TaskbarIcon = &taskbarIcon
	}
	attrs.PreferredTheme = copyThemePtr(attrs.PreferredTheme)
	if attrs.BackgroundColor != nil {
		color := *attrs.BackgroundColor
		attrs.BackgroundColor = &color
	}
	return func() {
		windowIcon.Close()
		taskbarIcon.Close()
		mode.Close()
	}, nil
}

// CreateWindow is Window::new: it creates a window whose messages become events of the
// event loop. It must run on the thread of the event loop. The owner supplies the hooks
// that are not translated yet; ExecuteInThread, PostToThread and TryWindowTheme are those
// of the event loop.
func CreateWindow(target *EventLoopWindowTarget, attrs tao.WindowAttributes, plAttrs PlatformSpecificWindowBuilderAttributes, hooks Hooks) (*Window, error) {
	executor := target.Executor()
	if !executor.InEventLoopThread() {
		return nil, ErrNotEventLoopThread
	}
	hooks.TryWindowTheme = TryWindowTheme
	hooks.ExecuteInThread = func(f func()) error {
		err := executor.ExecuteInThreadAndWait(f)
		if err != nil {
			slog.Error("tao: a function for the thread of a window did not run", "err", err)
		}
		return err
	}
	hooks.PostToThread = executor.ExecuteInThread
	return InitWindow(attrs, plAttrs, hooks, InitOptions{
		WndProc:                 sys.PublicWindowProc(),
		EventLoopPreferredTheme: target.preferredTheme.Load,
		TakePanicError: func() any {
			if err := target.runner.takePanicError(); err != nil {
				return err.value
			}
			return nil
		},
		AllowDarkModeForWindow: AllowDarkModeForWindow,
		target:                 target,
	})
}

// InitWindow implements tao's Windows init function. It must run on the thread that will
// own the window.
//
// When it returns an error or panics, no window is left behind: either CreateWindowExW
// has failed, and Windows has destroyed what there was, or the window has been destroyed
// or asked to be, as when upstream drops the Window it cannot return.
func InitWindow(
	attrs tao.WindowAttributes,
	plAttrs PlatformSpecificWindowBuilderAttributes,
	hooks Hooks,
	opts InitOptions,
) (*Window, error) {
	if opts.WndProc == 0 {
		return nil, errors.New("InitOptions.WndProc is not set")
	}
	releaseInputs, err := ownInputs(&attrs, &plAttrs)
	if err != nil {
		return nil, err
	}
	defer releaseInputs()

	className := registerWindowClass(plAttrs.WindowClassname, opts.WndProc)

	var windowFlags WindowFlags
	windowFlags.Set(MarkerDecorations, attrs.Decorations)
	windowFlags.Set(MarkerUndecoratedShadow, plAttrs.DecorationShadow)
	windowFlags.Set(AlwaysOnBottom, attrs.AlwaysOnBottom)
	windowFlags.Set(AlwaysOnTop, attrs.AlwaysOnTop)
	windowFlags.Set(NoBackBuffer, plAttrs.NoRedirectionBitmap)
	windowFlags.Set(Transparent, attrs.Transparent)
	// Visible and Maximized are set down below after the window has been configured.
	windowFlags.Set(Resizable, attrs.Resizable)
	windowFlags.Set(Minimizable, attrs.Minimizable)
	windowFlags.Set(Maximizable, attrs.Maximizable)
	// Will be changed later using SetClosable, but we need a default for diffing.
	windowFlags.Set(Closable, true)
	windowFlags.Set(Focusable, attrs.Focusable)
	windowFlags.Set(MarkerDontFocus, !attrs.Focused)
	windowFlags.Set(RightToLeftLayout, plAttrs.RTL)

	var parent HWND
	switch plAttrs.Parent.Kind {
	case ParentChildOf:
		windowFlags.Set(Child, true)
		if plAttrs.Menu != 0 {
			slog.Warn("tao: setting a menu on a child window is unsupported")
		}
		parent = plAttrs.Parent.HWND
	case ParentOwnedBy:
		windowFlags.Set(Popup, true)
		parent = plAttrs.Parent.HWND
	default:
		windowFlags.Set(OnTaskbar, true)
	}

	style, exStyle := windowFlags.ToWindowStyles()
	title := encodeWide(attrs.Title)

	targetMonitor, posX, posY, err := selectInitialMonitorAndPosition(attrs.Position, windowFlags)
	if err != nil {
		return nil, err
	}

	var desiredSize dpi.Size = attrs.InnerSize
	if desiredSize == nil {
		desiredSize = dpi.PhysicalSize{Width: 800, Height: 600}
	}
	clampedSize, err := attrs.InnerSizeConstraints.Clamp(desiredSize, targetMonitor.ScaleFactor())
	if err != nil {
		return nil, err
	}

	adjustedW, adjustedH, err := computeInitialAdjustedSize(clampedSize, targetMonitor, windowFlags, plAttrs.Menu != 0, exStyle)
	if err != nil {
		return nil, err
	}

	maximized := attrs.Maximized
	focused := attrs.Focused
	menu := plAttrs.Menu

	initData := &InitData{
		Attributes:  attrs,
		PlAttribs:   plAttrs,
		WindowFlags: windowFlags,
		Hooks:       hooks,
		Options:     opts,
	}
	creation := creationGuard{data: initData}
	defer creation.end()

	handle, createErr := sys.CreateWindowEx(
		exStyle,
		className,
		title,
		style,
		posX,
		posY,
		adjustedW,
		adjustedH,
		parent,
		menu,
		getInstanceHandle(),
		initData,
	)

	creation.returned, creation.handle = true, handle

	// If window creation in InitData panicked, re-panic here as upstream does.
	if opts.TakePanicError != nil {
		if p := opts.TakePanicError(); p != nil {
			panic(p)
		}
	}
	if initData.panicked != nil {
		panic(initData.panicked)
	}
	if initData.err != nil {
		return nil, initData.err
	}
	if createErr != nil {
		return nil, createErr
	}

	window := initData.Window
	if window == nil {
		return nil, errors.New("the window procedure did not pass WM_NCCREATE to InitData")
	}
	// The end of CreateWindowExW and TakePanicError can have closed the window.
	if window.isClosed() {
		return nil, ErrWindowClosed
	}

	if opts.AllowDarkModeForWindow != nil {
		opts.AllowDarkModeForWindow(handle, true)
	}

	// Need to set FULLSCREEN or MAXIMIZED after CreateWindowExW because if the
	// size is changed in WM_CREATE, the restored size will be stored as that size.
	if attrs.Fullscreen != nil {
		if err := window.SetFullscreenTao(attrs.Fullscreen); err != nil {
			return nil, err
		}
		window.forceActive()
	} else if maximized {
		window.SetMaximized(true)
	}

	if window.isClosed() {
		return nil, ErrWindowClosed
	}
	if !focused {
		window.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerDontFocus, false) })
	}

	creation.succeeded = true
	return window, nil
}

// creationGuard makes sure that InitWindow leaves no window behind when it fails. It
// stands for the drop of InitData.window, and for what upstream does not need: knowing
// that CreateWindowExW has failed, or that the window never got its Window.
type creationGuard struct {
	data      *InitData
	returned  bool // CreateWindowExW has returned
	handle    HWND // what it returned, 0 on failure
	succeeded bool
}

func (g *creationGuard) end() {
	w := g.data.created
	switch {
	case g.succeeded:
	case g.returned && g.handle == 0:
		// Windows has destroyed the window.
		if w != nil {
			w.life.finishDestroy()
		}
	case g.returned && g.data.Window == nil:
		// The window procedure let the creation succeed although OnNCCreate failed or
		// was not called. Nobody would answer DestroyMsgID. This is the owning thread.
		// If the window is gone already, the handle can belong to another one.
		if !g.data.ended && (w == nil || !w.life.isDestroyed()) {
			sys.DestroyWindow(g.handle)
		}
		if w != nil {
			w.life.finishDestroy()
		}
	default:
		// Also after a panic that went through CreateWindowExW.
		if w != nil {
			w.Close()
		}
	}
	if w != nil {
		w.end() // of the operation createWindow has begun
	}
}

func selectInitialMonitorAndPosition(position dpi.Position, windowFlags WindowFlags) (MonitorHandle, int32, int32, error) {
	if position != nil {
		var bestMonitor MonitorHandle
		var bestPos tao.PhysicalPosition
		var bestDist float64
		found := false

		for _, monitor := range AvailableMonitors() {
			mDPI := monitor.DPI()
			var frameThickness int32
			if windowFlags.ContainsShadow() {
				frameThickness = getFrameThickness(mDPI)
			}
			phys, dist, ok, err := positionOnMonitorDPI(position, mDPI, monitor.Position(), monitor.Size(), frameThickness)
			if err != nil {
				return 0, 0, 0, err
			}
			if ok && (!found || dist < bestDist) {
				found = true
				bestDist = dist
				bestMonitor = monitor
				bestPos = phys
			}
		}
		if found {
			return bestMonitor, bestPos.X, bestPos.Y, nil
		}
	}
	return PrimaryMonitor(), CW_USEDEFAULT, CW_USEDEFAULT, nil
}

func computeInitialAdjustedSize(clampedSize dpi.Size, targetMonitor MonitorHandle, windowFlags WindowFlags, hasMenu bool, exStyle uint32) (int32, int32, error) {
	phys, err := clampedSize.ToPhysicalU32(targetMonitor.ScaleFactor())
	if err != nil {
		return 0, 0, err
	}
	w, h := int32(phys.Width), int32(phys.Height)

	if windowFlags.Contains(MarkerDecorations) {
		adjStyle, _ := windowFlags.ToAdjustedWindowStyles()
		rect, err := sys.AdjustWindowRectEx(RECT{Left: 0, Top: 0, Right: w, Bottom: h}, adjStyle, hasMenu, exStyle)
		if err != nil {
			return 0, 0, fmt.Errorf("AdjustWindowRectEx failed: %w", err)
		}
		w = rect.Right - rect.Left
		h = rect.Bottom - rect.Top
	} else if windowFlags.UndecoratedWithShadows() {
		mDPI := targetMonitor.DPI()
		insets := calculateInsetsForDPI(mDPI)
		w += insets.Left + insets.Right
		h += insets.Top + insets.Bottom
	}
	return w, h, nil
}

func registerWindowClass(windowClassname string, wndProc uintptr) []uint16 {
	className := encodeWide(windowClassname)

	class := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		Style:         CS_HREDRAW | CS_VREDRAW | CS_OWNDC,
		LpfnWndProc:   wndProc,
		CbClsExtra:    0,
		CbWndExtra:    0,
		HInstance:     getInstanceHandle(),
		HIcon:         0,
		HCursor:       0, // must be null in order for cursor state to work properly
		HbrBackground: 0,
		LpszMenuName:  nil,
		HIconSm:       0,
	}

	// Upstream ignores errors because registering the same class twice fails
	// with ERROR_CLASS_ALREADY_EXISTS, and real errors surface in CreateWindowExW.
	_ = sys.RegisterClassEx(&class, className)
	return className
}

// forceWindowActive implements force_window_active. It stops when open reports that a
// handler has closed the window: Alt must not be pressed for a window that is going away.
func forceWindowActive(handle HWND, open func() bool) {
	// Try to focus the window without the hack first.
	if sys.SetForegroundWindow(handle) || !open() {
		return
	}

	// Simulate an Alt key press and release to bypass the foreground lock.
	altSC := uint16(sys.MapVirtualKey(uint32(VK_MENU), MAPVK_VK_TO_VSC))
	inputs := []INPUT{
		{
			Type: INPUT_KEYBOARD,
			Ki: KEYBDINPUT{
				WVk:     VK_LMENU,
				WScan:   altSC,
				DwFlags: KEYEVENTF_EXTENDEDKEY,
			},
		},
		{
			Type: INPUT_KEYBOARD,
			Ki: KEYBDINPUT{
				WVk:     VK_LMENU,
				WScan:   altSC,
				DwFlags: KEYEVENTF_EXTENDEDKEY | KEYEVENTF_KEYUP,
			},
		},
	}
	sys.SendInput(inputs)
	if !open() {
		return
	}
	_ = sys.SetForegroundWindow(handle)
}

func copyThemePtr(t *tao.Theme) *tao.Theme {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window.rs (InitData,
// init, register_window_class, force_window_active) and mod.rs (Parent,
// PlatformSpecificWindowBuilderAttributes).
//
// Not translated here (deferred to W2 / W6):
// - Drag and drop (OleInitialize, FileDropHandler, RegisterDragDrop) in
//   create_window_data (W6); exposed via InitOptions.OnCreateWindowData.
// - KeyEventBuilder, EventLoopRunner and WindowData allocation (W2); exposed
//   via InitOptions callbacks.
// - dark_mode::allow_dark_mode_for_window and try_window_theme (W2); exposed
//   via hooks/InitOptions.
// - public_window_callback (W2); passed via InitOptions.WndProc.

package windows

import (
	"errors"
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

// InitOptions supplies the W2/W6 plug-in points used by InitWindow.
type InitOptions struct {
	// WndProc is public_window_callback (deferred to W2).
	WndProc uintptr
	// ExtraStyle holds owner-required style bits kept across ApplyDiff.
	ExtraStyle uint32
	// Attach connects the *Window to the owner's message router before the first
	// native call inside createWindow.
	Attach func(*Window)
	// EventLoopPreferredTheme returns the event loop's preferred_theme (W2).
	EventLoopPreferredTheme func() *tao.Theme
	// OnRegisterWindow is runner_shared.register_window (W2).
	OnRegisterWindow func(HWND)
	// OnCreateWindowData is the plug-in point for W6 drag-and-drop
	// (OleInitialize, FileDropHandler, RegisterDragDrop) and W2 WindowData.
	OnCreateWindowData func(*Window) error
	// TakePanicError is runner_shared.take_panic_error (W2).
	TakePanicError func() any
	// AllowDarkModeForWindow is dark_mode::allow_dark_mode_for_window (W2).
	AllowDarkModeForWindow func(hwnd HWND, isDarkMode bool)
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
	preferredTheme := copyThemePtr(d.Attributes.PreferredTheme)
	themeQuery := preferredTheme
	if themeQuery == nil && d.Options.EventLoopPreferredTheme != nil {
		themeQuery = copyThemePtr(d.Options.EventLoopPreferredTheme())
	}
	currentTheme := tao.ThemeLight
	if d.Hooks.TryWindowTheme != nil {
		currentTheme = d.Hooks.TryWindowTheme(hwnd, themeQuery, false)
	}

	var windowIcon, taskbarIcon tao.Icon
	if d.Attributes.WindowIcon != nil {
		windowIcon = d.Attributes.WindowIcon.Clone()
		if windowIcon.Inner() == nil {
			return nil, ErrEmptyHandle
		}
	}
	if d.PlAttribs.TaskbarIcon != nil {
		taskbarIcon = d.PlAttribs.TaskbarIcon.Clone()
		if taskbarIcon.Inner() == nil {
			windowIcon.Close()
			return nil, ErrEmptyHandle
		}
	}

	var bgColor *tao.RGBA
	if d.Attributes.BackgroundColor != nil {
		c := *d.Attributes.BackgroundColor
		bgColor = &c
	}

	w := &Window{
		hwnd:  hwnd,
		hooks: d.Hooks,
	}
	w.state = WindowState{
		sizeConstraints: d.Attributes.InnerSizeConstraints,
		windowIcon:      windowIcon,
		taskbarIcon:     taskbarIcon,
		scaleFactor:     scaleFactor,
		currentTheme:    currentTheme,
		preferredTheme:  preferredTheme,
		backgroundColor: bgColor,
		extraStyle:      d.Options.ExtraStyle,
	}
	if d.Options.Attach != nil {
		d.Options.Attach(w)
	}
	w.state.SetWindowFlags(hwnd, func(f *WindowFlags) { *f = d.WindowFlags })
	if w.isClosed() {
		w.ReleaseState()
		return nil, ErrWindowClosed
	}

	EnableNonClientDpiScaling(hwnd)
	return w, nil
}

// createWindowData implements InitData::create_window_data.
// Drag-and-drop (W6) and EventLoopRunner/KeyEventBuilder (W2) plug in via
// Options.OnCreateWindowData and Options.OnRegisterWindow.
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
	return nil
}

// OnNCCreate implements InitData::on_nccreate.
func (d *InitData) OnNCCreate(hwnd HWND) (bool, error) {
	win, err := d.createWindow(hwnd)
	if err != nil {
		return false, err
	}
	if err := d.createWindowData(win); err != nil {
		win.ReleaseState()
		return false, err
	}
	if win.isClosed() {
		win.ReleaseState()
		return false, ErrWindowClosed
	}
	d.Window = win
	return true, nil
}

// OnCreate implements InitData::on_create.
func (d *InitData) OnCreate() error {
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
		if win.isClosed() {
			return ErrWindowClosed
		}
	}

	if d.PlAttribs.SkipTaskbar {
		_ = win.SetSkipTaskbar(true)
		if win.isClosed() {
			return ErrWindowClosed
		}
	}
	// Upstream sets icons again via WM_SETICON even though createWindow stored them.
	if err := win.SetWindowIcon(d.Attributes.WindowIcon); err != nil {
		return err
	}
	if win.isClosed() {
		return ErrWindowClosed
	}
	if err := win.SetTaskbarIcon(d.PlAttribs.TaskbarIcon); err != nil {
		return err
	}
	if win.isClosed() {
		return ErrWindowClosed
	}

	if d.Attributes.ContentProtection {
		win.SetContentProtection(true)
		if win.isClosed() {
			return ErrWindowClosed
		}
	}

	win.SetVisible(d.Attributes.Visible)
	if win.isClosed() {
		return ErrWindowClosed
	}
	win.SetClosable(d.Attributes.Closable)
	if win.isClosed() {
		return ErrWindowClosed
	}
	return nil
}

// InitWindow implements tao's Windows init function.
func InitWindow(
	attrs tao.WindowAttributes,
	plAttrs PlatformSpecificWindowBuilderAttributes,
	hooks Hooks,
	opts InitOptions,
) (*Window, error) {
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
	scaleFactor := targetMonitor.ScaleFactor()
	clampedSize, err := attrs.InnerSizeConstraints.Clamp(desiredSize, scaleFactor)
	if err != nil {
		return nil, err
	}

	adjustedW, adjustedH, err := computeInitialAdjustedSize(clampedSize, targetMonitor, scaleFactor, windowFlags, plAttrs.Menu != 0, exStyle)
	if err != nil {
		return nil, err
	}

	fullscreen := attrs.Fullscreen
	var fsClone *tao.Fullscreen
	var fsModeClone tao.VideoMode
	if fullscreen != nil {
		if fullscreen.IsExclusive() {
			fsModeClone = fullscreen.Exclusive.Clone()
			if fsModeClone.Inner() == nil {
				return nil, ErrEmptyHandle
			}
			fsClone = &tao.Fullscreen{Exclusive: &fsModeClone}
		} else {
			c := *fullscreen
			fsClone = &c
		}
	}
	defer fsModeClone.Close()

	maximized := attrs.Maximized
	focused := attrs.Focused
	menu := plAttrs.Menu

	initData := InitData{
		Attributes:  attrs,
		PlAttribs:   plAttrs,
		WindowFlags: windowFlags,
		Hooks:       hooks,
		Options:     opts,
	}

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
		&initData,
	)

	// If window creation in InitData panicked, re-panic here as upstream does.
	if opts.TakePanicError != nil {
		if p := opts.TakePanicError(); p != nil {
			if initData.Window != nil {
				initData.Window.ReleaseState()
			}
			panic(p)
		}
	}

	if createErr != nil {
		if initData.Window != nil {
			initData.Window.ReleaseState()
		}
		return nil, createErr
	}

	if opts.AllowDarkModeForWindow != nil {
		opts.AllowDarkModeForWindow(handle, true)
	}

	window := initData.Window
	if window == nil {
		return nil, errors.New("window creation succeeded without initializing InitData.Window")
	}
	if window.isClosed() {
		window.ReleaseState()
		return nil, ErrWindowClosed
	}

	// Need to set FULLSCREEN or MAXIMIZED after CreateWindowExW because if the
	// size is changed in WM_CREATE, the restored size will be stored as that size.
	if fsClone != nil {
		if err := window.SetFullscreenTao(fsClone); err != nil {
			window.ReleaseState()
			return nil, err
		}
		if window.isClosed() {
			window.ReleaseState()
			return nil, ErrWindowClosed
		}
		if window.hooks.ForceWindowActive != nil {
			window.hooks.ForceWindowActive(window.hwnd)
		} else {
			forceWindowActive(window.hwnd)
		}
	} else if maximized {
		window.SetMaximized(true)
	}

	if window.isClosed() {
		window.ReleaseState()
		return nil, ErrWindowClosed
	}
	if !focused {
		window.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerDontFocus, false) })
	}

	return window, nil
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

func computeInitialAdjustedSize(clampedSize dpi.Size, targetMonitor MonitorHandle, scaleFactor float64, windowFlags WindowFlags, hasMenu bool, exStyle uint32) (int32, int32, error) {
	phys, err := clampedSize.ToPhysicalU32(scaleFactor)
	if err != nil {
		return 0, 0, err
	}
	w, h := int32(phys.Width), int32(phys.Height)

	if windowFlags.Contains(MarkerDecorations) {
		adjStyle, _ := windowFlags.ToAdjustedWindowStyles()
		rect, ok := sys.AdjustWindowRectEx(RECT{Left: 0, Top: 0, Right: w, Bottom: h}, adjStyle, hasMenu, exStyle)
		if !ok {
			return 0, 0, errors.New("AdjustWindowRectEx failed")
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

// forceWindowActive implements force_window_active.
func forceWindowActive(handle HWND) {
	// Try to focus the window without the hack first.
	if sys.SetForegroundWindow(handle) {
		return
	}

	// Simulate an Alt key press and release to bypass the foreground lock.
	altSC := uint16(sys.MapVirtualKey(VK_MENU, MAPVK_VK_TO_VSC))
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
	_ = sys.SetForegroundWindow(handle)
}

func copyThemePtr(t *tao.Theme) *tao.Theme {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

//go:build windows

package windows

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/pkg/core"
)

// createAndRegisterOnMain creates a window and puts it on the list. Both happen in one
// go on the UI thread, so that cleanupOnExit, which runs there too, finds every window.
func (a *App) createAndRegisterOnMain(opts core.WindowOptions) (*Window, error) {
	if err := a.ensureMainThreadInit(); err != nil {
		return nil, err
	}
	win, err := a.createWindowOnMain(opts)
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	for _, existing := range a.windows {
		if existing != nil && existing.id == opts.Label {
			a.mu.Unlock()
			_ = win.Close()
			return nil, fmt.Errorf("window %q already exists", opts.Label)
		}
	}
	a.windows = append(a.windows, win)
	a.mu.Unlock()
	if _, err := win.open(); err != nil {
		// Closed from a hook or another goroutine before it was in the list.
		a.removeWindow(win)
		return nil, errClosedDuringCreation
	}
	return win, nil
}

var errClosedDuringCreation = fmt.Errorf("%w while it was being created", ErrWindowClosed)

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	// tao window.rs init. VISIBLE follows once the window is set up.
	flags := taowin.OnTaskbar | taowin.Closable // set_closable follows, as upstream
	flags.Set(taowin.MarkerDecorations, opts.HasDecorations())
	flags.Set(taowin.AlwaysOnBottom, opts.AlwaysOnBottom)
	flags.Set(taowin.AlwaysOnTop, opts.AlwaysOnTop)
	flags.Set(taowin.Transparent, opts.Transparent)
	flags.Set(taowin.Resizable, opts.Resizable)
	flags.Set(taowin.Minimizable, opts.IsMinimizable())
	flags.Set(taowin.Maximizable, opts.IsMaximizable())
	flags.Set(taowin.Focusable, opts.IsFocusable())
	flags.Set(taowin.MarkerDontFocus, a.smokeTest || !opts.IsFocused())
	decorated := opts.HasDecorations()
	// The web view is a child of this window, whose background must not be painted
	// over it. Upstream puts the web view in a container window with this style.
	const extraStyle = uint32(WS_CLIPCHILDREN)
	style, exStyle := flags.ToWindowStyles()
	style |= extraStyle
	screenW, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CXSCREEN)
	screenH, _, _ := syswin32.ProcGetSystemMetrics.Call(SM_CYSCREEN)
	// The process is per-monitor DPI aware, so CreateWindowExW takes physical pixels.
	// Window options are logical; scale them by the DPI the window will open on.
	// The menu bar is attached after creation, which grows the frame to match.
	createDPI := syswin32.GetSystemDPI()
	position, positioned := opts.Position()
	posX, posY := cwUseDefault, cwUseDefault
	if positioned {
		if p, dpi, ok := a.initialPositionOnMain(position, flags, opts.HasShadow()); ok {
			posX, posY, createDPI = p.X, p.Y, dpi
		}
	}
	physW := LogicalToPhysical(opts.Width, createDPI)
	physH := LogicalToPhysical(opts.Height, createDPI)
	outerW, outerH := syswin32.ComputeWindowOuterSize(physW, physH, style, exStyle, decorated, false, createDPI)
	if outerW <= 0 {
		outerW = int32(physW)
	}
	if outerH <= 0 {
		outerH = int32(physH)
	}
	_, x, y := ComputeCreateWindowParams(a.smokeTest, int(outerW), int(outerH), int(screenW), int(screenH))
	if positioned {
		x, y = posX, posY
	}

	hInst := syswin32.GetModuleHandle()
	classNamePtr := syswin32.UTF16Ptr(gouriWindowClassName)
	titlePtr := syswin32.UTF16Ptr(opts.Title)
	hwnd, _, lastErr := syswin32.ProcCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(style),
		uintptr(x),
		uintptr(y),
		uintptr(outerW),
		uintptr(outerH),
		0,
		0,
		hInst,
		0,
	)
	runtime.KeepAlive(classNamePtr)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 || !syswin32.IsValidWindow(hwnd) {
		return nil, fmt.Errorf("windows: CreateWindowExW failed (hwnd=0x%x): %v", hwnd, lastErr)
	}

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(a.getUserAgent())
	}

	darkVal, normTheme, themeErr := NormalizeWindowTheme(opts.Theme)
	if themeErr != nil {
		darkVal, normTheme = 0, ""
		if querySystemDarkMode() {
			darkVal = 1
		}
	}
	rawBG := strings.TrimSpace(opts.BackgroundColor)
	var parsedBG COREWEBVIEW2_COLOR
	hasCustomBG := false
	if rawBG != "" {
		if c, ok := WebView2ColorFromHex(rawBG); ok {
			parsedBG = c
			hasCustomBG = true
		}
	}

	w := &Window{
		id:         opts.Label,
		app:        a,
		// Option min sizes are logical (Tauri config) and follow the window's DPI.
		minWidth:   opts.MinWidth,
		minHeight:  opts.MinHeight,
		minLogical: true,
		// Tauri dragDropEnabled (default true): OS file drops become tauri://drag-*.
		dragDropEnabled:      opts.IsDragDropEnabled(),
		transparent:          opts.Transparent,
		shadow:               opts.HasShadow(),
		backgroundColor:      rawBG,
		useDirectComposition: a.useDirectComposition,
		wantVis:              opts.IsVisible(),
		userAgent:            ua,
		disableIPC:           opts.DisableIPC,
		theme:                normTheme,
		darkMode:             darkVal != 0,
		hasCustomBG:          hasCustomBG,
		bgColor:              parsedBG,
		skipTaskbar:          opts.SkipTaskbar,
		focusWebView:         opts.IsFocused(),
		hwnd:                 hwnd,
	}

	taowin.NewWindow(hwnd, flags, extraStyle, taowin.Hooks{
		ExecuteInThread:       func(f func()) { _ = a.dispatchMainSync(f) },
		ForceWindowActive:     forceWindowActive,
		TaskbarMarkFullscreen: syswin32.MarkTaskbarFullscreenWindow,
	}, func(native *taowin.Window) {
		w.native = native
		hwndRegistryMu.Lock()
		hwndWindows[hwnd] = w
		hwndRegistryMu.Unlock()
	})

	// Before anything can show the window. Upstream ignores a failure; a window
	// that was to be protected must not open without protection.
	if opts.ContentProtected {
		if err := setContentProtected(hwnd, true); err != nil {
			w.abandonOnMain()
			return nil, fmt.Errorf("windows: contentProtected: %w", err)
		}
	}
	if opts.VisibleOnAllWorkspaces {
		a.logger.Warn("window_option_unsupported", "window", w.id, "option", windowFlagVisibleOnAllWorkspaces)
	}

	syswin32.SetDwmDarkMode(hwnd, darkVal)
	a.mu.RLock()
	defaultIcon := append([]byte(nil), a.defaultIcon...)
	a.mu.RUnlock()
	if len(defaultIcon) > 0 {
		if err := w.applyIconBytesOnMain(defaultIcon); err != nil {
			a.logger.Warn("window_icon_apply_failed", "window", w.id, "error", err.Error())
		}
	}
	if !decorated {
		w.applyDwmChromeOnMain(hwnd)
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	}

	// GetDpiForSystem can be stale (scale changed since sign-in) or differ from the
	// monitor the window landed on; re-apply the logical size at the window's DPI.
	if winDPI := syswin32.GetWindowDPI(hwnd); winDPI != createDPI {
		ow, oh := syswin32.ComputeWindowOuterSize(LogicalToPhysical(opts.Width, winDPI), LogicalToPhysical(opts.Height, winDPI), style, exStyle, decorated, false, winDPI)
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(ow), uintptr(oh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	// Menu bars (App.SetMenu and plugin menus attached by the created hook) take
	// their height out of the client area; grow the frame so the requested client
	// size still holds, as AdjustWindowRectEx(bMenu=TRUE) would.
	var before RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&before)))
	a.applyCoreMenuOnMain(w)
	notifyWindowCreated(hwnd, w.id)
	if _, err := w.open(); err != nil {
		return nil, errClosedDuringCreation
	}
	var after RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&after)))
	if dh := (before.Bottom - before.Top) - (after.Bottom - after.Top); dh > 0 {
		var wr RECT
		_, _, _ = syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		_, _, _ = syswin32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(wr.Right-wr.Left), uintptr(wr.Bottom-wr.Top+dh), SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}

	if opts.SkipTaskbar {
		if err := setTaskbarTab(hwnd, false); err != nil {
			a.logger.Warn("window_skip_taskbar_failed", "window", w.id, "error", err.Error())
		}
	}
	if opts.IsVisible() || a.smokeTest {
		w.showOnMain(hwnd)
	}
	if !opts.IsClosable() {
		w.native.SetClosable(false)
	}
	if opts.Fullscreen {
		if err := w.SetFullscreen(true); err != nil {
			a.logger.Warn("window_fullscreen_failed", "window", w.id, "error", err.Error())
		}
		if _, err := w.open(); err == nil && !a.smokeTest {
			forceWindowActive(hwnd)
		}
	} else if opts.Maximized {
		w.native.SetMaximized(true)
	}
	if !a.smokeTest {
		w.native.RemoveDontFocus()
	}
	// Showing or resizing the window runs application hooks, which can close it.
	if _, err := w.open(); err != nil {
		return nil, errClosedDuringCreation
	}

	a.ensureWebView2EnvironmentOnMain(func(env *ICoreWebView2Environment, err error) {
		if err != nil {
			a.logger.Error("webview2_init_failed", "window", w.id, "error", err.Error())
			return
		}
		w.initWebView2ControllerOnMain(env)
	})

	return w, nil
}

// cwUseDefault is CW_USEDEFAULT: Windows picks the position.
const cwUseDefault = int32(-0x80000000)

// initialPositionOnMain finds the monitor a logical position is on and converts
// the position with its scale factor. UI thread.
func (a *App) initialPositionOnMain(position core.Position, flags taowin.WindowFlags, shadow bool) (tao.PhysicalPosition, uint32, bool) {
	infos, err := a.AvailableMonitors()
	if err != nil {
		return tao.PhysicalPosition{}, 0, false
	}
	monitors := make([]taowin.MonitorArea, 0, len(infos))
	for _, m := range infos {
		monitors = append(monitors, taowin.MonitorArea{
			DPI:      uint32(math.Round(m.ScaleFactor * 96)),
			Position: tao.PhysicalPosition{X: int32(m.Position.X), Y: int32(m.Position.Y)},
			Size:     tao.PhysicalSize{Width: uint32(m.Size.Width), Height: uint32(m.Size.Height)},
		})
	}
	flags.Set(taowin.MarkerUndecoratedShadow, shadow)
	return taowin.InitialPosition(tao.LogicalPosition{X: position.X, Y: position.Y}, flags, monitors, frameThickness)
}

// frameThickness is tao util.rs get_frame_thickness.
func frameThickness(dpi uint32) int32 {
	const smCxSizeFrame, smCxPaddedBorder = 32, 92
	return syswin32.GetSystemMetricsForDPI(smCxSizeFrame, dpi) + syswin32.GetSystemMetricsForDPI(smCxPaddedBorder, dpi)
}

// abandonOnMain destroys a window whose creation failed. Nobody has heard of it, so
// nobody is told it is gone, and the application does not end with it. UI thread.
func (w *Window) abandonOnMain() {
	w.destroyedEmitted.Store(true)
	if res, ok := w.detachResources(); ok {
		cleanupWin32AndCOM(res, true)
	}
}

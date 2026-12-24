//go:build windows

package windows

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/pkg/core"
)

const (
	gouriWindowClassName   = "GouriWin32WindowClass"
	gouriDispatchClassName = "GouriWin32DispatchClass"
)

var (
	hwndRegistryMu sync.RWMutex
	hwndWindows    = make(map[uintptr]*Window)
	hwndDispatch   = make(map[uintptr]*App)
)

// init pins the main goroutine to the process's initial OS thread, as the darwin
// runtime does: windows created in main() before Run, and the message loop Run
// starts, then share one thread (Win32 window affinity, tao's main-thread rule).
func init() {
	runtime.LockOSThread()
}

// Run pins the calling goroutine to the OS main thread, initializes COM STA and Win32
// windowing, opens configured windows if none have been created yet, and pumps the
// Win32 message loop until Quit() is called or all windows close.
func (a *App) Run() (err error) {
	a.mu.RLock()
	cfg := a.cfg
	hasCfg := a.hasCfg
	a.mu.RUnlock()
	if hasCfg {
		if err := cfg.ValidateLegacyOriginConfig(); err != nil {
			return err
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Win32 delivers a window's messages only to the thread that created it. If
	// windows were created on another thread, this loop would never see their
	// input, timers or WM_QUIT and the app would freeze silently.
	if tid := a.mainThreadID.Load(); tid != 0 && !a.isMainThread() {
		return fmt.Errorf("windows: Run must be called on the OS thread that created the app's windows (thread %d, Run is on thread %d); call CreateWindow and Run from the main goroutine", tid, syswin32.GetCurrentThreadID())
	}

	if err := a.ensureMainThreadInit(); err != nil {
		return err
	}
	var watchdog *time.Timer
	// Also if a function of the app panics: what is left on this thread when it ends can crash the process.
	defer func() {
		a.running.Store(false)
		if watchdog != nil {
			watchdog.Stop()
		}
		a.cleanupOnExit()
		if err == nil {
			err = a.getRunErr()
		}
	}()

	a.mu.RLock()
	needDefaultWindows := len(a.windows) == 0 && a.hasCfg && len(a.cfg.App.Windows) > 0
	var cfgWindows []core.WindowOptions
	if needDefaultWindows {
		cfgWindows = append([]core.WindowOptions(nil), a.cfg.App.Windows...)
	}
	smokeTest := a.smokeTest
	smokeTimeout := a.smokeTimeout
	a.mu.RUnlock()

	for _, wOpts := range cfgWindows {
		if _, err := a.CreateWindow(wOpts); err != nil {
			return fmt.Errorf("create configured window %q: %w", wOpts.Label, err)
		}
	}

	if smokeTest {
		if smokeTimeout <= 0 {
			smokeTimeout = 10 * time.Second
		}
		a.logger.Info("smoke_test_started", "timeout", smokeTimeout.String())
		watchdog = time.AfterFunc(smokeTimeout, func() {
			a.logger.Error("smoke_test_timeout",
				"timeout", smokeTimeout.String(),
				"error", "smoke test timed out before Quit()",
			)
			a.setRunErr(fmt.Errorf("smoke test timed out after %s", smokeTimeout))
			a.Quit()
		})
	}

	a.running.Store(true)
	// Drain any closures queued before the loop began.
	a.dispatcher.Drain()

	var msg MSG
	for {
		ret, _, _ := syswin32.ProcGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(ret) {
		case 0:
			// WM_QUIT received.
			return nil
		case -1:
			a.setRunErr(errors.New("windows: GetMessageW returned -1"))
			return nil
		default:
			if translateAccelerator(&msg) {
				continue
			}
			_, _, _ = syswin32.ProcTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = syswin32.ProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

// Quit cleanly exits the Win32 message loop from any goroutine.
func (a *App) Quit() {
	a.quitOnce.Do(func() {
		close(a.quitCh)
		_ = a.dispatchMainAsync(func() {
			_, _, _ = syswin32.ProcPostQuitMessage.Call(0)
		})
	})
}

func (a *App) setRunErr(err error) {
	a.runErrMu.Lock()
	if a.runErr == nil {
		a.runErr = err
	}
	a.runErrMu.Unlock()
}

func (a *App) getRunErr() error {
	a.runErrMu.Lock()
	err := a.runErr
	a.runErrMu.Unlock()
	return err
}

func (a *App) isMainThread() bool {
	tid := a.mainThreadID.Load()
	return tid != 0 && tid == syswin32.GetCurrentThreadID()
}

func (a *App) postDispatchWakeup() {
	a.initMu.Lock()
	hwnd := a.dispatchHWND
	a.initMu.Unlock()
	if hwnd != 0 {
		_, _, _ = syswin32.ProcPostMessageW.Call(hwnd, WM_APP_DISPATCH, 0, 0)
	}
}

// dispatchMainAsync runs fn on the UI thread: now when already there, otherwise later.
// It returns errWindowThreadGone if the UI thread takes no more work. On the UI thread
// itself fn always runs, also after the message loop has ended: cleanup needs that.
func (a *App) dispatchMainAsync(fn func()) error {
	if fn == nil {
		return nil
	}
	if a.isMainThread() {
		fn()
		return nil
	}
	return a.dispatcher.Dispatch(fn)
}

// dispatchMainSync runs fn on the UI thread and waits for it. It returns
// errWindowThreadGone if fn has not run and never will. A caller that can return an
// error must pass it on, and one that cannot must not take the results of fn for real.
// On the UI thread itself fn always runs, also after the message loop has ended.
func (a *App) dispatchMainSync(fn func()) error {
	if fn == nil {
		return nil
	}
	if a.mainThreadID.Load() == 0 || a.isMainThread() {
		fn()
		return nil
	}
	return a.dispatcher.DispatchSync(fn)
}

// onMain is dispatchMainSync for a function with an error of its own.
func (a *App) onMain(fn func() error) error {
	var err error
	if gone := a.dispatchMainSync(func() { err = fn() }); gone != nil {
		return gone
	}
	return err
}

// DispatchMainAsync schedules fn to execute asynchronously on the Win32 UI main thread.
// Once the app has left its message loop, fn is dropped, unless the caller is on that
// thread: there it runs at once, as always.
func (a *App) DispatchMainAsync(fn func()) {
	if a == nil {
		return
	}
	_ = a.dispatchMainAsync(fn)
}

// DispatchMainSync executes fn synchronously on the Win32 UI main thread. Once the app
// has left its message loop, it returns without having run fn, unless the caller is on
// that thread: there fn runs at once, as always.
func (a *App) DispatchMainSync(fn func()) {
	if a == nil {
		return
	}
	_ = a.dispatchMainSync(fn)
}

func (a *App) ensureMainThreadInit() (err error) {
	a.initMu.Lock()
	defer a.initMu.Unlock()
	if a.mainInited {
		return nil
	}
	a.mainThreadID.Store(syswin32.GetCurrentThreadID())

	// Must precede the first HWND: awareness and AUMID are fixed once UI is created.
	syswin32.EnableProcessDPIAwareness()
	a.applyAppUserModelID()

	defer func() {
		if err != nil {
			a.closeApartment()
		}
	}()
	if a.comInited, err = syswin32.CoInitializeSTA(); err != nil {
		return err
	}
	if err := oleInitialize(); err != nil {
		return err
	}
	a.oleInited = true

	if err := registerWindowClasses(); err != nil {
		return err
	}

	hInst := syswin32.GetModuleHandle()
	// The same window as tao's create_event_target_window: not message-only but
	// top-level and WS_VISIBLE, which nobody sees because a layered window is not
	// drawn before it is given its attributes. Windows then treats the program as one
	// that still has a window on the desktop while its real windows are hidden, and
	// lets it bring one to the front by showing it. WS_EX_TOOLWINDOW keeps it off the
	// taskbar also after Explorer restarts.
	dispatchHWND, _, lastErr := syswin32.ProcCreateWindowExW.Call(
		WS_EX_NOACTIVATE|wsExTransparent|wsExLayered|WS_EX_TOOLWINDOW,
		uintptr(unsafe.Pointer(syswin32.UTF16Ptr(gouriDispatchClassName))),
		0,
		0, // WS_OVERLAPPED
		0, 0, 0, 0,
		0,
		0,
		hInst,
		0,
	)
	if dispatchHWND == 0 {
		return fmt.Errorf("windows: create dispatch window: %v", lastErr)
	}
	syswin32.SetWindowLongStyle(dispatchHWND, WS_VISIBLE|WS_POPUP)

	hwndRegistryMu.Lock()
	hwndDispatch[dispatchHWND] = a
	hwndRegistryMu.Unlock()

	a.dispatchHWND = dispatchHWND
	a.mainInited = true
	return nil
}

func (a *App) cleanupOnExit() {
	a.dispatcher.Close()

	a.mu.Lock()
	wins := append([]*Window(nil), a.windows...)
	a.windows = nil
	tempDir := a.tempUserDataFolder
	a.tempUserDataFolder = ""
	a.mu.Unlock()

	for _, w := range wins {
		_ = w.Close()
	}

	a.envMu.Lock()
	env := a.env
	a.env = nil
	a.envMu.Unlock()
	if env != nil {
		env.Release()
	}

	a.initMu.Lock()
	dHWND := a.dispatchHWND
	a.dispatchHWND = 0
	a.mainInited = false
	a.initMu.Unlock()

	if dHWND != 0 {
		hwndRegistryMu.Lock()
		delete(hwndDispatch, dHWND)
		hwndRegistryMu.Unlock()
		_, _, _ = syswin32.ProcDestroyWindow.Call(dHWND)
	}

	a.initMu.Lock()
	a.closeApartment()
	a.initMu.Unlock()

	if tempDir != "" {
		_ = os.RemoveAll(tempDir)
	}
}

// closeApartment gives back what ensureMainThreadInit has initialized. Otherwise Windows closes the
// apartment while the thread ends and releases the drop targets that OLE still has, which is a call into
// Go on a thread that the Go runtime has already given up: a crash without a message. Needs a.initMu.
func (a *App) closeApartment() {
	if a.oleInited {
		a.oleInited = false
		_, _, _ = procOleUninitialize.Call()
	}
	if a.comInited {
		a.comInited = false
		syswin32.CoUninitialize()
	}
}

// --- Win32 Window Class Registration & WndProcs ---

var registerWindowClasses = registerWin32WindowClasses // a test lets it fail

// registerWin32WindowClasses runs for every app: Windows can drop the classes of a process when its last
// thread with a window ends.
func registerWin32WindowClasses() error {
	const errorClassAlreadyExists = syscall.Errno(1410)
	register := func(name string, class WNDCLASSEXW) error {
		className := syswin32.UTF16Ptr(name)
		class.CbSize = uint32(unsafe.Sizeof(class))
		class.LpszClassName = className
		atom, _, err := syswin32.ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&class)))
		runtime.KeepAlive(className)
		if atom == 0 && err != errorClassAlreadyExists {
			return fmt.Errorf("RegisterClassExW(%s): %v", name, err)
		}
		return nil
	}
	hInst := syswin32.GetModuleHandle()
	cursor, _, _ := syswin32.ProcLoadCursorW.Call(0, IDC_ARROW)
	iconLarge, iconSmall := syswin32.LoadAppIcons(hInst)
	if err := register(gouriWindowClassName, WNDCLASSEXW{
		Style:       CS_HREDRAW | CS_VREDRAW | CS_DBLCLKS,
		LpfnWndProc: syscall.NewCallback(gouriWindowProc),
		HInstance:   hInst,
		HIcon:       iconLarge,
		HCursor:     cursor,
		HIconSm:     iconSmall,
	}); err != nil {
		return err
	}
	return register(gouriDispatchClassName, WNDCLASSEXW{
		LpfnWndProc: syscall.NewCallback(gouriDispatchProc),
		HInstance:   hInst,
	})
}

func gouriDispatchProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if msg == WM_APP_DISPATCH {
		hwndRegistryMu.RLock()
		app := hwndDispatch[hwnd]
		hwndRegistryMu.RUnlock()
		if app != nil {
			app.dispatcher.Drain()
		}
		return 0
	}
	r1, _, _ := syswin32.ProcDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r1
}

const (
	wsExTransparent = 0x00000020
	wsExLayered     = 0x00080000
)

const (
	wmWindowPosChanging = 0x0046
	wmStyleChanging     = 0x007C
	wmSysCommand        = 0x0112
)

type styleStruct struct {
	StyleOld uint32
	StyleNew uint32
}

func gouriWindowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	hwndRegistryMu.RLock()
	win := hwndWindows[hwnd]
	hwndRegistryMu.RUnlock()

	if win != nil {
		if msg == uintptr(taowin.SetRetainStateOnSizeMsgID()) {
			win.native.OnSetRetainStateOnSize(wParam)
			return 0
		}
		if msg == taskbarCreatedMsg() && msg != 0 {
			win.onTaskbarCreated(hwnd)
		}
		switch msg {
		case WM_SIZE:
			win.native.OnSize(wParam)
			win.resizeWebViewToClient()
			if width, height, emit := ParseWMSize(wParam, lParam); emit {
				win.emitEvent("tauri://resize", map[string]int{
					"width":  width,
					"height": height,
				})
				if win.app != nil {
					if cb := win.app.getOnWindowResized(); cb != nil {
						callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
							cb(win.id, width, height)
						})
					}
				}
			}
			return 0
		case WM_ENTERSIZEMOVE:
			win.native.OnEnterSizeMove()
			if win.app != nil {
				if cb := win.app.getOnWindowLiveResize(); cb != nil {
					callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
						cb(win.id, true)
					})
				}
			}
			return 0
		case WM_EXITSIZEMOVE:
			win.native.OnExitSizeMove()
			if win.app != nil {
				if cb := win.app.getOnWindowLiveResize(); cb != nil {
					callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
						cb(win.id, false)
					})
				}
			}
			return 0
		case WM_MOVE:
			win.notifyControllerMoved()
			x, y := ParseWMMove(lParam)
			win.emitEvent("tauri://move", map[string]int{
				"x": x,
				"y": y,
			})
			return 0
		case WM_DPICHANGED:
			// Per-monitor awareness: Windows no longer rescales the window when it crosses
			// to a monitor with a different scale, it suggests a rect and expects the
			// window to apply it (tao event_loop.rs WM_DPICHANGED).
			if lParam != 0 {
				rc := *(*RECT)(syswin32.PtrFromUintptr(lParam))
				_, _, _ = syswin32.ProcSetWindowPos.Call(
					hwnd,
					0,
					uintptr(rc.Left), uintptr(rc.Top),
					uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top),
					SWP_NOZORDER|SWP_NOACTIVATE,
				)
			}
			win.resizeWebViewToClient()
			scale := ScaleFactorFromDPI(ParseWMDPIChanged(wParam))
			win.emitEvent("tauri://scale-change", map[string]any{
				"scaleFactor": scale,
			})
			if win.app != nil {
				if cb := win.app.getOnWindowDPIChanged(); cb != nil {
					callVoidCallbackSafe(win.app.Logger(), "on_window_dpi_changed_panic", func() {
						cb(win.id, scale)
					})
				}
			}
			return 0
		case WM_ACTIVATE:
			active := (wParam & 0xFFFF) != WA_INACTIVE
			win.handleFocusChanged(active)
		case WM_SETFOCUS:
			// The WebView2 content lives in child windows of another process; the
			// parent receiving focus (alt-tab, taskbar click, Focus()) does not move
			// keyboard focus into the page. Forward it like wry's parent_subclass_proc.
			win.moveFocusToWebView()
			win.handleFocusChanged(true)
		case WM_KILLFOCUS:
			// Focus moving into the window's own WebView2 children (MoveFocus on
			// activation, a click into the page) is not a blur; leaving the window
			// is reported by WM_ACTIVATE(WA_INACTIVE).
			if wParam != 0 {
				if r, _, _ := syswin32.ProcIsChild.Call(hwnd, wParam); r != 0 {
					break
				}
			}
			win.handleFocusChanged(false)
		case wmStyleChanging:
			// The web view is a direct child of this window, whose background must not
			// be painted over it. Upstream puts the web view in a container window with
			// WS_CLIPCHILDREN; keep that bit on every GWL_STYLE (-16) write here rather
			// than diverging inside internal/port/tao.
			if int32(wParam) == -16 && lParam != 0 {
				ss := (*styleStruct)(syswin32.PtrFromUintptr(lParam))
				ss.StyleNew |= WS_CLIPCHILDREN
				return 0
			}
		case wmWindowPosChanging:
			if lParam != 0 {
				win.native.OnWindowPosChanging((*taowin.WINDOWPOS)(syswin32.PtrFromUintptr(lParam)))
				return 0
			}
		case wmSysCommand:
			if win.native.OnSysCommand(wParam) {
				return 0
			}
		case WM_SETCURSOR:
			if win.handleCompositionSetCursor(hwnd, lParam) {
				return 1
			}
		case WM_MOUSEMOVE,
			WM_LBUTTONDOWN, WM_LBUTTONUP, WM_LBUTTONDBLCLK,
			WM_RBUTTONDOWN, WM_RBUTTONUP, WM_RBUTTONDBLCLK,
			WM_MBUTTONDOWN, WM_MBUTTONUP, WM_MBUTTONDBLCLK,
			WM_XBUTTONDOWN, WM_XBUTTONUP, WM_XBUTTONDBLCLK,
			WM_MOUSEWHEEL, WM_MOUSEHWHEEL, WM_MOUSELEAVE:
			if ret, handled := win.handleCompositionMouseMessage(hwnd, msg, wParam, lParam); handled {
				return ret
			}
		case WM_NCCALCSIZE:
			decorated := win.native.IsDecorated()
			fullscreen := win.native.Fullscreen() != nil
			if !decorated {
				if fullscreen || lParam == 0 {
					return 0
				}
				var clientRect *RECT
				if wParam == 0 {
					clientRect = (*RECT)(syswin32.PtrFromUintptr(lParam))
				} else {
					clientRect = &(*NCCALCSIZE_PARAMS)(syswin32.PtrFromUintptr(lParam)).Rgrc[0]
				}
				if zoomed, _, _ := syswin32.ProcIsZoomed.Call(hwnd); zoomed != 0 {
					if mi, ok := syswin32.GetMonitorInfoForRectOrWindow(clientRect, hwnd); ok {
						*clientRect = AdjustMaximizedUndecoratedRect(mi.RcWork, syswin32.QueryAutoHideTaskbarEdges())
					}
				}
				return 0
			}
		case WM_NCHITTEST:
			decorated := win.native.IsDecorated()
			resizable := win.native.IsResizable()
			fullscreen := win.native.Fullscreen() != nil
			if !decorated && resizable && !fullscreen {
				if zoomed, _, _ := syswin32.ProcIsZoomed.Call(hwnd); zoomed == 0 {
					var rc RECT
					if ok, _, _ := syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
						cx, cy := ParseWMMove(lParam)
						dpi := syswin32.GetWindowDPI(hwnd)
						pad := syswin32.GetSystemMetricsForDPI(SM_CXPADDEDBORDER, dpi)
						borderX := syswin32.GetSystemMetricsForDPI(SM_CXFRAME, dpi) + pad
						borderY := syswin32.GetSystemMetricsForDPI(SM_CYFRAME, dpi) + pad
						if hit, matched := HitTestUndecoratedBorder(rc, int32(cx), int32(cy), borderX, borderY); matched {
							return hit
						}
					}
				}
			}
		case WM_ERASEBKGND:
			win.mu.Lock()
			transparent := win.transparent
			hasCustomBG := win.hasCustomBG
			customBG := win.bgColor
			darkMode := win.darkMode
			win.mu.Unlock()
			if colorRef, paint := ResolveEraseBackground(transparent, hasCustomBG, customBG, darkMode); paint && wParam != 0 {
				var rc RECT
				if ok, _, _ := syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
					brush, _, _ := syswin32.ProcCreateSolidBrush.Call(uintptr(colorRef))
					if brush != 0 {
						_, _, _ = syswin32.ProcFillRect.Call(wParam, uintptr(unsafe.Pointer(&rc)), brush)
						_, _, _ = syswin32.ProcDeleteObject.Call(brush)
					}
				}
			}
			return 1
		case WM_SETTINGCHANGE:
			if lParam == 0 || IsThemeSettingChange(syswin32.UTF16PtrToString((*uint16)(syswin32.PtrFromUintptr(lParam)))) {
				win.refreshAutoThemeOnMain(hwnd)
			}
		case WM_GETMINMAXINFO:
			dpi := syswin32.GetWindowDPI(hwnd)
			minW, minH := win.minInnerSizeAt(dpi)
			style, exStyle := win.native.State().WindowFlags().ToWindowStyles()
			decorated := win.native.IsDecorated()
			if lParam != 0 && (minW > 0 || minH > 0) {
				// MinTrackSize is the physical outer size for the window's current DPI.
				outerW, outerH := syswin32.ComputeWindowOuterSize(minW, minH, style, exStyle, decorated, AttachedMenuBar(hwnd) != 0, dpi)
				mmi := (*MINMAXINFO)(syswin32.PtrFromUintptr(lParam))
				if minW > 0 {
					mmi.MinTrackSize.X = outerW
				}
				if minH > 0 {
					mmi.MinTrackSize.Y = outerH
				}
				return 0
			}
		case WM_CLOSE:
			win.closeRequested()
			return 0
		case WM_COMMAND:
			// Menu-bar selection (HIWORD(wParam) == 0) or accelerator (== 1), no control handle.
			if code := (wParam >> 16) & 0xFFFF; (code == 0 || code == accelCommandHiWord) && lParam == 0 {
				cmdID := uint16(wParam & 0xFFFF)
				if win.app != nil && win.app.handleCoreMenuCommand(win, hwnd, cmdID) {
					return 0
				}
				if dispatchMenuCommand(hwnd, cmdID) {
					return 0
				}
			}
		case WM_DESTROY:
			// The attached menu bar is destroyed with the window.
			win.mu.Lock()
			win.coreMenu = nil
			win.mu.Unlock()
			releaseWindowAccelerators(hwnd)
			notifyWindowDestroyed(hwnd, win.id)
			win.cleanupFromDestroy()
			return 0
		}
	}

	r1, _, _ := syswin32.ProcDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r1
}

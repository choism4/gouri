// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5: what src/lib.rs, src/window/windows.rs,
// src/monitor/windows.rs and src/dialog/windows.rs call on Windows.
//
// Missing: the icons of tao (WinIcon), so every icon fails with a BadIcon; the overlay icon; the
// progress bar of the taskbar; softbuffer, so a transparent window is not drawn.
//
// The thread of the event loop belongs to COM as soon as it has a window. It has to live as long as
// the process, see doc.go of internal/port/wry/webview2.

//go:build windows

package tauriruntimewry

import (
	"errors"
	"log/slog"
	"os"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/webview2"
)

var (
	procEnableWindow          = win32.User32DLL.NewProc("EnableWindow")
	procIsWindowEnabled       = win32.User32DLL.NewProc("IsWindowEnabled")
	procAdjustWindowRect      = win32.User32DLL.NewProc("AdjustWindowRect")
	procDwmGetWindowAttribute = win32.DwmapiDLL.NewProc("DwmGetWindowAttribute")
)

// NativeSystem is the System of Windows.
func NativeSystem() System { return systemWindows{} }

type systemWindows struct{ UnsupportedSystem }

func (systemWindows) OS() OS { return OSWindows }

func (systemWindows) CurrentThread() uint64 {
	id, _, _ := win32.ProcGetCurrentThreadID.Call()
	return uint64(uint32(id))
}

func (systemWindows) NewEventLoop(options EventLoopOptions) (tao.EventLoop, error) {
	attributes := windows.DefaultPlatformSpecificEventLoopAttributes()
	attributes.AnyThread = options.AnyThread
	attributes.ExitProcess = os.Exit
	if hook := options.MsgHook; hook != nil {
		attributes.MsgHook = func(msg *windows.MSG) bool { return hook(uintptr(unsafe.Pointer(msg))) }
	}
	builder := tao.NewEventLoopBuilder()
	builder.PlatformSpecific = attributes
	return builder.Build(windows.EventLoopBackend{})
}

func (systemWindows) RunReturn(loop tao.EventLoop, handler tao.EventHandler) (int32, error) {
	return loop.Platform().(*windows.EventLoop).RunReturn(handler), nil
}

func (systemWindows) Exit(code int32) { os.Exit(int(code)) }

func (systemWindows) Icons() tao.IconBackend             { return missingIcons{} }
func (systemWindows) Windows() tao.PlatformWindowBackend { return windowsBackend{} }
func (systemWindows) Webviews() wry.WebViewBackend       { return webview2Backend{} }
func (systemWindows) WebContexts() wry.WebContextFactory { return nil }

func (systemWindows) BuilderAttributes(a PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	out := windows.DefaultPlatformSpecificWindowBuilderAttributes()
	switch {
	case a.ParentWindow != 0:
		out.Parent = windows.Parent{Kind: windows.ParentChildOf, HWND: a.ParentWindow}
	case a.OwnerWindow != 0:
		out.Parent = windows.Parent{Kind: windows.ParentOwnedBy, HWND: a.OwnerWindow}
	}
	out.WindowClassname = a.WindowClassname
	out.NoRedirectionBitmap = a.NoRedirectionBitmap
	out.DragAndDrop = a.DragAndDrop
	out.DecorationShadow = a.UndecoratedShadow
	out.SkipTaskbar = a.SkipTaskbar
	return out
}

func winWindow(w *tao.Window) *windows.Window { return w.Inner().(windowsWindow).Window }
func winWebview(w *wry.WebView) webview2.InnerWebView {
	return w.Inner().(webview2Webview).InnerWebView
}

func (systemWindows) WindowHandle(w *tao.Window) (any, error) { return winWindow(w).HWND(), nil }

func (systemWindows) DisplayHandle(tao.EventLoopWindowTarget) (any, error) {
	return WindowsDisplayHandle{}, nil
}

// WindowsDisplayHandle is raw_window_handle::WindowsDisplayHandle, which has nothing in it.
type WindowsDisplayHandle struct{}

func (systemWindows) RawWindow(w *tao.Window) tauriruntime.RawWindow {
	return tauriruntime.RawWindow{HWND: winWindow(w).HWND()}
}

func (systemWindows) WorkArea(m tao.MonitorHandle) PhysicalRect {
	var handle uintptr
	if inner, ok := m.Inner().(interface{ Hmonitor() uintptr }); ok {
		handle = inner.Hmonitor()
	}
	return MonitorWorkAreaWindows(nativeMonitorInfo{}, handle, m)
}

func (systemWindows) SetEnabled(w *tao.Window, enabled bool) {
	native := winWindow(w)
	WindowSetEnabledWindows(nativeWindow{native}, native.HWND(), enabled)
}

func (systemWindows) IsEnabled(w *tao.Window) bool {
	native := winWindow(w)
	return WindowIsEnabledWindows(nativeWindow{native}, native.HWND())
}

func (systemWindows) Center(w *tao.Window) {
	native := winWindow(w)
	WindowCenterWindows(nativeWindow{native}, native.HWND())
}

func (systemWindows) Webview(_ *tao.Window, w *wry.WebView) (any, func()) {
	native := winWebview(w)
	controller, environment := native.Controller(), native.Environment()
	return WebviewWindows{Controller: controller, Environment: environment}, func() {
		environment.Release()
		controller.Release()
	}
}

func (systemWindows) NewWindowWebview(w *wry.WebView) (any, error) {
	return winWebview(w).WebView(), nil
}

func (systemWindows) Reparent(w *wry.WebView, window *tao.Window) error {
	return winWebview(w).Reparent(winWindow(window).HWND())
}

func (systemWindows) SetSkipTaskbar(w *tao.Window, skip bool) error {
	return winWindow(w).SetSkipTaskbar(skip)
}

func (systemWindows) SetShadow(w *tao.Window, enable bool) { winWindow(w).SetUndecoratedShadow(enable) }

func (systemWindows) SetOverlayIcon(*tao.Window, *tao.Icon) {
	slog.Warn("tauri-runtime-wry: the overlay icon is not translated yet")
}

func (systemWindows) SetWebviewTheme(w *wry.WebView, theme wry.Theme) error {
	return winWebview(w).SetTheme(theme)
}

func (systemWindows) NewSurface(*tao.Window) (Surface, error) {
	return nil, errors.New("tauri-runtime-wry: softbuffer is not translated yet")
}

func (systemWindows) AdjustWindowRect() (left, top, right int32, ok bool) {
	const wsOverlappedWindow = 0x00CF0000
	var rect MonitorRect
	r, _, _ := procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&rect)), wsOverlappedWindow, 0)
	return rect.Left, rect.Top, rect.Right, uint32(r) != 0
}

func (systemWindows) AddFocusListeners(w *wry.WebView, gotFocus, lostFocus func()) (gotErr, lostErr error) {
	native := winWebview(w)
	return native.AddGotFocus(gotFocus), native.AddLostFocus(lostFocus)
}

func (systemWindows) AddFullscreenListener(w *wry.WebView, changed func(bool)) error {
	return winWebview(w).AddContainsFullScreenElementChanged(changed)
}

// WebviewRuntimeMissing shows the MessageBoxW of upstream without the feature common-controls-v6, as a Go
// program has no manifest that asks for these controls.
func (systemWindows) WebviewRuntimeMissing(message string) {
	DialogErrorWindows(nativeDialog{}, false, message)
}

func (systemWindows) ResizeHandler() ResizeHandler { return resizeWindows{} }

// resizeWindows is the module undecorated_resizing.
type resizeWindows struct{}

func (resizeWindows) AttachWindow(w *tao.Window) {
	native := winWindow(w)
	if err := AttachResizeHandler(NativeResizeSys{}, native.HWND(), native.HasUndecoratedShadow()); err != nil {
		slog.Error("tauri-runtime-wry: attach_resize_handler", "err", err)
	}
}

func (resizeWindows) DetachWindow(w *tao.Window) {
	DetachResizeHandler(NativeResizeSys{}, winWindow(w).HWND())
}

func (resizeWindows) UpdateDragRegion(w *tao.Window, hasUndecoratedShadow bool) {
	UpdateDragHwndRgnForUndecorated(NativeResizeSys{}, winWindow(w).HWND(), hasUndecoratedShadow)
}

func (resizeWindows) AttachWebview(*wry.WebView) {}

// missingIcons stands for the icons of tao.
type missingIcons struct{}

func (missingIcons) IconFromRGBA(rgba []byte, width, height uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewNoIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	return nil, tao.BadIconOsError{Err: errors.New("the icons of Windows are not translated yet")}
}

// nativeMonitorInfo is MonitorInfoSys.
type nativeMonitorInfo struct{}

func (nativeMonitorInfo) GetMonitorInfoW(monitor uintptr) (MonitorRect, bool) {
	var info struct {
		size          uint32
		monitor, work MonitorRect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	r, _, _ := win32.ProcGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info.work, uint32(r) != 0
}

// nativeWindow is WindowWinSys.
type nativeWindow struct{ window *windows.Window }

func (nativeWindow) EnableWindow(hwnd uintptr, enabled bool) {
	var value uintptr
	if enabled {
		value = 1
	}
	_, _, _ = procEnableWindow.Call(hwnd, value)
}

func (nativeWindow) IsWindowEnabled(hwnd uintptr) bool {
	r, _, _ := procIsWindowEnabled.Call(hwnd)
	return uint32(r) != 0
}

func (n nativeWindow) CurrentMonitor() (PhysicalRect, bool) {
	monitor, ok := n.window.CurrentMonitor()
	if !ok {
		return PhysicalRect{}, false
	}
	return MonitorWorkAreaWindows(nativeMonitorInfo{}, monitor.Hmonitor(), monitor.ToTaoMonitorHandle()), true
}

func (n nativeWindow) OuterSize() dpi.PhysicalSize { return windowsWindow{n.window}.OuterSize() }
func (n nativeWindow) InnerSize() dpi.PhysicalSize { return windowsWindow{n.window}.InnerSize() }
func (n nativeWindow) IsDecorated() bool           { return n.window.IsDecorated() }

func (nativeWindow) DwmExtendedFrameBounds(hwnd uintptr) (MonitorRect, bool) {
	const extendedFrameBounds = 9
	var rect MonitorRect
	if procDwmGetWindowAttribute.Find() != nil {
		return rect, false
	}
	hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, extendedFrameBounds, uintptr(unsafe.Pointer(&rect)), unsafe.Sizeof(rect))
	return rect, int32(hr) >= 0
}

func (n nativeWindow) SetOuterPosition(position dpi.PhysicalPosition) {
	windowsWindow{n.window}.SetOuterPosition(position)
}

// nativeDialog is DialogWinSys.
type nativeDialog struct{}

func (nativeDialog) MessageBoxW(hwnd uintptr, text, caption string, flags uint32) int32 {
	r, _, _ := win32.ProcMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(win32.UTF16Ptr(text))),
		uintptr(unsafe.Pointer(win32.UTF16Ptr(caption))), uintptr(flags))
	return int32(r)
}

// TaskDialogIndirect and ShellExecuteW belong to common-controls-v6.
func (nativeDialog) TaskDialogIndirect(TaskDialogConfig) int32 { return -1 }
func (nativeDialog) ShellExecuteW(string, int32)               {}

// windowsBackend makes the windows of tao.
type windowsBackend struct{}

func (windowsBackend) NewWindow(target tao.PlatformEventLoopWindowTarget, attributes tao.WindowAttributes, specific tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	loop, ok := target.(*windows.EventLoopWindowTarget)
	if !ok {
		return nil, errors.New("the event loop is not that of Windows")
	}
	own, ok := specific.(windows.PlatformSpecificWindowBuilderAttributes)
	if !ok {
		return nil, errors.New("the window attributes are not those of Windows")
	}
	window, err := windows.CreateWindow(loop, attributes, own, windows.Hooks{
		TaskbarMarkFullscreen: win32.MarkTaskbarFullscreenWindow,
		SetSkipTaskbar:        setSkipTaskbar,
	})
	if err != nil {
		return nil, err
	}
	return windowsWindow{window}, nil
}

// setSkipTaskbar is set_skip_taskbar of tao. COM is there, as every window of tao initializes it for drag
// and drop or, like here, does it first.
func setSkipTaskbar(hwnd windows.HWND, skip bool) error {
	const apartmentThreaded, addTab, deleteTab = 0x2, 4, 5
	// S_FALSE and RPC_E_CHANGED_MODE are fine: COM is initialized. As com_initialized of tao, this is
	// never undone.
	_, _, _ = win32.ProcCoInitializeEx.Call(0, apartmentThreaded)
	clsid := win32.CLSIDTaskbarList
	iid := win32.MustParseGUID("{56FDF342-FD6D-11D0-958A-006097C9A090}")
	var list unsafe.Pointer
	hr, _, _ := win32.ProcCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, win32.CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&list)))
	if int32(hr) < 0 || list == nil {
		return syscall.Errno(uint32(hr))
	}
	defer win32.ComRelease(list)
	slot := uintptr(addTab)
	if skip {
		slot = deleteTab
	}
	table := *(*unsafe.Pointer)(list)
	method := *(*uintptr)(unsafe.Add(table, slot*unsafe.Sizeof(slot)))
	if hr, _, _ := win32.ComSyscall(method, uintptr(list), hwnd); int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

// windowsWindow makes a tao.PlatformWindow of the window of tao: where upstream logs or ignores an error
// that its methods do not return, this logs it.
type windowsWindow struct{ *windows.Window }

func logWindow(method string, err error) {
	if err != nil {
		slog.Error("tao: "+method, "err", err)
	}
}

func osError(err error) tao.ExternalError {
	if err == nil {
		return nil
	}
	return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(err)}
}

func (w windowsWindow) Id() tao.PlatformWindowId { return w.ID() }

func (w windowsWindow) InnerSize() dpi.PhysicalSize {
	size, err := w.Window.InnerSize()
	logWindow("inner_size", err)
	return size
}

func (w windowsWindow) OuterSize() dpi.PhysicalSize {
	size, err := w.Window.OuterSize()
	logWindow("outer_size", err)
	return size
}

func (w windowsWindow) SetOuterPosition(position dpi.Position) {
	logWindow("set_outer_position", w.Window.SetOuterPosition(position))
}
func (w windowsWindow) SetInnerSize(size dpi.Size) {
	logWindow("set_inner_size", w.Window.SetInnerSize(size))
}
func (w windowsWindow) SetMinInnerSize(size dpi.Size) {
	logWindow("set_min_inner_size", w.Window.SetMinInnerSize(size))
}
func (w windowsWindow) SetMaxInnerSize(size dpi.Size) {
	logWindow("set_max_inner_size", w.Window.SetMaxInnerSize(size))
}
func (w windowsWindow) SetInnerSizeConstraints(c tao.WindowSizeConstraints) {
	logWindow("set_inner_size_constraints", w.Window.SetInnerSizeConstraints(c))
}
func (w windowsWindow) SetWindowIcon(icon *tao.Icon) {
	logWindow("set_window_icon", w.Window.SetWindowIcon(icon))
}
func (w windowsWindow) SetImePosition(position dpi.Position) {
	logWindow("set_ime_position", w.Window.SetImePosition(position))
}

func (w windowsWindow) SetFullscreen(f *tao.Fullscreen) error { return w.SetFullscreenTao(f) }
func (w windowsWindow) Fullscreen() *tao.Fullscreen           { return w.FullscreenTao() }

func (w windowsWindow) SetProgressBar(tao.ProgressBarState) {
	slog.Warn("tao: the progress bar of the taskbar is not translated yet")
}

// SetVisibleOnAllWorkspaces does nothing on Windows.
func (w windowsWindow) SetVisibleOnAllWorkspaces(bool) {}

func (w windowsWindow) SetCursorPosition(position dpi.Position) tao.ExternalError {
	return osError(w.Window.SetCursorPosition(position))
}
func (w windowsWindow) SetCursorGrab(grab bool) tao.ExternalError {
	return osError(w.Window.SetCursorGrab(grab))
}
func (w windowsWindow) DragWindow() tao.ExternalError {
	w.Window.DragWindow()
	return nil
}
func (w windowsWindow) DragResizeWindow(direction tao.ResizeDirection) tao.ExternalError {
	w.Window.DragResizeWindow(direction)
	return nil
}
func (w windowsWindow) SetIgnoreCursorEvents(ignore bool) tao.ExternalError {
	w.Window.SetIgnoreCursorEvents(ignore)
	return nil
}
func (w windowsWindow) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	position, err := w.Window.CursorPosition()
	return position, osError(err)
}

func taoMonitor(m windows.MonitorHandle, ok bool) (tao.MonitorHandle, bool) {
	if !ok {
		return tao.MonitorHandle{}, false
	}
	return m.ToTaoMonitorHandle(), true
}

func (w windowsWindow) CurrentMonitor() (tao.MonitorHandle, bool) {
	return taoMonitor(w.Window.CurrentMonitor())
}
func (w windowsWindow) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return taoMonitor(w.Window.PrimaryMonitor())
}
func (w windowsWindow) MonitorFromPoint(x, y float64) (tao.MonitorHandle, bool) {
	return taoMonitor(w.Window.MonitorFromPoint(x, y))
}
func (w windowsWindow) AvailableMonitors() []tao.PlatformMonitorHandle {
	var all []tao.PlatformMonitorHandle
	for _, m := range w.Window.AvailableMonitors() {
		all = append(all, m.ToTaoMonitorHandle().Inner())
	}
	return all
}

// webview2Backend makes the web views of wry.
type webview2Backend struct{}

func (webview2Backend) New(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return madeWebview(webview2.New(webview2.Host{Sys: webview2.NativeSys{}}, window, *a, *p))
}

func (webview2Backend) NewAsChild(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return madeWebview(webview2.NewAsChild(webview2.Host{Sys: webview2.NativeSys{}}, window, *a, *p))
}

func (webview2Backend) WebViewVersion() (string, error) {
	return webview2.PlatformWebViewVersion(webview2.NativeSys{})
}

func madeWebview(made webview2.InnerWebView, err error) (wry.InnerWebView, error) {
	if err != nil {
		return nil, err
	}
	return webview2Webview{made}, nil
}

// webview2Webview has WebViewExtWindows. What it returns as any is a webview2.Owned.
type webview2Webview struct{ webview2.InnerWebView }

var _ wry.WebViewExtWindows = webview2Webview{}

func (w webview2Webview) Controller() any                 { return w.InnerWebView.Controller() }
func (w webview2Webview) Environment() any                { return w.InnerWebView.Environment() }
func (w webview2Webview) RawWebView() any                 { return w.InnerWebView.WebView() }
func (w webview2Webview) ReparentHWND(hwnd uintptr) error { return w.InnerWebView.Reparent(hwnd) }

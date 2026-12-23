// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/mod.rs (first half: container
// window, environment, controller, settings, theme, background color, memory
// usage level, DevTools, bounds, visibility, focus, reparent, and version).
//
// Handlers, IPC, custom protocols, cookies, zoom, history, print, clear
// browsing data, drag-and-drop, and browser extension loading are left for W4
// and connect through W4Hooks. See doc.go for the ownership table and W4
// plug-in points.

package webview2

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

const containerClassName = "WRY_WEBVIEW"

// containerWndProcID is a stable identity token representing defaultWindowProc
// when comparing WNDCLASSEXW.WndProcID for stale DLL class detection.
const containerWndProcID uintptr = 1

// W4Hooks holds optional plug-in points implemented by slice W4.
// Any nil field is skipped cleanly by W3.
type W4Hooks struct {
	// IsClosed, if non-nil, is checked after every operation that can run a
	// nested message loop or send a window message during construction.
	IsClosed func() bool

	// AttachHandlers installs window-close, title, page-load, navigation,
	// new-window, download, IPC, custom-protocol, clipboard, and permission
	// handlers (mod.rs:554-627, 721-1281).
	AttachHandlers func(hwnd HWND, webview WebView2, env Environment, attrs *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes, webviewID string) error

	// AddInitScript adds an initialization script (mod.rs:549-552, 1462-1473).
	AddInitScript func(webview WebView2, script string) error

	// LoadURLWithHeaders navigates with HTTP headers (mod.rs:638-640, 1998-2027).
	LoadURLWithHeaders func(webview WebView2, env Environment, url string, headers *wry.HeaderMap) error

	// LoadExtensions loads browser extensions (mod.rs:662-668, 1549-1568).
	LoadExtensions func(webview WebView2, extensionPath string) error

	// AttachDragDrop disables external drop, creates DragDropController, attaches
	// the main-thread dispatcher subclass, and returns a release function called
	// first in InnerWebView.Close() (mod.rs:172-184, 1290-1362).
	AttachDragDrop func(hwnd HWND, controller Controller, handler any) (release func(), err error)
}

func (h *W4Hooks) isClosed() bool {
	return h != nil && h.IsClosed != nil && h.IsClosed()
}

// parentSubclassEntry keeps the cloned controller alive for the parent
// window subclass. dwRefData stores an opaque uint64 ID, never a Go pointer.
type parentSubclassEntry struct {
	sys        Sys
	controller Controller
	proc       SubclassProc
}

var (
	parentSubclassesMu sync.Mutex
	parentSubclasses   = map[uintptr]*parentSubclassEntry{}
	nextSubclassID     atomic.Uintptr
)

func storeParentSubclass(entry *parentSubclassEntry) uintptr {
	id := nextSubclassID.Add(1)
	if id == 0 {
		id = nextSubclassID.Add(1)
	}
	parentSubclassesMu.Lock()
	parentSubclasses[id] = entry
	parentSubclassesMu.Unlock()
	return id
}

func takeParentSubclass(id uintptr) (*parentSubclassEntry, bool) {
	parentSubclassesMu.Lock()
	entry, ok := parentSubclasses[id]
	if ok {
		delete(parentSubclasses, id)
	}
	parentSubclassesMu.Unlock()
	return entry, ok
}

func peekParentSubclass(id uintptr) (*parentSubclassEntry, bool) {
	parentSubclassesMu.Lock()
	entry, ok := parentSubclasses[id]
	parentSubclassesMu.Unlock()
	return entry, ok
}

// RegisterExecMsg registers the "Wry::ExecMsg" window message (EXEC_MSG_ID,
// mod.rs:47-48).
func RegisterExecMsg(sys Sys) uint32 {
	return sys.RegisterWindowMessageA(ExecMsgName)
}

// InnerWebView is the translated wry::webview2::InnerWebView (mod.rs:61-74).
// All native calls must occur on the owning UI thread. mu protects the Go
// fields against reentrant Close() calls and is never held across a native call.
type InnerWebView struct {
	sys Sys
	id  string

	mu              sync.Mutex
	closed          bool
	parent          HWND
	hwnd            HWND
	isChild         bool
	controller      Controller
	webview         WebView2
	env             Environment
	dragDropRelease func()
}

// Close translates Drop for InnerWebView (mod.rs:76-89).
// It is safe to call more than once or reentrantly from inside a message loop:
// only the first caller executes teardown, with mu unlocked during native calls.
func (w *InnerWebView) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	releaseDragDrop := w.dragDropRelease
	controller := w.controller
	webview := w.webview
	env := w.env
	hwnd := w.hwnd
	parent := w.parent
	isChild := w.isChild
	sys := w.sys
	w.dragDropRelease = nil
	w.controller = nil
	w.webview = nil
	w.env = nil
	w.hwnd = 0
	w.parent = 0
	w.mu.Unlock()

	// Revoke drop targets while the windows they are registered on still exist.
	if releaseDragDrop != nil {
		releaseDragDrop()
	}
	if controller != nil {
		_ = controller.Close()
		controller.Release()
	}
	if webview != nil {
		webview.Release()
	}
	if env != nil {
		env.Release()
	}
	if isChild {
		if hwnd != 0 && sys != nil {
			_ = sys.DestroyWindow(hwnd)
		}
	} else {
		if parent != 0 && sys != nil {
			detachParentSubclass(sys, parent)
		}
	}
}

// IsClosed reports whether Close has been initiated on w.
func (w *InnerWebView) IsClosed() bool {
	if w == nil {
		return true
	}
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	return closed
}

// New translates InnerWebView::new (mod.rs:94-104).
func New(
	sys Sys,
	window wry.HasWindowHandle,
	attrs wry.WebViewAttributes,
	plAttrs wry.PlatformSpecificWebViewAttributes,
	hooks *W4Hooks,
) (*InnerWebView, error) {
	hwnd, err := extractWin32HWND(window)
	if err != nil {
		return nil, err
	}
	return newInHWND(sys, hwnd, attrs, plAttrs, false, hooks)
}

// NewAsChild translates InnerWebView::new_as_child (mod.rs:107-118).
func NewAsChild(
	sys Sys,
	parent wry.HasWindowHandle,
	attrs wry.WebViewAttributes,
	plAttrs wry.PlatformSpecificWebViewAttributes,
	hooks *W4Hooks,
) (*InnerWebView, error) {
	hwnd, err := extractWin32HWND(parent)
	if err != nil {
		return nil, err
	}
	return newInHWND(sys, hwnd, attrs, plAttrs, true, hooks)
}

func extractWin32HWND(h wry.HasWindowHandle) (HWND, error) {
	if h == nil {
		return 0, ErrUnsupportedWindowHandle
	}
	raw, err := h.WindowHandle()
	if err != nil {
		return 0, err
	}
	hwnd, ok := raw.(HWND)
	if !ok || hwnd == 0 {
		return 0, ErrUnsupportedWindowHandle
	}
	return hwnd, nil
}

// newInHWND translates InnerWebView::new_in_hwnd (mod.rs:121-199).
func newInHWND(
	sys Sys,
	parent HWND,
	attrs wry.WebViewAttributes,
	plAttrs wry.PlatformSpecificWebViewAttributes,
	isChild bool,
	hooks *W4Hooks,
) (*InnerWebView, error) {
	if sys == nil {
		return nil, ErrNoSystemBackend
	}
	if parent == 0 {
		return nil, ErrUnsupportedWindowHandle
	}

	_ = sys.CoInitializeEx(0, COINIT_APARTMENTTHREADED)
	if hooks.isClosed() {
		return nil, ErrWebViewClosed
	}

	hwnd, err := createContainerHWND(sys, parent, &attrs, isChild)
	if err != nil {
		return nil, err
	}
	cleanupHWND := true
	defer func() {
		if cleanupHWND {
			_ = sys.DestroyWindow(hwnd)
		}
	}()
	if hooks.isClosed() {
		return nil, ErrWebViewClosed
	}

	dropHandler := attrs.DragDropHandler
	attrs.DragDropHandler = nil
	bounds := attrs.Bounds

	var id string
	if attrs.ID != nil {
		id = *attrs.ID
	} else {
		id = strconv.FormatInt(int64(hwnd), 10)
	}

	var backgroundColor *wry.RGBA
	if attrs.Transparent {
		c := wry.RGBA{R: 0, G: 0, B: 0, A: 0}
		backgroundColor = &c
	} else if attrs.BackgroundColor != nil {
		c := *attrs.BackgroundColor
		backgroundColor = &c
	}

	var env Environment
	if plAttrs.Environment != nil {
		existing, ok := plAttrs.Environment.(Environment)
		if !ok {
			return nil, fmt.Errorf("webview2: invalid environment type %T", plAttrs.Environment)
		}
		env = existing.Clone()
	} else {
		env, err = createEnvironment(sys, &attrs, plAttrs, hooks)
		if err != nil {
			return nil, err
		}
	}
	cleanupEnv := true
	defer func() {
		if cleanupEnv && env != nil {
			env.Release()
		}
	}()
	if hooks.isClosed() {
		return nil, ErrWebViewClosed
	}

	controller, err := createController(sys, hwnd, env, attrs.Incognito, backgroundColor, plAttrs.ProfileName, hooks)
	if err != nil {
		return nil, err
	}
	cleanupController := true
	defer func() {
		if cleanupController && controller != nil {
			_ = controller.Close()
			controller.Release()
		}
	}()
	if hooks.isClosed() {
		return nil, ErrWebViewClosed
	}

	webview, subclassAttached, err := initWebView(sys, parent, hwnd, id, attrs, env, controller, plAttrs, isChild, hooks)
	if err != nil {
		if subclassAttached {
			detachParentSubclass(sys, parent)
		}
		return nil, err
	}
	cleanupWebView := true
	defer func() {
		if cleanupWebView && webview != nil {
			webview.Release()
		}
	}()
	if hooks.isClosed() {
		if subclassAttached {
			detachParentSubclass(sys, parent)
		}
		return nil, ErrWebViewClosed
	}

	var releaseDragDrop func()
	if dropHandler != nil && hooks != nil && hooks.AttachDragDrop != nil {
		releaseDragDrop, err = hooks.AttachDragDrop(hwnd, controller, dropHandler)
		if err != nil {
			if subclassAttached {
				detachParentSubclass(sys, parent)
			}
			return nil, err
		}
		if hooks.isClosed() {
			if releaseDragDrop != nil {
				releaseDragDrop()
			}
			if subclassAttached {
				detachParentSubclass(sys, parent)
			}
			return nil, ErrWebViewClosed
		}
	}

	w := &InnerWebView{
		sys:             sys,
		id:              id,
		parent:          parent,
		hwnd:            hwnd,
		isChild:         isChild,
		controller:      controller,
		webview:         webview,
		env:             env,
		dragDropRelease: releaseDragDrop,
	}

	// Ownership has moved into w; disable partial defers before final sizing.
	cleanupHWND = false
	cleanupEnv = false
	cleanupController = false
	cleanupWebView = false

	if isChild {
		target := wry.DefaultRect()
		if bounds != nil {
			target = *bounds
		}
		if err := w.SetBounds(target); err != nil {
			w.Close()
			return nil, err
		}
	} else {
		if err := w.ResizeToParent(); err != nil {
			w.Close()
			_ = sys.DestroyWindow(hwnd)
			return nil, err
		}
	}
	if hooks.isClosed() || w.IsClosed() {
		w.Close()
		return nil, ErrWebViewClosed
	}

	return w, nil
}

// createContainerHWND translates InnerWebView::create_container_hwnd (mod.rs:203-328).
func createContainerHWND(sys Sys, parent HWND, attrs *wry.WebViewAttributes, isChild bool) (HWND, error) {
	defaultWindowProc := func(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
		if msg == WM_SETFOCUS {
			// Fix dioxus issue #2900: forward focus to the first child window
			// (the WebView2 document window).
			if child, err := sys.GetWindow(hwnd, GW_CHILD); err == nil && child != 0 {
				_, _ = sys.SetFocus(child)
			}
		}
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}

	hinstance := sys.GetInstanceHandle()
	class := WNDCLASSEXW{
		CbSize:        uint32(0), // populated by real backend if needed
		Style:         CS_HREDRAW | CS_VREDRAW,
		LpfnWndProc:   defaultWindowProc,
		WndProcID:     containerWndProcID,
		HInstance:     hinstance,
		LpszClassName: containerClassName,
	}

	// If registration fails, the class already exists in this module or was
	// left behind by an unloaded DLL with a stale window procedure.
	if sys.RegisterClassExW(&class) == 0 {
		registered, ok := sys.GetClassInfoExW(hinstance, containerClassName)
		stale := ok && registered.WndProcID != containerWndProcID
		if stale {
			if err := sys.UnregisterClassW(containerClassName, hinstance); err == nil {
				sys.RegisterClassExW(&class)
			}
		}
	}

	windowStyles := WS_CHILD | WS_CLIPCHILDREN
	if attrs.Visible {
		windowStyles |= WS_VISIBLE
	}

	winDPI := HWNDDPI(sys, parent)
	scaleFactor := DPIToScaleFactor(winDPI)

	var x, y, width, height int32
	if isChild {
		if attrs.Bounds != nil {
			pos, err := posToPhysicalF64CastI32(attrs.Bounds.Position, scaleFactor)
			if err != nil {
				return 0, err
			}
			sz, err := sizeToPhysicalU32CastI32(attrs.Bounds.Size, scaleFactor)
			if err != nil {
				return 0, err
			}
			x, y = pos.X, pos.Y
			width, height = sz.Width, sz.Height
		} else {
			x, y = CW_USEDEFAULT, CW_USEDEFAULT
			width, height = CW_USEDEFAULT, CW_USEDEFAULT
		}
	} else {
		pb, err := parentBounds(sys, parent)
		if err != nil {
			return 0, err
		}
		x, y = 0, 0
		width, height = pb.Width, pb.Height
	}

	hwnd, err := sys.CreateWindowExW(
		0,
		containerClassName,
		"",
		windowStyles,
		x, y, width, height,
		parent,
		0,
		hinstance,
		0,
	)
	if err != nil {
		return 0, err
	}

	if err := sys.SetWindowPos(
		hwnd,
		HWND_TOP,
		0, 0, 0, 0,
		SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOOWNERZORDER|SWP_NOSIZE,
	); err != nil {
		_ = sys.DestroyWindow(hwnd)
		return 0, err
	}

	return hwnd, nil
}

// buildAdditionalBrowserArgs produces the WebView2 additional browser args
// matching mod.rs:341-370.
func buildAdditionalBrowserArgs(attrs *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) string {
	if plAttrs.AdditionalBrowserArgs != nil {
		return *plAttrs.AdditionalBrowserArgs
	}
	// remove "mini menu" and "smart screen"
	var b strings.Builder
	b.WriteString("--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection")
	if attrs.Autoplay {
		b.WriteString(" --autoplay-policy=no-user-gesture-required")
	}
	if attrs.ProxyConfig != nil {
		switch p := attrs.ProxyConfig.(type) {
		case wry.ProxyConfigHTTP:
			b.WriteString(" --proxy-server=http://")
			b.WriteString(p.Endpoint.Host)
			b.WriteByte(':')
			b.WriteString(p.Endpoint.Port)
		case *wry.ProxyConfigHTTP:
			if p != nil {
				b.WriteString(" --proxy-server=http://")
				b.WriteString(p.Endpoint.Host)
				b.WriteByte(':')
				b.WriteString(p.Endpoint.Port)
			}
		case wry.ProxyConfigSocks5:
			b.WriteString(" --proxy-server=socks5://")
			b.WriteString(p.Endpoint.Host)
			b.WriteByte(':')
			b.WriteString(p.Endpoint.Port)
		case *wry.ProxyConfigSocks5:
			if p != nil {
				b.WriteString(" --proxy-server=socks5://")
				b.WriteString(p.Endpoint.Host)
				b.WriteByte(':')
				b.WriteString(p.Endpoint.Port)
			}
		}
	}
	return b.String()
}

// createEnvironment translates InnerWebView::create_environment (mod.rs:332-412).
func createEnvironment(
	sys Sys,
	attrs *wry.WebViewAttributes,
	plAttrs wry.PlatformSpecificWebViewAttributes,
	hooks *W4Hooks,
) (Environment, error) {
	var dataDirectory string
	if attrs.Context != nil {
		if dd := attrs.Context.DataDirectory(); dd != nil {
			dataDirectory = *dd
		}
	}

	additionalBrowserArgs := buildAdditionalBrowserArgs(attrs, &plAttrs)

	options, err := sys.NewEnvironmentOptions()
	if err != nil {
		return nil, err
	}
	defer options.Release()

	if err := options.SetAdditionalBrowserArguments(additionalBrowserArgs); err != nil {
		return nil, err
	}
	if err := options.SetAreBrowserExtensionsEnabled(plAttrs.BrowserExtensionsEnabled); err != nil {
		return nil, err
	}

	lcid := sys.GetUserDefaultUILanguage()
	lang := sys.LCIDToLocaleName(uint32(lcid), LOCALE_ALLOW_NEUTRAL_NAMES)
	if err := options.SetLanguage(lang); err != nil {
		return nil, err
	}

	scrollBarStyle := COREWEBVIEW2_SCROLLBAR_STYLE_DEFAULT
	if plAttrs.ScrollBarStyle == wry.ScrollBarStyleFluentOverlay {
		scrollBarStyle = COREWEBVIEW2_SCROLLBAR_STYLE_FLUENT_OVERLAY
	}
	if err := options.SetScrollBarStyle(scrollBarStyle); err != nil {
		return nil, err
	}

	var (
		done   bool
		resEnv Environment
		resErr error
	)
	if err := sys.CreateCoreWebView2EnvironmentWithOptions("", dataDirectory, options, func(hr HRESULT, env Environment) {
		done = true
		if hr != S_OK {
			if env != nil {
				env.Release()
			}
			resErr = &COMError{Op: "CreateCoreWebView2EnvironmentWithOptions", Code: hr}
			return
		}
		if env == nil {
			resErr = ErrNilEnvironment
			return
		}
		resEnv = env
	}); err != nil {
		return nil, err
	}

	if err := sys.WaitWithPump(func() bool { return done }); err != nil {
		if resEnv != nil {
			resEnv.Release()
		}
		return nil, err
	}
	if resErr != nil {
		return nil, resErr
	}
	if hooks.isClosed() {
		if resEnv != nil {
			resEnv.Release()
		}
		return nil, ErrWebViewClosed
	}
	return resEnv, nil
}

// createController translates InnerWebView::create_controller (mod.rs:416-471).
func createController(
	sys Sys,
	hwnd HWND,
	env Environment,
	incognito bool,
	backgroundColor *wry.RGBA,
	profileName *string,
	hooks *W4Hooks,
) (Controller, error) {
	var (
		done    bool
		resCtrl Controller
		resErr  error
	)
	completed := func(hr HRESULT, controller Controller) {
		done = true
		if hr != S_OK {
			if controller != nil {
				_ = controller.Close()
				controller.Release()
			}
			resErr = &COMError{Op: "CreateCoreWebView2Controller", Code: hr}
			return
		}
		if controller == nil {
			resErr = ErrNilController
			return
		}
		resCtrl = controller
	}

	if env10, ok := env.AsEnvironment10(); ok {
		func() {
			defer env10.Release()
			opts, err := env10.CreateCoreWebView2ControllerOptions()
			if err != nil {
				resErr = err
				done = true
				return
			}
			defer opts.Release()

			if backgroundColor != nil {
				if opts3, ok := opts.AsControllerOptions3(); ok {
					a := backgroundColor.A
					if a != 0 {
						a = 255
					}
					err := opts3.SetDefaultBackgroundColor(Color{
						R: backgroundColor.R,
						G: backgroundColor.G,
						B: backgroundColor.B,
						A: a,
					})
					opts3.Release()
					if err != nil {
						resErr = err
						done = true
						return
					}
				}
			}

			if err := opts.SetIsInPrivateModeEnabled(incognito); err != nil {
				resErr = err
				done = true
				return
			}

			if profileName != nil {
				if err := opts.SetProfileName(*profileName); err != nil {
					resErr = err
					done = true
					return
				}
			}

			if err := env10.CreateCoreWebView2ControllerWithOptions(hwnd, opts, completed); err != nil {
				resErr = err
				done = true
			}
		}()
		if resErr != nil && done {
			return nil, resErr
		}
	} else {
		if err := env.CreateCoreWebView2Controller(hwnd, completed); err != nil {
			return nil, err
		}
	}

	if err := sys.WaitWithPump(func() bool { return done }); err != nil {
		if resCtrl != nil {
			_ = resCtrl.Close()
			resCtrl.Release()
		}
		return nil, err
	}
	if resErr != nil {
		return nil, resErr
	}
	if hooks.isClosed() {
		if resCtrl != nil {
			_ = resCtrl.Close()
			resCtrl.Release()
		}
		return nil, ErrWebViewClosed
	}
	return resCtrl, nil
}

// initWebView translates InnerWebView::init_webview (mod.rs:475-671).
// Returns (webview, subclassAttached, err) so the caller can detach the parent
// subclass if a later step fails or observes a reentrant close.
func initWebView(
	sys Sys,
	parent HWND,
	hwnd HWND,
	webviewID string,
	attrs wry.WebViewAttributes,
	env Environment,
	controller Controller,
	plAttrs wry.PlatformSpecificWebViewAttributes,
	isChild bool,
	hooks *W4Hooks,
) (WebView2, bool, error) {
	webview, err := controller.CoreWebView2()
	if err != nil {
		return nil, false, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			webview.Release()
		}
	}()

	// Theme (ignore E_NOINTERFACE per mod.rs:489-499).
	if plAttrs.Theme != nil {
		if err := SetTheme(webview, *plAttrs.Theme); err != nil && !IsNoInterface(err) {
			return nil, false, err
		}
	}

	// Background color
	if attrs.BackgroundColor != nil && !attrs.Transparent {
		if err := SetBackgroundColor(sys, controller, *attrs.BackgroundColor); err != nil {
			return nil, false, err
		}
	}

	// Transparent
	if attrs.Transparent && !isWindows7(sys) {
		if err := SetBackgroundColor(sys, controller, wry.RGBA{R: 0, G: 0, B: 0, A: 0}); err != nil {
			return nil, false, err
		}
	}

	// WebView settings
	if err := setWebViewSettings(webview, &attrs, &plAttrs); err != nil {
		return nil, false, err
	}

	// W4 plug-in: handlers, IPC, custom protocols, clipboard, permissions
	if hooks != nil && hooks.AttachHandlers != nil {
		if err := hooks.AttachHandlers(hwnd, webview, env, &attrs, &plAttrs, webviewID); err != nil {
			return nil, false, err
		}
		if hooks.isClosed() {
			return nil, false, ErrWebViewClosed
		}
	}

	httpOrHTTPS := "http"
	if plAttrs.UseHTTPS {
		httpOrHTTPS = "https"
	}

	// W4 plug-in: initialization scripts
	if hooks != nil && hooks.AddInitScript != nil {
		for _, s := range attrs.InitializationScripts {
			if err := hooks.AddInitScript(webview, s.Script); err != nil {
				return nil, false, err
			}
			if hooks.isClosed() {
				return nil, false, ErrWebViewClosed
			}
		}
	}

	// Initial navigation
	if attrs.URL != nil {
		targetURL := *attrs.URL
		if protocol, _, ok := strings.Cut(targetURL, "://"); ok {
			if _, registered := attrs.CustomProtocols[protocol]; registered {
				targetURL = wry.ApplyURIWorkAround(targetURL, httpOrHTTPS, protocol)
			}
		}
		if attrs.Headers != nil && hooks != nil && hooks.LoadURLWithHeaders != nil {
			if err := hooks.LoadURLWithHeaders(webview, env, targetURL, attrs.Headers); err != nil {
				return nil, false, err
			}
		} else if attrs.Headers == nil {
			if err := webview.Navigate(targetURL); err != nil {
				return nil, false, err
			}
		}
		if hooks.isClosed() {
			return nil, false, ErrWebViewClosed
		}
	} else if attrs.HTML != nil {
		if err := webview.NavigateToString(*attrs.HTML); err != nil {
			return nil, false, err
		}
		if hooks.isClosed() {
			return nil, false, ErrWebViewClosed
		}
	}

	// Subclass parent for resizing and focus
	subclassAttached := false
	if !isChild {
		attachParentSubclass(sys, parent, controller)
		subclassAttached = true
	}

	if err := controller.SetIsVisible(attrs.Visible); err != nil {
		return nil, subclassAttached, err
	}
	if hooks.isClosed() {
		return nil, subclassAttached, ErrWebViewClosed
	}

	if attrs.Focused {
		// Ignore this error since it fails when the window is minimized.
		_ = controller.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
		if hooks.isClosed() {
			return nil, subclassAttached, ErrWebViewClosed
		}
	}

	// W4 plug-in: extension loading
	if plAttrs.BrowserExtensionsEnabled && plAttrs.ExtensionPath != nil && hooks != nil && hooks.LoadExtensions != nil {
		if err := hooks.LoadExtensions(webview, *plAttrs.ExtensionPath); err != nil {
			return nil, subclassAttached, err
		}
		if hooks.isClosed() {
			return nil, subclassAttached, ErrWebViewClosed
		}
	}

	cleanup = false
	return webview, subclassAttached, nil
}

// setWebViewSettings translates InnerWebView::set_webview_settings (mod.rs:675-717).
func setWebViewSettings(
	webview WebView2,
	attrs *wry.WebViewAttributes,
	plAttrs *wry.PlatformSpecificWebViewAttributes,
) error {
	settings, err := webview.Settings()
	if err != nil {
		return err
	}
	defer settings.Release()

	if err := settings.SetIsStatusBarEnabled(false); err != nil {
		return err
	}
	if err := settings.SetAreDefaultContextMenusEnabled(plAttrs.DefaultContextMenus); err != nil {
		return err
	}
	if err := settings.SetIsZoomControlEnabled(attrs.ZoomHotkeysEnabled); err != nil {
		return err
	}
	if err := settings.SetAreDevToolsEnabled(attrs.Devtools); err != nil {
		return err
	}
	if err := settings.SetIsScriptEnabled(!attrs.JavaScriptDisabled); err != nil {
		return err
	}

	if attrs.UserAgent != nil {
		if s2, ok := settings.AsSettings2(); ok {
			err := s2.SetUserAgent(*attrs.UserAgent)
			s2.Release()
			if err != nil {
				return err
			}
		}
	}

	if !plAttrs.BrowserAcceleratorKeys {
		if s3, ok := settings.AsSettings3(); ok {
			err := s3.SetAreBrowserAcceleratorKeysEnabled(false)
			s3.Release()
			if err != nil {
				return err
			}
		}
	}

	if s4, ok := settings.AsSettings4(); ok {
		err := s4.SetIsGeneralAutofillEnabled(attrs.GeneralAutofillEnabled)
		s4.Release()
		if err != nil {
			return err
		}
	}

	if s5, ok := settings.AsSettings5(); ok {
		err := s5.SetIsPinchZoomEnabled(attrs.ZoomHotkeysEnabled)
		s5.Release()
		if err != nil {
			return err
		}
	}

	if s6, ok := settings.AsSettings6(); ok {
		err := s6.SetIsSwipeNavigationEnabled(attrs.BackForwardNavigationGesture)
		s6.Release()
		if err != nil {
			return err
		}
	}

	if s9, ok := settings.AsSettings9(); ok {
		err := s9.SetIsNonClientRegionSupportEnabled(true)
		s9.Release()
		if err != nil {
			return err
		}
	}

	return nil
}

// parentBounds translates InnerWebView::parent_bounds (mod.rs:1364-1371).
func parentBounds(sys Sys, hwnd HWND) (dpi.PhysicalSizeI32, error) {
	rect, err := sys.GetClientRect(hwnd)
	if err != nil {
		return dpi.PhysicalSizeI32{}, err
	}
	return dpi.PhysicalSizeI32{
		Width:  rect.Right - rect.Left,
		Height: rect.Bottom - rect.Top,
	}, nil
}

// parentSubclassProc translates InnerWebView::parent_subclass_proc (mod.rs:1373-1434).
func parentSubclassProc(hwnd HWND, msg uint32, wparam, lparam, _ uintptr, dwRefData uintptr) uintptr {
	entry, ok := peekParentSubclass(dwRefData)
	if !ok {
		return 0
	}
	sys := entry.sys

	switch msg {
	case WM_SIZE:
		if wparam != SIZE_MINIMIZED {
			pb, err := parentBounds(sys, hwnd)
			if err != nil {
				return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
			}
			_ = entry.controller.SetBounds(RECT{
				Left:   0,
				Top:    0,
				Right:  pb.Width,
				Bottom: pb.Height,
			})
			if childHWND, err := entry.controller.ParentWindow(); err == nil {
				_ = sys.SetWindowPos(
					childHWND,
					0,
					0, 0, pb.Width, pb.Height,
					SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOZORDER,
				)
			}
		}

	case WM_SETFOCUS:
		_ = entry.controller.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)

	case WM_MOVE, WM_MOVING:
		_ = entry.controller.NotifyParentWindowPositionChanged()

	case WM_DESTROY, ParentDestroyMessage:
		if removed, found := takeParentSubclass(dwRefData); found {
			sys.RemoveWindowSubclass(hwnd, removed.proc, uintptr(ParentSubclassID))
			removed.controller.Release()
		}
	}

	return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
}

// attachParentSubclass translates InnerWebView::attach_parent_subclass (mod.rs:1438-1448).
func attachParentSubclass(sys Sys, parent HWND, controller Controller) {
	entry := &parentSubclassEntry{
		sys:        sys,
		controller: controller.Clone(),
		proc:       parentSubclassProc,
	}
	id := storeParentSubclass(entry)
	if !sys.SetWindowSubclass(parent, entry.proc, uintptr(ParentSubclassID), id) {
		if removed, ok := takeParentSubclass(id); ok {
			removed.controller.Release()
		}
	}
}

// detachParentSubclass translates InnerWebView::dettach_parent_subclass (mod.rs:1450-1458).
func detachParentSubclass(sys Sys, parent HWND) {
	sys.SendMessageW(parent, ParentDestroyMessage, 0, 0)
	sys.RemoveWindowSubclass(parent, parentSubclassProc, uintptr(ParentSubclassID))
}

// ID translates InnerWebView::id (mod.rs:1572-1574).
func (w *InnerWebView) ID() string {
	return w.id
}

// HWND translates InnerWebView::hwnd (mod.rs:1577-1579).
func (w *InnerWebView) HWND() HWND {
	w.mu.Lock()
	hwnd := w.hwnd
	w.mu.Unlock()
	return hwnd
}

// Controller returns an AddRef'd clone of the underlying Controller, or nil if closed.
func (w *InnerWebView) Controller() Controller {
	w.mu.Lock()
	c := w.controller
	var out Controller
	if !w.closed && c != nil {
		out = c.Clone()
	}
	w.mu.Unlock()
	return out
}

// WebView returns an AddRef'd clone of the underlying WebView2, or nil if closed.
func (w *InnerWebView) WebView() WebView2 {
	w.mu.Lock()
	wv := w.webview
	var out WebView2
	if !w.closed && wv != nil {
		out = wv.Clone()
	}
	w.mu.Unlock()
	return out
}

// Environment returns an AddRef'd clone of the underlying Environment, or nil if closed.
func (w *InnerWebView) Environment() Environment {
	w.mu.Lock()
	env := w.env
	var out Environment
	if !w.closed && env != nil {
		out = env.Clone()
	}
	w.mu.Unlock()
	return out
}

// Bounds translates InnerWebView::bounds (mod.rs:1640-1660).
func (w *InnerWebView) Bounds() (wry.Rect, error) {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return wry.Rect{}, ErrWebViewClosed
	}
	sys := w.sys
	isChild := w.isChild
	hwnd := w.hwnd
	parent := w.parent
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	bounds := wry.DefaultRect()
	var rect RECT
	var err error
	if isChild {
		rect, err = sys.GetClientRect(hwnd)
		if err != nil {
			return wry.Rect{}, err
		}
		pts := []POINT{{X: rect.Left, Y: rect.Top}}
		sys.MapWindowPoints(hwnd, parent, pts)
		bounds.Position = tao.PhysicalPosition{X: pts[0].X, Y: pts[0].Y}
	} else {
		rect, err = controller.Bounds()
		if err != nil {
			return wry.Rect{}, err
		}
	}

	sz := dpi.PhysicalSizeI32{Width: rect.Right - rect.Left, Height: rect.Bottom - rect.Top}.CastU32()
	bounds.Size = wry.PhysicalSize{Width: sz.Width, Height: sz.Height}
	return bounds, nil
}

// SetBoundsInner translates InnerWebView::set_bounds_inner (mod.rs:1662-1687).
func (w *InnerWebView) SetBoundsInner(size dpi.PhysicalSizeI32, position dpi.PhysicalPosition) error {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	hwnd := w.hwnd
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	if err := controller.SetBounds(RECT{
		Top:    0,
		Left:   0,
		Right:  size.Width,
		Bottom: size.Height,
	}); err != nil {
		return err
	}
	if w.IsClosed() {
		return ErrWebViewClosed
	}

	return sys.SetWindowPos(
		hwnd,
		0,
		position.X, position.Y, size.Width, size.Height,
		SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOZORDER,
	)
}

// SetBounds translates InnerWebView::set_bounds (mod.rs:1689-1695).
func (w *InnerWebView) SetBounds(bounds wry.Rect) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	hwnd := w.hwnd
	w.mu.Unlock()

	winDPI := HWNDDPI(sys, hwnd)
	scaleFactor := DPIToScaleFactor(winDPI)
	size, err := sizeToPhysicalI32(bounds.Size, scaleFactor)
	if err != nil {
		return err
	}
	pos, err := posToPhysicalI32(bounds.Position, scaleFactor)
	if err != nil {
		return err
	}
	return w.SetBoundsInner(size, pos)
}

// ResizeToParent translates InnerWebView::resize_to_parent (mod.rs:1698-1701).
func (w *InnerWebView) ResizeToParent() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	parent := w.parent
	w.mu.Unlock()

	pb, err := parentBounds(sys, parent)
	if err != nil {
		return err
	}
	return w.SetBoundsInner(pb, dpi.PhysicalPosition{X: 0, Y: 0})
}

// SetVisible translates InnerWebView::set_visible (mod.rs:1703-1717).
func (w *InnerWebView) SetVisible(visible bool) error {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	hwnd := w.hwnd
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	cmd := SW_HIDE
	if visible {
		cmd = SW_SHOW
	}
	_ = sys.ShowWindow(hwnd, cmd)
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	return controller.SetIsVisible(visible)
}

// Focus translates InnerWebView::focus (mod.rs:1719-1726).
func (w *InnerWebView) Focus() error {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	return controller.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
}

// FocusParent translates InnerWebView::focus_parent (mod.rs:1728-1737).
func (w *InnerWebView) FocusParent() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	parent := w.parent
	w.mu.Unlock()

	if parent != 0 {
		_, err := sys.SetFocus(parent)
		return err
	}
	return nil
}

// Reparent translates InnerWebView::reparent (mod.rs:1915-1930).
func (w *InnerWebView) Reparent(parent HWND) error {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	hwnd := w.hwnd
	isChild := w.isChild
	previousParent := w.parent
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	if _, err := sys.SetParent(hwnd, parent); err != nil {
		return err
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	w.parent = parent
	w.mu.Unlock()

	if !isChild {
		detachParentSubclass(sys, previousParent)
		if w.IsClosed() {
			return ErrWebViewClosed
		}
		attachParentSubclass(sys, parent, controller)
		return w.ResizeToParent()
	}
	return nil
}

// SetTheme translates InnerWebView::set_theme (mod.rs:1953-1955).
func (w *InnerWebView) SetTheme(theme wry.Theme) error {
	w.mu.Lock()
	if w.closed || w.webview == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	webview := w.webview.Clone()
	w.mu.Unlock()
	defer webview.Release()

	return SetTheme(webview, theme)
}

// SetBackgroundColor translates InnerWebView::set_background_color (mod.rs:1957-1959).
func (w *InnerWebView) SetBackgroundColor(backgroundColor wry.RGBA) error {
	w.mu.Lock()
	if w.closed || w.controller == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	sys := w.sys
	controller := w.controller.Clone()
	w.mu.Unlock()
	defer controller.Release()

	return SetBackgroundColor(sys, controller, backgroundColor)
}

// SetMemoryUsageLevel translates InnerWebView::set_memory_usage_level (mod.rs:1961-1970).
func (w *InnerWebView) SetMemoryUsageLevel(level wry.MemoryUsageLevel) error {
	w.mu.Lock()
	if w.closed || w.webview == nil {
		w.mu.Unlock()
		return ErrWebViewClosed
	}
	webview := w.webview.Clone()
	w.mu.Unlock()
	defer webview.Release()

	wv19, err := webview.AsWebView19()
	if err != nil {
		return err
	}
	defer wv19.Release()

	nativeLevel := COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL
	if level == wry.MemoryUsageLevelLow {
		nativeLevel = COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW
	}
	return wv19.SetMemoryUsageTargetLevel(nativeLevel)
}

// OpenDevtools translates InnerWebView::open_devtools (mod.rs:1973-1975).
func (w *InnerWebView) OpenDevtools() {
	w.mu.Lock()
	if w.closed || w.webview == nil {
		w.mu.Unlock()
		return
	}
	webview := w.webview.Clone()
	w.mu.Unlock()
	defer webview.Release()

	_ = webview.OpenDevToolsWindow()
}

// CloseDevtools translates InnerWebView::close_devtools (mod.rs:1978).
// Upstream is a no-op on WebView2.
func (w *InnerWebView) CloseDevtools() {}

// IsDevtoolsOpen translates InnerWebView::is_devtools_open (mod.rs:1981-1983).
// Upstream always returns false on WebView2.
func (w *InnerWebView) IsDevtoolsOpen() bool {
	return false
}

// SetBackgroundColor translates set_background_color (mod.rs:2030-2049).
// Raises non-zero alpha (or any alpha on Windows 7) to 255.
func SetBackgroundColor(sys Sys, controller Controller, backgroundColor wry.RGBA) error {
	a := backgroundColor.A
	if isWindows7(sys) || a != 0 {
		a = 255
	}
	ctrl2, err := controller.AsController2()
	if err != nil {
		return err
	}
	defer ctrl2.Release()

	return ctrl2.SetDefaultBackgroundColor(Color{
		R: backgroundColor.R,
		G: backgroundColor.G,
		B: backgroundColor.B,
		A: a,
	})
}

// SetTheme translates set_theme (mod.rs:2053-2065).
func SetTheme(webview WebView2, theme wry.Theme) error {
	wv13, err := webview.AsWebView13()
	if err != nil {
		return err
	}
	defer wv13.Release()

	profile, err := wv13.Profile()
	if err != nil {
		return err
	}
	defer profile.Release()

	scheme := COREWEBVIEW2_PREFERRED_COLOR_SCHEME_AUTO
	switch theme {
	case wry.ThemeDark:
		scheme = COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK
	case wry.ThemeLight:
		scheme = COREWEBVIEW2_PREFERRED_COLOR_SCHEME_LIGHT
	case wry.ThemeAuto:
		scheme = COREWEBVIEW2_PREFERRED_COLOR_SCHEME_AUTO
	}
	return profile.SetPreferredColorScheme(scheme)
}

// PlatformWebViewVersion translates platform_webview_version (mod.rs:2067-2071).
func PlatformWebViewVersion(sys Sys) (string, error) {
	if sys == nil {
		return "", ErrNoSystemBackend
	}
	return sys.GetAvailableCoreWebView2BrowserVersionString("")
}

// isWindows7 translates is_windows_7 (mod.rs:2074-2078).
func isWindows7(sys Sys) bool {
	v := sys.OsVersion()
	return v.Major == 6 && v.Minor == 1
}

// posToPhysicalF64CastI32 converts tao.Position via internal/port/dpi matching
// `position.to_physical::<f64>(scale_factor).into()` in mod.rs:281-285.
func posToPhysicalF64CastI32(pos tao.Position, scaleFactor float64) (dpi.PhysicalPosition, error) {
	switch p := pos.(type) {
	case tao.PhysicalPosition:
		return dpi.PhysicalPosition{X: p.X, Y: p.Y}, nil
	case tao.LogicalPosition:
		f, err := (dpi.LogicalPosition{X: p.X, Y: p.Y}).ToPhysicalF64(scaleFactor)
		if err != nil {
			return dpi.PhysicalPosition{}, err
		}
		return f.CastI32(), nil
	default:
		return dpi.PhysicalPosition{}, fmt.Errorf("unsupported position type %T", pos)
	}
}

// posToPhysicalI32 converts tao.Position via internal/port/dpi matching
// `position.to_physical::<i32>(scale_factor)` in mod.rs:1693.
func posToPhysicalI32(pos tao.Position, scaleFactor float64) (dpi.PhysicalPosition, error) {
	switch p := pos.(type) {
	case tao.PhysicalPosition:
		return dpi.PhysicalPosition{X: p.X, Y: p.Y}, nil
	case tao.LogicalPosition:
		return (dpi.LogicalPosition{X: p.X, Y: p.Y}).ToPhysicalI32(scaleFactor)
	default:
		return dpi.PhysicalPosition{}, fmt.Errorf("unsupported position type %T", pos)
	}
}

// sizeToPhysicalU32CastI32 converts wry.Size via internal/port/dpi matching
// `size.to_physical::<u32>(scale_factor).into()` in mod.rs:286-290.
func sizeToPhysicalU32CastI32(sz wry.Size, scaleFactor float64) (dpi.PhysicalSizeI32, error) {
	switch s := sz.(type) {
	case wry.PhysicalSize:
		return (dpi.PhysicalSize{Width: s.Width, Height: s.Height}).CastI32(), nil
	case wry.LogicalSize:
		u, err := (dpi.LogicalSize{Width: s.Width, Height: s.Height}).ToPhysicalU32(scaleFactor)
		if err != nil {
			return dpi.PhysicalSizeI32{}, err
		}
		return u.CastI32(), nil
	default:
		return dpi.PhysicalSizeI32{}, fmt.Errorf("unsupported size type %T", sz)
	}
}

// sizeToPhysicalI32 converts wry.Size via internal/port/dpi matching
// `size.to_physical::<i32>(scale_factor)` in mod.rs:1692.
func sizeToPhysicalI32(sz wry.Size, scaleFactor float64) (dpi.PhysicalSizeI32, error) {
	switch s := sz.(type) {
	case wry.PhysicalSize:
		return (dpi.PhysicalSize{Width: s.Width, Height: s.Height}).CastI32(), nil
	case wry.LogicalSize:
		return (dpi.LogicalSize{Width: s.Width, Height: s.Height}).ToPhysicalI32(scaleFactor)
	default:
		return dpi.PhysicalSizeI32{}, fmt.Errorf("unsupported size type %T", sz)
	}
}

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/mod.rs, the first half: container window,
// environment, controller, settings, theme, background color, memory usage level,
// DevTools, bounds, visibility, focus, reparenting and version.
//
// The second half is in handlers.go, dispatcher.go and operations.go. See doc.go for who
// owns what.

package webview2

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

const (
	parentSubclassID     = uintptr(WM_USER + 0x64)
	parentDestroyMessage = WM_USER + 0x65
)

const containerClassName = "WRY_WEBVIEW"

// Errors of a wrong integration. Upstream has no such case.
var (
	ErrIncompleteHost = errors.New("webview2: Host needs Sys")
	// ErrContainerClass: another module has the class of the container, and the system
	// refuses to report the end of such a window. Upstream uses the window blindly.
	ErrContainerClass     = errors.New("webview2: the class of the container belongs to another module")
	ErrInvalidEnvironment = errors.New("webview2: the environment must be an Owned[Environment]")
)

// Handlers are the functions of the second half of mod.rs, see handlers.go. newInHWND and
// initWebView call them where upstream does and under the same conditions. Objects
// are borrowed for the call; Retain what is kept.
//
// attributes is &mut WebViewAttributes: a handler that is moved out of it upstream may
// be set to nil.
type Handlers interface {
	// AttachHandlers is attach_handlers (721). Always called.
	AttachHandlers(hwnd HWND, webview WebView2, attributes *wry.WebViewAttributes, env Environment) error
	// AttachIPCHandler is attach_ipc_handler (993), if there is a handler.
	AttachIPCHandler(webview WebView2, handler func(wry.Request[string]), stopped func() bool) error
	// AttachCustomProtocolHandler is attach_custom_protocol_handler (1045), if there
	// are custom protocols. It takes the map out of attributes.
	AttachCustomProtocolHandler(webview WebView2, env Environment, hwnd HWND, webviewID, httpOrHTTPS string, attributes *wry.WebViewAttributes) error
	// AddScriptToExecuteOnDocumentCreated is the function of that name (1462), once per
	// script. It waits for the answer with a message pump.
	AddScriptToExecuteOnDocumentCreated(webview WebView2, js string, stopped func() bool) error
	// AttachClipboardPermission is the first PermissionRequested handler (555), if
	// the clipboard is enabled.
	AttachClipboardPermission(webview WebView2) error
	// AttachPermissionHandler is the second one (575), if there is a handler.
	AttachPermissionHandler(webview WebView2, handler func(wry.PermissionKind) wry.PermissionResponse) error
	// LoadURLWithHeaders is load_url_with_headers (1998), instead of Navigate if there
	// are headers. The address is already rewritten.
	LoadURLWithHeaders(webview WebView2, env Environment, url string, headers *wry.HeaderMap) error
	// LoadExtensions is load_extensions (1549), if extensions are enabled and there is a
	// path.
	LoadExtensions(webview WebView2, extensionPath string) error
	// AttachDragDrop is the closure in new_in_hwnd (172-184), if there is a handler. It
	// ignores every error. The dispatcher subclass must Take the cell on WM_DESTROY of
	// the container (1334).
	AttachDragDrop(hwnd HWND, controller Controller, handler func(wry.DragDropEvent) bool) *DragDropCell
}

// DragDropCell is the Rc<Cell<Option<DragDropController>>> that the web view shares with
// the subclass of its container.
type DragDropCell struct {
	drop func()
}

// NewDragDropCell returns a cell with a controller that drop revokes.
func NewDragDropCell(drop func()) *DragDropCell { return &DragDropCell{drop: drop} }

// Take takes the controller out and drops it. Later calls find the cell empty.
func (c *DragDropCell) Take() {
	if c == nil || c.drop == nil {
		return
	}
	drop := c.drop
	c.drop = nil
	drop()
}

// Host is what a web view needs from outside.
type Host struct {
	Sys Sys
	// Handlers are those of upstream if nil. Tests replace them.
	Handlers Handlers
	// IsClosed reports that the window is closed or closing. Only creation asks, as
	// there is no InnerWebView to close yet. It may be nil: a destroyed parent is
	// noticed without it.
	IsClosed func() bool
}

// InnerWebView is the InnerWebView of upstream. Copies are the same web view.
type InnerWebView struct {
	*innerWebView
}

type innerWebView struct {
	sys        Sys
	id         string
	parent     *windowLife
	container  *windowLife // hwnd
	isChild    bool
	controller Owned[Controller]
	webview    Owned[WebView2]
	env        Owned[Environment]
	// Shared with the subclass of the container window, which drops the controller on
	// WM_DESTROY: the container can be destroyed before the web view is dropped (by
	// destroying its parent window), and the drop targets must be revoked before that.
	dragDropController *DragDropCell

	closed           bool
	changingSubclass bool
	// Count the changes, so that one that was overtaken by a nested one notices.
	parentChanges, boundsChanges, visibleChanges uint
}

// Close is Drop (76-90). Only the first call does something, also if a later one comes
// from inside it or through a copy. The error is always nil; wry.InnerWebView has one.
func (w InnerWebView) Close() error {
	if w.IsClosed() {
		return nil
	}
	w.closed = true
	// Revoke the drop targets while the windows they are registered on still exist.
	w.dragDropController.Take()
	_ = w.controller.Get().Close()
	if w.isChild {
		_ = w.container.destroy()
	} else {
		detachParentSubclass(w.parent)
	}
	w.controller.Release()
	w.webview.Release()
	w.env.Release()
	w.container.unwatch()
	w.parent.unwatch()
	return nil
}

// IsClosed reports whether Close has been called. Not in upstream.
func (w InnerWebView) IsClosed() bool { return w.innerWebView == nil || w.closed }

// windowGone reports that the handle of the container must not be used: the web view is
// closed, or the window is destroyed. The second does not close the web view.
func (w InnerWebView) windowGone() bool { return w.IsClosed() || w.container.gone }

// parentGone reports that the handle of the parent must not be used. If the system refused
// to watch the parent, it is there as long as the container is its child.
func (w InnerWebView) parentGone() bool {
	return w.IsClosed() || w.parent.gone ||
		!w.parent.watched && (w.container.gone || !w.sys.IsChild(w.parent.hwnd, w.container.hwnd))
}

// New is InnerWebView::new (94). The web view fills the window.
//
// The reference in platformAttributes.Environment, an Owned[Environment], is used up in
// every case, as platformAttributes is moved in.
func New(host Host, window wry.HasWindowHandle, attributes wry.WebViewAttributes, platformAttributes wry.PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	return newWithHandle(host, window, attributes, platformAttributes, false)
}

// NewAsChild is InnerWebView::new_as_child (107).
func NewAsChild(host Host, parent wry.HasWindowHandle, attributes wry.WebViewAttributes, platformAttributes wry.PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	return newWithHandle(host, parent, attributes, platformAttributes, true)
}

func newWithHandle(host Host, window wry.HasWindowHandle, attributes wry.WebViewAttributes, platformAttributes wry.PlatformSpecificWebViewAttributes, isChild bool) (InnerWebView, error) {
	var given Owned[Environment]
	if platformAttributes.Environment != nil {
		var ok bool
		if given, ok = platformAttributes.Environment.(Owned[Environment]); !ok || given.IsEmpty() {
			return InnerWebView{}, ErrInvalidEnvironment
		}
	}
	defer given.Release()
	if host.Sys == nil {
		return InnerWebView{}, ErrIncompleteHost
	}
	if host.Handlers == nil {
		host.Handlers = NewHandlers(host.Sys)
	}
	hwnd, err := win32Handle(window)
	if err != nil {
		return InnerWebView{}, err
	}
	return newInHWND(host, hwnd, attributes, platformAttributes, given, isChild)
}

func win32Handle(window wry.HasWindowHandle) (HWND, error) {
	if window == nil {
		return 0, wry.UnsupportedWindowHandleError{}
	}
	handle, err := window.WindowHandle()
	if err != nil {
		return 0, wry.WindowHandleError{Err: err}
	}
	if hwnd, ok := handle.(HWND); ok && hwnd != 0 {
		return hwnd, nil
	}
	return 0, wry.UnsupportedWindowHandleError{}
}

// newInHWND is InnerWebView::new_in_hwnd (121).
//
// Upstream quirk: a failure before the InnerWebView exists drops what the function has,
// and nothing more. The container stays on its parent, visible if the web view is, and so
// does a web view that has already been attached to the parent, page and all.
func newInHWND(
	host Host,
	parent HWND,
	attributes wry.WebViewAttributes,
	platformAttributes wry.PlatformSpecificWebViewAttributes,
	givenEnvironment Owned[Environment],
	isChild bool,
) (InnerWebView, error) {
	sys := host.Sys
	parentWindow := watchWindow(sys, parent)
	var (
		window         *windowLife
		env            Owned[Environment]
		controller     Owned[Controller]
		webview        Owned[WebView2]
		parentSubclass uintptr
	)
	stopped := func() bool {
		return host.IsClosed != nil && host.IsClosed() || parentWindow.gone || window != nil && window.gone
	}
	// fail drops the locals. If the window is closing, it takes back the rest too, and
	// that is the error: WebView2 answers E_ABORT when the container is destroyed.
	fail := func(err error) (InnerWebView, error) {
		if stopped() {
			err = ErrWebViewClosed
			if !controller.IsEmpty() {
				_ = controller.Get().Close()
			}
			if parentSubclass != 0 && parentWindow.slot == parentSubclass {
				detachParentSubclass(parentWindow)
			}
			if window != nil {
				_ = window.destroy()
			}
		}
		webview.Release()
		controller.Release()
		env.Release()
		if window != nil {
			window.unwatch()
		}
		parentWindow.unwatch()
		return InnerWebView{}, intoError(err)
	}

	_ = sys.CoInitializeEx(COINIT_APARTMENTTHREADED)
	if stopped() {
		return fail(ErrWebViewClosed)
	}

	window, err := createContainerHWND(sys, parentWindow, &attributes, isChild, host.IsClosed)
	if err != nil {
		return fail(err)
	}
	hwnd := window.hwnd
	if stopped() {
		return fail(ErrWebViewClosed)
	}

	dropHandler := attributes.DragDropHandler
	attributes.DragDropHandler = nil
	bounds := attributes.Bounds

	id := strconv.FormatInt(int64(hwnd), 10)
	if attributes.ID != nil {
		id = *attributes.ID
	}

	backgroundColor := attributes.BackgroundColor
	if attributes.Transparent {
		backgroundColor = &wry.RGBA{}
	}

	if !givenEnvironment.IsEmpty() {
		env = givenEnvironment.Clone()
	} else if env, err = createEnvironment(sys, &attributes, &platformAttributes, stopped); err != nil {
		return fail(err)
	}
	if stopped() {
		return fail(ErrWebViewClosed)
	}

	controller, err = createController(sys, hwnd, env.Get(), attributes.Incognito, backgroundColor, platformAttributes.ProfileName, stopped)
	if err != nil {
		return fail(err)
	}
	if stopped() {
		return fail(ErrWebViewClosed)
	}

	webview, parentSubclass, err = initWebView(host, stopped, parentWindow, window, id, &attributes, env.Get(), controller.Get(), &platformAttributes, isChild)
	if err != nil {
		return fail(err)
	}

	var dragDropController *DragDropCell
	if dropHandler != nil {
		dragDropController = host.Handlers.AttachDragDrop(hwnd, controller.Get(), dropHandler)
	}

	w := InnerWebView{&innerWebView{
		sys:                sys,
		id:                 id,
		parent:             parentWindow,
		container:          window,
		isChild:            isChild,
		controller:         controller,
		webview:            webview,
		env:                env,
		dragDropController: dragDropController,
	}}

	err = ErrWebViewClosed
	switch {
	case stopped():
	case isChild:
		target := wry.DefaultRect()
		if bounds != nil {
			target = *bounds
		}
		err = w.setBounds(target, stopped)
	default:
		err = w.resizeToParent(stopped)
	}
	if err == nil && stopped() {
		err = ErrWebViewClosed
	}
	if err != nil {
		if stopped() { // before Close, which ends the container of a child
			err = ErrWebViewClosed
		}
		_ = w.Close()
		if stopped() {
			_ = window.destroy()
		}
		return InnerWebView{}, err
	}
	return w, nil
}

// defaultWindowProc is default_window_proc (208).
var defaultWindowProc = &WndProc{Fn: defaultWindowProcFunc}

func defaultWindowProcFunc(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case WM_SETFOCUS:
		// Fix https://github.com/DioxusLabs/dioxus/issues/2900
		// Get the first child window of the window
		if child, err := sys.GetWindow(hwnd, GW_CHILD); err == nil {
			// Set focus to the child window(WebView document)
			_, _ = sys.SetFocus(child)
		}
	case WM_NCCREATE: // not upstream
		windowCreated(sys, hwnd)
	case WM_NCDESTROY: // not upstream
		windowDestroyed(sys, hwnd)
	}
	return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
}

// createContainerHWND is create_container_hwnd (203).
func createContainerHWND(sys Sys, parentWindow *windowLife, attributes *wry.WebViewAttributes, isChild bool, isClosed func() bool) (*windowLife, error) {
	parent := parentWindow.hwnd
	hinstance := sys.GetInstanceHandle()
	class := WNDCLASSEXW{
		Style:         CS_HREDRAW | CS_VREDRAW,
		LpfnWndProc:   defaultWindowProc,
		HInstance:     hinstance,
		LpszClassName: containerClassName,
	}

	// This fails when the class is registered under this module already: by
	// an earlier WebView, or by a module that was loaded at this address
	// before and is gone, since a DLL's classes outlive its unload. The
	// second names a procedure that is not ours, so replace it.
	ownClass := true
	if sys.RegisterClassExW(&class) == 0 {
		registered, ok := sys.GetClassInfoExW(hinstance, containerClassName)
		ownClass = ok && registered.LpfnWndProc == defaultWindowProc
		if ok && !ownClass {
			// A class that still has a window is in use cannot be unregistered,
			// and the window is created on it as before.
			if sys.UnregisterClassW(containerClassName, hinstance) == nil {
				ownClass = sys.RegisterClassExW(&class) != 0
			}
		}
	}

	windowStyles := WS_CHILD | WS_CLIPCHILDREN
	if attributes.Visible {
		windowStyles |= WS_VISIBLE
	}

	if parentWindow.gone {
		return nil, ErrWebViewClosed
	}
	scaleFactor := DPIToScaleFactor(HWNDDPI(sys, parent))
	if parentWindow.gone {
		return nil, ErrWebViewClosed
	}

	x, y, width, height := CW_USEDEFAULT, CW_USEDEFAULT, CW_USEDEFAULT, CW_USEDEFAULT
	if !isChild {
		size, err := parentBounds(sys, parent)
		if err != nil {
			return nil, err
		}
		x, y, width, height = 0, 0, size.Width, size.Height
	} else if attributes.Bounds != nil {
		position, err := posToPhysicalF64CastI32(attributes.Bounds.Position, scaleFactor)
		if err != nil {
			return nil, err
		}
		size, err := sizeToPhysicalU32CastI32(attributes.Bounds.Size, scaleFactor)
		if err != nil {
			return nil, err
		}
		x, y, width, height = position.X, position.Y, size.Width, size.Height
	}

	if parentWindow.gone {
		return nil, ErrWebViewClosed
	}
	hwnd, err := sys.CreateWindowExW(0, containerClassName, windowStyles, x, y, width, height, parent, hinstance)
	if err != nil {
		return nil, err
	}
	window := containerLife(sys, parent, hwnd, ownClass)
	if window == nil {
		_ = sys.DestroyWindow(hwnd)
		return nil, ErrContainerClass
	}
	if window.gone || isClosed != nil && isClosed() {
		return window, nil // the caller looks too
	}

	err = sys.SetWindowPos(hwnd, HWND_TOP, 0, 0, 0, 0,
		SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOMOVE|SWP_NOOWNERZORDER|SWP_NOSIZE)
	return window, err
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

// createEnvironment is create_environment (332).
func createEnvironment(sys Sys, attributes *wry.WebViewAttributes, platformAttributes *wry.PlatformSpecificWebViewAttributes, stopped func() bool) (Owned[Environment], error) {
	var dataDirectory string
	if attributes.Context != nil {
		if directory := attributes.Context.DataDirectory(); directory != nil {
			dataDirectory = *directory
		}
	}

	options := EnvironmentOptions{
		AdditionalBrowserArguments:  buildAdditionalBrowserArgs(attributes, platformAttributes),
		AreBrowserExtensionsEnabled: platformAttributes.BrowserExtensionsEnabled,
		// Get user's system language
		Language:       sys.LCIDToLocaleName(uint32(sys.GetUserDefaultUILanguage()), LOCALE_ALLOW_NEUTRAL_NAMES),
		ScrollBarStyle: COREWEBVIEW2_SCROLLBAR_STYLE_DEFAULT,
		Schemes:        attributes.Extension.Schemes,
	}
	if platformAttributes.ScrollBarStyle == wry.ScrollBarStyleFluentOverlay {
		options.ScrollBarStyle = COREWEBVIEW2_SCROLLBAR_STYLE_FLUENT_OVERLAY
	}

	completed := &completion[Environment]{sys: sys}
	defer completed.drop()
	if err := sys.CreateCoreWebView2EnvironmentWithOptions(nil, dataDirectory, options, completed.invoke); err != nil {
		return Owned[Environment]{}, err
	}
	if err := waitWithPump(sys, completed.ready, stopped); err != nil {
		return Owned[Environment]{}, err
	}
	return completed.receive()
}

// createController is create_controller (416).
func createController(sys Sys, hwnd HWND, env Environment, incognito bool, backgroundColor *wry.RGBA, profileName *string, stopped func() bool) (Owned[Controller], error) {
	completed := &completion[Controller]{sys: sys}
	defer completed.drop()
	if err := requestController(hwnd, env, incognito, backgroundColor, profileName, completed.invoke, stopped); err != nil {
		return Owned[Controller]{}, err
	}
	if err := waitWithPump(sys, completed.ready, stopped); err != nil {
		return Owned[Controller]{}, err
	}
	return completed.receive()
}

// requestController is the unsafe block of create_controller (440). It is a function
// of its own so that the options are dropped before the pump.
func requestController(hwnd HWND, env Environment, incognito bool, backgroundColor *wry.RGBA, profileName *string, handler ControllerCompleted, stopped func() bool) error {
	env10, ok := env.AsEnvironment10()
	if !ok {
		return env.CreateCoreWebView2Controller(hwnd, handler)
	}
	defer env10.Release()

	options, err := env10.CreateCoreWebView2ControllerOptions()
	if err != nil {
		return err
	}
	defer options.Release()

	if backgroundColor != nil {
		if options3, ok := options.AsControllerOptions3(); ok {
			color := Color{R: backgroundColor.R, G: backgroundColor.G, B: backgroundColor.B, A: backgroundColor.A}
			if color.A != 0 {
				color.A = 255
			}
			err := options3.SetDefaultBackgroundColor(color)
			options3.Release()
			if err != nil {
				return err
			}
		}
	}

	if err := options.SetIsInPrivateModeEnabled(incognito); err != nil {
		return err
	}
	if profileName != nil {
		if err := options.SetProfileName(*profileName); err != nil {
			return err
		}
	}
	if stopped() {
		return ErrWebViewClosed
	}
	return env10.CreateCoreWebView2ControllerWithOptions(hwnd, options, handler)
}

// initWebView is init_webview (475). It also returns the reference data of the parent
// subclass if it has attached one, on failure too.
func initWebView(
	host Host,
	stopped func() bool,
	parent, container *windowLife,
	webviewID string,
	attributes *wry.WebViewAttributes,
	env Environment,
	controller Controller,
	platformAttributes *wry.PlatformSpecificWebViewAttributes,
	isChild bool,
) (result Owned[WebView2], parentSubclass uintptr, err error) {
	sys, handlers, hwnd := host.Sys, host.Handlers, container.hwnd

	object, err := controller.CoreWebView2()
	if err != nil {
		return result, 0, err
	}
	owned := Own(object)
	defer func() {
		if err != nil {
			owned.Release()
		}
	}()
	webview := owned.Get()

	// Each step may have closed the window. Then the next one must not run.
	step := func(err error) error {
		if err == nil && stopped() {
			return ErrWebViewClosed
		}
		return err
	}
	if err = step(nil); err != nil {
		return result, 0, err
	}

	// Theme
	if platformAttributes.Theme != nil {
		err = setTheme(webview, *platformAttributes.Theme)
		// Ignore cast error
		if isNoInterface(err) {
			err = nil
		}
		// Return error if other things went wrong
		if err = step(err); err != nil {
			return result, 0, err
		}
	}

	// Background color
	if attributes.BackgroundColor != nil && !attributes.Transparent {
		if err = step(setBackgroundColor(sys, controller, *attributes.BackgroundColor)); err != nil {
			return result, 0, err
		}
	}

	// Transparent
	if attributes.Transparent && !isWindows7(sys) {
		if err = step(setBackgroundColor(sys, controller, wry.RGBA{})); err != nil {
			return result, 0, err
		}
	}

	// Webview Settings
	if err = step(setWebViewSettings(webview, attributes, platformAttributes)); err != nil {
		return result, 0, err
	}

	// Webview handlers
	if err = step(handlers.AttachHandlers(hwnd, webview, attributes, env)); err != nil {
		return result, 0, err
	}

	// IPC handler
	if handler := attributes.IPCHandler; handler != nil {
		attributes.IPCHandler = nil
		if err = step(handlers.AttachIPCHandler(webview, handler, stopped)); err != nil {
			return result, 0, err
		}
	}

	// Custom protocols handler
	httpOrHTTPS := "http"
	if platformAttributes.UseHTTPS {
		httpOrHTTPS = "https"
	}
	// The names are needed below, and the handler takes the map.
	customProtocols := make(map[string]struct{}, len(attributes.CustomProtocols))
	for name := range attributes.CustomProtocols {
		customProtocols[name] = struct{}{}
	}
	if len(attributes.CustomProtocols) != 0 {
		if err = step(handlers.AttachCustomProtocolHandler(webview, env, hwnd, webviewID, httpOrHTTPS, attributes)); err != nil {
			return result, 0, err
		}
	}

	// Initialize main and subframe scripts
	for _, script := range attributes.InitializationScripts {
		if err = step(handlers.AddScriptToExecuteOnDocumentCreated(webview, script.Script, stopped)); err != nil {
			return result, 0, err
		}
	}

	// Enable clipboard
	if attributes.Clipboard {
		if err = step(handlers.AttachClipboardPermission(webview)); err != nil {
			return result, 0, err
		}
	}

	// Permission handler
	if handler := attributes.PermissionHandler; handler != nil {
		attributes.PermissionHandler = nil
		if err = step(handlers.AttachPermissionHandler(webview, handler)); err != nil {
			return result, 0, err
		}
	}

	// Navigation
	if attributes.URL != nil {
		url := *attributes.URL
		if protocol, _, ok := strings.Cut(url, "://"); ok {
			if _, ok := customProtocols[protocol]; ok && !slices.Contains(attributes.Extension.Schemes, protocol) {
				// WebView2 supports non-standard protocols only on Windows 10+, so we have to use this workaround
				// See https://github.com/MicrosoftEdge/WebView2Feedback/issues/73
				url = wry.ApplyURIWorkAround(url, httpOrHTTPS, protocol)
			}
		}

		if attributes.Headers != nil {
			err = handlers.LoadURLWithHeaders(webview, env, url, attributes.Headers)
		} else {
			err = webview.Navigate(url)
		}
	} else if attributes.HTML != nil {
		err = webview.NavigateToString(*attributes.HTML)
	}
	if err = step(err); err != nil {
		return result, 0, err
	}

	// Subclass parent for resizing and focus
	if !isChild {
		parentSubclass = attachParentSubclass(parent, container, controller)
		if err = step(nil); err != nil {
			return result, parentSubclass, err
		}
	}

	if err = step(controller.SetIsVisible(attributes.Visible)); err != nil {
		return result, parentSubclass, err
	}

	if attributes.Focused {
		// Ignore this error since it fails when the window is minimized
		_ = controller.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
		if err = step(nil); err != nil {
			return result, parentSubclass, err
		}
	}

	// Extension loading
	if platformAttributes.BrowserExtensionsEnabled && platformAttributes.ExtensionPath != nil {
		if err = step(handlers.LoadExtensions(webview, *platformAttributes.ExtensionPath)); err != nil {
			return result, parentSubclass, err
		}
	}

	return owned, parentSubclass, nil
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

// parentSubclassProc is parent_subclass_proc (1373).
var parentSubclassProc = &SubclassProc{}

func init() { parentSubclassProc.Fn = parentSubclass }

// Not upstream: the messages use a reference of their own, as a call can close the web
// view and drop the box, and stop when that has happened. Data without a box forwards the
// message.
//
// Not upstream: the subclass is there as long as the window is watched, see watchWindow. So
// WM_DESTROY only drops the box, and the subclass goes with WM_NCDESTROY, which reports the
// end of the window.
func parentSubclass(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, dwRefData uintptr) uintptr {
	entry := lookupSubclassEntry(dwRefData)
	switch msg {
	case WM_SIZE, WM_SETFOCUS, WM_MOVE, WM_MOVING:
		if entry != nil {
			controller := entry.controller.Clone()
			switch msg {
			case WM_SIZE:
				if wparam != SIZE_MINIMIZED {
					entry.sizes++
					size := entry.sizes
					overtaken := func() bool {
						return entry.sizes != size || entry.container.gone || lookupSubclassEntry(dwRefData) != entry
					}
					resizeWithParent(sys, hwnd, controller.Get(), overtaken)
				}
			case WM_SETFOCUS:
				_ = controller.Get().MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
			default:
				_ = controller.Get().NotifyParentWindowPositionChanged()
			}
			controller.Release()
		}

	case WM_DESTROY, parentDestroyMessage:
		dropSubclassEntry(dwRefData)

	case WM_NCDESTROY:
		windowDestroyed(sys, hwnd)
		sys.RemoveWindowSubclass(hwnd, parentSubclassProc, parentSubclassID)
		return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
	}

	if entry != nil && entry.parent.gone {
		return 0
	}
	return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
}

// resizeWithParent is the WM_SIZE arm of parent_subclass_proc (1383).
func resizeWithParent(sys Sys, parent HWND, controller Controller, overtaken func() bool) {
	size, err := parentBounds(sys, parent)
	if err != nil || overtaken() {
		return
	}
	_ = controller.SetBounds(RECT{Right: size.Width, Bottom: size.Height})
	if overtaken() {
		return
	}
	// The number is that of the container, which overtaken has an eye on.
	if hwnd, err := controller.ParentWindow(); err == nil && !overtaken() {
		_ = sys.SetWindowPos(hwnd, 0, 0, 0, size.Width, size.Height,
			SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOZORDER)
	}
}

// attachParentSubclass is attach_parent_subclass (1438). It returns the reference data, 0
// if the call failed. The box, which upstream leaks then, is dropped.
//
// Upstream quirk: a window has one slot. A second web view that fills the same parent
// takes it, and the first does not follow the size of the parent anymore.
//
// The subclass is there already. This gives it the data, so the system refuses it only on a
// parent that is not watched.
func attachParentSubclass(parent, container *windowLife, controller Controller) uintptr {
	data := newSubclassEntry(parent, container, controller)
	if !parent.watched || !parent.sys.SetWindowSubclass(parent.hwnd, parentSubclassProc, parentSubclassID, data) {
		dropSubclassEntry(data)
		return 0
	}
	installSubclassEntry(data)
	return data
}

// detachParentSubclass is dettach_parent_subclass (1450).
//
// Upstream quirk: this empties the slot of the parent, whoever has it. If two web views
// fill the same parent and the first is dropped, the second loses its slot.
//
// Not upstream: nothing is sent to a parent that is gone, or that is not watched. The
// system has refused the slot on such a parent too, so there is nothing to detach.
func detachParentSubclass(parent *windowLife) {
	if parent.watched && !parent.gone {
		parent.sys.SendMessageW(parent.hwnd, parentDestroyMessage, 0, 0)
	}
	// Not upstream: the message may not have arrived. unwatch removes the subclass.
	dropSubclassEntry(parent.slot)
}

// ID is InnerWebView::id (1572).
func (w InnerWebView) ID() wry.WebViewID { return w.id }

// HWND is InnerWebView::hwnd (1577).
func (w InnerWebView) HWND() HWND { return w.container.hwnd }

// Controller returns a new reference to the field controller, empty after Close.
func (w InnerWebView) Controller() Owned[Controller] { return w.controller.Clone() }

// WebView returns a new reference to the field webview, empty after Close.
func (w InnerWebView) WebView() Owned[WebView2] { return w.webview.Clone() }

// Environment returns a new reference to the field env, empty after Close.
func (w InnerWebView) Environment() Owned[Environment] { return w.env.Clone() }

// Bounds is InnerWebView::bounds (1640).
func (w InnerWebView) Bounds() (wry.Rect, error) {
	if w.IsClosed() {
		return wry.Rect{}, ErrWebViewClosed
	}
	bounds := wry.DefaultRect()
	var rect RECT
	var err error
	if w.isChild {
		if w.windowGone() || w.parentGone() {
			return wry.Rect{}, ErrWebViewClosed
		}
		if rect, err = w.sys.GetClientRect(w.container.hwnd); err != nil {
			return wry.Rect{}, intoError(err)
		}
		if w.windowGone() || w.parentGone() {
			return wry.Rect{}, ErrWebViewClosed
		}
		point := []POINT{{X: rect.Left, Y: rect.Top}}
		w.sys.MapWindowPoints(w.container.hwnd, w.parent.hwnd, point)
		bounds.Position = tao.PhysicalPosition{X: point[0].X, Y: point[0].Y}
	} else {
		controller := w.controller.Clone()
		defer controller.Release()
		if rect, err = controller.Get().Bounds(); err != nil {
			return wry.Rect{}, intoError(err)
		}
	}
	size := dpi.PhysicalSizeI32{Width: rect.Right - rect.Left, Height: rect.Bottom - rect.Top}.CastU32()
	bounds.Size = wry.PhysicalSize{Width: size.Width, Height: size.Height}
	return bounds, nil
}

// SetBoundsInner is InnerWebView::set_bounds_inner (1662).
func (w InnerWebView) SetBoundsInner(size dpi.PhysicalSizeI32, position dpi.PhysicalPosition) error {
	return w.setBoundsInner(size, position, w.windowGone)
}

func (w InnerWebView) setBoundsInner(size dpi.PhysicalSizeI32, position dpi.PhysicalPosition, stopped func() bool) error {
	if stopped() {
		return ErrWebViewClosed
	}
	w.boundsChanges++
	change := w.boundsChanges
	controller := w.controller.Clone()
	defer controller.Release()

	if err := controller.Get().SetBounds(RECT{Right: size.Width, Bottom: size.Height}); err != nil {
		return intoError(err)
	}
	if stopped() {
		return ErrWebViewClosed
	}
	if w.boundsChanges != change {
		return nil
	}
	return intoError(w.sys.SetWindowPos(w.container.hwnd, 0, position.X, position.Y, size.Width, size.Height,
		SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOZORDER))
}

// SetBounds is InnerWebView::set_bounds (1689).
func (w InnerWebView) SetBounds(bounds wry.Rect) error { return w.setBounds(bounds, w.windowGone) }

func (w InnerWebView) setBounds(bounds wry.Rect, stopped func() bool) error {
	if stopped() {
		return ErrWebViewClosed
	}
	scaleFactor := DPIToScaleFactor(HWNDDPI(w.sys, w.container.hwnd))
	size, err := sizeToPhysicalI32(bounds.Size, scaleFactor)
	if err != nil {
		return err
	}
	position, err := posToPhysicalI32(bounds.Position, scaleFactor)
	if err != nil {
		return err
	}
	return w.setBoundsInner(size, position, stopped)
}

// resizeToParent is InnerWebView::resize_to_parent (1698).
func (w InnerWebView) resizeToParent(stopped func() bool) error {
	if stopped() || w.parentGone() {
		return ErrWebViewClosed
	}
	size, err := parentBounds(w.sys, w.parent.hwnd)
	if err != nil {
		return intoError(err)
	}
	return w.setBoundsInner(size, dpi.PhysicalPosition{}, stopped)
}

// SetVisible is InnerWebView::set_visible (1703).
func (w InnerWebView) SetVisible(visible bool) error {
	if w.windowGone() {
		return ErrWebViewClosed
	}
	w.visibleChanges++
	change := w.visibleChanges
	controller := w.controller.Clone()
	defer controller.Release()

	command := SW_HIDE
	if visible {
		command = SW_SHOW
	}
	_ = w.sys.ShowWindow(w.container.hwnd, command)
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	if w.visibleChanges != change {
		return nil
	}
	return intoError(controller.Get().SetIsVisible(visible))
}

// Focus is InnerWebView::focus (1719).
func (w InnerWebView) Focus() error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	controller := w.controller.Clone()
	defer controller.Release()
	return intoError(controller.Get().MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC))
}

// FocusParent is InnerWebView::focus_parent (1728).
func (w InnerWebView) FocusParent() error {
	if w.parentGone() {
		return ErrWebViewClosed
	}
	if w.parent.hwnd != 0 {
		_, err := w.sys.SetFocus(w.parent.hwnd)
		return intoError(err)
	}
	return nil
}

// Reparent is InnerWebView::reparent (1915).
func (w InnerWebView) Reparent(parent HWND) error {
	if w.windowGone() {
		return ErrWebViewClosed
	}
	change := w.parentChanges
	controller := w.controller.Clone()
	defer controller.Release()
	next := watchWindow(w.sys, parent)

	if _, err := w.sys.SetParent(w.container.hwnd, parent); err != nil {
		next.unwatch()
		return intoError(err)
	}
	if w.windowGone() {
		next.unwatch()
		return ErrWebViewClosed
	}
	// A nested move can run on either side of the native change. Wry
	// always records the outer argument. Follow the actual child HWND
	// instead, so the subclass and focus follow the last native move.
	if w.parentChanges != change && w.sys.GetParent(w.container.hwnd) != parent {
		next.unwatch()
		return nil
	}
	// Like wry, replace the parent only after SetParent succeeds. Count
	// committed moves so a failed nested call cannot cancel this one.
	w.parentChanges++
	previous := w.parent
	w.parent = next
	defer previous.unwatch()

	if w.isChild || w.changingSubclass {
		return nil
	}

	// Wry attaches to the requested parent even if its detach message
	// moved the view again. Let nested moves update w.parent, but leave
	// the transfer to this call so a pending detach cannot undo it.
	w.changingSubclass = true
	defer func() { w.changingSubclass = false }()
	detachParentSubclass(previous)
	for !w.windowGone() {
		target := w.parent
		slot := attachParentSubclass(target, w.container, controller.Get())
		if !w.windowGone() && target == w.parent {
			err := w.resizeToParent(w.windowGone)
			if target == w.parent {
				return err
			}
		}
		if slot != 0 && target.slot == slot {
			// The slot may be the last watch. Keep it through the
			// detach message, which can also destroy this parent.
			target.retain()
			detachParentSubclass(target)
			target.unwatch()
		}
	}
	return ErrWebViewClosed
}

// ProfileName reads the profile actually opened by WebView2. An older
// runtime can ignore the name requested in the controller options.
func (w InnerWebView) ProfileName() (string, error) {
	if w.IsClosed() {
		return "", ErrWebViewClosed
	}
	base := w.webview.Clone()
	defer base.Release()
	view, err := base.Get().AsWebView13()
	if err != nil {
		return "", intoError(err)
	}
	defer view.Release()
	profile, err := view.Profile()
	if err != nil {
		return "", intoError(err)
	}
	defer profile.Release()
	name, err := profile.ProfileName()
	return name, intoError(err)
}

// SetTheme is InnerWebView::set_theme (1953).
func (w InnerWebView) SetTheme(theme wry.Theme) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	webview := w.webview.Clone()
	defer webview.Release()
	return intoError(setTheme(webview.Get(), theme))
}

// SetBackgroundColor is InnerWebView::set_background_color (1957).
func (w InnerWebView) SetBackgroundColor(backgroundColor wry.RGBA) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	controller := w.controller.Clone()
	defer controller.Release()
	return intoError(setBackgroundColor(w.sys, controller.Get(), backgroundColor))
}

// SetMemoryUsageLevel is InnerWebView::set_memory_usage_level (1961).
func (w InnerWebView) SetMemoryUsageLevel(level wry.MemoryUsageLevel) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	base := w.webview.Clone()
	defer base.Release()
	webview, err := base.Get().AsWebView19()
	if err != nil {
		return intoError(err)
	}
	defer webview.Release()
	// https://learn.microsoft.com/en-us/dotnet/api/microsoft.web.webview2.core.corewebview2memoryusagetargetlevel
	target := COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL
	if level == wry.MemoryUsageLevelLow {
		target = COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW
	}
	return intoError(webview.SetMemoryUsageTargetLevel(target))
}

// OpenDevtools is InnerWebView::open_devtools (1973). Upstream compiles the three DevTools
// methods only into debug builds or with the feature devtools; the caller decides that.
func (w InnerWebView) OpenDevtools() {
	if w.IsClosed() {
		return
	}
	webview := w.webview.Clone()
	defer webview.Release()
	_ = webview.Get().OpenDevToolsWindow()
}

// CloseDevtools is InnerWebView::close_devtools (1978), which does nothing.
func (w InnerWebView) CloseDevtools() {}

// IsDevtoolsOpen is InnerWebView::is_devtools_open (1981), which is always false.
func (w InnerWebView) IsDevtoolsOpen() bool { return false }

// setBackgroundColor is set_background_color (2030).
func setBackgroundColor(sys Sys, controller Controller, backgroundColor wry.RGBA) error {
	color := Color{R: backgroundColor.R, G: backgroundColor.G, B: backgroundColor.B, A: backgroundColor.A}
	if isWindows7(sys) || color.A != 0 {
		color.A = 255
	}
	controller2, err := controller.AsController2()
	if err != nil {
		return err
	}
	defer controller2.Release()
	return controller2.SetDefaultBackgroundColor(color)
}

// setTheme is set_theme (2053).
func setTheme(base WebView2, theme wry.Theme) error {
	webview, err := base.AsWebView13()
	if err != nil {
		return err
	}
	defer webview.Release()
	profile, err := webview.Profile()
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
	}
	return profile.SetPreferredColorScheme(scheme)
}

// PlatformWebViewVersion is platform_webview_version (2067).
func PlatformWebViewVersion(sys Sys) (string, error) {
	version, err := sys.GetAvailableCoreWebView2BrowserVersionString(nil)
	return version, intoError(err)
}

// isWindows7 is is_windows_7 (2074).
func isWindows7(sys Sys) bool {
	v := sys.OsVersion()
	// windows 7 is 6.1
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

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/mod.rs: how a web view is made, and its handlers.

package webkitgtk

import (
	"log/slog"
	"strconv"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// New is new: a web view that fills an X11 window.
func New(window wry.HasWindowHandle, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) (*InnerWebView, error) {
	return newX11(window, attributes, plAttrs, false)
}

// NewAsChild is new_as_child: a web view in a part of an X11 window.
func NewAsChild(parent wry.HasWindowHandle, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) (*InnerWebView, error) {
	return newX11(parent, attributes, plAttrs, true)
}

// newX11 is new_x11. With an error, everything it has made is destroyed again; upstream leaves the windows.
func newX11(window wry.HasWindowHandle, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes, isChild bool) (_ *InnerWebView, err error) {
	if err := ready(); err != nil {
		return nil, err
	}
	if window == nil {
		return nil, wry.UnsupportedWindowHandleError{}
	}
	handle, err := window.WindowHandle()
	if err != nil {
		return nil, wry.WindowHandleError{Err: err}
	}
	xlibHandle, ok := handle.(XlibWindowHandle)
	if !ok {
		return nil, wry.UnsupportedWindowHandleError{}
	}
	parent := xlibHandle.Window

	if err := sys.X11Open(); err != nil {
		return nil, wry.XlibError{Err: err}
	}
	// Upstream panics if the display is not one of X11.
	gdkDisplay, x11Display, ok := sys.X11Display()
	if !ok {
		return nil, wry.X11DisplayNotFoundError{}
	}

	x11Window := parent
	if isChild {
		if x11Window, err = createContainerX11Window(x11Display, parent, attributes); err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				sys.X11DestroyWindow(x11Display, x11Window)
			}
		}()
	}

	gtkWindow, vbox, err := createGTKWindow(gdkDisplay, x11Window)
	if err != nil {
		return nil, err
	}
	defer sys.Unref(vbox)

	visible := attributes.Visible
	w, err := newGTK(vbox, attributes, plAttrs)
	if err != nil {
		sys.WidgetDestroy(gtkWindow)
		sys.Unref(gtkWindow)
		return nil, err
	}
	// for some reason, if the webview starts as hidden,
	// we will need about 3 calls to `webview.set_visible`
	// with alternating value.
	// calling gtk_window.show_all() then hiding it again
	// seems to fix the issue.
	sys.WidgetShowAll(gtkWindow)
	if !visible {
		_ = w.SetVisible(false)
	}
	w.x11 = &x11Data{
		isChild: isChild, destroyWindow: isChild || !attributes.Extension.Wry058,
		x11Display: x11Display, x11Window: x11Window, gtkWindow: gtkWindow,
	}
	return w, nil
}

// createContainerX11Window is create_container_x11_window.
//
// A width or height of 0 becomes 1. The X server refuses such a window, and GDK ends the program for that.
func createContainerX11Window(display, parent uintptr, attributes *wry.WebViewAttributes) (uintptr, error) {
	scaleFactor, err := scaleFactorFromX11(display, parent)
	if err != nil {
		return 0, err
	}
	position, size := dpi.PhysicalPosition{}, dpi.PhysicalSize{Width: 1, Height: 1}
	if b := attributes.Bounds; b != nil {
		switch p := b.Position.(type) {
		case tao.LogicalPosition:
			physical, err := dpi.LogicalPosition(p).ToPhysicalF64(scaleFactor)
			if err != nil {
				return 0, err
			}
			position = physical.CastI32()
		case tao.PhysicalPosition:
			position = dpi.PhysicalPosition(p)
		}
		switch s := b.Size.(type) {
		case wry.LogicalSize:
			if size, err = dpi.LogicalSize(s).ToPhysicalU32(scaleFactor); err != nil {
				return 0, err
			}
		case wry.PhysicalSize:
			size = dpi.PhysicalSize(s)
		}
	}
	window := sys.X11CreateWindow(display, parent, position.X, position.Y, max(size.Width, 1), max(size.Height, 1))
	if attributes.Visible {
		sys.X11MapWindow(display, window)
	}
	return window, nil
}

// createGTKWindow is create_gtk_window. The caller owns both references. Upstream goes on with a null pointer if
// the X11 window does not exist.
func createGTKWindow(display ID, x11Window uintptr) (window, vbox ID, err error) {
	// Gdk.Window
	gdkWindow := sys.NewX11ForeignWindow(display, x11Window)
	if gdkWindow == 0 {
		return 0, 0, ErrNoWindow
	}

	// Gtk.Window
	window = sys.NewToplevel()
	weak := gdkWindow // only until it is given back below, when GTK has it or never will
	sys.OnRealize(window, func() {
		if weak != 0 {
			sys.WidgetSetWindow(window, sys.Ref(weak))
		}
	})
	sys.WidgetSetHasWindow(window, true)
	sys.WidgetRealize(window)
	weak = 0
	sys.Unref(gdkWindow)

	// Gtk.Box (vertical)
	vbox = sys.NewVerticalBox()
	sys.ContainerAdd(window, vbox)
	return window, vbox, nil
}

// NewGTK is new_gtk. The container is an Owned, or the address of the object; it is only borrowed.
func NewGTK(container any, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) (*InnerWebView, error) {
	if err := ready(); err != nil {
		return nil, err
	}
	v, err := newGTK(widget(container), attributes, plAttrs)
	if err == nil {
		_, v.fixedLayout = container.(FixedContainer)
	}
	return v, err
}

func newGTK(container ID, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) (_ *InnerWebView, err error) {
	if container == 0 || !sys.IsContainer(container) {
		return nil, ErrNotAContainer
	}
	webContext := attributes.Context
	if attributes.Incognito || webContext == nil {
		if attributes.Incognito {
			webContext = wry.NewEphemeralWebContextWithFactory(Factory{})
		} else {
			webContext = wry.NewWebContextWithFactory(nil, Factory{})
		}
		// The web view keeps what it needs of a context that nobody else has.
		defer webContext.OS().(*WebContextImpl).Close()
	}
	os, err := osOf(webContext)
	if err != nil {
		return nil, err
	}

	if attributes.ProxyConfig != nil {
		var proxyURI string
		switch proxy := attributes.ProxyConfig.(type) {
		case wry.ProxyConfigHTTP:
			proxyURI = "http://" + proxy.Endpoint.Host + ":" + proxy.Endpoint.Port
		case wry.ProxyConfigSocks5:
			proxyURI = "socks5://" + proxy.Endpoint.Host + ":" + proxy.Endpoint.Port
		}
		if manager := sys.ContextWebsiteDataManager(os.context); manager != 0 && proxyURI != "" {
			sys.DataManagerSetProxy(manager, proxyURI)
		}
	}

	// Extension loading
	if plAttrs.ExtensionPath != nil {
		os.setWebExtensionsDirectory(*plAttrs.ExtensionPath)
	}

	webview := createWebView(os, attributes, plAttrs)
	w := &InnerWebView{&innerWebView{webview: webview, pendingScripts: &pendingScripts{waiting: true}}}
	defer func() {
		if err != nil {
			_ = w.Close()
		}
	}()

	// Transparent
	if attributes.Transparent {
		sys.ViewSetBackgroundColor(webview, 0, 0, 0, 0)
	} else if attributes.BackgroundColor != nil {
		// background color
		setBackgroundColor(webview, *attributes.BackgroundColor)
	}

	// Webview Settings
	setWebViewSettings(webview, attributes)

	// Webview handlers
	attachHandlers(webview, os, attributes)

	// IPC handler
	if attributes.IPCHandler != nil {
		if err := attachIPCHandler(webview, attributes.IPCHandler); err != nil {
			return nil, err
		}
	}

	// Drag drop handler
	if attributes.DragDropHandler != nil {
		connectDragEvent(webview, attributes.DragDropHandler)
	}

	os.registerAutomation(webview)

	if w.isInFixedParent, err = addToContainer(webview, container, attributes); err != nil {
		return nil, err
	}

	attachInspectorHandlers(webview, &w.isInspectorOpen)

	if attributes.ID != nil {
		w.id = *attributes.ID
	} else {
		w.id = strconv.FormatInt(int64(webview), 10)
	}
	webviewIDs[webview] = w.id

	if globals := attributes.Extension.WebKitGlobals; globals != "" {
		if err := w.init(globals, true); err != nil {
			return nil, err
		}
	}
	// Initialize message handler
	if attributes.IPCHandler != nil {
		if err := w.init(ipcScript, true); err != nil {
			return nil, err
		}
	}

	// Initialize scripts
	for _, script := range attributes.InitializationScripts {
		if err := w.init(script.Script, script.ForMainFrameOnly); err != nil {
			return nil, err
		}
	}

	// Run pending webview.eval() scripts once webview loads.
	pending := w.pendingScripts
	sys.OnLoadChanged(webview, func(event int) {
		defer recoverCallback("load-changed")
		if event == native.LoadCommitted {
			for _, script := range pending.take() {
				sys.ViewRunJavaScript(webview, script, nil)
			}
		}
	})

	// Custom protocols handler
	for name, handler := range attributes.CustomProtocols {
		if err := registerURIScheme(webContext, name, handler); err != nil {
			return nil, err
		}
	}

	// Navigation
	if attributes.URL != nil {
		loadURI(webview, *attributes.URL, attributes.Headers)
	} else if attributes.HTML != nil {
		sys.ViewLoadHTML(webview, *attributes.HTML)
	}

	if attributes.Visible {
		sys.WidgetShowAll(webview)
	}
	if attributes.Focused {
		sys.WidgetGrabFocus(webview)
	}
	return w, nil
}

const ipcScript = `Object.defineProperty(window, 'ipc', { value: Object.freeze({ postMessage: function(x) { window.webkit.messageHandlers['ipc'].postMessage(x) } }) })`

// createWebView is create_webview.
func createWebView(webContext *WebContextImpl, attributes *wry.WebViewAttributes, plAttrs *wry.PlatformSpecificWebViewAttributes) ID {
	return sys.NewWebView(native.ViewOptions{
		Automation:    webContext.automation,
		AllowAutoplay: attributes.Autoplay,
		Related:       widget(plAttrs.RelatedView),
		Context:       webContext.context,
	})
}

// setWebViewSettings is set_webview_settings.
//
// Upstream quirk: a web view with a related one shares its settings, so these change the opener's too.
func setWebViewSettings(webview ID, attributes *wry.WebViewAttributes) {
	// Disable input preedit,fcitx input editor can anchor at edit cursor position
	sys.ViewDisablePreedit(webview)

	// use system scrollbars
	if context := sys.ViewContext(webview); context != 0 {
		sys.ContextSetSystemScrollbars(context, false)
	}

	settings := sys.ViewSettings(webview)
	if settings == 0 {
		return
	}
	// Enable webgl, webaudio, canvas features as default.
	sys.SettingsSetWebGL(settings, true)
	sys.SettingsSetWebAudio(settings, true)
	sys.SettingsSetGestures(settings, attributes.BackForwardNavigationGesture)

	// Enable clipboard
	if attributes.Clipboard {
		sys.SettingsSetClipboard(settings, true)
	}

	// Enable App cache
	sys.SettingsSetPageCache(settings, true)

	// Set user agent
	sys.SettingsSetUserAgent(settings, attributes.UserAgent)

	// Devtools
	if attributes.Devtools {
		sys.SettingsSetDeveloper(settings, true)
	}

	if attributes.JavaScriptDisabled {
		sys.SettingsSetJavaScript(settings, false)
	}
}

// attachHandlers is attach_handlers. The web view is alive while one of its signals runs, also if the handler of
// the application closes it.
func attachHandlers(webview ID, webContext *WebContextImpl, attributes *wry.WebViewAttributes) {
	// First, so that every other handler of the signal finds the new page.
	trackPages(webview)
	trackNavigations(webview, attributes)

	// window.close()
	sys.OnClose(webview, func() { sys.WidgetDestroy(webview) })

	// Synthetic mouse events
	setupSyntheticMouseEvents(webview)

	// Document title changed handler
	if handler := attributes.DocumentTitleChangedHandler; handler != nil {
		sys.OnTitle(webview, func() {
			defer recoverCallback("notify::title")
			title, _ := sys.ViewTitle(webview)
			handler(title)
		})
	}

	// Page load handler. Upstream panics if the web view has no address then; the handler gets an empty one.
	if handler := attributes.OnPageLoadHandler; handler != nil {
		sys.OnLoadChanged(webview, func(event int) {
			defer recoverCallback("load-changed")
			switch event {
			case native.LoadCommitted:
				url, _ := sys.ViewURI(webview)
				handler(wry.PageLoadStarted, url)
			case native.LoadFinished:
				url, _ := sys.ViewURI(webview)
				handler(wry.PageLoadFinished, url)
			}
		})
	}

	// window creation handler
	if handler := attributes.NewWindowReqHandler; handler != nil {
		wry058 := attributes.Extension.Wry058
		related := map[uint32]*InnerWebView{}
		sys.OnCreate(webview, func(action ID) ID {
			defer recoverCallback("create")
			tellNavigation(attributes, wry.Navigation{NewWindow: true, Type: navigationType(sys.ActionType(action))})
			return openWindow(webview, action, handler, related, wry058)
		})
	}

	// Navigation handler
	if handler := attributes.NavigationHandler; handler != nil {
		sys.OnDecidePolicy(webview, func(decision ID, kind int) bool {
			if kind != native.PolicyNavigationAction {
				return false
			}
			uri, ok := sys.NavigationDecisionURI(decision)
			if !ok {
				return false
			}
			tellNavigation(attributes, wry.Navigation{Type: navigationType(sys.NavigationDecisionType(decision))})
			if ask("decide-policy", false, func() bool { return handler(uri) }) {
				sys.DecisionUse(decision)
			} else {
				sys.DecisionIgnore(decision)
			}
			return true
		})
	}

	// Permission handler
	if handler := attributes.PermissionHandler; handler != nil {
		sys.OnPermissionRequest(webview, func(request ID) bool {
			response := permissionResponse(request, func(kind wry.PermissionKind) wry.PermissionResponse {
				return ask("permission-request", wry.PermissionResponseDeny, func() wry.PermissionResponse { return handler(kind) })
			})
			switch response {
			case wry.PermissionResponseAllow:
				sys.PermissionAllow(request)
				return true
			case wry.PermissionResponseDeny:
				sys.PermissionDeny(request)
				return true
			}
			return false // let WebKitGTK show default prompt
		})
	}

	// Download handler
	if attributes.DownloadStartedHandler != nil || attributes.DownloadCompletedHandler != nil {
		webContext.registerDownloadHandler(attributes.DownloadStartedHandler, attributes.DownloadCompletedHandler, webview, attributes.Extension.OwnDownloads, attributes.Extension.DownloadFailed)
	}

	attachExtension(webview, attributes)
}

// ask is a question to the application. If its handler panics, which aborts upstream, the answer is the one that
// allows nothing.
func ask[T any](name string, refusal T, handler func() T) (answer T) {
	answer = refusal
	defer recoverCallback(name)
	return handler()
}

// openWindow is the closure of connect_create. It returns a reference to the new web view, or 0.
//
// Upstream quirk: the web views it makes are kept under the number of the window of the opener, one for each. So a
// second one takes the place of the first, whose window stays open without a web view, and closing either
// window drops the web view that is there.
//
// The application runs inside of some of these calls and can destroy the new window there. Upstream then keeps
// the web view of a window that is gone. Here it is closed, and WebKit gets none.
func openWindow(webview, action ID, handler func(string, wry.NewWindowFeatures) wry.NewWindowResponse, related map[uint32]*InnerWebView, wry058 bool) ID {
	url, ok := sys.ActionURI(action)
	if !ok {
		return 0
	}
	opener := NewOwned(sys.Ref(webview))
	defer opener.Release()
	switch response := handler(url, wry.NewWindowFeatures{Opener: wry.NewWindowOpener{WebView: opener}}).(type) {
	case wry.NewWindowResponseAllow:
		// Upstream panics if the web view is not in a GtkApplicationWindow of an application. It is not, for
		// instance, if the handler has closed it.
		toplevel := sys.WidgetToplevel(webview)
		if !sys.IsApplicationWindow(toplevel) {
			slog.Error("wry: no new window, because the web view is not in a GtkApplicationWindow")
			return 0
		}
		app := sys.WindowApplication(toplevel)
		if app == 0 {
			slog.Error("wry: no new window, because the window belongs to no application")
			return 0
		}

		// Read the borrowed opener's ID before construction, as in wry 0.57.
		// Adding the new window to the application can close the opener.
		var id uint32
		if !wry058 {
			id = sys.ApplicationWindowID(toplevel)
		}
		window := sys.NewApplicationWindow(app, url)
		defer sys.Unref(window)
		if wry058 { // Each popup owns its own web view.
			id = sys.ApplicationWindowID(window)
		}

		// Connect before adding the box. A destroy during add would leave
		// the Go owner without a future destroy signal to release it.
		destroyed := false
		sys.OnDestroy(window, func() {
			defer recoverCallback("destroy")
			destroyed = true
			if w := related[id]; w != nil {
				delete(related, id)
				_ = w.Close()
			}
		})

		box := sys.NewVerticalBox()
		defer sys.Unref(box)
		sys.ContainerAdd(window, box)
		if destroyed {
			return 0
		}
		sys.WidgetShowAll(window)
		if destroyed {
			return 0
		}
		attributes := wry.DefaultWebViewAttributes()
		plAttrs := wry.DefaultPlatformSpecificWebViewAttributes()
		plAttrs.RelatedView = opener
		w, err := newGTK(box, &attributes, &plAttrs)
		if err != nil {
			slog.Error("wry: no web view for a new window", "err", err)
			return 0
		}
		if destroyed {
			_ = w.Close()
			return 0
		}
		result := sys.Ref(w.webview)
		old := related[id]
		related[id] = w
		if old != nil {
			_ = old.Close()
		}
		if w.closed { // by the destroy handler, as the old one was closed
			sys.Unref(result)
			return 0
		}
		return result
	case wry.NewWindowResponseCreate:
		created, _ := response.WebView.(Owned)
		if created.Get() == 0 {
			slog.Error("wry: the new window handler returned no web view")
		}
		return created.take()
	}
	return 0
}

// permissionResponse is what connect_permission_request does with the answers of the application.
func permissionResponse(request ID, ask func(wry.PermissionKind) wry.PermissionResponse) wry.PermissionResponse {
	switch sys.PermissionKind(request) {
	case native.RequestGeolocation:
		return ask(wry.PermissionKindGeolocation)
	case native.RequestNotification:
		return ask(wry.PermissionKindNotifications)
	case native.RequestPointerLock:
		return ask(wry.PermissionKindPointerLock)
	case native.RequestUserMedia:
	default:
		return ask(wry.PermissionKindOther)
	}

	isAudio, isVideo := sys.PermissionMedia(request)
	// wry does not enable the feature that asks for a display device.
	if !isAudio && !isVideo {
		// Screen sharing request
		return ask(wry.PermissionKindDisplayCapture)
	}

	// For combined audio+video requests, check each individually.
	// Deny wins: if either is denied, deny the whole request.
	//
	// Upstream quirk: the camera is asked last and decides whether there is an answer at all, so a microphone
	// that is left to WebKit is allowed together with the camera.
	response := wry.PermissionResponseDefault
	if isAudio {
		response = ask(wry.PermissionKindMicrophone)
	}
	if isVideo && response != wry.PermissionResponseDeny {
		response = ask(wry.PermissionKindCamera)
	}
	return response
}

// addToContainer is add_to_container. It says whether the container is a GtkFixed.
func addToContainer(webview, container ID, attributes *wry.WebViewAttributes) (bool, error) {
	switch sys.TypeName(container) {
	case "GtkBox":
		sys.BoxPackStart(container, webview)
	case "GtkFixed":
		var x, y, width, height int32 = 0, 0, 1, 1
		if attributes.Bounds != nil {
			var err error
			if x, y, width, height, err = toLogical(*attributes.Bounds, float64(sys.WidgetScaleFactor(webview))); err != nil {
				return false, err
			}
		}
		sys.WidgetSetSizeRequest(webview, width, height)
		sys.FixedPut(container, webview, x, y)
		return true, nil
	default:
		sys.ContainerAdd(container, webview)
	}
	return false, nil
}

// attachIPCHandler is attach_ipc_handler.
//
// The address of a request is the one the engine has for the web view, not a claim of the page. WebKitGTK does
// not say which frame sent a message: see ORIGIN.md. CommittedPage has the address that was committed. A message ends at its first NUL character.
func attachIPCHandler(webview ID, handler func(wry.Request[string])) error {
	// Message handler
	manager := sys.ViewUserContentManager(webview)
	if manager == 0 {
		return ErrNoContentManager // upstream panics
	}

	// The manager belongs to the view: a strong view here would keep both alive forever.
	alive := true
	sys.OnDisposed(webview, func() { alive = false })
	// Connect before registering as recommended by the docs
	sys.OnScriptMessage(manager, func(message string, ok bool) {
		defer recoverCallback("script-message-received")
		if !alive || !ok {
			return
		}
		uri, _ := sys.ViewURI(webview)
		request, err := http.BuildRequest(withPage(http.NewRequestBuilder().URI(uri), webview), message)
		if err != nil {
			slog.Warn("wry: WebView received invalid IPC request", "err", err)
			return
		}
		handler(request)
	})

	// Register the handler we just connected
	sys.ContentManagerRegisterHandler(manager, "ipc")
	return nil
}

// attachInspectorHandlers is attach_inspector_handlers.
func attachInspectorHandlers(webview ID, isOpen *bool) {
	inspector := sys.ViewInspector(webview)
	if inspector == 0 {
		return
	}
	sys.OnInspectorBringToFront(inspector, func() bool {
		*isOpen = true
		return false
	})
	sys.OnInspectorClosed(inspector, func() { *isOpen = false })
}

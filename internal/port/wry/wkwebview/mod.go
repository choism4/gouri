// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs, without what is in mod_create.go,
// mod_appkit.go and mod_cookie.go. PrintMargin and PrintOptions are in package wry. The feature
// mac-proxy, with proxy.rs, is not enabled by default and not translated: a proxy is ignored, as
// upstream without it.

package wkwebview

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// Delegates is what slice M4 translates. The three constructors return an object the caller
// owns, or an error; WebKit only has weak references to them. IDs are borrowed for the call:
// Retain what is kept.
type Delegates interface {
	// NewNavigationDelegate is WryNavigationDelegate::new. The delegate must evaluate what
	// PendingScripts.Take returns when the first page commits, or Eval never runs anything.
	NewNavigationDelegate(NavigationDelegateParams) (ID, error)
	// NewDownloadDelegate is WryDownloadDelegate::new. One of the handlers can be nil.
	NewDownloadDelegate(started func(url string, path *string) bool, completed func(url string, path *string, success bool)) (ID, error)
	// NewUIDelegate is WryWebViewUIDelegate::new. The handlers can be nil.
	NewUIDelegate(newWindow func(url string, features wry.NewWindowFeatures) wry.NewWindowResponse, permission func(wry.PermissionKind) wry.PermissionResponse) (ID, error)

	// The functions of drag_drop.rs. They return a set of NSDragOperation.
	DraggingEntered(webview ID, ivars *WryWebViewIvars, info ID) uint
	DraggingUpdated(webview ID, ivars *WryWebViewIvars, info ID) uint
	PerformDragOperation(webview ID, ivars *WryWebViewIvars, info ID) bool
	DraggingExited(webview ID, ivars *WryWebViewIvars, info ID)
	// The functions of synthetic_mouse_events.rs.
	OtherMouseDown(webview, event ID)
	OtherMouseUp(webview, event ID)
}

// NavigationDelegateParams are the arguments of WryNavigationDelegate::new.
type NavigationDelegateParams struct {
	WebView                             ID
	PendingScripts                      *PendingScripts
	HasDownloadHandler                  bool
	NavigationHandler                   func(string) bool
	DownloadDelegate                    ID // 0 without download handlers
	OnPageLoadHandler                   func(wry.PageLoadEvent, string)
	OnWebContentProcessTerminateHandler func()
}

// PendingScripts are the scripts that wait for the first page: Arc<Mutex<Option<Vec<String>>>>.
type PendingScripts struct {
	mu      sync.Mutex
	scripts []string
	waiting bool // Some
}

// push adds a script, unless the first page has been committed.
func (p *PendingScripts) push(js string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.waiting {
		p.scripts = append(p.scripts, js)
	}
	return p.waiting
}

// Take returns the scripts that waited. After that, Eval runs scripts at once.
func (p *PendingScripts) Take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	scripts := p.scripts
	p.scripts, p.waiting = nil, false
	return scripts
}

// InnerWebView is the InnerWebView of upstream. All methods but ID are for the main thread and
// return wry.NotMainThreadError elsewhere, which Rust does not compile. After Close they return
// ErrWebViewClosed.
//
// Copies of the value are the same web view: what it owns is behind one pointer, so it is given back once.
// Rust forbids the copy. The zero value is a closed web view.
type InnerWebView struct{ *innerWebView }

type innerWebView struct {
	id string
	// These are retained, or 0.
	webview, manager, dataStore, nsView ID
	ipcHandlerDelegate                  ID
	documentTitleChangedObserver        ID
	navigationPolicyDelegate            ID
	downloadDelegate                    ID
	uiDelegate                          ID
	parentView                          ID // to update the traffic light inset

	isChild        bool
	pendingScripts *PendingScripts

	// Not in upstream.
	state            *webviewState // what New put under id
	countsController bool          // New has counted manager
	closed           bool
}

var (
	_ wry.InnerWebView           = (*InnerWebView)(nil)
	_ wry.WebViewExtDarwin       = (*InnerWebView)(nil)
	_ wry.WebViewBackend         = Backend{}
	_ wry.DarwinDataStoreBackend = Backend{}
)

// enter runs a method. The web view stays alive until it returns, also if the application closes it
// from inside.
func (w *InnerWebView) enter(fn func(webview ID) error) (err error) {
	if !sys.IsMainThread() {
		return wry.NotMainThreadError{}
	}
	if w.innerWebView == nil || w.closed {
		return ErrWebViewClosed
	}
	webview := sys.Retain(w.webview)
	defer sys.Release(webview)
	sys.AutoreleasePool(func() { err = fn(webview) })
	return err
}

// owned is for the getters of WebViewExtMacOS and WebViewExtIOS.
func (w *InnerWebView) owned(get func(webview ID) ID) (o Owned) {
	_ = w.enter(func(webview ID) error {
		if id := get(webview); id != 0 {
			o = NewOwned(id)
		}
		return nil
	})
	return o
}

// RawWebView is WebViewExtMacOS::webview. It returns an Owned, empty after Close.
func (w *InnerWebView) RawWebView() any {
	return w.owned(func(webview ID) ID { return sys.Retain(webview) })
}

// Manager is WebViewExtMacOS::manager. It returns an Owned, empty after Close.
func (w *InnerWebView) Manager() any { return w.owned(func(ID) ID { return sys.Retain(w.manager) }) }

// ID is id.
func (w *InnerWebView) ID() wry.WebViewID {
	if w.innerWebView == nil {
		return ""
	}
	return w.id
}

// URL is url.
func (w *InnerWebView) URL() (url string, err error) {
	err = w.enter(func(webview ID) error {
		url, err = urlFromWebView(webview)
		return err
	})
	return url, err
}

// Eval is eval. callback gets the result as JSON, or "" for a script that failed, has no result, or
// has one without a form in JSON.
//
// Upstream quirk: a script that comes before the first page waits for it, and its callback is never
// called.
func (w *InnerWebView) Eval(js string, callback func(string)) error {
	return w.enter(func(webview ID) error {
		if w.pendingScripts.push(js) {
			return nil
		}
		if callback == nil {
			sys.WebViewEvaluateJavaScript(webview, js, nil)
			return nil
		}
		sys.WebViewEvaluateJavaScript(webview, js, func(value ID) {
			defer recoverCallback("evaluateJavaScript")
			var result string
			if value != 0 {
				var ok bool
				if result, ok = sys.JSON(value); !ok {
					// NSJSONSerialization raises an exception for it, which ends the program upstream.
					slog.Error("wry: the result of a script has no form in JSON")
				}
			}
			callback(result)
		})
		return nil
	})
}

// init adds a script to every page that is loaded from now on.
func (w *InnerWebView) init(js string, forMainOnly bool) {
	sys.ControllerAddUserScriptAtDocumentStart(w.manager, js, forMainOnly)
}

// LoadURL is load_url.
func (w *InnerWebView) LoadURL(url string) error { return w.LoadURLWithHeaders(url, nil) }

// LoadURLWithHeaders is load_url_with_headers.
func (w *InnerWebView) LoadURLWithHeaders(url string, headers *wry.HeaderMap) error {
	return w.enter(func(webview ID) error { return navigateToURL(webview, url, headers) })
}

// LoadHTML is load_html.
func (w *InnerWebView) LoadHTML(html string) error {
	return w.do(func(webview ID) { sys.WebViewLoadHTMLString(webview, html) })
}

// do is enter for a method that cannot fail.
func (w *InnerWebView) do(fn func(webview ID)) error {
	return w.enter(func(webview ID) error { fn(webview); return nil })
}

// Reload reloads the current page.
func (w *InnerWebView) Reload() error { return w.do(sys.WebViewReload) }

// GoForward is go_forward.
func (w *InnerWebView) GoForward() error { return w.do(sys.WebViewGoForward) }

// GoBack is go_back.
func (w *InnerWebView) GoBack() error { return w.do(sys.WebViewGoBack) }

// CanGoForward is can_go_forward.
func (w *InnerWebView) CanGoForward() (can bool, err error) {
	err = w.do(func(webview ID) { can = sys.WebViewCanGoForward(webview) })
	return can, err
}

// CanGoBack is can_go_back.
func (w *InnerWebView) CanGoBack() (can bool, err error) {
	err = w.do(func(webview ID) { can = sys.WebViewCanGoBack(webview) })
	return can, err
}

// ClearAllBrowsingData is clear_all_browsing_data. It does not wait until the data is gone.
func (w *InnerWebView) ClearAllBrowsingData() error {
	return w.do(func(webview ID) {
		config := sys.WebViewConfiguration(webview)
		defer sys.Release(config)
		store := sys.ConfigurationWebsiteDataStore(config)
		defer sys.Release(store)
		sys.DataStoreRemoveAllData(store)
	})
}

// navigateToURL is navigate_to_url. Upstream panics if url is not one.
func navigateToURL(webview ID, url string, headers *wry.HeaderMap) error {
	nsURL := sys.URLWithString(url)
	if nsURL == 0 {
		return wry.URLParseError{Err: fmt.Errorf("invalid URL %q", url)}
	}
	defer sys.Release(nsURL)
	request := sys.RequestWithURL(nsURL)
	defer sys.Release(request)
	if headers != nil {
		for _, h := range headers.Iter() {
			value, _ := h.Value.ToStr() // "" if it is not ASCII
			sys.RequestAddHeader(request, h.Name.String(), value)
		}
	}
	sys.WebViewLoadRequest(webview, request)
	return nil
}

// Print is print.
func (w *InnerWebView) Print() error { return w.PrintWithOptions(&wry.PrintOptions{}) }

// PrintWithOptions is print_with_options. It returns before the user has answered.
func (w *InnerWebView) PrintWithOptions(options *wry.PrintOptions) error {
	if options == nil {
		options = &wry.PrintOptions{}
	}
	return w.enter(func(webview ID) error { return half.print(webview, options) })
}

// OpenDevtools is open_devtools. It uses private API.
func (w *InnerWebView) OpenDevtools() {
	_ = w.do(func(webview ID) { half.inspector(webview, func(tool ID) { mac.InspectorShow(tool) }) })
}

// CloseDevtools is close_devtools. It uses private API.
func (w *InnerWebView) CloseDevtools() {
	_ = w.do(func(webview ID) { half.inspector(webview, func(tool ID) { mac.InspectorClose(tool) }) })
}

// IsDevtoolsOpen is is_devtools_open. It uses private API.
func (w *InnerWebView) IsDevtoolsOpen() (open bool) {
	_ = w.do(func(webview ID) { half.inspector(webview, func(tool ID) { open = mac.InspectorIsVisible(tool) }) })
	return open
}

// Zoom is zoom.
func (w *InnerWebView) Zoom(scaleFactor float64) error {
	return w.do(func(webview ID) { sys.WebViewSetPageZoom(webview, scaleFactor) })
}

// SetBackgroundColor is set_background_color.
func (w *InnerWebView) SetBackgroundColor(color wry.RGBA) error {
	return w.do(func(webview ID) { half.setBackgroundColor(w, webview, color) })
}

// Bounds is bounds.
func (w *InnerWebView) Bounds() (rect wry.Rect, err error) {
	err = w.enter(func(webview ID) error {
		parent := sys.ViewSuperview(webview)
		if parent == 0 {
			return ErrWindowClosed
		}
		defer sys.Release(parent)
		frame := sys.ViewFrame(webview)

		// The inverse of windowPosition.
		y := frame.Origin.Y
		if !half.isFlipped(parent) {
			y = sys.ViewFrame(parent).Size.Height - frame.Origin.Y - frame.Size.Height
		}
		rect = wry.Rect{
			Position: tao.LogicalPosition{X: frame.Origin.X, Y: y},
			Size:     wry.LogicalSize{Width: frame.Size.Width, Height: frame.Size.Height},
		}
		return nil
	})
	return rect, err
}

// SetBounds is set_bounds.
func (w *InnerWebView) SetBounds(bounds wry.Rect) error {
	return w.enter(func(webview ID) error { return half.setBounds(w, webview, bounds) })
}

// SetVisible is set_visible.
func (w *InnerWebView) SetVisible(visible bool) error {
	return w.do(func(webview ID) { sys.WebViewSetHidden(webview, !visible) })
}

// Focus is focus.
func (w *InnerWebView) Focus() error { return w.enter(half.focus) }

// FocusParent is focus_parent.
func (w *InnerWebView) FocusParent() error {
	return w.do(func(webview ID) {
		window := sys.ViewWindow(webview)
		if window == 0 {
			return
		}
		defer sys.Release(window)
		nsView := sys.Retain(w.nsView)
		defer sys.Release(nsView)
		half.focusParent(window, nsView)
	})
}

// Close is Drop for InnerWebView. Only the first call does anything, also if a later one comes
// from inside it.
func (w *InnerWebView) Close() error {
	if !sys.IsMainThread() {
		return wry.NotMainThreadError{}
	}
	sys.AutoreleasePool(w.close)
	return nil
}

func (w *InnerWebView) close() {
	if w.innerWebView == nil || w.closed {
		return
	}
	w.closed = true

	if w.state != nil {
		delete(webviewStates, w.id)
		forgetSchemeTasks(w.webview, w.id)
	}
	// This prevents a segfault on the did_receive hook,
	// see https://github.com/tauri-apps/wry/pull/700
	if w.countsController && releaseController(w.manager) && w.ipcHandlerDelegate != 0 {
		// this will decrease the retain count of the ipc handler and trigger the drop
		removeIPCHandler(w.manager)
		sys.Release(take(&w.ipcHandlerDelegate))
	}
	if w.webview != 0 {
		// Remove webview from window's NSView before dropping.
		sys.ViewRemoveFromSuperview(w.webview)
	}
	for _, field := range []*ID{
		&w.webview, &w.manager, &w.dataStore, &w.nsView, &w.ipcHandlerDelegate, &w.documentTitleChangedObserver,
		&w.navigationPolicyDelegate, &w.downloadDelegate, &w.uiDelegate, &w.parentView,
	} {
		sys.Release(take(field))
	}
}

func take(field *ID) ID {
	id := *field
	*field = 0
	return id
}

// Backend is this package for wry.SetBackend.
type Backend struct{ Delegates Delegates }

// New implements wry.WebViewBackend.
func (b Backend) New(window wry.HasWindowHandle, attrs *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return result(New(b.Delegates, window, attrs, platform))
}

// NewAsChild implements wry.WebViewBackend.
func (b Backend) NewAsChild(window wry.HasWindowHandle, attrs *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return result(NewAsChild(b.Delegates, window, attrs, platform))
}

func result(w *InnerWebView, err error) (wry.InnerWebView, error) {
	if err != nil {
		return nil, err // not a nil *InnerWebView in an interface
	}
	return w, nil
}

// WebViewVersion implements wry.WebViewBackend.
func (Backend) WebViewVersion() (string, error) { return platformWebViewVersion() }

// FetchDataStoreIdentifiers is fetch_data_store_identifiers: all data store identifiers of this
// application. It needs an event loop to run.
func (Backend) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	if !sys.IsMainThread() {
		return wry.NotMainThreadError{}
	}
	if !sys.DataStoreManagesIdentifiers() { // upstream sends the message all the same
		return errNoIdentifiers
	}
	called := false // make the callback run once
	sys.FetchAllDataStoreIdentifiers(func(stores [][16]byte) {
		defer recoverCallback("fetchAllDataStoreIdentifiers")
		if !called {
			called = true
			cb(stores)
		}
	})
	return nil
}

var errNoIdentifiers = wry.IOError{Err: errors.New("this version of the system has no custom data stores")}

// RemoveDataStore is remove_data_store: it deletes a data store by its identifier. It needs an
// event loop to run.
func (Backend) RemoveDataStore(uuid [16]byte, cb func(error)) {
	if !sys.IsMainThread() {
		cb(wry.NotMainThreadError{})
		return
	}
	if !sys.DataStoreManagesIdentifiers() { // upstream sends the message all the same
		cb(errNoIdentifiers)
		return
	}
	called := false // make the callback run once
	sys.RemoveDataStoreForIdentifier(uuid, func(failed bool) {
		defer recoverCallback("removeDataStoreForIdentifier")
		if called {
			return
		}
		called = true
		if failed {
			cb(wry.DataStoreInUseError{})
		} else {
			cb(nil)
		}
	})
}

// urlFromWebView is url_from_webview.
func urlFromWebView(webview ID) (string, error) {
	// WKWebView.URL() is nil when the webview has no active navigation, for
	// example after a failed initial navigation.
	url := sys.WebViewURL(webview)
	if url == 0 {
		return "", wry.IOError{Err: errors.New("WKWebView URL is nil")}
	}
	defer sys.Release(url)
	absoluteURL, ok := sys.URLAbsoluteString(url)
	if !ok {
		return "", wry.IOError{Err: errors.New("WKWebView URL absoluteString is nil")}
	}
	return absoluteURL, nil
}

// platformWebViewVersion is platform_webview_version. Upstream unloads the bundle afterwards; here
// WebKit stays loaded, since the classes of this package are made from its classes.
func platformWebViewVersion() (string, error) {
	version, err := sys.BundleVersion("com.apple.WebKit")
	if err != nil {
		return "", wry.IOError{Err: err}
	}
	return version, nil
}

// windowPosition converts from wry screen-coordinates to macOS screen-coordinates.
// wry: top-left is (0, 0) and y increasing downwards
// macOS:
//
//	Default coordinate system: a bottom-left is (0, 0) and y increasing upwards.
//	Flipped coordinate system: a top-left is (0, 0) and y increasing downwards.
func windowPosition(view ID, x, y int32, height float64) NSPoint {
	if half.isFlipped(view) {
		return NSPoint{X: float64(x), Y: float64(y)}
	}
	return NSPoint{X: float64(x), Y: sys.ViewFrame(view).Size.Height - float64(y) - height}
}

// waitForBlockingOperation lets the main run loop work until the receiver has a message, for at
// most a second. The application can run in there.
func waitForBlockingOperation[T any](receiver <-chan T) (T, error) {
	const interval = 2 * time.Millisecond
	const limit = time.Second
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for elapsed := time.Duration(0); ; {
		timer.Reset(interval)
		select {
		case response := <-receiver:
			return response, nil
		case <-timer.C:
		}
		if elapsed += interval; elapsed >= limit {
			var none T
			return none, wry.IOError{Err: errCookiesTimeout}
		}
		// Go progress the event loop if we didn't get the result
		sys.RunLoopAcceptInput(interval.Seconds())
	}
}

var errCookiesTimeout = errors.New("timed out waiting for cookies response")

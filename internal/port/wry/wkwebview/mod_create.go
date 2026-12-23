// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs: InnerWebView::new, new_as_child and
// new_ns_view, with the reference count of the content controllers. The parts behind
// cfg(target_os = "macos") are in mod_appkit.go.

package wkwebview

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/choism4/gouri/internal/port/wry"
)

var counter = wry.NewCounter()

// webviewState is WebViewState.
type webviewState struct {
	protocols []wry.CustomProtocolHandler
}

// webviewStates is WEBVIEW_STATE, by the id of the web view. Main thread only.
//
// Upstream quirk: a second web view with the same id takes the entry over, and whichever
// is closed first removes it.
var webviewStates = map[string]*webviewState{}

// controllerRefCount is a manual reference count of the live webviews using each
// WKUserContentController. It is CONTROLLER_REF_COUNT.
//
// New increments it and Close decrements it, removing the entry at zero. A webview built on its
// opener's configuration (NewWindowResponseCreate) shares the opener's controller. When the count
// is already above zero, the new webview skips its init scripts and ipc handler: the opener's
// already serve the controller, and removing the handler on drop would remove the opener's.
//
// Upstream quirk: if the opener is closed first, its ipc handler stays on the controller for good, as
// the popup, which is then the last one, has none to remove.
var controllerRefCount = map[ID]int{}

// retainController increments the reference count of controller, returning whether another live
// webview already uses it.
func retainController(controller ID) bool {
	controllerRefCount[controller]++
	return controllerRefCount[controller] > 1
}

// releaseController decrements the reference count of controller, returning if this is the last
// webview using it.
func releaseController(controller ID) bool {
	count, ok := controllerRefCount[controller]
	if !ok {
		return false
	}
	if count > 1 {
		controllerRefCount[controller]--
		return false
	}
	delete(controllerRefCount, controller)
	return true
}

// Errors that upstream does not have. It panics on the first two, and its types rule out the
// others.
var (
	ErrWindowClosed         = errors.New("wkwebview: the window is closed")
	ErrNativeObject         = errors.New("wkwebview: a native object could not be made")
	ErrWebViewClosed        = errors.New("wkwebview: the web view is closed")
	ErrInvalidConfiguration = errors.New("wkwebview: the configuration must be an Owned WKWebViewConfiguration")
	ErrIncompleteHost       = errors.New("wkwebview: Backend needs Delegates")
)

// creation is the state of new_ns_view that its parts share.
type creation struct {
	window     wry.HasWindowHandle
	nsView     ID // retained while the web view is made
	attributes *wry.WebViewAttributes
	platform   *wry.PlatformSpecificWebViewAttributes
	isChild    bool
	config     ID
	webview    ID // allocated, and not initialized before newWebView; owned until then
	osMajor    int
	osMinor    int
}

// open returns ErrWindowClosed if the window went away since the creation began. The application
// can close it from inside several of the native calls.
func (c *creation) open() error {
	view, err := nsViewOf(c.window)
	if err != nil || view != c.nsView {
		return ErrWindowClosed
	}
	return nil
}

// initWebView is initWithFrame:configuration: for the web view that newNSView has allocated. The result is
// owned by the caller, or 0; the allocation is used up in both cases.
func (c *creation) initWebView(frame NSRect) ID {
	return sys.InitWryWebView(take(&c.webview), frame, c.config)
}

// nsWindow is ns_view.window().unwrap(). The window is owned by the caller.
func (c *creation) nsWindow() (ID, error) {
	if window := sys.ViewWindow(c.nsView); window != 0 {
		return window, nil
	}
	return 0, ErrWindowClosed
}

func nsViewOf(window wry.HasWindowHandle) (ID, error) {
	if window == nil {
		return 0, wry.UnsupportedWindowHandleError{}
	}
	handle, err := window.WindowHandle()
	if err != nil {
		return 0, wry.WindowHandleError{Err: err}
	}
	if handle, ok := handle.(AppKitWindowHandle); ok && handle.NSView != 0 {
		return handle.NSView, nil
	}
	return 0, wry.UnsupportedWindowHandleError{}
}

// New is InnerWebView::new. The web view becomes the content of the window.
//
// The reference in platform.WebViewConfiguration, an Owned, is used up in every case, as
// upstream moves the attributes in.
func New(delegates Delegates, window wry.HasWindowHandle, attributes *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (*InnerWebView, error) {
	return newWithHandle(delegates, window, attributes, platform, false)
}

// NewAsChild is InnerWebView::new_as_child. The web view is one view of several in the window.
func NewAsChild(delegates Delegates, window wry.HasWindowHandle, attributes *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (*InnerWebView, error) {
	return newWithHandle(delegates, window, attributes, platform, true)
}

func newWithHandle(delegates Delegates, window wry.HasWindowHandle, attributes *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes, isChild bool) (w *InnerWebView, err error) {
	if !sys.IsMainThread() {
		// Main thread first, unlike upstream: a reference may only be released there. The one
		// in platform is lost.
		return nil, wry.NotMainThreadError{}
	}
	var given Owned
	if platform.WebViewConfiguration != nil {
		var ok bool
		if given, ok = platform.WebViewConfiguration.(Owned); !ok || given.Get() == 0 {
			return nil, ErrInvalidConfiguration
		}
	}
	sys.AutoreleasePool(func() {
		defer given.Release()
		if delegates == nil {
			err = ErrIncompleteHost
			return
		}
		var nsView ID
		if nsView, err = nsViewOf(window); err != nil {
			return
		}
		sys.Retain(nsView)
		defer sys.Release(nsView)
		c := &creation{window: window, nsView: nsView, attributes: attributes, platform: platform, isChild: isChild}
		w, err = c.newNSView(delegates, given.Get())
	})
	return w, err
}

// newNSView is new_ns_view.
func (c *creation) newNSView(delegates Delegates, given ID) (_ *InnerWebView, err error) {
	attributes, platform := c.attributes, c.platform

	w := &InnerWebView{&innerWebView{isChild: c.isChild}}
	if attributes.ID != nil {
		w.id = *attributes.ID
	} else {
		w.id = strconv.FormatUint(uint64(counter.Next()), 10)
	}

	usingExistingConfig := given != 0
	if usingExistingConfig {
		c.config = sys.Retain(given)
	} else if c.config = sys.NewConfiguration(); c.config == 0 {
		return nil, fmt.Errorf("%w: WKWebViewConfiguration", ErrNativeObject)
	}
	config := c.config
	defer sys.Release(config)

	// What w holds from here on is given back by Close, also if a later step fails.
	defer func() {
		if err != nil {
			w.close()
		}
	}()

	// Incognito mode
	c.osMajor, c.osMinor, _ = operatingSystemVersion()
	customDataStoreAvailable := c.osMajor >= half.firstWithDataStores()

	if usingExistingConfig {
		w.dataStore = sys.ConfigurationWebsiteDataStore(config)
	} else {
		switch {
		case attributes.Incognito:
			w.dataStore = sys.NonPersistentDataStore()
		// if data_store_identifier is given and custom data stores are available, use custom store
		case customDataStoreAvailable && platform.DataStoreIdentifier != nil:
			w.dataStore = sys.DataStoreForIdentifier(*platform.DataStoreIdentifier)
		default:
			w.dataStore = sys.DefaultDataStore()
		}
		if w.dataStore != 0 {
			sys.ConfigurationSetWebsiteDataStore(config, w.dataStore)
		}
	}
	if w.dataStore == 0 {
		return nil, fmt.Errorf("%w: WKWebsiteDataStore", ErrNativeObject)
	}

	// Register Custom Protocols
	state := &webviewState{}
	for _, name := range slices.Sorted(maps.Keys(attributes.CustomProtocols)) { // no order upstream
		if usingExistingConfig {
			if registered := sys.ConfigurationURLSchemeHandler(config, name); registered != 0 {
				sys.Release(registered)
				continue
			}
		}
		handler := createURLSchemeHandler(w.id, len(state.protocols))
		if handler == 0 {
			return nil, fmt.Errorf("%w: WKURLSchemeHandler", ErrNativeObject)
		}
		state.protocols = append(state.protocols, attributes.CustomProtocols[name])
		registered := sys.ConfigurationSetURLSchemeHandler(config, handler, name)
		sys.Release(handler)
		if !registered {
			return nil, wry.URLSchemeRegisterError{Scheme: name}
		}
	}
	webviewStates[w.id] = state
	w.state = state

	// WebView and manager. The controller and the preferences are asked of the configuration before
	// the web view copies it: WebKit makes them on the first use, and a copy made before that
	// would get others.
	if w.manager = sys.ConfigurationUserContentController(config); w.manager == 0 {
		return nil, fmt.Errorf("%w: WKUserContentController", ErrNativeObject)
	}
	ivars := &WryWebViewIvars{
		IsChild:          c.isChild,
		DragDropHandler:  attributes.DragDropHandler,
		acceptFirstMouse: attributes.AcceptFirstMouse,
		delegates:        delegates,
	}
	if ivars.DragDropHandler == nil {
		ivars.DragDropHandler = func(wry.DragDropEvent) bool { return false }
	}
	if c.webview = allocObject(webviews, ivars, sys.AllocWryWebView); c.webview == 0 {
		return nil, fmt.Errorf("%w: WryWebView", ErrNativeObject)
	}
	defer func() {
		if c.webview != 0 {
			// An error before init. WebKit crashes in the dealloc of a web view that was never initialized, so
			// it is initialized to be released. Upstream panics in these cases.
			sys.Release(c.initWebView(NSRect{}))
		}
	}()
	preferences := sys.ConfigurationPreferences(config)
	defer sys.Release(preferences)
	if preferences == 0 {
		return nil, fmt.Errorf("%w: WKPreferences", ErrNativeObject)
	}

	half.configure(c)

	// NOTE: Private API on macOS — allowsPictureInPictureMediaPlayback is a private KVC key on
	// WKPreferences.
	sys.SetBoolForKey(preferences, "allowsPictureInPictureMediaPlayback", true)

	if attributes.JavaScriptDisabled {
		sys.ConfigurationDisallowContentJavaScript(config)
	}
	// allowsInlineMediaPlayback, which is iOS only and left for slice I4, belongs here.
	if h, ok := half.(interface{ afterJavaScript(*creation) }); ok {
		h.afterJavaScript(c)
	}
	if attributes.Autoplay {
		const WKAudiovisualMediaTypeNone = 0
		sys.ConfigurationSetMediaTypesRequiringUserActionForPlayback(config, WKAudiovisualMediaTypeNone)
	}
	if attributes.Transparent || attributes.BackgroundColor != nil {
		sys.SetBoolForKey(config, "drawsBackground", false)
	}

	if half.hasElementFullscreen(c.osMajor, c.osMinor) {
		// NOTE: Public API alternative for private config fullScreenEnabled (see below)
		// Only available on macOS 12.3+ and iOS 15.4+
		sys.PreferencesSetElementFullscreenEnabled(preferences, true)
	} else {
		// NOTE: Private API — fullScreenEnabled is a private KVC key on WKPreferences.
		// This is the private API alternative to setElementFullscreenEnabled above that also works
		// on older macOS/iOS versions.
		sys.SetBoolForKey(preferences, "fullScreenEnabled", true)
	}

	if w.webview, err = half.newWebView(c); err != nil {
		return nil, err
	}
	webview := w.webview

	// change background throttling policy if attributes.background_throttling is set
	// which works for iOS 17.0+,iPadOS 17.0+,Mac Catalyst 17.0+, macOS 14.0+, visionOS 1.0+
	if policy := attributes.BackgroundThrottling; policy != nil && c.osMajor >= half.firstWithDataStores() {
		var value int32
		switch *policy {
		case wry.BackgroundThrottlingDisabled:
			value = wkInactiveSchedulingPolicyNone
		case wry.BackgroundThrottlingSuspend:
			value = wkInactiveSchedulingPolicySuspend
		case wry.BackgroundThrottlingThrottle:
			value = wkInactiveSchedulingPolicyThrottle
		default:
			return nil, fmt.Errorf("unknown background throttling policy %d", *policy)
		}
		sys.SetIntForKey(preferences, "inactiveSchedulingPolicy", value)
	}

	half.arrange(c, webview, preferences)

	if !attributes.Visible {
		sys.WebViewSetHidden(webview, true)
	}

	// Upstream compiles this in with debug_assertions or the feature devtools.
	if attributes.Devtools {
		// Enables debugging via Safari's Web Inspector, NOT via in-webview devtools.
		if sys.WebViewRespondsToSetInspectable(webview) {
			sys.WebViewSetInspectable(webview, true)
		}
		// NOTE: Private API — developerExtrasEnabled is a private KVC key on WKPreferences.
		// This enables the in-webview devtools
		sys.SetBoolForKey(preferences, "developerExtrasEnabled", true)
	}

	sharesController := retainController(w.manager)
	w.countsController = true

	// Message handler
	if !sharesController && attributes.IPCHandler != nil {
		if w.ipcHandlerDelegate = newWryWebViewDelegate(w.manager, attributes.IPCHandler); w.ipcHandlerDelegate == 0 {
			return nil, fmt.Errorf("%w: WryWebViewDelegate", ErrNativeObject)
		}
	}

	// Document title changed handler
	if attributes.DocumentTitleChangedHandler != nil {
		w.documentTitleChangedObserver = newDocumentTitleChangedObserver(webview, attributes.DocumentTitleChangedHandler)
		if w.documentTitleChangedObserver == 0 {
			return nil, fmt.Errorf("%w: DocumentTitleChangedObserver", ErrNativeObject)
		}
	}

	w.pendingScripts = &PendingScripts{waiting: true}
	hasDownloadHandler := attributes.DownloadStartedHandler != nil
	// Download handler
	if hasDownloadHandler || attributes.DownloadCompletedHandler != nil {
		w.downloadDelegate, err = delegates.NewDownloadDelegate(attributes.DownloadStartedHandler, attributes.DownloadCompletedHandler)
		if err != nil {
			return nil, err
		}
	}

	w.navigationPolicyDelegate, err = delegates.NewNavigationDelegate(NavigationDelegateParams{
		WebView:                             webview,
		PendingScripts:                      w.pendingScripts,
		HasDownloadHandler:                  hasDownloadHandler,
		NavigationHandler:                   attributes.NavigationHandler,
		DownloadDelegate:                    w.downloadDelegate,
		OnPageLoadHandler:                   attributes.OnPageLoadHandler,
		OnWebContentProcessTerminateHandler: platform.OnWebContentProcessTerminateHandler,
	})
	if err != nil {
		return nil, err
	}
	sys.WebViewSetNavigationDelegate(webview, w.navigationPolicyDelegate)

	w.uiDelegate, err = delegates.NewUIDelegate(attributes.NewWindowReqHandler, attributes.PermissionHandler)
	if err != nil {
		return nil, err
	}
	sys.WebViewSetUIDelegate(webview, w.uiDelegate)

	if err := half.prepareWindow(c); err != nil {
		return nil, err
	}

	w.nsView = sys.Retain(c.nsView)

	if w.ipcHandlerDelegate != 0 {
		// Initialize scripts
		w.init(
			`Object.defineProperty(window, 'ipc', { value: Object.freeze({ postMessage: function(s) { window.webkit.messageHandlers.ipc.postMessage(s) } }) });`,
			true,
		)
	}
	if !sharesController {
		for _, script := range attributes.InitializationScripts {
			w.init(script.Script, script.ForMainFrameOnly)
		}
	}

	// Set user agent
	if attributes.UserAgent != nil {
		sys.WebViewSetCustomUserAgent(webview, *attributes.UserAgent)
	}

	// Navigation
	if attributes.URL != nil {
		if err := navigateToURL(webview, *attributes.URL, attributes.Headers); err != nil {
			return nil, err
		}
	} else if attributes.HTML != nil {
		sys.WebViewLoadHTMLString(webview, *attributes.HTML)
	}

	// Allow Link Preview
	sys.WebViewSetAllowsLinkPreview(webview, platform.AllowLinkPreview)

	// Inject the web view into the window as main content
	if err := half.inject(c, w); err != nil {
		return nil, err
	}
	if err := c.open(); err != nil {
		return nil, err
	}
	return w, nil
}

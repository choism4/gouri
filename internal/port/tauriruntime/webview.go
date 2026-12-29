// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/webview.rs.
//
// Changed in form, not in behaviour:
//   - The fields and handlers that upstream has on one system only are here on all of them.
//   - The setters of WebviewAttributes start with With, as the fields have the plain names.
//   - DetachedWebview has no hash: use Label as the key of a map, which is what upstream hashes.
//   - PendingWebview has Take and Close, for the move and the drop.

package tauriruntime

import (
	"runtime"
	"slices"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// goos stands for the cfg attributes, so that a test can check every system.
var goos = runtime.GOOS

// CommittedSender is a native extension of the messages for a webview's IPC
// handler. A request over a custom scheme needs none, see ipc.Documents. Capture the sending frame's committed document URL
// at delivery. A proposed navigation, HTTP header or script is not a source.
type CommittedSender struct {
	Label     string
	URL       string
	MainFrame bool
	// FrameUnknown is explicit. False with MainFrame false is a known
	// subframe. Only WebKitGTK may report an unknown frame.
	FrameUnknown bool
	// TopFrameOnly attests that the invoke-key script was installed only
	// for the top frame. It does not describe user initialization scripts.
	TopFrameOnly bool
	// IsCurrent reports whether this committed document is still current
	// and its key script is installed. It may run on any goroutine.
	// Required for an unknown frame.
	IsCurrent func() bool
}

// The handlers of a webview. Unless it says otherwise they run on the main thread, and what they are
// given is borrowed for the call. None is called after the webview is gone.
type (
	// UriSchemeProtocolHandler answers a request to a custom scheme of the webview with the given
	// label. respond may be called later and from every goroutine, but once. The handler itself may be
	// called from every thread.
	UriSchemeProtocolHandler func(webviewLabel string, request http.Request[[]byte], respond func(http.Response[[]byte]))

	// WebResourceRequestHandler may change the response to a request for an asset of the app. It may
	// be called from every thread.
	WebResourceRequestHandler func(request http.Request[[]byte], response *http.Response[[]byte])

	// NavigationHandler returns false to prevent a navigation.
	NavigationHandler func(url *url.URL) bool

	// NewWindowHandler decides what happens when the page opens a window.
	NewWindowHandler func(url *url.URL, features NewWindowFeatures) NewWindowResponse

	// OnPageLoadHandler is told when a page starts and finishes loading.
	OnPageLoadHandler func(url *url.URL, event PageLoadEvent)

	// DocumentTitleChangedHandler gets the new title of the document.
	DocumentTitleChangedHandler func(title string)

	// DownloadHandler returns false to prevent a requested download; the result does not matter for a
	// finished one. It may be called from every thread.
	DownloadHandler func(event DownloadEvent) bool

	// PermissionRequestHandler decides about a permission. It may be called from every thread.
	PermissionRequestHandler func(kind PermissionKind) PermissionResponse

	// OnWebContentProcessTerminateHandler is told that the web content process is gone (macOS, iOS).
	OnWebContentProcessTerminateHandler func()

	// OnWebviewCreatedHandler is told that the webview was created (Android).
	OnWebviewCreatedHandler func(context CreationContext) error

	// WebviewIpcHandler gets a message that the page posted.
	WebviewIpcHandler func(webview DetachedWebview, request http.Request[string])
)

// InputAccessoryViewBuilder returns the input accessory view of the webview it is given, or nil
// (iOS).
type InputAccessoryViewBuilder = wry.InputAccessoryViewBuilder

// DownloadEvent is a download event.
type DownloadEvent interface{ downloadEvent() }

// DownloadEventRequested says that a download was requested.
type DownloadEventRequested struct {
	// URL is being downloaded.
	URL *url.URL
	// Destination is where the file will be downloaded to. The handler can change what it points to,
	// until it returns.
	Destination *string
}

// SetFileName applies PathBuf::set_file_name to the requested destination.
// Only call it while handling the download request.
func (e DownloadEventRequested) SetFileName(name string) {
	if e.Destination == nil {
		return
	}
	paths := rustpath.Unix
	if goos == "windows" {
		paths = rustpath.Windows
	}
	paths.SetFileName(e.Destination, name)
}

// DownloadEventFinished says that a download finished.
type DownloadEventFinished struct {
	// URL of the original download request.
	URL *url.URL
	// Path the file was downloaded to, if known.
	Path *string
	// Success says whether the download succeeded.
	Success bool
}

func (DownloadEventRequested) downloadEvent() {}
func (DownloadEventFinished) downloadEvent()  {}

// CreationContext is what an OnWebviewCreatedHandler gets (Android). All of it is borrowed for the
// call.
type CreationContext struct {
	// Env is the JNI environment.
	Env any
	// Activity is the activity of the webview.
	Activity any
	// Webview is the Android webview.
	Webview any
}

// PageLoadEvent is the kind of event for the page load handler.
type PageLoadEvent int

const (
	// PageLoadEventStarted says that the page started to load.
	PageLoadEventStarted PageLoadEvent = iota
	// PageLoadEventFinished says that the page finished loading.
	PageLoadEventFinished
)

// NewWindowOpener holds the native objects of the webview that opens a window. They are borrowed for
// the call; what is given on to WebviewAttributes has to be a reference of its own.
type NewWindowOpener = wry.NewWindowOpener

// NewWindowFeatures are the features of a window that is requested to open.
type NewWindowFeatures struct {
	size     *dpi.LogicalSize
	position *dpi.LogicalPosition
	opener   NewWindowOpener
}

// NewNewWindowFeatures is NewWindowFeatures::new. size and position may be nil.
func NewNewWindowFeatures(size *dpi.LogicalSize, position *dpi.LogicalPosition, opener NewWindowOpener) NewWindowFeatures {
	return NewWindowFeatures{clonePtr(size), clonePtr(position), opener}
}

// Size is the size of the content area in logical pixels, nil if it was not specified.
func (f NewWindowFeatures) Size() *dpi.LogicalSize { return clonePtr(f.size) }

// Position is the position relative to the work area in logical pixels, nil if not specified.
func (f NewWindowFeatures) Position() *dpi.LogicalPosition { return clonePtr(f.position) }

// Opener is the webview that opens the window.
func (f NewWindowFeatures) Opener() NewWindowOpener { return f.opener }

// NewWindowResponse is the response to a request for a new window. A nil response is Deny.
type NewWindowResponse interface{ newWindowResponse() }

// NewWindowResponseAllow opens the window with the default behaviour of the platform.
type NewWindowResponseAllow struct{}

// NewWindowResponseCreate shows the page in an existing window of the runtime (desktop only).
type NewWindowResponseCreate struct{ WindowID WindowID }

// NewWindowResponseDeny denies the window.
type NewWindowResponseDeny struct{}

func (NewWindowResponseAllow) newWindowResponse()  {}
func (NewWindowResponseCreate) newWindowResponse() {}
func (NewWindowResponseDeny) newWindowResponse()   {}

// ScrollBarStyle is the scrollbar style to use in the webview. Its zero value is upstream's default.
// The style has to be the same for all webviews with the same data directory.
type ScrollBarStyle int

const (
	// ScrollBarStyleDefault is the scrollbar of the platform or webview.
	ScrollBarStyleDefault ScrollBarStyle = iota
	// ScrollBarStyleFluentOverlay is the Fluent UI style overlay scrollbar (Windows). It requires
	// WebView2 Runtime 125.0.2535.41 or later and does nothing with older ones.
	ScrollBarStyleFluentOverlay
)

// PendingWebview is a webview that has yet to be built. Make it with NewPendingWebview.
//
// It owns the attributes until a runtime takes them. Whoever does not give it to a runtime calls
// Close. A nil handler is none.
type PendingWebview struct {
	// Label is the label that the webview will be named.
	Label string
	// WebviewAttributes are what the webview will be created with.
	WebviewAttributes WebviewAttributes
	// UriSchemeProtocols are the custom protocols, by scheme.
	UriSchemeProtocols map[string]UriSchemeProtocolHandler
	// IpcHandler gets the messages of the page.
	IpcHandler WebviewIpcHandler
	// NavigationHandler decides about navigations.
	NavigationHandler NavigationHandler
	// NewWindowHandler decides about new windows.
	NewWindowHandler NewWindowHandler
	// DocumentTitleChangedHandler gets the titles.
	DocumentTitleChangedHandler DocumentTitleChangedHandler
	// URL is the resolved URL to load on the webview.
	URL string
	// OnWebviewCreated is told that the webview was created (Android).
	OnWebviewCreated OnWebviewCreatedHandler
	// WebResourceRequestHandler may change responses.
	WebResourceRequestHandler WebResourceRequestHandler
	// OnPageLoadHandler is told about page loads.
	OnPageLoadHandler OnPageLoadHandler
	// DownloadHandler decides about downloads.
	DownloadHandler DownloadHandler
	// PermissionRequestHandler decides about permissions.
	PermissionRequestHandler PermissionRequestHandler
	// OnWebContentProcessTerminateHandler is told about the end of the process (macOS and iOS).
	OnWebContentProcessTerminateHandler OnWebContentProcessTerminateHandler
	// Extension is not part of tauri-runtime.
	Extension wry.Extension

	used atomic.Bool
}

// NewPendingWebview creates a PendingWebview with a label from the given attributes. It takes the
// attributes, also when it fails.
func NewPendingWebview(webviewAttributes WebviewAttributes, label string) (*PendingWebview, error) {
	if !IsLabelValid(label) {
		webviewAttributes.Close()
		return nil, InvalidWindowLabelError{}
	}
	return &PendingWebview{
		Label:              label,
		WebviewAttributes:  webviewAttributes,
		UriSchemeProtocols: map[string]UriSchemeProtocolHandler{},
		URL:                "tauri://localhost",
	}, nil
}

// RegisterUriSchemeProtocol sets the handler of a scheme. The last one for a scheme counts.
func (p *PendingWebview) RegisterUriSchemeProtocol(uriScheme string, protocolHandler UriSchemeProtocolHandler) {
	if p.UriSchemeProtocols == nil {
		p.UriSchemeProtocols = map[string]UriSchemeProtocolHandler{}
	}
	p.UriSchemeProtocols[uriScheme] = protocolHandler
}

// WithOnWebviewCreated is on_webview_created (Android).
func (p *PendingWebview) WithOnWebviewCreated(f OnWebviewCreatedHandler) *PendingWebview {
	p.OnWebviewCreated = f
	return p
}

// Take moves the content out, so that p owns nothing any more. A runtime calls it first when it is
// given a pending webview, and from then on closes what it does not use. It works once.
func (p *PendingWebview) Take() (*PendingWebview, error) {
	if p == nil {
		return nil, InvalidArgumentError{"the pending webview is nil"}
	}
	if p.used.Swap(true) {
		return nil, AlreadyUsedError{"pending webview"}
	}
	out := &PendingWebview{
		Label:                               p.Label,
		WebviewAttributes:                   p.WebviewAttributes,
		UriSchemeProtocols:                  p.UriSchemeProtocols,
		IpcHandler:                          p.IpcHandler,
		NavigationHandler:                   p.NavigationHandler,
		NewWindowHandler:                    p.NewWindowHandler,
		DocumentTitleChangedHandler:         p.DocumentTitleChangedHandler,
		Extension:                           p.Extension,
		URL:                                 p.URL,
		OnWebviewCreated:                    p.OnWebviewCreated,
		WebResourceRequestHandler:           p.WebResourceRequestHandler,
		OnPageLoadHandler:                   p.OnPageLoadHandler,
		DownloadHandler:                     p.DownloadHandler,
		PermissionRequestHandler:            p.PermissionRequestHandler,
		OnWebContentProcessTerminateHandler: p.OnWebContentProcessTerminateHandler,
	}
	p.WebviewAttributes, p.UriSchemeProtocols = WebviewAttributes{}, nil
	return out, nil
}

// Close is the drop. It does nothing if the content was taken, or after another Close.
func (p *PendingWebview) Close() {
	if p == nil || p.used.Swap(true) {
		return
	}
	p.WebviewAttributes.Close()
	p.WebviewAttributes, p.UriSchemeProtocols = WebviewAttributes{}, nil
}

// DetachedWebview is a webview that is not yet managed by Tauri. It is a value that owns nothing.
type DetachedWebview struct {
	// Label is the name of the webview.
	Label string
	// Dispatcher is the handle to the webview.
	Dispatcher WebviewDispatch
}

// Clone copies the value.
func (w DetachedWebview) Clone() DetachedWebview { return w }

// Equal compares the labels only.
func (w DetachedWebview) Equal(other DetachedWebview) bool { return w.Label == other.Label }

// WebviewAttributes are the attributes used to create a webview. Make them with
// NewWebviewAttributes: the zero value does not have the defaults of upstream.
//
// The setters return a changed copy and leave the receiver alone. Copies share the native
// references, and closing any of them releases these for all, once.
type WebviewAttributes struct {
	URL                       tauriutils.WebviewUrl
	UserAgent                 *string
	InitializationScripts     []InitializationScript
	DataDirectory             *string
	DragDropHandlerEnabled    bool
	Clipboard                 bool
	AcceptFirstMouse          bool
	AdditionalBrowserArgs     *string
	WindowEffects             *tauriutils.WindowEffectsConfig
	Incognito                 bool
	Transparent               bool
	Focus                     bool
	Bounds                    *Rect
	AutoResize                bool
	ProxyURL                  *url.URL
	ZoomHotkeysEnabled        bool
	BrowserExtensionsEnabled  bool
	BrowserAcceleratorKeys    bool
	ExtensionsPath            *string
	DataStoreIdentifier       *[16]byte
	ProfileIdentifier         *[16]byte
	UseHTTPSScheme            bool
	Devtools                  *bool
	BackgroundColor           *tauriutils.Color
	TrafficLightPosition      dpi.Position // nil for none
	BackgroundThrottling      *tauriutils.BackgroundThrottlingPolicy
	JavaScriptDisabled        bool
	AllowLinkPreview          bool
	ScrollBarStyle            ScrollBarStyle
	GeneralAutofillEnabled    bool
	InputAccessoryViewBuilder InputAccessoryViewBuilder // iOS
	// LimitNavigationsToAppBoundDomains is for iOS.
	LimitNavigationsToAppBoundDomains bool

	// Environment is the ICoreWebView2Environment to share (Windows), as wry/webview2 takes it.
	Environment NativeRef
	// RelatedView is the webkit2gtk::WebView to be related to (Linux and the BSDs).
	RelatedView NativeRef
	// WebviewConfiguration is the WKWebViewConfiguration to use (macOS), as wry/wkwebview takes it.
	WebviewConfiguration NativeRef
}

// WebviewAttributesFromConfig is From<&WindowConfig>. The proxy URL is a string in the Go config, so
// it can fail with InvalidProxyURLError; one that was read from a file has been checked.
func WebviewAttributesFromConfig(config *tauriutils.WindowConfig) (WebviewAttributes, error) {
	if config == nil {
		return WebviewAttributes{}, InvalidArgumentError{"the window config is nil"}
	}
	style := ScrollBarStyleDefault
	if goos == "windows" && config.ScrollBarStyle == tauriutils.ScrollBarStyleFluentOverlay {
		style = ScrollBarStyleFluentOverlay
	}
	builder := NewWebviewAttributes(config.URL).
		WithIncognito(config.Incognito).
		WithFocused(config.Focus).
		WithZoomHotkeysEnabled(config.ZoomHotkeysEnabled).
		WithUseHTTPSScheme(config.UseHTTPSScheme).
		WithBrowserExtensionsEnabled(config.BrowserExtensionsEnabled).
		WithBrowserAcceleratorKeys(config.BrowserAcceleratorKeys).
		WithBackgroundThrottling(config.BackgroundThrottling).
		WithDevtools(config.Devtools).
		WithTransparent(config.Transparent).
		WithScrollBarStyle(style).
		WithLimitNavigationsToAppBoundDomains(config.LimitNavigationsToAppBoundDomain).
		WithGeneralAutofillEnabled(config.GeneralAutofillEnabled)

	if p := config.TrafficLightPosition; goos == "darwin" && p != nil {
		builder = builder.WithTrafficLightPosition(dpi.LogicalPosition{X: p.X, Y: p.Y})
	}
	builder = builder.WithAcceptFirstMouse(config.AcceptFirstMouse)
	if !config.DragDropEnabled {
		builder = builder.DisableDragDropHandler()
	}
	if config.UserAgent != nil {
		builder = builder.WithUserAgent(*config.UserAgent)
	}
	if config.AdditionalBrowserArgs != nil {
		builder = builder.WithAdditionalBrowserArgs(*config.AdditionalBrowserArgs)
	}
	if config.WindowEffects != nil {
		builder = builder.WithWindowEffects(*config.WindowEffects)
	}
	if config.ProxyURL != nil {
		proxy, err := url.Parse(*config.ProxyURL)
		if err != nil {
			return WebviewAttributes{}, InvalidProxyURLError{}
		}
		builder = builder.WithProxyURL(proxy)
	}
	if config.BackgroundColor != nil {
		builder = builder.WithBackgroundColor(*config.BackgroundColor)
	}
	builder.DataStoreIdentifier = clonePtr(config.DataStoreIdentifier)
	builder.ProfileIdentifier = clonePtr(config.ProfileIdentifier)
	builder.JavaScriptDisabled = config.JavaScriptDisabled
	builder.AllowLinkPreview = config.AllowLinkPreview
	if goos == "ios" && config.DisableInputAccessoryView {
		builder.InputAccessoryViewBuilder = func(any) any { return nil }
	}
	return builder, nil
}

// NewWebviewAttributes initializes the default attributes for a webview.
func NewWebviewAttributes(url tauriutils.WebviewUrl) WebviewAttributes {
	return WebviewAttributes{
		URL:                    url,
		DragDropHandlerEnabled: true,
		Focus:                  true,
		AllowLinkPreview:       true,
		BrowserAcceleratorKeys: true,
		GeneralAutofillEnabled: true,
	}
}

// Close releases the native references of attributes that no webview was made of. A PendingWebview
// does it for those it was given.
func (a WebviewAttributes) Close() {
	a.Environment.Release()
	a.RelatedView.Release()
	a.WebviewConfiguration.Release()
}

// WithUserAgent sets the user agent.
func (a WebviewAttributes) WithUserAgent(userAgent string) WebviewAttributes {
	a.UserAgent = &userAgent
	return a
}

// WithInitializationScript adds an init script for the main frame only. It runs when the page is
// created, before the scripts of the page.
func (a WebviewAttributes) WithInitializationScript(script string) WebviewAttributes {
	return a.withScript(InitializationScript{Script: script, ForMainFrameOnly: true})
}

// WithInitializationScriptOnAllFrames adds an init script for the main frame and all subframes. On
// Windows scripts are always added to subframes.
func (a WebviewAttributes) WithInitializationScriptOnAllFrames(script string) WebviewAttributes {
	return a.withScript(InitializationScript{Script: script, ForMainFrameOnly: false})
}

func (a WebviewAttributes) withScript(script InitializationScript) WebviewAttributes {
	a.InitializationScripts = append(slices.Clip(a.InitializationScripts), script)
	return a
}

// WithDataDirectory sets the data directory for the webview.
func (a WebviewAttributes) WithDataDirectory(dataDirectory string) WebviewAttributes {
	a.DataDirectory = &dataDirectory
	return a
}

// DisableDragDropHandler disables the drag and drop handler. This is required to use HTML5 drag and
// drop APIs on the frontend on Windows.
func (a WebviewAttributes) DisableDragDropHandler() WebviewAttributes {
	a.DragDropHandlerEnabled = false
	return a
}

// EnableClipboardAccess enables clipboard access for the page rendered on Linux and Windows. macOS
// doesn't provide such a method and is always enabled by default.
func (a WebviewAttributes) EnableClipboardAccess() WebviewAttributes {
	a.Clipboard = true
	return a
}

// WithAcceptFirstMouse sets whether clicking an inactive window also clicks through to the webview.
func (a WebviewAttributes) WithAcceptFirstMouse(accept bool) WebviewAttributes {
	a.AcceptFirstMouse = accept
	return a
}

// WithAdditionalBrowserArgs sets additional browser arguments (Windows).
func (a WebviewAttributes) WithAdditionalBrowserArgs(additionalArgs string) WebviewAttributes {
	a.AdditionalBrowserArgs = &additionalArgs
	return a
}

// WithWindowEffects sets window effects.
func (a WebviewAttributes) WithWindowEffects(effects tauriutils.WindowEffectsConfig) WebviewAttributes {
	effects.Effects = slices.Clone(effects.Effects)
	effects.State, effects.Radius, effects.Color = clonePtr(effects.State), clonePtr(effects.Radius), clonePtr(effects.Color)
	a.WindowEffects = &effects
	return a
}

// WithIncognito enables or disables incognito mode for the webview.
func (a WebviewAttributes) WithIncognito(incognito bool) WebviewAttributes {
	a.Incognito = incognito
	return a
}

// WithTransparent enables or disables transparency for the webview.
func (a WebviewAttributes) WithTransparent(transparent bool) WebviewAttributes {
	a.Transparent = transparent
	return a
}

// WithFocused says whether the webview should be focused or not.
func (a WebviewAttributes) WithFocused(focus bool) WebviewAttributes {
	a.Focus = focus
	return a
}

// WithAutoResize sets the webview to automatically grow and shrink its size and position when the
// parent window resizes.
func (a WebviewAttributes) WithAutoResize() WebviewAttributes {
	a.AutoResize = true
	return a
}

// WithProxyURL sets a proxy for the webview. Only http and socks5 are supported.
func (a WebviewAttributes) WithProxyURL(url *url.URL) WebviewAttributes {
	a.ProxyURL = url
	return a
}

// WithZoomHotkeysEnabled sets whether page zooming by hotkeys is enabled.
func (a WebviewAttributes) WithZoomHotkeysEnabled(enabled bool) WebviewAttributes {
	a.ZoomHotkeysEnabled = enabled
	return a
}

// WithBrowserAcceleratorKeys controls WebView2 browser shortcuts.
func (a WebviewAttributes) WithBrowserAcceleratorKeys(enabled bool) WebviewAttributes {
	a.BrowserAcceleratorKeys = enabled
	return a
}

// WithBrowserExtensionsEnabled sets whether browser extensions can be installed for the webview
// process (Windows).
func (a WebviewAttributes) WithBrowserExtensionsEnabled(enabled bool) WebviewAttributes {
	a.BrowserExtensionsEnabled = enabled
	return a
}

// WithUseHTTPSScheme sets whether the custom protocols should use https://<scheme>.localhost instead
// of the default http://<scheme>.localhost on Windows and Android.
func (a WebviewAttributes) WithUseHTTPSScheme(enabled bool) WebviewAttributes {
	a.UseHTTPSScheme = enabled
	return a
}

// WithDevtools sets whether web inspector, which is usually called browser devtools, is enabled or
// not, nil for the default.
func (a WebviewAttributes) WithDevtools(enabled *bool) WebviewAttributes {
	a.Devtools = clonePtr(enabled)
	return a
}

// WithBackgroundColor sets the window and webview background color.
func (a WebviewAttributes) WithBackgroundColor(color tauriutils.Color) WebviewAttributes {
	a.BackgroundColor = &color
	return a
}

// WithTrafficLightPosition changes the position of the window controls (macOS). It requires the
// title bar style Overlay and decorations.
func (a WebviewAttributes) WithTrafficLightPosition(position dpi.Position) WebviewAttributes {
	a.TrafficLightPosition = position
	return a
}

// WithAllowLinkPreview sets whether to show a link preview when long pressing on links (macOS, iOS).
func (a WebviewAttributes) WithAllowLinkPreview(allowLinkPreview bool) WebviewAttributes {
	a.AllowLinkPreview = allowLinkPreview
	return a
}

// WithLimitNavigationsToAppBoundDomains limits navigations to app-bound domains. It does something on
// iOS only.
func (a WebviewAttributes) WithLimitNavigationsToAppBoundDomains(limitNavigations bool) WebviewAttributes {
	if goos == "ios" {
		a.LimitNavigationsToAppBoundDomains = limitNavigations
	}
	return a
}

// WithBackgroundThrottling changes the default background throttling behavior, nil for the default.
func (a WebviewAttributes) WithBackgroundThrottling(policy *tauriutils.BackgroundThrottlingPolicy) WebviewAttributes {
	a.BackgroundThrottling = clonePtr(policy)
	return a
}

// WithScrollBarStyle specifies the native scrollbar style to use with the webview.
func (a WebviewAttributes) WithScrollBarStyle(style ScrollBarStyle) WebviewAttributes {
	a.ScrollBarStyle = style
	return a
}

// WithGeneralAutofillEnabled controls the general autofill of WebView2 (Windows).
func (a WebviewAttributes) WithGeneralAutofillEnabled(enabled bool) WebviewAttributes {
	a.GeneralAutofillEnabled = enabled
	return a
}

// InitializationScript is a script that runs before those of the page.
type InitializationScript struct {
	// Script is the script to run.
	Script string
	// ForMainFrameOnly says whether the script should be injected to the main frame only.
	ForMainFrameOnly bool
	// InvokeKeyScript identifies the transport script whose installation
	// in the top frame is required when the native frame is unknown.
	InvokeKeyScript bool
	// GlobalDeclarations reserves window properties before WebKit installs
	// window.ipc. The app's code and the invoke key always come later.
	GlobalDeclarations bool
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

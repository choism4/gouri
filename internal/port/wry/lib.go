// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/lib.rs (shared types, attributes, builder,
// drag-and-drop events, and backend interfaces).
//
// HTTP and cookie types are split into lib_http.go.
// Platform backends (webview2, wkwebview, webkitgtk, android) are not
// implemented here. Where lib.rs forwards to InnerWebView or platform
// extension traits, this file declares interfaces without implementing them;
// *WebView does not implement the extension interfaces.
//
// Re-exported PrintMargin / PrintOptions (from src/wkwebview/mod.rs) and
// ScrollBarStyle (from src/webview2/mod.rs) are declared here so callers and
// PlatformSpecificWebViewAttributes do not need platform-tagged imports.
//
// Native lifetime contract (following port/ARCHITECTURE.md):
//   - No Go finalizers are used for native handles. Callers invoke
//     WebView.Close() (which calls InnerWebView.Close()) on the owning thread
//     exactly once.
//   - Native objects stored in PlatformSpecificWebViewAttributes
//     (WebViewConfiguration, Environment, RelatedView), NewWindowOpener, and
//     NewWindowResponseCreate are currently typed as any because this package
//     carries no platform tags. The backends take an Owned of their package. A
//     builder owns the reference it is given, as a moved Rust value: another call
//     releases the one before, Build hands it to the backend, which uses it up
//     also with an error, and Close releases that of a builder nobody builds.
//   - Getters returning native handles (Controller, Environment, RawWebView,
//     Manager, NSWindow) must return owned retained references per
//     ARCHITECTURE.md (Retain / AddRef before returning). Android's Handle is an
//     activity ID wrapper (lib.rs:2589-2593), not a retained native handle.
//   - Callback arguments passed to OnWebViewCreated and
//     InputAccessoryViewBuilder are borrowed for the duration of the call;
//     retaining them past return requires explicit native retain.

package wry

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"sync"

	"github.com/choism4/gouri/internal/port/tao"
)

var (
	// errNoWebViewBackend is returned when Build, BuildAsChild, BuildGTK,
	// NewGTK, or WebViewVersion is called with no compatible WebViewBackend.
	errNoWebViewBackend = errors.New("no webview backend registered")
	// errBuilderConsumed is returned when Build, BuildAsChild, or BuildGTK is
	// called more than once on the same WebViewBuilder.
	errBuilderConsumed = errors.New("webview builder already consumed")
)

// checkContextProtocol reports whether the target OS checks
// WebContext.IsCustomProtocolRegistered inside WebViewBuilder's custom
// protocol registration methods. Upstream checks this under
// #[cfg(any(target_os = "linux", target_os = "dragonfly", target_os = "freebsd", target_os = "netbsd", target_os = "openbsd"))].
// It is a variable so unit tests can exercise both branches on any OS.
var checkContextProtocol = isUnixDesktop

func isUnixDesktop() bool {
	switch runtime.GOOS {
	case "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
		return true
	default:
		return false
	}
}

// LogicalSize is dpi::LogicalSize<f64>.
// TEMPORARY shim: will be replaced by internal/port/dpi once slice 3 lands.
type LogicalSize struct {
	Width  float64
	Height float64
}

// PhysicalSize is dpi::PhysicalSize<u32>.
// TEMPORARY shim: will be replaced by internal/port/dpi once slice 3 lands.
type PhysicalSize tao.PhysicalSize

// Size is the dpi::Size enum: either PhysicalSize or LogicalSize.
// TEMPORARY shim: will be replaced by internal/port/dpi once slice 3 lands.
type Size interface {
	// ToPhysical is Size::to_physical::<u32>. The error is for an invalid scale
	// factor, for which upstream panics.
	ToPhysical(scaleFactor float64) (tao.PhysicalSize, error)
}

// ToPhysical returns s unchanged as tao.PhysicalSize.
func (s PhysicalSize) ToPhysical(float64) (tao.PhysicalSize, error) {
	return tao.PhysicalSize(s), nil
}

// ToPhysical scales s and rounds half away from zero, as Pixel::from_f64 does.
func (s LogicalSize) ToPhysical(scaleFactor float64) (tao.PhysicalSize, error) {
	if !tao.ValidateScaleFactor(scaleFactor) {
		return tao.PhysicalSize{}, fmt.Errorf("invalid scale factor %v", scaleFactor)
	}
	return tao.PhysicalSize{
		Width:  pixelU32(s.Width * scaleFactor),
		Height: pixelU32(s.Height * scaleFactor),
	}, nil
}

// pixelU32 is `round(f) as u32`. Rust float casts saturate and turn NaN into 0,
// while an out-of-range Go conversion is implementation-defined.
func pixelU32(f float64) uint32 {
	f = math.Round(f)
	switch {
	case math.IsNaN(f), f <= 0:
		return 0
	case f >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(f)
}

// HasWindowHandle corresponds to raw_window_handle::HasWindowHandle.
// Platform adapters bridge this to NativeHandle.
type HasWindowHandle interface {
	WindowHandle() (any, error)
}

// InputAccessoryViewBuilder is the iOS-only builder function for overriding
// the keyboard accessory view. Upstream receives &UIView (borrowed for the
// call) and returns Option<Retained<UIView>> (owned by the caller if non-nil).
type InputAccessoryViewBuilder func(view any) any

// PrintMargin is wkwebview::PrintMargin (re-exported by wry on macOS/iOS).
type PrintMargin struct {
	Top    float32
	Right  float32
	Bottom float32
	Left   float32
}

// PrintOptions is wkwebview::PrintOptions (re-exported by wry on macOS/iOS).
type PrintOptions struct {
	Margins PrintMargin
}

// ScrollBarStyle is webview2::ScrollBarStyle (re-exported by wry on Windows).
type ScrollBarStyle int

// ScrollBarStyle values in upstream order.
const (
	// ScrollBarStyleDefault is the browser default scrollbar style (#[default]).
	ScrollBarStyleDefault ScrollBarStyle = iota
	// ScrollBarStyleFluentOverlay is Fluent UI style overlay scrollbars.
	ScrollBarStyleFluentOverlay
)

// DefaultScrollBarStyle returns ScrollBarStyle::default().
func DefaultScrollBarStyle() ScrollBarStyle {
	return ScrollBarStyleDefault
}

// Rect is a rectangular region.
type Rect struct {
	// Position is the rect position.
	Position tao.Position
	// Size is the rect size.
	Size Size
}

// DefaultRect returns Rect::default(): LogicalPosition(0, 0) and LogicalSize(0, 0).
// Note that DefaultWebViewAttributes sets Bounds to LogicalSize(200, 200), not DefaultRect().
func DefaultRect() Rect {
	return Rect{
		Position: tao.LogicalPosition{X: 0, Y: 0},
		Size:     LogicalSize{Width: 0, Height: 0},
	}
}

// RequestAsyncResponder resolves a custom protocol Request asynchronously.
//
// See WebViewBuilder.WithAsynchronousCustomProtocol.
// Upstream enforces single-call semantics through FnOnce; here sync.Once
// guarantees the underlying callback runs at most once per pointer. Do not copy
// a RequestAsyncResponder by value (that would duplicate the sync.Once guard).
// Callers transfer ownership of response headers, extensions, and body bytes to
// Respond and must not mutate them after calling Respond.
type RequestAsyncResponder struct {
	once      sync.Once
	responder func(Response[[]byte])
}

// NewRequestAsyncResponder constructs a RequestAsyncResponder wrapping fn.
func NewRequestAsyncResponder(fn func(Response[[]byte])) *RequestAsyncResponder {
	return &RequestAsyncResponder{responder: fn}
}

// Respond resolves the request with all parts of response (Status, Version,
// Headers, Extensions, Body). Calling Respond more than once (or on a nil
// receiver) is a no-op.
func (r *RequestAsyncResponder) Respond(response Response[[]byte]) {
	if r == nil {
		return
	}
	var fn func(Response[[]byte])
	r.once.Do(func() {
		fn = r.responder
		r.responder = nil
	})
	if fn != nil {
		fn(response)
	}
}

// NewWindowResponse is the sealed interface for wry::NewWindowResponse.
//
// See WebViewBuilder.WithNewWindowReqHandler.
type NewWindowResponse interface {
	newWindowResponse()
}

// NewWindowResponseAllow allows the window to be opened with the default implementation.
type NewWindowResponseAllow struct{}

func (NewWindowResponseAllow) newWindowResponse() {}

// NewWindowResponseCreate allows the window to be opened with the given
// platform webview instance (webkit2gtk::WebView on Linux, ICoreWebView2 on
// Windows, Retained<WKWebView> on macOS). Transfers an owned reference to the
// backend when concrete platform types are bound.
// Upstream cfg: not(any(target_os = "android", target_os = "ios")).
type NewWindowResponseCreate struct {
	WebView any
}

func (NewWindowResponseCreate) newWindowResponse() {}

// NewWindowResponseDeny denies the window from being opened.
type NewWindowResponseDeny struct{}

func (NewWindowResponseDeny) newWindowResponse() {}

// NewWindowOpener holds information about the webview that initiated a new
// window request. Native fields are borrowed for the callback unless explicitly
// retained by the callee per port/ARCHITECTURE.md.
type NewWindowOpener struct {
	// WebView is the instance of the webview that initiated the new window request.
	// Linux: webkit2gtk::WebView; Windows: ICoreWebView2; macOS: Retained<WKWebView>.
	WebView any
	// Environment is the WebView2 environment of the opener (Windows only).
	Environment any
	// TargetConfiguration is the WKWebViewConfiguration for the target webview (macOS only).
	TargetConfiguration any
}

// NewWindowFeatures describes window features of a window requested to open.
// Upstream marks NewWindowFeatures as #[non_exhaustive].
type NewWindowFeatures struct {
	// Size specifies the size of the content area in logical coordinates.
	Size *LogicalSize
	// Position specifies the position relative to the work area in logical coordinates.
	Position *tao.LogicalPosition
	// Opener contains data about the webview opener.
	Opener NewWindowOpener
}

// WebViewID is an id for a webview (upstream: pub type WebViewId<'a> = &'a str).
type WebViewID = string

// CustomProtocolHandler handles an asynchronous custom protocol request.
type CustomProtocolHandler func(id WebViewID, request Request[[]byte], responder *RequestAsyncResponder)

// SyncCustomProtocolHandler handles a synchronous custom protocol request.
type SyncCustomProtocolHandler func(id WebViewID, request Request[[]byte]) Response[[]byte]

// WebViewAttributes holds the cross-platform configuration for a WebView.
// Upstream keeps this struct pub(crate); it is exported here so platform
// subpackages and tests can inspect it directly.
type WebViewAttributes struct {
	ID                           *WebViewID
	Context                      *WebContext
	UserAgent                    *string
	Visible                      bool
	Transparent                  bool
	BackgroundColor              *RGBA
	URL                          *string
	Headers                      *HeaderMap
	ZoomHotkeysEnabled           bool
	HTML                         *string
	InitializationScripts        []InitializationScript
	CustomProtocols              map[string]CustomProtocolHandler
	IPCHandler                   func(Request[string])
	DragDropHandler              func(DragDropEvent) bool
	NavigationHandler            func(string) bool
	DownloadStartedHandler       func(url string, path *string) bool
	DownloadCompletedHandler     func(url string, path *string, success bool)
	NewWindowReqHandler          func(url string, features NewWindowFeatures) NewWindowResponse
	Clipboard                    bool
	Devtools                     bool
	AcceptFirstMouse             bool
	BackForwardNavigationGesture bool
	DocumentTitleChangedHandler  func(string)
	Incognito                    bool
	Autoplay                     bool
	OnPageLoadHandler            func(PageLoadEvent, string)
	ProxyConfig                  ProxyConfig
	Focused                      bool
	Bounds                       *Rect
	BackgroundThrottling         *BackgroundThrottlingPolicy
	JavaScriptDisabled           bool
	PermissionHandler            func(PermissionKind) PermissionResponse
	GeneralAutofillEnabled       bool
	Extension                    Extension // not part of wry
}

// NewWebViewAttributes returns WebViewAttributes::default() using
// devtoolsDefault for the devtools field (upstream uses cfg!(debug_assertions):
// true in debug builds, false in release builds).
func NewWebViewAttributes(devtoolsDefault bool) WebViewAttributes {
	return WebViewAttributes{
		ID:                           nil,
		Context:                      nil,
		UserAgent:                    nil,
		Visible:                      true,
		Transparent:                  false,
		BackgroundColor:              nil,
		URL:                          nil,
		Headers:                      nil,
		HTML:                         nil,
		InitializationScripts:        nil,
		CustomProtocols:              make(map[string]CustomProtocolHandler),
		IPCHandler:                   nil,
		DragDropHandler:              nil,
		NavigationHandler:            nil,
		DownloadStartedHandler:       func(string, *string) bool { return true },
		DownloadCompletedHandler:     nil,
		NewWindowReqHandler:          nil,
		Clipboard:                    false,
		Devtools:                     devtoolsDefault,
		ZoomHotkeysEnabled:           false,
		AcceptFirstMouse:             false,
		BackForwardNavigationGesture: false,
		DocumentTitleChangedHandler:  nil,
		Incognito:                    false,
		Autoplay:                     true,
		OnPageLoadHandler:            nil,
		ProxyConfig:                  nil,
		Focused:                      true,
		Bounds: &Rect{
			Position: tao.LogicalPosition{X: 0, Y: 0},
			Size:     LogicalSize{Width: 200, Height: 200},
		},
		BackgroundThrottling:   nil,
		JavaScriptDisabled:     false,
		PermissionHandler:      nil,
		GeneralAutofillEnabled: true,
	}
}

// DefaultWebViewAttributes returns release-mode WebViewAttributes::default()
// (Devtools: false). Call NewWebViewAttributes(true) for debug-mode defaults.
func DefaultWebViewAttributes() WebViewAttributes {
	return NewWebViewAttributes(false)
}

func (a *WebViewAttributes) clone() WebViewAttributes {
	cp := *a
	cp.ID = cloneStringPtr(a.ID)
	// Context intentionally preserves pointer identity (shared WebContext).
	cp.Context = a.Context
	cp.UserAgent = cloneStringPtr(a.UserAgent)
	cp.BackgroundColor = cloneRGBAPtr(a.BackgroundColor)
	cp.URL = cloneStringPtr(a.URL)
	cp.Headers = a.Headers.Clone()
	cp.HTML = cloneStringPtr(a.HTML)
	if a.InitializationScripts != nil {
		cp.InitializationScripts = make([]InitializationScript, len(a.InitializationScripts))
		copy(cp.InitializationScripts, a.InitializationScripts)
	}
	if a.CustomProtocols != nil {
		cp.CustomProtocols = make(map[string]CustomProtocolHandler, len(a.CustomProtocols))
		for k, v := range a.CustomProtocols {
			cp.CustomProtocols[k] = v
		}
	}
	cp.Bounds = cloneRectPtr(a.Bounds)
	cp.BackgroundThrottling = cloneThrottlingPtr(a.BackgroundThrottling)
	cp.ProxyConfig = cloneProxyConfig(a.ProxyConfig)
	return cp
}

// PlatformSpecificWebViewAttributes combines the platform-specific builder
// fields from upstream's cfg-gated PlatformSpecificWebViewAttributes structs.
//
// WebViewConfiguration, Environment and RelatedView each hold one owned native
// reference, an Owned of the backend. A copy of this struct is not a second one.
type PlatformSpecificWebViewAttributes struct {
	// Darwin (macOS / iOS)
	DataStoreIdentifier                 *[16]byte
	TrafficLightInset                   tao.Position
	AllowLinkPreview                    bool
	OnWebContentProcessTerminateHandler func()
	// iOS
	InputAccessoryViewBuilder         InputAccessoryViewBuilder
	LimitNavigationsToAppBoundDomains bool
	// macOS
	WebViewConfiguration any

	// Windows
	AdditionalBrowserArgs    *string
	BrowserAcceleratorKeys   bool
	Theme                    *Theme
	UseHTTPS                 bool // Windows: use_https, Android: https_scheme
	ScrollBarStyle           ScrollBarStyle
	BrowserExtensionsEnabled bool
	ExtensionPath            *string // Windows & Unix
	DefaultContextMenus      bool
	Environment              any
	ProfileName              *string

	// Android
	OnWebViewCreated  func(any) error
	AssetLoaderDomain *string
	// Additional exact HTTP(S) origins allowed to send Android IPC. No command permissions.
	IPCOrigins []string

	// Unix (Linux / BSD)
	RelatedView any
}

// DefaultPlatformSpecificWebViewAttributes returns the default
// PlatformSpecificWebViewAttributes matching all upstream platform defaults.
func DefaultPlatformSpecificWebViewAttributes() PlatformSpecificWebViewAttributes {
	return PlatformSpecificWebViewAttributes{
		// Darwin default: platform default for allow_link_preview is true.
		AllowLinkPreview: true,
		// Windows defaults: WebView2 enables accelerator keys and context menus by default.
		BrowserAcceleratorKeys: true,
		DefaultContextMenus:    true,
		UseHTTPS:               false,
		ScrollBarStyle:         ScrollBarStyleDefault,
	}
}

func (p *PlatformSpecificWebViewAttributes) clone() PlatformSpecificWebViewAttributes {
	cp := *p
	if p.DataStoreIdentifier != nil {
		id := *p.DataStoreIdentifier
		cp.DataStoreIdentifier = &id
	}
	cp.AdditionalBrowserArgs = cloneStringPtr(p.AdditionalBrowserArgs)
	if p.Theme != nil {
		t := *p.Theme
		cp.Theme = &t
	}
	cp.ExtensionPath = cloneStringPtr(p.ExtensionPath)
	cp.ProfileName = cloneStringPtr(p.ProfileName)
	cp.IPCOrigins = append([]string(nil), p.IPCOrigins...)
	cp.AssetLoaderDomain = cloneStringPtr(p.AssetLoaderDomain)
	cp.TrafficLightInset = clonePosition(p.TrafficLightInset)
	return cp
}

func cloneProxyConfig(cfg ProxyConfig) ProxyConfig {
	switch v := cfg.(type) {
	case ProxyConfigHTTP:
		return v
	case *ProxyConfigHTTP:
		if v == nil {
			return nil
		}
		return *v
	case ProxyConfigSocks5:
		return v
	case *ProxyConfigSocks5:
		if v == nil {
			return nil
		}
		return *v
	default:
		return cfg
	}
}

func clonePosition(pos tao.Position) tao.Position {
	switch v := pos.(type) {
	case tao.LogicalPosition:
		return v
	case *tao.LogicalPosition:
		if v == nil {
			return nil
		}
		return *v
	case tao.PhysicalPosition:
		return v
	case *tao.PhysicalPosition:
		if v == nil {
			return nil
		}
		return *v
	default:
		return pos
	}
}

func cloneSize(size Size) Size {
	switch v := size.(type) {
	case LogicalSize:
		return v
	case *LogicalSize:
		if v == nil {
			return nil
		}
		return *v
	case PhysicalSize:
		return v
	case *PhysicalSize:
		if v == nil {
			return nil
		}
		return *v
	default:
		return size
	}
}

func cloneRect(r Rect) Rect {
	return Rect{
		Position: clonePosition(r.Position),
		Size:     cloneSize(r.Size),
	}
}

func cloneRGBAPtr(c *RGBA) *RGBA {
	if c == nil {
		return nil
	}
	v := *c
	return &v
}

func cloneRectPtr(r *Rect) *Rect {
	if r == nil {
		return nil
	}
	v := cloneRect(*r)
	return &v
}

func cloneThrottlingPtr(p *BackgroundThrottlingPolicy) *BackgroundThrottlingPolicy {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// WebViewBuilder constructs a WebView from attributes and platform options.
//
// Like Rust's WebViewBuilder, building consumes the builder: subsequent calls
// to Build, BuildAsChild, or BuildGTK return errBuilderConsumed, and every
// built WebView receives an independent deep copy of mutable attributes (while
// preserving the shared WebContext pointer identity).
type WebViewBuilder struct {
	attrs            WebViewAttributes
	platformSpecific PlatformSpecificWebViewAttributes
	// err records errors before Build is called. Matches Rust's
	// self.error = self.error.and(err), where the first error is kept.
	err      error
	consumed bool
}

// NewWebViewBuilder creates a new WebViewBuilder with release-mode default
// attributes (Devtools: false). Use NewWebViewBuilderWithDefaults(true) for
// debug-mode defaults.
func NewWebViewBuilder() *WebViewBuilder {
	return NewWebViewBuilderWithDefaults(false)
}

// NewWebViewBuilderWithDefaults creates a new WebViewBuilder with an explicit
// devtools default (matching Rust's cfg!(debug_assertions)).
func NewWebViewBuilderWithDefaults(devtoolsDefault bool) *WebViewBuilder {
	return &WebViewBuilder{
		attrs:            NewWebViewAttributes(devtoolsDefault),
		platformSpecific: DefaultPlatformSpecificWebViewAttributes(),
	}
}

// NewWebViewBuilderWithWebContext creates a new WebViewBuilder with a shared
// WebContext and release-mode devtools default.
func NewWebViewBuilderWithWebContext(webContext *WebContext) *WebViewBuilder {
	return NewWebViewBuilderWithWebContextAndDefaults(webContext, false)
}

// NewWebViewBuilderWithWebContextAndDefaults creates a new WebViewBuilder with
// a shared WebContext and an explicit devtools default.
func NewWebViewBuilderWithWebContextAndDefaults(webContext *WebContext, devtoolsDefault bool) *WebViewBuilder {
	attrs := NewWebViewAttributes(devtoolsDefault)
	attrs.Context = webContext
	return &WebViewBuilder{
		attrs:            attrs,
		platformSpecific: DefaultPlatformSpecificWebViewAttributes(),
	}
}

// Attributes returns a deep copy snapshot of the builder's cross-platform
// attributes (preserving WebContext pointer identity). Mutating the returned
// struct cannot affect the builder or any built WebView.
func (b *WebViewBuilder) Attributes() WebViewAttributes {
	return b.attrs.clone()
}

// PlatformAttributes returns a deep copy snapshot of the builder's
// platform-specific attributes. Its native references are borrowed from the builder.
func (b *WebViewBuilder) PlatformAttributes() PlatformSpecificWebViewAttributes {
	return b.platformSpecific.clone()
}

// nativeReference is what the Owned types of the backends have in common.
type nativeReference interface{ Release() }

func releaseNative(reference any) {
	if r, ok := reference.(nativeReference); ok {
		r.Release()
	}
}

func (p *PlatformSpecificWebViewAttributes) releaseNative() {
	releaseNative(p.WebViewConfiguration)
	releaseNative(p.Environment)
	releaseNative(p.RelatedView)
}

// replaceNative is Option::replace, whose result upstream drops, for a native reference
// that the caller moves in. In Go it can be a copy of the one that is there already.
func (b *WebViewBuilder) replaceNative(field *any, reference any) *WebViewBuilder {
	if b.consumed {
		releaseNative(reference)
		return b
	}
	old := *field
	*field = reference
	if !reflect.ValueOf(old).IsValid() || reflect.ValueOf(old).Comparable() && old == reference {
		return b
	}
	releaseNative(old)
	return b
}

// ThreadChecker is a WebViewBackend whose native references belong to one thread.
type ThreadChecker interface {
	// CheckThread is an error away from that thread.
	CheckThread() error
}

// checkThread refuses a build on the wrong thread before the builder gives up its native references,
// so that Close can release them on the right one. Upstream has dropped the builder then.
func (b *WebViewBuilder) checkThread(wb WebViewBackend) error {
	if c, ok := wb.(ThreadChecker); ok && !b.consumed {
		return c.CheckThread()
	}
	return nil
}

// Close drops a builder that is not built, and with it the native references it owns.
// After Build, or a second time, it does nothing.
func (b *WebViewBuilder) Close() {
	if _, plat, err := b.takeState(); err == nil {
		plat.releaseNative()
	}
}

// recordError matches Rust's `self.error = self.error.and(Err(err))`:
// the first recorded error wins and subsequent errors do not overwrite it.
func (b *WebViewBuilder) recordError(err error) {
	if b.err == nil {
		b.err = err
	}
}

// takeState consumes the builder, detaching its storage and returning an
// independent deep copy of attrs and platformSpecific (keeping Context pointer
// identity).
func (b *WebViewBuilder) takeState() (WebViewAttributes, PlatformSpecificWebViewAttributes, error) {
	if b.consumed {
		return WebViewAttributes{}, PlatformSpecificWebViewAttributes{}, errBuilderConsumed
	}
	b.consumed = true
	err := b.err
	attrs := b.attrs.clone()
	plat := b.platformSpecific.clone()
	// Detach storage so nothing retained via the builder aliases the built WebView.
	b.attrs = WebViewAttributes{}
	b.platformSpecific = PlatformSpecificWebViewAttributes{}
	b.err = nil
	if err != nil {
		plat.releaseNative()
		return WebViewAttributes{}, PlatformSpecificWebViewAttributes{}, err
	}
	return attrs, plat, nil
}

// WithID sets an id passed when this webview makes requests in certain callbacks.
func (b *WebViewBuilder) WithID(id WebViewID) *WebViewBuilder {
	if b.consumed {
		return b
	}
	v := id
	b.attrs.ID = &v
	return b
}

// WithBackForwardNavigationGestures sets whether horizontal swipe gestures
// trigger backward and forward page navigation.
func (b *WebViewBuilder) WithBackForwardNavigationGestures(gesture bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.BackForwardNavigationGesture = gesture
	return b
}

// WithTransparent sets whether the WebView should be transparent.
func (b *WebViewBuilder) WithTransparent(transparent bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Transparent = transparent
	return b
}

// WithBackgroundColor specifies the webview background color (ignored if
// transparent is true).
func (b *WebViewBuilder) WithBackgroundColor(backgroundColor RGBA) *WebViewBuilder {
	if b.consumed {
		return b
	}
	c := backgroundColor
	b.attrs.BackgroundColor = &c
	return b
}

// WithVisible sets whether the WebView should be visible.
func (b *WebViewBuilder) WithVisible(visible bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Visible = visible
	return b
}

// WithAutoplay sets whether all media can be played without user interaction.
func (b *WebViewBuilder) WithAutoplay(autoplay bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Autoplay = autoplay
	return b
}

// WithInitializationScript adds an initialization script for the main frame only.
func (b *WebViewBuilder) WithInitializationScript(js string) *WebViewBuilder {
	return b.WithInitializationScriptForMainOnly(js, true)
}

// WithInitializationScriptForMainOnly adds an initialization script targeting
// either the main frame only or all frames. Empty scripts are ignored.
func (b *WebViewBuilder) WithInitializationScriptForMainOnly(js string, forMainFrameOnly bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	if js != "" {
		b.attrs.InitializationScripts = append(b.attrs.InitializationScripts, InitializationScript{
			Script:           js,
			ForMainFrameOnly: forMainFrameOnly,
		})
	}
	return b
}

// WithCustomProtocol registers a synchronous custom protocol handler.
//
// Upstream quirk (doc vs code): the upstream doc comment claims the last
// registered protocol wins, but the code actually rejects duplicates with
// DuplicateCustomProtocolError and keeps the first handler. On Linux/BSD, a
// protocol already registered on the WebContext also records
// DuplicateCustomProtocolError (not ContextDuplicateCustomProtocolError).
func (b *WebViewBuilder) WithCustomProtocol(name string, handler SyncCustomProtocolHandler) *WebViewBuilder {
	if b.consumed {
		return b
	}
	if checkContextProtocol() && b.attrs.Context != nil && b.attrs.Context.IsCustomProtocolRegistered(name) {
		b.recordError(DuplicateCustomProtocolError{Name: name})
		return b
	}
	if _, exists := b.attrs.CustomProtocols[name]; exists {
		b.recordError(DuplicateCustomProtocolError{Name: name})
		return b
	}
	if b.attrs.CustomProtocols == nil {
		b.attrs.CustomProtocols = make(map[string]CustomProtocolHandler)
	}
	b.attrs.CustomProtocols[name] = func(id WebViewID, request Request[[]byte], responder *RequestAsyncResponder) {
		httpResponse := handler(id, request)
		responder.Respond(httpResponse)
	}
	return b
}

// WithAsynchronousCustomProtocol registers an asynchronous custom protocol handler.
//
// See WithCustomProtocol for the duplicate-registration upstream quirks.
func (b *WebViewBuilder) WithAsynchronousCustomProtocol(name string, handler CustomProtocolHandler) *WebViewBuilder {
	if b.consumed {
		return b
	}
	if checkContextProtocol() && b.attrs.Context != nil && b.attrs.Context.IsCustomProtocolRegistered(name) {
		b.recordError(DuplicateCustomProtocolError{Name: name})
		return b
	}
	if _, exists := b.attrs.CustomProtocols[name]; exists {
		b.recordError(DuplicateCustomProtocolError{Name: name})
		return b
	}
	if b.attrs.CustomProtocols == nil {
		b.attrs.CustomProtocols = make(map[string]CustomProtocolHandler)
	}
	b.attrs.CustomProtocols[name] = handler
	return b
}

// WithIPCHandler sets the IPC handler for window.ipc.postMessage calls.
func (b *WebViewBuilder) WithIPCHandler(handler func(Request[string])) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.IPCHandler = handler
	return b
}

// WithDragDropHandler sets the handler for incoming DragDropEvent values.
func (b *WebViewBuilder) WithDragDropHandler(handler func(DragDropEvent) bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.DragDropHandler = handler
	return b
}

// WithURLAndHeaders sets the initial URL and headers.
func (b *WebViewBuilder) WithURLAndHeaders(rawURL string, headers *HeaderMap) *WebViewBuilder {
	if b.consumed {
		return b
	}
	u := rawURL
	b.attrs.URL = &u
	b.attrs.Headers = headers.Clone()
	return b
}

// WithURL sets the initial URL and clears any previously set headers.
func (b *WebViewBuilder) WithURL(rawURL string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	u := rawURL
	b.attrs.URL = &u
	b.attrs.Headers = nil
	return b
}

// WithHeaders sets headers used when loading the requested URL.
func (b *WebViewBuilder) WithHeaders(headers *HeaderMap) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Headers = headers.Clone()
	return b
}

// WithHTML sets the initial HTML string (ignored if URL is provided).
func (b *WebViewBuilder) WithHTML(html string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	h := html
	b.attrs.HTML = &h
	return b
}

// WithUserAgent sets a custom User-Agent string.
func (b *WebViewBuilder) WithUserAgent(userAgent string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	ua := userAgent
	b.attrs.UserAgent = &ua
	return b
}

// WithDevtools enables or disables browser devtools.
func (b *WebViewBuilder) WithDevtools(devtools bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Devtools = devtools
	return b
}

// WithHotkeysZoom sets whether page zooming by hotkeys or gestures is enabled.
func (b *WebViewBuilder) WithHotkeysZoom(zoom bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.ZoomHotkeysEnabled = zoom
	return b
}

// WithNavigationHandler sets the callback deciding if a URL may navigate.
func (b *WebViewBuilder) WithNavigationHandler(callback func(string) bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.NavigationHandler = callback
	return b
}

// WithPermissionHandler sets the handler for webview permission requests.
func (b *WebViewBuilder) WithPermissionHandler(handler func(PermissionKind) PermissionResponse) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.PermissionHandler = handler
	return b
}

// WithDownloadStartedHandler sets the handler for incoming downloads.
func (b *WebViewBuilder) WithDownloadStartedHandler(handler func(url string, path *string) bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.DownloadStartedHandler = handler
	return b
}

// WithDownloadCompletedHandler sets the handler for finished downloads.
func (b *WebViewBuilder) WithDownloadCompletedHandler(handler func(url string, path *string, success bool)) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.DownloadCompletedHandler = handler
	return b
}

// WithClipboard enables clipboard access on Linux and Windows.
func (b *WebViewBuilder) WithClipboard(clipboard bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Clipboard = clipboard
	return b
}

// WithNewWindowReqHandler sets the handler for window.open requests.
func (b *WebViewBuilder) WithNewWindowReqHandler(callback func(url string, features NewWindowFeatures) NewWindowResponse) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.NewWindowReqHandler = callback
	return b
}

// WithAcceptFirstMouse sets whether clicking an inactive window clicks through
// to the webview (macOS).
func (b *WebViewBuilder) WithAcceptFirstMouse(acceptFirstMouse bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.AcceptFirstMouse = acceptFirstMouse
	return b
}

// WithDocumentTitleChangedHandler sets the handler for document title changes.
func (b *WebViewBuilder) WithDocumentTitleChangedHandler(callback func(string)) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.DocumentTitleChangedHandler = callback
	return b
}

// WithIncognito runs the WebView in incognito mode (ignores WebContext).
func (b *WebViewBuilder) WithIncognito(incognito bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Incognito = incognito
	return b
}

// WithOnPageLoadHandler sets the handler for page loading events.
func (b *WebViewBuilder) WithOnPageLoadHandler(handler func(PageLoadEvent, string)) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.OnPageLoadHandler = handler
	return b
}

// WithProxyConfig sets a proxy configuration for the webview.
// Pointer variants (*ProxyConfigHTTP, *ProxyConfigSocks5) are normalized to
// owned values so caller mutations cannot alias builder or built state.
func (b *WebViewBuilder) WithProxyConfig(configuration ProxyConfig) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.ProxyConfig = cloneProxyConfig(configuration)
	return b
}

// WithFocused sets whether the webview should be focused when created.
func (b *WebViewBuilder) WithFocused(focused bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Focused = focused
	return b
}

// WithBounds sets the webview bounds for child / gtk::Fixed webviews.
// Pointer Position/Size variants are normalized to owned values.
func (b *WebViewBuilder) WithBounds(bounds Rect) *WebViewBuilder {
	if b.consumed {
		return b
	}
	r := cloneRect(bounds)
	b.attrs.Bounds = &r
	return b
}

// WithBackgroundThrottling sets the background throttling policy.
func (b *WebViewBuilder) WithBackgroundThrottling(policy BackgroundThrottlingPolicy) *WebViewBuilder {
	if b.consumed {
		return b
	}
	p := policy
	b.attrs.BackgroundThrottling = &p
	return b
}

// WithJavaScriptDisabled disables JavaScript.
func (b *WebViewBuilder) WithJavaScriptDisabled() *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.JavaScriptDisabled = true
	return b
}

// WithGeneralAutofillEnabled controls browser-level general autofill behavior.
func (b *WebViewBuilder) WithGeneralAutofillEnabled(enabled bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.GeneralAutofillEnabled = enabled
	return b
}

// --- WebViewBuilderExtDarwin ---

// WithDataStoreIdentifier sets a custom data store identifier (macOS >= 14, iOS >= 17).
func (b *WebViewBuilder) WithDataStoreIdentifier(identifier [16]byte) *WebViewBuilder {
	if b.consumed {
		return b
	}
	id := identifier
	b.platformSpecific.DataStoreIdentifier = &id
	return b
}

// WithTrafficLightInset sets the window controls inset (macOS / iOS).
// Pointer Position variants are normalized to owned values.
func (b *WebViewBuilder) WithTrafficLightInset(position tao.Position) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.TrafficLightInset = clonePosition(position)
	return b
}

// WithAllowLinkPreview sets whether link previews are shown on long press (macOS / iOS).
func (b *WebViewBuilder) WithAllowLinkPreview(allowLinkPreview bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.AllowLinkPreview = allowLinkPreview
	return b
}

// WithOnWebContentProcessTerminateHandler sets a handler for web content
// process termination (macOS / iOS).
func (b *WebViewBuilder) WithOnWebContentProcessTerminateHandler(handler func()) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.OnWebContentProcessTerminateHandler = handler
	return b
}

// --- WebViewBuilderExtMacos ---

// WithWebViewConfiguration sets the WKWebViewConfiguration for the new webview (macOS).
// configuration is a wkwebview.Owned, whose reference the builder takes over and gives
// back on the thread that calls it, which must be the main thread.
func (b *WebViewBuilder) WithWebViewConfiguration(configuration any) *WebViewBuilder {
	return b.replaceNative(&b.platformSpecific.WebViewConfiguration, configuration)
}

// --- WebViewBuilderExtIos ---

// WithInputAccessoryViewBuilder sets the keyboard accessory view builder (iOS).
func (b *WebViewBuilder) WithInputAccessoryViewBuilder(builder InputAccessoryViewBuilder) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.InputAccessoryViewBuilder = builder
	return b
}

// WithLimitNavigationsToAppBoundDomains limits navigations to App-Bound Domains (iOS).
func (b *WebViewBuilder) WithLimitNavigationsToAppBoundDomains(limitNavigations bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.LimitNavigationsToAppBoundDomains = limitNavigations
	return b
}

// --- WebViewBuilderExtWindows ---

// WithAdditionalBrowserArgs passes additional browser args to WebView2 (Windows).
func (b *WebViewBuilder) WithAdditionalBrowserArgs(additionalArgs string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	args := additionalArgs
	b.platformSpecific.AdditionalBrowserArgs = &args
	return b
}

// WithBrowserAcceleratorKeys sets whether browser accelerator keys are enabled (Windows).
func (b *WebViewBuilder) WithBrowserAcceleratorKeys(enabled bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.BrowserAcceleratorKeys = enabled
	return b
}

// WithDefaultContextMenus sets whether default context menus are enabled (Windows).
func (b *WebViewBuilder) WithDefaultContextMenus(enabled bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.DefaultContextMenus = enabled
	return b
}

// WithTheme sets the WebView2 theme (Windows).
func (b *WebViewBuilder) WithTheme(theme Theme) *WebViewBuilder {
	if b.consumed {
		return b
	}
	t := theme
	b.platformSpecific.Theme = &t
	return b
}

// WithHTTPSScheme selects https://<scheme>.<host> instead of http://<scheme>.<host>
// for custom protocols (Windows & Android).
func (b *WebViewBuilder) WithHTTPSScheme(enabled bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.UseHTTPS = enabled
	return b
}

// WithScrollBarStyle sets the native scrollbar style for WebView2 (Windows).
func (b *WebViewBuilder) WithScrollBarStyle(style ScrollBarStyle) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.ScrollBarStyle = style
	return b
}

// WithBrowserExtensionsEnabled sets whether extensions are enabled (Windows).
func (b *WebViewBuilder) WithBrowserExtensionsEnabled(enabled bool) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.BrowserExtensionsEnabled = enabled
	return b
}

// WithExtensionsPath sets the unpacked extensions path (Windows & Unix).
func (b *WebViewBuilder) WithExtensionsPath(path string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	p := path
	b.platformSpecific.ExtensionPath = &p
	return b
}

// WithEnvironment sets the WebView2 environment (Windows).
// environment is a webview2.Owned[webview2.Environment], whose reference the builder
// takes over and gives back on the thread that calls it, which must be the one of the environment.
func (b *WebViewBuilder) WithEnvironment(environment any) *WebViewBuilder {
	return b.replaceNative(&b.platformSpecific.Environment, environment)
}

// WithProfileName sets the WebView2 profile name (Windows).
func (b *WebViewBuilder) WithProfileName(name string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	n := name
	b.platformSpecific.ProfileName = &n
	return b
}

// --- WebViewBuilderExtAndroid ---

// OnWebViewCreated registers the Android on_webview_created callback.
// The context argument passed to f is borrowed for the duration of the call.
func (b *WebViewBuilder) OnWebViewCreated(f func(any) error) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.platformSpecific.OnWebViewCreated = f
	return b
}

// WithAssetLoader registers the Android WebViewAssetLoader domain for protocol.
// Upstream inserts directly into custom_protocols without duplicate checking
// and responds with Response::builder().body(Vec::new()).unwrap() (HTTP 200 OK,
// HTTP/1.1, empty headers and body).
func (b *WebViewBuilder) WithAssetLoader(protocol string) *WebViewBuilder {
	if b.consumed {
		return b
	}
	if b.attrs.CustomProtocols == nil {
		b.attrs.CustomProtocols = make(map[string]CustomProtocolHandler)
	}
	b.attrs.CustomProtocols[protocol] = func(_ WebViewID, _ Request[[]byte], responder *RequestAsyncResponder) {
		responder.Respond(DefaultResponse([]byte{}))
	}
	domain := protocol + ".assets"
	b.platformSpecific.AssetLoaderDomain = &domain
	return b
}

// --- WebViewBuilderExtUnix ---

// WithRelatedView sets the related webkit2gtk::WebView (Unix). The builder takes the
// reference over.
func (b *WebViewBuilder) WithRelatedView(webview any) *WebViewBuilder {
	return b.replaceNative(&b.platformSpecific.RelatedView, webview)
}

// --- Backend interfaces and builder build methods ---

// InnerWebView is the platform webview interface that WebView forwards to.
// Close must be called on the owning thread exactly once (matching Drop in
// webview2/mod.rs, wkwebview/mod.rs, and webkitgtk/mod.rs).
type InnerWebView interface {
	ID() WebViewID
	URL() (string, error)
	Eval(js string, callback func(string)) error
	Print() error
	CookiesForURL(url string) ([]Cookie, error)
	Cookies() ([]Cookie, error)
	SetCookie(cookie *Cookie) error
	DeleteCookie(cookie *Cookie) error
	OpenDevtools()
	CloseDevtools()
	IsDevtoolsOpen() bool
	Zoom(scaleFactor float64) error
	SetBackgroundColor(backgroundColor RGBA) error
	LoadURL(url string) error
	Reload() error
	GoForward() error
	GoBack() error
	CanGoForward() (bool, error)
	CanGoBack() (bool, error)
	LoadURLWithHeaders(url string, headers *HeaderMap) error
	LoadHTML(html string) error
	ClearAllBrowsingData() error
	Bounds() (Rect, error)
	SetBounds(bounds Rect) error
	SetVisible(visible bool) error
	Focus() error
	FocusParent() error
	Close() error
}

// WebViewBackend creates platform InnerWebView instances and reports the
// platform webview engine version. Backends receive independent copies of
// attrs and platformAttrs (preserving WebContext pointer identity) and own any
// native references transferred to them.
type WebViewBackend interface {
	New(window HasWindowHandle, attrs *WebViewAttributes, platformAttrs *PlatformSpecificWebViewAttributes) (InnerWebView, error)
	NewAsChild(window HasWindowHandle, attrs *WebViewAttributes, platformAttrs *PlatformSpecificWebViewAttributes) (InnerWebView, error)
	WebViewVersion() (string, error)
}

// WebViewGTKBackend is an optional extension of WebViewBackend for Unix GTK
// container creation (WebViewBuilderExtUnix::build_gtk).
type WebViewGTKBackend interface {
	NewGTK(widget any, attrs *WebViewAttributes, platformAttrs *PlatformSpecificWebViewAttributes) (InnerWebView, error)
}

// DarwinDataStoreBackend is an optional extension of WebViewBackend for the
// static WKWebsiteDataStore methods on WebViewExtDarwin (lib.rs:2489-2510,
// wkwebview/mod.rs:1392-1446).
//
// Implementations must enforce main-thread execution:
//   - FetchDataStoreIdentifiers returns NotMainThreadError immediately off the
//     main thread and invokes cb at most once.
//   - RemoveDataStore invokes cb(NotMainThreadError{}) immediately off the main
//     thread, and cb(DataStoreInUseError{}) on a native removal error.
type DarwinDataStoreBackend interface {
	FetchDataStoreIdentifiers(cb func([][16]byte)) error
	RemoveDataStore(uuid [16]byte, cb func(error))
}

var (
	backendMu sync.RWMutex
	backend   WebViewBackend
)

// SetBackend installs the package-level WebViewBackend used by Build,
// BuildAsChild, BuildGTK, NewGTK, FetchDataStoreIdentifiers, RemoveDataStore,
// and WebViewVersion.
func SetBackend(b WebViewBackend) {
	backendMu.Lock()
	backend = b
	backendMu.Unlock()
}

func currentBackend() WebViewBackend {
	backendMu.RLock()
	b := backend
	backendMu.RUnlock()
	return b
}

// Build consumes the builder configuration and creates a WebView via the
// registered WebViewBackend.
func (b *WebViewBuilder) Build(window HasWindowHandle) (*WebView, error) {
	return b.BuildWith(currentBackend(), window)
}

// BuildWith consumes the builder and creates a WebView using wb.
func (b *WebViewBuilder) BuildWith(wb WebViewBackend, window HasWindowHandle) (*WebView, error) {
	if err := b.checkThread(wb); err != nil {
		return nil, err
	}
	attrs, plat, err := b.takeState()
	if err != nil {
		return nil, err
	}
	if wb == nil {
		plat.releaseNative()
		return nil, errNoWebViewBackend
	}
	inner, err := wb.New(window, &attrs, &plat)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
}

// BuildAsChild consumes the builder and creates a child WebView via the
// registered WebViewBackend.
func (b *WebViewBuilder) BuildAsChild(window HasWindowHandle) (*WebView, error) {
	return b.BuildAsChildWith(currentBackend(), window)
}

// BuildAsChildWith consumes the builder and creates a child WebView using wb.
func (b *WebViewBuilder) BuildAsChildWith(wb WebViewBackend, window HasWindowHandle) (*WebView, error) {
	if err := b.checkThread(wb); err != nil {
		return nil, err
	}
	attrs, plat, err := b.takeState()
	if err != nil {
		return nil, err
	}
	if wb == nil {
		plat.releaseNative()
		return nil, errNoWebViewBackend
	}
	inner, err := wb.NewAsChild(window, &attrs, &plat)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
}

// BuildGTK consumes the builder and creates a WebView inside a GTK container
// widget (WebViewBuilderExtUnix::build_gtk).
func (b *WebViewBuilder) BuildGTK(widget any) (*WebView, error) {
	return b.BuildGTKWith(currentBackend(), widget)
}

// BuildGTKWith consumes the builder and creates a WebView inside a GTK
// container using wb.
func (b *WebViewBuilder) BuildGTKWith(wb WebViewBackend, widget any) (*WebView, error) {
	if err := b.checkThread(wb); err != nil {
		return nil, err
	}
	attrs, plat, err := b.takeState()
	if err != nil {
		return nil, err
	}
	gtkBackend, ok := wb.(WebViewGTKBackend)
	if !ok || gtkBackend == nil {
		plat.releaseNative()
		return nil, errNoWebViewBackend
	}
	inner, err := gtkBackend.NewGTK(widget, &attrs, &plat)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
}

// NewGTK is WebViewExtUnix::new_gtk: creates a WebView with default attributes
// inside widget via the registered WebViewBackend.
func NewGTK(widget any) (*WebView, error) {
	return NewWebViewBuilder().BuildGTK(widget)
}

// NewGTKWith creates a WebView with default attributes inside widget using wb.
func NewGTKWith(wb WebViewBackend, widget any) (*WebView, error) {
	return NewWebViewBuilder().BuildGTKWith(wb, widget)
}

// FetchDataStoreIdentifiers calls WebViewExtDarwin::fetch_data_store_identifiers
// via the registered WebViewBackend.
func FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	return FetchDataStoreIdentifiersWith(currentBackend(), cb)
}

// FetchDataStoreIdentifiersWith calls DarwinDataStoreBackend.FetchDataStoreIdentifiers
// on wb, returning errNoWebViewBackend if wb does not implement it.
func FetchDataStoreIdentifiersWith(wb WebViewBackend, cb func([][16]byte)) error {
	ds, ok := wb.(DarwinDataStoreBackend)
	if !ok || ds == nil {
		return errNoWebViewBackend
	}
	return ds.FetchDataStoreIdentifiers(cb)
}

// RemoveDataStore calls WebViewExtDarwin::remove_data_store via the registered
// WebViewBackend.
func RemoveDataStore(uuid [16]byte, cb func(error)) {
	RemoveDataStoreWith(currentBackend(), uuid, cb)
}

// RemoveDataStoreWith calls DarwinDataStoreBackend.RemoveDataStore on wb.
// If wb does not implement DarwinDataStoreBackend and cb is non-nil, cb is
// invoked once with errNoWebViewBackend.
func RemoveDataStoreWith(wb WebViewBackend, uuid [16]byte, cb func(error)) {
	ds, ok := wb.(DarwinDataStoreBackend)
	if !ok || ds == nil {
		if cb != nil {
			cb(errNoWebViewBackend)
		}
		return
	}
	ds.RemoveDataStore(uuid, cb)
}

// WebView wraps an InnerWebView and forwards all cross-platform operations to it.
type WebView struct {
	webview InnerWebView
}

// NewWebView wraps an existing InnerWebView.
func NewWebView(inner InnerWebView) *WebView {
	return &WebView{webview: inner}
}

// Inner returns the underlying InnerWebView.
func (w *WebView) Inner() InnerWebView {
	return w.webview
}

// ID returns the id of this webview.
func (w *WebView) ID() WebViewID {
	return w.webview.ID()
}

// URL returns the current URL of the webview.
func (w *WebView) URL() (string, error) {
	return w.webview.URL()
}

// EvaluateScript evaluates JavaScript code without a result callback.
func (w *WebView) EvaluateScript(js string) error {
	return w.webview.Eval(js, nil)
}

// EvaluateScriptWithCallback evaluates JavaScript code and passes the JSON
// serialized result string to callback.
func (w *WebView) EvaluateScriptWithCallback(js string, callback func(string)) error {
	return w.webview.Eval(js, callback)
}

// Print launches the print modal for the webview content.
func (w *WebView) Print() error {
	return w.webview.Print()
}

// CookiesForURL returns cookies for the specified URL.
func (w *WebView) CookiesForURL(url string) ([]Cookie, error) {
	return w.webview.CookiesForURL(url)
}

// Cookies returns all cookies (always empty on Android).
func (w *WebView) Cookies() ([]Cookie, error) {
	return w.webview.Cookies()
}

// SetCookie sets a cookie for the webview, preserving omitted vs explicit false
// for Secure, HTTPOnly, and Partitioned.
func (w *WebView) SetCookie(cookie *Cookie) error {
	return w.webview.SetCookie(cookie)
}

// DeleteCookie deletes a cookie for the webview.
func (w *WebView) DeleteCookie(cookie *Cookie) error {
	return w.webview.DeleteCookie(cookie)
}

// OpenDevtools opens the web inspector.
// Upstream gates this with #[cfg(any(debug_assertions, feature = "devtools"))].
func (w *WebView) OpenDevtools() {
	w.webview.OpenDevtools()
}

// CloseDevtools closes the web inspector.
// Upstream gates this with #[cfg(any(debug_assertions, feature = "devtools"))].
func (w *WebView) CloseDevtools() {
	w.webview.CloseDevtools()
}

// IsDevtoolsOpen reports whether devtools are open.
// Upstream gates this with #[cfg(any(debug_assertions, feature = "devtools"))].
func (w *WebView) IsDevtoolsOpen() bool {
	return w.webview.IsDevtoolsOpen()
}

// Zoom sets the webview zoom level.
func (w *WebView) Zoom(scaleFactor float64) error {
	return w.webview.Zoom(scaleFactor)
}

// SetBackgroundColor sets the webview background color.
func (w *WebView) SetBackgroundColor(backgroundColor RGBA) error {
	return w.webview.SetBackgroundColor(backgroundColor)
}

// LoadURL navigates to the specified URL.
func (w *WebView) LoadURL(url string) error {
	return w.webview.LoadURL(url)
}

// Reload reloads the current page.
func (w *WebView) Reload() error {
	return w.webview.Reload()
}

// GoForward navigates to the next page.
func (w *WebView) GoForward() error {
	return w.webview.GoForward()
}

// GoBack navigates to the previous page.
func (w *WebView) GoBack() error {
	return w.webview.GoBack()
}

// CanGoForward reports whether forward navigation is available.
func (w *WebView) CanGoForward() (bool, error) {
	return w.webview.CanGoForward()
}

// CanGoBack reports whether backward navigation is available.
func (w *WebView) CanGoBack() (bool, error) {
	return w.webview.CanGoBack()
}

// LoadURLWithHeaders navigates to url using the specified headers.
func (w *WebView) LoadURLWithHeaders(url string, headers *HeaderMap) error {
	return w.webview.LoadURLWithHeaders(url, headers)
}

// LoadHTML loads HTML content into the webview.
func (w *WebView) LoadHTML(html string) error {
	return w.webview.LoadHTML(html)
}

// ClearAllBrowsingData clears all browsing data.
func (w *WebView) ClearAllBrowsingData() error {
	return w.webview.ClearAllBrowsingData()
}

// Bounds returns the webview bounds.
func (w *WebView) Bounds() (Rect, error) {
	return w.webview.Bounds()
}

// SetBounds sets the webview bounds.
func (w *WebView) SetBounds(bounds Rect) error {
	return w.webview.SetBounds(bounds)
}

// SetVisible shows or hides the webview.
func (w *WebView) SetVisible(visible bool) error {
	return w.webview.SetVisible(visible)
}

// Focus attempts to move focus to the webview.
func (w *WebView) Focus() error {
	return w.webview.Focus()
}

// FocusParent attempts to move focus back to the parent window.
func (w *WebView) FocusParent() error {
	return w.webview.FocusParent()
}

// Close releases the underlying platform webview on its owning thread.
// Call exactly once; no finalizer is used (per port/ARCHITECTURE.md).
func (w *WebView) Close() error {
	return w.webview.Close()
}

// DragDropEvent is the sealed interface for wry::DragDropEvent.
// Upstream marks DragDropEvent as #[non_exhaustive].
type DragDropEvent interface {
	dragDropEvent()
}

// DragDropEnter reports a drag operation entering the webview.
type DragDropEnter struct {
	Paths    []string
	Position [2]int32
}

func (DragDropEnter) dragDropEvent() {}

// DragDropOver reports a drag operation moving over the webview.
type DragDropOver struct {
	Position [2]int32
}

func (DragDropOver) dragDropEvent() {}

// DragDropDrop reports files dropped onto the webview.
type DragDropDrop struct {
	Paths    []string
	Position [2]int32
}

func (DragDropDrop) dragDropEvent() {}

// DragDropLeave reports a drag operation cancelled or leaving the webview.
type DragDropLeave struct{}

func (DragDropLeave) dragDropEvent() {}

// WebViewVersion returns the WebView/WebKit version on the current platform
// via the registered WebViewBackend.
func WebViewVersion() (string, error) {
	wb := currentBackend()
	if wb == nil {
		return "", errNoWebViewBackend
	}
	return wb.WebViewVersion()
}

// MemoryUsageLevel is wry::MemoryUsageLevel (Windows only upstream).
// Upstream marks MemoryUsageLevel as #[non_exhaustive].
type MemoryUsageLevel int

// MemoryUsageLevel values in upstream order.
const (
	// MemoryUsageLevelNormal is the default memory usage level (#[default]).
	MemoryUsageLevelNormal MemoryUsageLevel = iota
	// MemoryUsageLevelLow reduces memory consumption when inactive.
	MemoryUsageLevelLow
)

// DefaultMemoryUsageLevel returns MemoryUsageLevel::default().
func DefaultMemoryUsageLevel() MemoryUsageLevel {
	return MemoryUsageLevelNormal
}

// Extension interfaces below are declarations only; *WebView does not
// implement them in this shared package. Getters returning native handles
// must return owned retained references per port/ARCHITECTURE.md.
// Per-platform Reparent methods have distinct names to avoid signature conflicts.

// WebViewExtWindows declares the Windows-specific WebView extension methods.
type WebViewExtWindows interface {
	Controller() any
	Environment() any
	RawWebView() any
	SetTheme(theme Theme) error
	SetMemoryUsageLevel(level MemoryUsageLevel) error
	ReparentHWND(hwnd uintptr) error
	HWND() uintptr
}

// WebViewExtUnix declares the Linux/BSD-specific WebView extension methods.
// Note: WebViewExtUnix::new_gtk is provided as package function NewGTK.
type WebViewExtUnix interface {
	RawWebView() any
	ReparentWidget(widget any) error
}

var _ WebViewExtUnix = (*WebView)(nil)

// RawWebView returns an owned native reference on backends that expose one.
// On WebKitGTK the caller releases it after use, just like the clone returned
// by WebViewExtUnix::webview in Wry.
func (w *WebView) RawWebView() any {
	if native, ok := w.webview.(interface{ RawWebView() any }); ok {
		return native.RawWebView()
	}
	return nil
}

// ReparentWidget moves the existing WebKitGTK view to another GTK container.
func (w *WebView) ReparentWidget(widget any) error {
	if gtk, ok := w.webview.(WebViewExtUnix); ok {
		return gtk.ReparentWidget(widget)
	}
	return errNoWebViewBackend
}

// WebViewExtDarwin declares the macOS/iOS-specific WebView extension methods.
// Static associated functions fetch_data_store_identifiers and
// remove_data_store are declared on optional interface DarwinDataStoreBackend.
type WebViewExtDarwin interface {
	PrintWithOptions(options *PrintOptions) error
}

// WebViewExtMacOS declares the macOS-specific WebView extension methods.
type WebViewExtMacOS interface {
	RawWebView() any
	Manager() any
	NSWindow() any
	ReparentNSWindow(window any) error
	PrintWithOptions(options *PrintOptions) error
	SetTrafficLightInset(position tao.Position) error
}

// WebViewExtIOS declares the iOS-specific WebView extension methods.
type WebViewExtIOS interface {
	RawWebView() any
	Manager() any
}

// WebViewExtAndroid declares the Android-specific WebView extension methods.
type WebViewExtAndroid interface {
	Handle() any
}

// Theme represents the WebView theme.
type Theme int

// Theme values in upstream order.
const (
	ThemeDark Theme = iota
	ThemeLight
	ThemeAuto
)

// RGBA is a color in RGBA format (each channel 0..255 inclusive).
type RGBA struct {
	R, G, B, A uint8
}

// PageLoadEvent represents the type of page loading event.
type PageLoadEvent int

// PageLoadEvent values in upstream order.
const (
	PageLoadStarted PageLoadEvent = iota
	PageLoadFinished
)

// BackgroundThrottlingPolicy controls background throttling behavior.
type BackgroundThrottlingPolicy int

// BackgroundThrottlingPolicy values in upstream order.
const (
	// BackgroundThrottlingDisabled disables background throttling.
	BackgroundThrottlingDisabled BackgroundThrottlingPolicy = iota
	// BackgroundThrottlingSuspend fully suspends tasks when not in a window.
	BackgroundThrottlingSuspend
	// BackgroundThrottlingThrottle limits processing without fully suspending tasks.
	BackgroundThrottlingThrottle
)

// InitializationScript describes a script to inject when loading new pages.
type InitializationScript struct {
	// Script is the JavaScript source to run.
	Script string
	// ForMainFrameOnly injects into the main frame only when true, or also
	// into subframes when false.
	ForMainFrameOnly bool
}

var _ WebViewExtAndroid = (*WebView)(nil)

// Handle obtains the Android backend's JniHandle for this view. The backend
// also binds the activity ID to its owning view so a recycled ID cannot
// redirect work to a replacement. Other platforms have no Android handle.
func (w *WebView) Handle() any {
	if android, ok := w.webview.(WebViewExtAndroid); ok {
		return android.Handle()
	}
	return nil
}

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/lib.rs (shared types, attributes, builder,
// drag-and-drop events, and backend interfaces).
//
// Platform backends (webview2, wkwebview, webkitgtk, android) are not
// implemented here. Where lib.rs forwards to InnerWebView or platform
// extension traits, this file declares interfaces without implementing them.
//
// Re-exported PrintMargin / PrintOptions (from src/wkwebview/mod.rs) and
// ScrollBarStyle (from src/webview2/mod.rs) are declared here so callers and
// PlatformSpecificWebViewAttributes do not need platform-tagged imports.

package wry

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"sort"
	"sync"

	"github.com/choism4/gouri/internal/port/tao"
)

// errNoWebViewBackend is returned when Build, BuildAsChild, BuildGTK, or
// WebViewVersion is called with no platform WebViewBackend registered.
var errNoWebViewBackend = errors.New("no webview backend registered")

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
// Declared locally until internal/port/tao/dpi.go adds LogicalSize and Size.
type LogicalSize struct {
	Width  float64
	Height float64
}

// PhysicalSize is dpi::PhysicalSize<u32>.
// Declared locally until internal/port/tao/dpi.go adds Size.
type PhysicalSize tao.PhysicalSize

// Size is the dpi::Size enum: either PhysicalSize or LogicalSize.
// Declared locally until internal/port/tao/dpi.go adds Size.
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

// HeaderEntry is a single (name, value) header pair with an ASCII-lowercased name.
type HeaderEntry struct {
	Name  string
	Value string
}

// HeaderMap models http::HeaderMap from Rust's http crate (re-exported by wry).
//
// Unlike net/http.Header, header names are ASCII-lowercased rather than
// MIME-canonicalized, and multi-value headers are preserved in insertion order.
// Use HeaderMapFromHTTP / ToHTTPHeader to convert at net/http boundaries.
type HeaderMap map[string][]string

// NewHeaderMap creates an empty HeaderMap.
func NewHeaderMap() HeaderMap {
	return make(HeaderMap)
}

// asciiLower converts ASCII 'A'..'Z' to 'a'..'z' without Unicode folding,
// matching Rust's str::to_ascii_lowercase / http::HeaderName behavior.
func asciiLower(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b == nil {
				b = []byte(s)
			}
			b[i] = c + ('a' - 'A')
		}
	}
	if b == nil {
		return s
	}
	return string(b)
}

// Insert replaces all values for name with value (ASCII-lowercasing name),
// matching HeaderMap::insert.
func (m HeaderMap) Insert(name, value string) {
	m[asciiLower(name)] = []string{value}
}

// Append adds value to the list for name (ASCII-lowercasing name), preserving
// insertion order and matching HeaderMap::append.
func (m HeaderMap) Append(name, value string) {
	k := asciiLower(name)
	m[k] = append(m[k], value)
}

// Get returns the first value associated with name, matching HeaderMap::get.
func (m HeaderMap) Get(name string) (string, bool) {
	vals := m[asciiLower(name)]
	if len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

// GetAll returns a copy of all values for name in insertion order, matching
// HeaderMap::get_all.
func (m HeaderMap) GetAll(name string) []string {
	vals := m[asciiLower(name)]
	if len(vals) == 0 {
		return nil
	}
	out := make([]string, len(vals))
	copy(out, vals)
	return out
}

// ContainsKey reports whether name is present in m with at least one value.
func (m HeaderMap) ContainsKey(name string) bool {
	return len(m[asciiLower(name)]) > 0
}

// Remove deletes all values for name and returns the first value if present,
// matching HeaderMap::remove.
func (m HeaderMap) Remove(name string) (string, bool) {
	k := asciiLower(name)
	vals := m[k]
	delete(m, k)
	if len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

// Len returns the total number of (name, value) pairs stored in m, matching
// HeaderMap::len (not HeaderMap::keys_len).
func (m HeaderMap) Len() int {
	n := 0
	for _, vals := range m {
		n += len(vals)
	}
	return n
}

// KeysLen returns the number of distinct header names with at least one value,
// matching HeaderMap::keys_len.
func (m HeaderMap) KeysLen() int {
	n := 0
	for _, vals := range m {
		if len(vals) > 0 {
			n++
		}
	}
	return n
}

// IsEmpty reports whether m contains no header values.
func (m HeaderMap) IsEmpty() bool {
	return m.Len() == 0
}

// Clone returns a deep copy of m (nil stays nil).
func (m HeaderMap) Clone() HeaderMap {
	if m == nil {
		return nil
	}
	cp := make(HeaderMap, len(m))
	for k, vals := range m {
		if vals == nil {
			continue
		}
		v := make([]string, len(vals))
		copy(v, vals)
		cp[k] = v
	}
	return cp
}

// Entries returns all (name, value) pairs sorted by lowercased name with
// values kept in insertion order.
func (m HeaderMap) Entries() []HeaderEntry {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []HeaderEntry
	for _, k := range keys {
		for _, v := range m[k] {
			out = append(out, HeaderEntry{Name: k, Value: v})
		}
	}
	return out
}

// HeaderMapFromHTTP converts a net/http.Header into a HeaderMap by
// ASCII-lowercasing keys and preserving value order within each key. When
// distinct keys fold to the same lowercased name, they are appended in sorted
// key order for deterministic output.
func HeaderMapFromHTTP(h http.Header) HeaderMap {
	if h == nil {
		return nil
	}
	m := make(HeaderMap, len(h))
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		lower := asciiLower(k)
		for _, v := range h[k] {
			m[lower] = append(m[lower], v)
		}
	}
	return m
}

// ToHTTPHeader converts m into a net/http.Header using Add (which applies
// MIME header key canonicalization).
func (m HeaderMap) ToHTTPHeader() http.Header {
	if m == nil {
		return nil
	}
	h := make(http.Header, len(m))
	for _, entry := range m.Entries() {
		h.Add(entry.Name, entry.Value)
	}
	return h
}

// Request models http::Request<T> for custom protocols and IPC handlers.
// URI preserves the raw URI string without re-encoding via net/url.URL.
type Request[T any] struct {
	Method  string
	URI     string
	Headers HeaderMap
	Body    T
}

// Response models http::Response<T> for custom protocols.
type Response[T any] struct {
	Status  int
	Headers HeaderMap
	Body    T
}

// HasWindowHandle corresponds to raw_window_handle::HasWindowHandle.
type HasWindowHandle interface {
	WindowHandle() (any, error)
}

// InputAccessoryViewBuilder is the iOS-only builder function for overriding
// the keyboard accessory view. Upstream receives &UIView and returns
// Option<Retained<UIView>>.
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
// guarantees the underlying callback runs at most once even if Respond is
// called concurrently.
type RequestAsyncResponder struct {
	once      sync.Once
	responder func(Response[[]byte])
}

// NewRequestAsyncResponder constructs a RequestAsyncResponder wrapping fn.
func NewRequestAsyncResponder(fn func(Response[[]byte])) *RequestAsyncResponder {
	return &RequestAsyncResponder{responder: fn}
}

// Respond resolves the request with the given response.
// Calling Respond more than once (or on a nil receiver) is a no-op.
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
// Windows, Retained<WKWebView> on macOS).
// Upstream cfg: not(any(target_os = "android", target_os = "ios")).
type NewWindowResponseCreate struct {
	WebView any
}

func (NewWindowResponseCreate) newWindowResponse() {}

// NewWindowResponseDeny denies the window from being opened.
type NewWindowResponseDeny struct{}

func (NewWindowResponseDeny) newWindowResponse() {}

// NewWindowOpener holds information about the webview that initiated a new
// window request.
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
	Headers                      HeaderMap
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
}

// DefaultWebViewAttributes returns WebViewAttributes::default().
//
// Departure from upstream: upstream sets devtools to cfg!(debug_assertions)
// (true in debug builds, false in release builds). Go has no equivalent
// compile-time debug flag, so Devtools defaults to false here; callers that
// want devtools enabled call WithDevtools(true).
func DefaultWebViewAttributes() WebViewAttributes {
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
		Devtools:                     false,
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

// PlatformSpecificWebViewAttributes combines the platform-specific builder
// fields from upstream's cfg-gated PlatformSpecificWebViewAttributes structs.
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

// WebViewBuilder constructs a WebView from attributes and platform options.
type WebViewBuilder struct {
	attrs            WebViewAttributes
	platformSpecific PlatformSpecificWebViewAttributes
	// err records errors before Build is called. Matches Rust's
	// self.error = self.error.and(err), where the first error is kept.
	err error
}

// NewWebViewBuilder creates a new WebViewBuilder with default attributes.
func NewWebViewBuilder() *WebViewBuilder {
	return &WebViewBuilder{
		attrs:            DefaultWebViewAttributes(),
		platformSpecific: DefaultPlatformSpecificWebViewAttributes(),
	}
}

// NewWebViewBuilderWithWebContext creates a new WebViewBuilder with a shared WebContext.
func NewWebViewBuilderWithWebContext(webContext *WebContext) *WebViewBuilder {
	attrs := DefaultWebViewAttributes()
	attrs.Context = webContext
	return &WebViewBuilder{
		attrs:            attrs,
		platformSpecific: DefaultPlatformSpecificWebViewAttributes(),
	}
}

// Attributes returns the builder's cross-platform attributes.
// This is a Go helper for platform subpackages and tests.
func (b *WebViewBuilder) Attributes() *WebViewAttributes {
	return &b.attrs
}

// PlatformAttributes returns the builder's platform-specific attributes.
// This is a Go helper for platform subpackages and tests.
func (b *WebViewBuilder) PlatformAttributes() *PlatformSpecificWebViewAttributes {
	return &b.platformSpecific
}

// recordError matches Rust's `self.error = self.error.and(Err(err))`:
// the first recorded error wins and subsequent errors do not overwrite it.
func (b *WebViewBuilder) recordError(err error) {
	if b.err == nil {
		b.err = err
	}
}

// WithID sets an id passed when this webview makes requests in certain callbacks.
func (b *WebViewBuilder) WithID(id WebViewID) *WebViewBuilder {
	v := id
	b.attrs.ID = &v
	return b
}

// WithBackForwardNavigationGestures sets whether horizontal swipe gestures
// trigger backward and forward page navigation.
func (b *WebViewBuilder) WithBackForwardNavigationGestures(gesture bool) *WebViewBuilder {
	b.attrs.BackForwardNavigationGesture = gesture
	return b
}

// WithTransparent sets whether the WebView should be transparent.
func (b *WebViewBuilder) WithTransparent(transparent bool) *WebViewBuilder {
	b.attrs.Transparent = transparent
	return b
}

// WithBackgroundColor specifies the webview background color (ignored if
// transparent is true).
func (b *WebViewBuilder) WithBackgroundColor(backgroundColor RGBA) *WebViewBuilder {
	c := backgroundColor
	b.attrs.BackgroundColor = &c
	return b
}

// WithVisible sets whether the WebView should be visible.
func (b *WebViewBuilder) WithVisible(visible bool) *WebViewBuilder {
	b.attrs.Visible = visible
	return b
}

// WithAutoplay sets whether all media can be played without user interaction.
func (b *WebViewBuilder) WithAutoplay(autoplay bool) *WebViewBuilder {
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
	b.attrs.IPCHandler = handler
	return b
}

// WithDragDropHandler sets the handler for incoming DragDropEvent values.
func (b *WebViewBuilder) WithDragDropHandler(handler func(DragDropEvent) bool) *WebViewBuilder {
	b.attrs.DragDropHandler = handler
	return b
}

// WithURLAndHeaders sets the initial URL and headers.
func (b *WebViewBuilder) WithURLAndHeaders(rawURL string, headers HeaderMap) *WebViewBuilder {
	u := rawURL
	b.attrs.URL = &u
	b.attrs.Headers = headers.Clone()
	return b
}

// WithURL sets the initial URL and clears any previously set headers.
func (b *WebViewBuilder) WithURL(rawURL string) *WebViewBuilder {
	u := rawURL
	b.attrs.URL = &u
	b.attrs.Headers = nil
	return b
}

// WithHeaders sets headers used when loading the requested URL.
func (b *WebViewBuilder) WithHeaders(headers HeaderMap) *WebViewBuilder {
	b.attrs.Headers = headers.Clone()
	return b
}

// WithHTML sets the initial HTML string (ignored if URL is provided).
func (b *WebViewBuilder) WithHTML(html string) *WebViewBuilder {
	h := html
	b.attrs.HTML = &h
	return b
}

// WithUserAgent sets a custom User-Agent string.
func (b *WebViewBuilder) WithUserAgent(userAgent string) *WebViewBuilder {
	ua := userAgent
	b.attrs.UserAgent = &ua
	return b
}

// WithDevtools enables or disables browser devtools.
func (b *WebViewBuilder) WithDevtools(devtools bool) *WebViewBuilder {
	b.attrs.Devtools = devtools
	return b
}

// WithHotkeysZoom sets whether page zooming by hotkeys or gestures is enabled.
func (b *WebViewBuilder) WithHotkeysZoom(zoom bool) *WebViewBuilder {
	b.attrs.ZoomHotkeysEnabled = zoom
	return b
}

// WithNavigationHandler sets the callback deciding if a URL may navigate.
func (b *WebViewBuilder) WithNavigationHandler(callback func(string) bool) *WebViewBuilder {
	b.attrs.NavigationHandler = callback
	return b
}

// WithPermissionHandler sets the handler for webview permission requests.
func (b *WebViewBuilder) WithPermissionHandler(handler func(PermissionKind) PermissionResponse) *WebViewBuilder {
	b.attrs.PermissionHandler = handler
	return b
}

// WithDownloadStartedHandler sets the handler for incoming downloads.
func (b *WebViewBuilder) WithDownloadStartedHandler(handler func(url string, path *string) bool) *WebViewBuilder {
	b.attrs.DownloadStartedHandler = handler
	return b
}

// WithDownloadCompletedHandler sets the handler for finished downloads.
func (b *WebViewBuilder) WithDownloadCompletedHandler(handler func(url string, path *string, success bool)) *WebViewBuilder {
	b.attrs.DownloadCompletedHandler = handler
	return b
}

// WithClipboard enables clipboard access on Linux and Windows.
func (b *WebViewBuilder) WithClipboard(clipboard bool) *WebViewBuilder {
	b.attrs.Clipboard = clipboard
	return b
}

// WithNewWindowReqHandler sets the handler for window.open requests.
func (b *WebViewBuilder) WithNewWindowReqHandler(callback func(url string, features NewWindowFeatures) NewWindowResponse) *WebViewBuilder {
	b.attrs.NewWindowReqHandler = callback
	return b
}

// WithAcceptFirstMouse sets whether clicking an inactive window clicks through
// to the webview (macOS).
func (b *WebViewBuilder) WithAcceptFirstMouse(acceptFirstMouse bool) *WebViewBuilder {
	b.attrs.AcceptFirstMouse = acceptFirstMouse
	return b
}

// WithDocumentTitleChangedHandler sets the handler for document title changes.
func (b *WebViewBuilder) WithDocumentTitleChangedHandler(callback func(string)) *WebViewBuilder {
	b.attrs.DocumentTitleChangedHandler = callback
	return b
}

// WithIncognito runs the WebView in incognito mode (ignores WebContext).
func (b *WebViewBuilder) WithIncognito(incognito bool) *WebViewBuilder {
	b.attrs.Incognito = incognito
	return b
}

// WithOnPageLoadHandler sets the handler for page loading events.
func (b *WebViewBuilder) WithOnPageLoadHandler(handler func(PageLoadEvent, string)) *WebViewBuilder {
	b.attrs.OnPageLoadHandler = handler
	return b
}

// WithProxyConfig sets a proxy configuration for the webview.
func (b *WebViewBuilder) WithProxyConfig(configuration ProxyConfig) *WebViewBuilder {
	b.attrs.ProxyConfig = configuration
	return b
}

// WithFocused sets whether the webview should be focused when created.
func (b *WebViewBuilder) WithFocused(focused bool) *WebViewBuilder {
	b.attrs.Focused = focused
	return b
}

// WithBounds sets the webview bounds for child / gtk::Fixed webviews.
func (b *WebViewBuilder) WithBounds(bounds Rect) *WebViewBuilder {
	r := bounds
	b.attrs.Bounds = &r
	return b
}

// WithBackgroundThrottling sets the background throttling policy.
func (b *WebViewBuilder) WithBackgroundThrottling(policy BackgroundThrottlingPolicy) *WebViewBuilder {
	p := policy
	b.attrs.BackgroundThrottling = &p
	return b
}

// WithJavaScriptDisabled disables JavaScript.
func (b *WebViewBuilder) WithJavaScriptDisabled() *WebViewBuilder {
	b.attrs.JavaScriptDisabled = true
	return b
}

// WithGeneralAutofillEnabled controls browser-level general autofill behavior.
func (b *WebViewBuilder) WithGeneralAutofillEnabled(enabled bool) *WebViewBuilder {
	b.attrs.GeneralAutofillEnabled = enabled
	return b
}

// --- WebViewBuilderExtDarwin ---

// WithDataStoreIdentifier sets a custom data store identifier (macOS >= 14, iOS >= 17).
func (b *WebViewBuilder) WithDataStoreIdentifier(identifier [16]byte) *WebViewBuilder {
	id := identifier
	b.platformSpecific.DataStoreIdentifier = &id
	return b
}

// WithTrafficLightInset sets the window controls inset (macOS / iOS).
func (b *WebViewBuilder) WithTrafficLightInset(position tao.Position) *WebViewBuilder {
	b.platformSpecific.TrafficLightInset = position
	return b
}

// WithAllowLinkPreview sets whether link previews are shown on long press (macOS / iOS).
func (b *WebViewBuilder) WithAllowLinkPreview(allowLinkPreview bool) *WebViewBuilder {
	b.platformSpecific.AllowLinkPreview = allowLinkPreview
	return b
}

// WithOnWebContentProcessTerminateHandler sets a handler for web content
// process termination (macOS / iOS).
func (b *WebViewBuilder) WithOnWebContentProcessTerminateHandler(handler func()) *WebViewBuilder {
	b.platformSpecific.OnWebContentProcessTerminateHandler = handler
	return b
}

// --- WebViewBuilderExtMacos ---

// WithWebViewConfiguration sets the WKWebViewConfiguration for the new webview (macOS).
func (b *WebViewBuilder) WithWebViewConfiguration(configuration any) *WebViewBuilder {
	b.platformSpecific.WebViewConfiguration = configuration
	return b
}

// --- WebViewBuilderExtIos ---

// WithInputAccessoryViewBuilder sets the keyboard accessory view builder (iOS).
func (b *WebViewBuilder) WithInputAccessoryViewBuilder(builder InputAccessoryViewBuilder) *WebViewBuilder {
	b.platformSpecific.InputAccessoryViewBuilder = builder
	return b
}

// WithLimitNavigationsToAppBoundDomains limits navigations to App-Bound Domains (iOS).
func (b *WebViewBuilder) WithLimitNavigationsToAppBoundDomains(limitNavigations bool) *WebViewBuilder {
	b.platformSpecific.LimitNavigationsToAppBoundDomains = limitNavigations
	return b
}

// --- WebViewBuilderExtWindows ---

// WithAdditionalBrowserArgs passes additional browser args to WebView2 (Windows).
func (b *WebViewBuilder) WithAdditionalBrowserArgs(additionalArgs string) *WebViewBuilder {
	args := additionalArgs
	b.platformSpecific.AdditionalBrowserArgs = &args
	return b
}

// WithBrowserAcceleratorKeys sets whether browser accelerator keys are enabled (Windows).
func (b *WebViewBuilder) WithBrowserAcceleratorKeys(enabled bool) *WebViewBuilder {
	b.platformSpecific.BrowserAcceleratorKeys = enabled
	return b
}

// WithDefaultContextMenus sets whether default context menus are enabled (Windows).
func (b *WebViewBuilder) WithDefaultContextMenus(enabled bool) *WebViewBuilder {
	b.platformSpecific.DefaultContextMenus = enabled
	return b
}

// WithTheme sets the WebView2 theme (Windows).
func (b *WebViewBuilder) WithTheme(theme Theme) *WebViewBuilder {
	t := theme
	b.platformSpecific.Theme = &t
	return b
}

// WithHTTPSScheme selects https://<scheme>.<host> instead of http://<scheme>.<host>
// for custom protocols (Windows & Android).
func (b *WebViewBuilder) WithHTTPSScheme(enabled bool) *WebViewBuilder {
	b.platformSpecific.UseHTTPS = enabled
	return b
}

// WithScrollBarStyle sets the native scrollbar style for WebView2 (Windows).
func (b *WebViewBuilder) WithScrollBarStyle(style ScrollBarStyle) *WebViewBuilder {
	b.platformSpecific.ScrollBarStyle = style
	return b
}

// WithBrowserExtensionsEnabled sets whether extensions are enabled (Windows).
func (b *WebViewBuilder) WithBrowserExtensionsEnabled(enabled bool) *WebViewBuilder {
	b.platformSpecific.BrowserExtensionsEnabled = enabled
	return b
}

// WithExtensionsPath sets the unpacked extensions path (Windows & Unix).
func (b *WebViewBuilder) WithExtensionsPath(path string) *WebViewBuilder {
	p := path
	b.platformSpecific.ExtensionPath = &p
	return b
}

// WithEnvironment sets the WebView2 environment (Windows).
func (b *WebViewBuilder) WithEnvironment(environment any) *WebViewBuilder {
	b.platformSpecific.Environment = environment
	return b
}

// WithProfileName sets the WebView2 profile name (Windows).
func (b *WebViewBuilder) WithProfileName(name string) *WebViewBuilder {
	n := name
	b.platformSpecific.ProfileName = &n
	return b
}

// --- WebViewBuilderExtAndroid ---

// OnWebViewCreated registers the Android on_webview_created callback.
func (b *WebViewBuilder) OnWebViewCreated(f func(any) error) *WebViewBuilder {
	b.platformSpecific.OnWebViewCreated = f
	return b
}

// WithAssetLoader registers the Android WebViewAssetLoader domain for protocol.
// Upstream inserts directly into custom_protocols without duplicate checking
// and responds with an empty body.
func (b *WebViewBuilder) WithAssetLoader(protocol string) *WebViewBuilder {
	if b.attrs.CustomProtocols == nil {
		b.attrs.CustomProtocols = make(map[string]CustomProtocolHandler)
	}
	b.attrs.CustomProtocols[protocol] = func(_ WebViewID, _ Request[[]byte], responder *RequestAsyncResponder) {
		responder.Respond(Response[[]byte]{})
	}
	domain := protocol + ".assets"
	b.platformSpecific.AssetLoaderDomain = &domain
	return b
}

// --- WebViewBuilderExtUnix ---

// WithRelatedView sets the related webkit2gtk::WebView (Unix).
func (b *WebViewBuilder) WithRelatedView(webview any) *WebViewBuilder {
	b.platformSpecific.RelatedView = webview
	return b
}

// --- Backend interfaces and builder build methods ---

// InnerWebView is the platform webview interface that WebView forwards to.
type InnerWebView interface {
	ID() WebViewID
	URL() (string, error)
	Eval(js string, callback func(string)) error
	Print() error
	CookiesForURL(url string) ([]*http.Cookie, error)
	Cookies() ([]*http.Cookie, error)
	SetCookie(cookie *http.Cookie) error
	DeleteCookie(cookie *http.Cookie) error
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
	LoadURLWithHeaders(url string, headers HeaderMap) error
	LoadHTML(html string) error
	ClearAllBrowsingData() error
	Bounds() (Rect, error)
	SetBounds(bounds Rect) error
	SetVisible(visible bool) error
	Focus() error
	FocusParent() error
}

// WebViewBackend creates platform InnerWebView instances and reports the
// platform webview engine version.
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

var (
	backendMu sync.RWMutex
	backend   WebViewBackend
)

// SetBackend installs the package-level WebViewBackend used by Build,
// BuildAsChild, BuildGTK, and WebViewVersion.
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

// BuildWith creates a WebView using the explicitly supplied backend.
func (b *WebViewBuilder) BuildWith(wb WebViewBackend, window HasWindowHandle) (*WebView, error) {
	if b.err != nil {
		return nil, b.err
	}
	if wb == nil {
		return nil, errNoWebViewBackend
	}
	inner, err := wb.New(window, &b.attrs, &b.platformSpecific)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
}

// BuildAsChild creates a child WebView via the registered WebViewBackend.
func (b *WebViewBuilder) BuildAsChild(window HasWindowHandle) (*WebView, error) {
	return b.BuildAsChildWith(currentBackend(), window)
}

// BuildAsChildWith creates a child WebView using the explicitly supplied backend.
func (b *WebViewBuilder) BuildAsChildWith(wb WebViewBackend, window HasWindowHandle) (*WebView, error) {
	if b.err != nil {
		return nil, b.err
	}
	if wb == nil {
		return nil, errNoWebViewBackend
	}
	inner, err := wb.NewAsChild(window, &b.attrs, &b.platformSpecific)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
}

// BuildGTK creates a WebView inside a GTK container widget (WebViewBuilderExtUnix::build_gtk).
func (b *WebViewBuilder) BuildGTK(widget any) (*WebView, error) {
	return b.BuildGTKWith(currentBackend(), widget)
}

// BuildGTKWith creates a WebView inside a GTK container using wb.
func (b *WebViewBuilder) BuildGTKWith(wb WebViewBackend, widget any) (*WebView, error) {
	if b.err != nil {
		return nil, b.err
	}
	gtkBackend, ok := wb.(WebViewGTKBackend)
	if !ok || gtkBackend == nil {
		return nil, errNoWebViewBackend
	}
	inner, err := gtkBackend.NewGTK(widget, &b.attrs, &b.platformSpecific)
	if err != nil {
		return nil, err
	}
	return &WebView{webview: inner}, nil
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
func (w *WebView) CookiesForURL(url string) ([]*http.Cookie, error) {
	return w.webview.CookiesForURL(url)
}

// Cookies returns all cookies (always empty on Android).
func (w *WebView) Cookies() ([]*http.Cookie, error) {
	return w.webview.Cookies()
}

// SetCookie sets a cookie for the webview.
func (w *WebView) SetCookie(cookie *http.Cookie) error {
	return w.webview.SetCookie(cookie)
}

// DeleteCookie deletes a cookie for the webview.
func (w *WebView) DeleteCookie(cookie *http.Cookie) error {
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
func (w *WebView) LoadURLWithHeaders(url string, headers HeaderMap) error {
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

// WebViewExtWindows declares the Windows-specific WebView extension methods.
type WebViewExtWindows interface {
	Controller() any
	Environment() any
	RawWebView() any
	SetTheme(theme Theme) error
	SetMemoryUsageLevel(level MemoryUsageLevel) error
	Reparent(hwnd uintptr) error
	HWND() uintptr
}

// WebViewExtUnix declares the Linux/BSD-specific WebView extension methods.
type WebViewExtUnix interface {
	RawWebView() any
	Reparent(widget any) error
}

// WebViewExtDarwin declares the macOS/iOS-specific WebView extension methods.
// Upstream also includes associated functions fetch_data_store_identifiers and
// remove_data_store (no receiver); those belong on platform backend packages.
type WebViewExtDarwin interface {
	PrintWithOptions(options *PrintOptions) error
}

// WebViewExtMacOS declares the macOS-specific WebView extension methods.
type WebViewExtMacOS interface {
	RawWebView() any
	Manager() any
	NSWindow() any
	Reparent(window any) error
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

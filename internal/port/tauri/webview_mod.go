// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/webview/mod.rs.

package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

type NewWindowResponse interface{ webviewResponse() }
type NewWindowAllow struct{}
type NewWindowDeny struct{}
type NewWindowCreate struct{ Window *WebviewWindow }

func (NewWindowAllow) webviewResponse()  {}
func (NewWindowDeny) webviewResponse()   {}
func (NewWindowCreate) webviewResponse() {}

type webviewOptions struct {
	label                   string
	attrs                   rt.WebviewAttributes
	navigation              rt.NavigationHandler
	resource                rt.WebResourceRequestHandler
	newWindow               func(*url.URL, rt.NewWindowFeatures) NewWindowResponse
	configuredNewWindow     tauriutils.OnNewWindow
	configuredDataDirectory bool
	title                   func(*Webview, string)
	download                func(*Webview, rt.DownloadEvent) bool
	page                    func(*Webview, PageLoadPayload)
	permission              func(*Webview, rt.PermissionKind) rt.PermissionResponse
}

// Each setter moves the state into a new owner. Copies share the same claim.
type WebviewBuilder struct {
	state *atomic.Pointer[webviewOptions]
}

func ownWebview(o *webviewOptions) *WebviewBuilder {
	b := &WebviewBuilder{new(atomic.Pointer[webviewOptions])}
	b.state.Store(o)
	return b
}
func NewWebviewBuilder(label string, u tauriutils.WebviewUrl) *WebviewBuilder {
	return ownWebview(&webviewOptions{label: label, attrs: rt.NewWebviewAttributes(u)})
}
func WebviewBuilderFromConfig(config *tauriutils.WindowConfig) (*WebviewBuilder, error) {
	if config == nil {
		return nil, rt.InvalidArgumentError{What: "the window config is nil"}
	}
	// Resolve the path now. The manager's Tauri version is available only
	// when this builder is consumed by a window or a child webview.
	// Unlike upstream's oversight (leaving an invalid path in place when
	// resolve_data_dir_res is None), clear DataDirectory so an unsafe or
	// absolute config value is ignored as logged.
	c := *config
	if dir := c.DataDirectory; dir != nil {
		sys := rustpath.Unix
		if runtime.GOOS == "windows" {
			sys = rustpath.Windows
		}
		var resolved *string
		if base, e := path.NewPathResolver("", "").LocalDataDir(); e != nil {
			slog.Warn("failed to resolve data directory", "error", e)
		} else if safe, e := path.NewSafePathBuf(*dir); e != nil {
			slog.Warn("data_directory is not a safe path, ignoring config", "data_directory", *dir, "error", e)
		} else if sys.IsAbsolute(*dir) || filepath.IsAbs(*dir) {
			slog.Warn("data_directory is not a relative path, ignoring config", "data_directory", *dir)
		} else {
			p := filepath.Join(base, c.Label, safe.String())
			resolved = &p
		}
		c.DataDirectory = resolved
	}
	a, e := rt.WebviewAttributesFromConfig(&c)
	if e != nil {
		return nil, e
	}
	a.DataDirectory = c.DataDirectory
	return ownWebview(&webviewOptions{
		label: c.Label, attrs: a, configuredNewWindow: c.OnNewWindow,
		configuredDataDirectory: c.DataDirectory != nil,
	}), nil
}
func (b *WebviewBuilder) take() *webviewOptions {
	if b == nil || b.state == nil {
		return nil
	}
	return b.state.Swap(nil)
}
func (b *WebviewBuilder) Close() {
	if o := b.take(); o != nil {
		o.attrs.Close()
	}
}
func (b *WebviewBuilder) change(f func(*webviewOptions)) *WebviewBuilder {
	o := b.take()
	if o == nil {
		return nil
	}
	f(o)
	return ownWebview(o)
}
func (b *WebviewBuilder) native(x rt.NativeRef, field func(*rt.WebviewAttributes) *rt.NativeRef) *WebviewBuilder {
	o := b.take()
	if o != nil {
		p := field(&o.attrs)
		x, *p = *p, x
	}
	x.Release()
	if o == nil {
		return nil
	}
	return ownWebview(o)
}
func (b *WebviewBuilder) UserAgent(userAgent string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithUserAgent(userAgent) })
}
func (b *WebviewBuilder) InitializationScript(script string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithInitializationScript(script) })
}
func (b *WebviewBuilder) InitializationScriptForAllFrames(script string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithInitializationScriptOnAllFrames(script) })
}
func (b *WebviewBuilder) DataDirectory(dataDirectory string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) {
		o.configuredDataDirectory = false
		o.attrs = o.attrs.WithDataDirectory(dataDirectory)
	})
}
func (b *WebviewBuilder) DisableDragDropHandler() *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.DisableDragDropHandler() })
}
func (b *WebviewBuilder) EnableClipboardAccess() *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.EnableClipboardAccess() })
}
func (b *WebviewBuilder) AcceptFirstMouse(accept bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithAcceptFirstMouse(accept) })
}
func (b *WebviewBuilder) AdditionalBrowserArgs(additionalArgs string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithAdditionalBrowserArgs(additionalArgs) })
}
func (b *WebviewBuilder) Incognito(incognito bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithIncognito(incognito) })
}
func (b *WebviewBuilder) Transparent(transparent bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithTransparent(transparent) })
}
func (b *WebviewBuilder) Focused(focus bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithFocused(focus) })
}
func (b *WebviewBuilder) AutoResize() *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithAutoResize() })
}
func (b *WebviewBuilder) ProxyURL(url *url.URL) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithProxyURL(url) })
}
func (b *WebviewBuilder) ZoomHotkeysEnabled(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithZoomHotkeysEnabled(enabled) })
}
func (b *WebviewBuilder) BrowserExtensionsEnabled(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithBrowserExtensionsEnabled(enabled) })
}
func (b *WebviewBuilder) BrowserAcceleratorKeys(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithBrowserAcceleratorKeys(enabled) })
}
func (b *WebviewBuilder) UseHTTPSScheme(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithUseHTTPSScheme(enabled) })
}
func (b *WebviewBuilder) Devtools(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithDevtools(&enabled) })
}
func (b *WebviewBuilder) BackgroundColor(color tauriutils.Color) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithBackgroundColor(color) })
}
func (b *WebviewBuilder) AllowLinkPreview(allowLinkPreview bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithAllowLinkPreview(allowLinkPreview) })
}
func (b *WebviewBuilder) LimitNavigationsToAppBoundDomains(limitNavigations bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithLimitNavigationsToAppBoundDomains(limitNavigations) })
}
func (b *WebviewBuilder) BackgroundThrottling(policy tauriutils.BackgroundThrottlingPolicy) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithBackgroundThrottling(&policy) })
}
func (b *WebviewBuilder) ScrollBarStyle(style rt.ScrollBarStyle) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithScrollBarStyle(style) })
}
func (b *WebviewBuilder) GeneralAutofillEnabled(enabled bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs = o.attrs.WithGeneralAutofillEnabled(enabled) })
}
func (b *WebviewBuilder) ExtensionsPath(v string) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs.ExtensionsPath = &v })
}
func (b *WebviewBuilder) DataStoreIdentifier(v [16]byte) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs.DataStoreIdentifier = &v })
}
func (b *WebviewBuilder) ProfileIdentifier(v [16]byte) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs.ProfileIdentifier = &v })
}
func (b *WebviewBuilder) DisableJavaScript() *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs.JavaScriptDisabled = true })
}
func (b *WebviewBuilder) WithInputAccessoryViewBuilder(v rt.InputAccessoryViewBuilder) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.attrs.InputAccessoryViewBuilder = v })
}
func (b *WebviewBuilder) WithEnvironment(v rt.NativeRef) *WebviewBuilder {
	return b.native(v, func(a *rt.WebviewAttributes) *rt.NativeRef { return &a.Environment })
}
func (b *WebviewBuilder) WithRelatedView(v rt.NativeRef) *WebviewBuilder {
	return b.native(v, func(a *rt.WebviewAttributes) *rt.NativeRef { return &a.RelatedView })
}
func (b *WebviewBuilder) WithWebviewConfiguration(v rt.NativeRef) *WebviewBuilder {
	return b.native(v, func(a *rt.WebviewAttributes) *rt.NativeRef { return &a.WebviewConfiguration })
}
func (b *WebviewBuilder) OnNavigation(f rt.NavigationHandler) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.navigation = f })
}
func (b *WebviewBuilder) OnWebResourceRequest(f rt.WebResourceRequestHandler) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.resource = f })
}
func (b *WebviewBuilder) OnNewWindow(f func(*url.URL, rt.NewWindowFeatures) NewWindowResponse) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.newWindow = f; o.configuredNewWindow = tauriutils.OnNewWindow{} })
}
func (b *WebviewBuilder) OnDocumentTitleChanged(f func(*Webview, string)) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.title = f })
}
func (b *WebviewBuilder) OnDownload(f func(*Webview, rt.DownloadEvent) bool) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.download = f })
}
func (b *WebviewBuilder) OnPageLoad(f func(*Webview, PageLoadPayload)) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.page = f })
}
func (b *WebviewBuilder) OnPermissionRequest(f func(*Webview, rt.PermissionKind) rt.PermissionResponse) *WebviewBuilder {
	return b.change(func(o *webviewOptions) { o.permission = f })
}

// Runtime callbacks run inline on the thread chosen by the dispatcher.
// Only handlers receiving a Webview need a fresh registry lookup.
func (b *WebviewBuilder) pending(m Manager) (*rt.PendingWebview, error) {
	return b.pendingFor(m, nil)
}
func (b *WebviewBuilder) pendingFor(m Manager, identity *viewIdentity) (*rt.PendingWebview, error) {
	o := b.take()
	if o == nil {
		return nil, errors.New("webview builder already consumed")
	}
	// Before 2.13 the Rust WindowConfig conversion omitted data_directory.
	// Selecting a different profile here would hide existing web storage.
	// An explicit builder override takes effect on both versions. Keep the
	// configured profile for native Gouri apps without a pinned Tauri version.
	if o.configuredDataDirectory {
		if ctx := m.manager().context; ctx != nil && ctx.TauriCrateVersion != "" && !coreAtLeast13(ctx.TauriCrateVersion) {
			o.attrs.DataDirectory = nil
		}
	}
	p, e := rt.NewPendingWebview(o.attrs, o.label)
	if e != nil {
		return nil, e
	}
	label, core := o.label, m.manager()
	if identity == nil {
		if v := core.GetWebview(label); v != nil {
			identity = v.identity
		}
	}
	lookup := core.viewLookup(label, identity)
	p.NavigationHandler = o.navigation
	p.WebResourceRequestHandler = o.resource
	if f := o.newWindow; f != nil {
		p.NewWindowHandler = func(u *url.URL, features rt.NewWindowFeatures) rt.NewWindowResponse {
			switch r := f(u, features).(type) {
			case NewWindowAllow:
				return rt.NewWindowResponseAllow{}
			case NewWindowCreate:
				if runtime.GOOS == "android" || runtime.GOOS == "ios" {
					return rt.NewWindowResponseAllow{}
				}
				if r.Window != nil && r.Window.Window != nil {
					return rt.NewWindowResponseCreate{WindowID: r.Window.Window.detached.ID}
				}
			}
			return rt.NewWindowResponseDeny{}
		}
	} else if o.configuredNewWindow.Action != "" {
		p.NewWindowHandler, e = configNewWindowHandler(m.AppHandle(), label, o.configuredNewWindow)
		if e != nil {
			p.Close()
			return nil, e
		}
	}
	if f := o.title; f != nil {
		p.DocumentTitleChangedHandler = func(title string) {
			if w := lookup(); w != nil {
				f(w, title)
			}
		}
	}
	if f := o.download; f != nil {
		p.DownloadHandler = func(d rt.DownloadEvent) bool { w := lookup(); return w != nil && f(w, d) }
	}
	page := o.page
	p.OnPageLoadHandler = func(u *url.URL, ev rt.PageLoadEvent) {
		if w := lookup(); w != nil && page != nil {
			page(w, PageLoadPayload{u, ev})
		}
	}
	if f := o.permission; f != nil {
		p.PermissionRequestHandler = func(k rt.PermissionKind) rt.PermissionResponse {
			if w := lookup(); w != nil {
				return f(w, k)
			}
			return rt.PermissionResponseDefault
		}
	}
	return p, nil
}

type preparedView struct {
	*rt.PendingWebview
	identity *viewIdentity
	cancel   func()
}

func (b *WebviewBuilder) intoPendingWebview(m Manager, label string) (*preparedView, error) {
	identity := new(viewIdentity)
	p, e := b.pendingFor(m, identity)
	if e != nil {
		return nil, e
	}
	if e = m.manager().prepareWebview(m, p, label, identity); e != nil {
		p.Close()
		return nil, e
	}
	core, name := m.manager(), p.Label
	return &preparedView{p, identity, func() { core.cancelView(name, identity) }}, nil
}
func (b *WebviewBuilder) Build(w *Window, position dpi.Position, size dpi.Size) (*Webview, error) {
	p, e := b.intoPendingWebview(w, w.Label())
	if e != nil {
		return nil, e
	}
	defer p.cancel()
	defer p.Close()
	p.WebviewAttributes.Bounds = &rt.Rect{Position: position, Size: size}
	https := p.WebviewAttributes.UseHTTPSScheme
	d, e := w.Dispatcher().CreateWebview(p.PendingWebview)
	if e != nil {
		return nil, e
	}
	v, e := w.manager().AttachWebview(w, d, https)
	if e != nil && d.Dispatcher != nil {
		_ = d.Dispatcher.Close()
	}
	return v, e
}

type Webview struct {
	document uint64 // guarded by AppManager.mu, changes when page callbacks expire
	identity *viewIdentity
	managerRef
	detached rt.DetachedWebview
	mu       sync.RWMutex
	window   *Window
	https    bool
}

func newWebview(w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
	if w == nil || w.AppHandle() == nil || d.Dispatcher == nil {
		return nil, wrapRuntimeErr(rt.InvalidArgumentError{What: "missing webview dispatcher or owner"})
	}
	return &Webview{identity: new(viewIdentity), managerRef: managerRef{app: w.AppHandle(), table: resources.NewTable(), target: event.TargetOfWebview(d.Label)}, detached: d, window: w, https: https}, nil
}

// OnDocumentEnd registers f for the end of every document of this view: it navigates, or it closes. f
// also runs when a document begins, before its first request, and on any goroutine. What an earlier
// document has stored can be dropped then. Not part of Tauri.
func (w *Webview) OnDocumentEnd(f func()) {
	if d := w.identity.known(); d != nil {
		d.OnEnd(f)
	}
}
func (w *Webview) Label() string                  { return w.detached.Label }
func (w *Webview) Dispatcher() rt.WebviewDispatch { return w.detached.Dispatcher }
func (w *Webview) Window() *Window                { w.mu.RLock(); defer w.mu.RUnlock(); return w.window }
func (w *Webview) WindowLabel() string            { return w.Window().Label() }
func (w *Webview) IsRegistered() bool {
	current := w.GetWebview(w.Label())
	return current != nil && current.table == w.table
}
func (w *Webview) UseHTTPSScheme() bool                         { return w.https }
func (w *Webview) Equal(other *Webview) bool                    { return other != nil && w.Label() == other.Label() }
func (w *Webview) Clone() *Webview                              { return w }
func (w *Webview) String() string                               { return fmt.Sprintf("Webview { label: %q }", w.Label()) }
func (w *Webview) ChannelQueue() *ipc.ChannelDataIpcQueue       { return w.manager().channels }
func (w *Webview) ChannelInterceptor() ipc.ChannelInterceptorFn { return w.manager().interceptor }
func (w *Webview) StateManager() any                            { return w.manager().state }
func (w *Webview) Close() error {
	if e := w.Dispatcher().Close(); e != nil {
		return wrapRuntimeErr(e)
	}
	w.manager().closeWebview(w)
	return nil
}

// ReparentForApp applies the source application's feature check to both
// command and plugin calls. Read the current parent without keeping its
// mutex across enumeration, which also reads this webview's parent.
func (w *Webview) ReparentForApp(win *Window) error {
	c := w.manager().context
	if (c == nil || !c.Unstable) && (w.Window().isWebviewWindow() || win.isWebviewWindow()) {
		return &Error{Kind: ErrKindCannotReparentWebviewWindow}
	}
	return w.Reparent(win)
}

// Reparent follows the unstable API, including its owner update before dispatch.
func (w *Webview) Reparent(win *Window) error {
	w.mu.Lock()
	w.window = win
	w.mu.Unlock()
	err := w.Dispatcher().Reparent(win.detached.ID)
	// The runtime closes the detached view when the move fails.
	if err != nil {
		w.manager().closeWebview(w)
	}
	return wrapRuntimeErr(err)
}
func (w *Webview) URL() (*url.URL, error) {
	s, e := w.Dispatcher().URL()
	if e != nil {
		return nil, wrapRuntimeErr(e)
	}
	return url.Parse(s)
}
func (w *Webview) CursorPosition() (dpi.PhysicalPositionF64, error) {
	return webviewResult(w.AppHandle().RuntimeHandle().CursorPosition())
}
func (w *Webview) OnWebviewEvent(f func(WebviewEvent)) { w.Dispatcher().OnWebviewEvent(f) }
func (w *Webview) ConvertFileSrc(file string, scheme *string) (string, error) {
	if !utf8.ValidString(file) {
		return "", errors.New("non-UTF-8 path")
	}
	if runtime.GOOS == "windows" {
		file = rustpath.Windows.Simplified(file)
	}
	s := "asset"
	if scheme != nil {
		s = *scheme
	}
	return protocol.Origin(s, w.https, runtime.GOOS == "windows" || runtime.GOOS == "android") + "/" + protocol.EncodeURIComponent(file), nil
}

// PlatformWebview carries borrowed native handles for the duration of WithWebview.
type PlatformWebview struct{ Inner, Controller, Environment, NSWindow, ViewController, JNIHandle any }

func (w *Webview) WithWebview(f func(PlatformWebview), dropped ...func()) error {
	if f == nil {
		for _, d := range dropped {
			if d != nil {
				d()
			}
		}
		return rt.InvalidArgumentError{What: "the function is nil"}
	}
	return w.Dispatcher().WithWebview(func(raw any) {
		if v, ok := raw.(PlatformWebview); ok {
			f(v)
			return
		}
		// The runtime owns all three pointers for the duration of f.
		if handles, ok := raw.(interface {
			IOSWebviewHandles() (uintptr, uintptr, uintptr)
		}); ok {
			view, manager, controller := handles.IOSWebviewHandles()
			f(PlatformWebview{Inner: view, Controller: manager, ViewController: controller})
			return
		}
		if handle, ok := raw.(androidWebviewHandle); ok {
			f(PlatformWebview{JNIHandle: handle})
			return
		}
		f(PlatformWebview{Inner: raw})
	}, dropped...)
}
func (w *Webview) IsLocalURL(u *url.URL) bool {
	return w.localURL(u, runtime.GOOS == "windows" || runtime.GOOS == "android")
}
func (w *Webview) localURL(u *url.URL, windowsOrAndroid bool) bool {
	if u == nil {
		return false
	}
	https := u.Scheme() == "https"
	host, hasHost := u.Host()
	scheme, domain := "tauri", "localhost"
	if windowsOrAndroid {
		scheme, domain = "http", "tauri.localhost"
		if https {
			scheme = "https"
		}
	}
	if u.Scheme() == scheme && host.Domain == domain {
		return true
	}
	m := w.manager()
	// url::Url::make_relative ignores credentials and the path.
	if base, e := m.AppURL(https); e == nil && !base.CannotBeABase() {
		bh, ok := base.Host()
		bp, explicit := base.Port()
		p, set := u.Port()
		if base.Scheme() == u.Scheme() && ok == hasHost && bh == host && bp == p && explicit == set {
			return true
		}
	}
	if !windowsOrAndroid || slices.Contains(m.context.Schemes, u.Scheme()) {
		return m.HasProtocol(u.Scheme())
	}
	name, ok := strings.CutSuffix(host.Domain, ".localhost")
	return ok && u.Scheme() == scheme && m.HasProtocol(name)
}
func (w *Webview) origin(u *url.URL) ipc.Origin {
	if u == nil {
		return ipc.Origin{}
	}
	if w.IsLocalURL(u) && u.HasHost() && !u.CannotBeABase() {
		return ipc.LocalOrigin()
	}
	return ipc.RemoteOrigin(u.String())
}

type ResolvedScope[T any] struct {
	GlobalScope  ipc.GlobalScope[T]
	CommandScope ipc.CommandScope[T]
}

func ResolveWebviewCommandScope[T any](w *Webview, plugin, command string, decode ipc.ScopeObject[T]) (*ResolvedScope[T], error) {
	u, e := w.URL()
	if e != nil {
		return nil, e
	}
	a := w.manager().context.Authority
	if a == nil {
		return nil, nil
	}
	access := a.ResolveAccess("plugin:"+plugin+"|"+command, w.WindowLabel(), w.Label(), w.origin(u))
	if access == nil {
		return nil, nil
	}
	cs, e := ipc.ResolveCommandScope(a, access, decode)
	if e != nil {
		return nil, e
	}
	gs, e := ipc.ResolveGlobalScope(a, &plugin, decode)
	if e != nil {
		return nil, e
	}
	return &ResolvedScope[T]{gs, cs}, nil
}

func (w *Webview) OnMessage(req ipc.InvokeRequest, reply ipc.OwnedInvokeResponder) {
	m := w.manager()
	protocol := ipc.Protocol{Policy: m.context.DocumentPolicy, WebKitGTK: runtime.GOOS == "linux", Authority: m.context.Authority, InvokeKey: m.InvokeKey(), Debug: m.context.Dev}
	senderURL := req.URL
	if req.Sender.URL != "" {
		if parsed, err := url.Parse(req.Sender.URL); err == nil {
			senderURL = parsed
		}
	}
	deliverBase := reply
	reply = func(v ipc.Webview, cmd string, response ipc.InvokeResponse, success, failure ipc.CallbackFn) {
		if !req.DocumentCurrent() {
			return
		}
		if req.Sender.IsCurrent == nil && !ipc.SameCurrentOrigin(w, senderURL) {
			return
		}
		deliverBase(v, cmd, response, success, failure)
	}
	checked, denial := protocol.Authorize(w, req)
	if denial != "" {
		r := ipc.NewInvokeResolver(w, reply, req.Command, ipc.CallbackFn(req.Callback), ipc.CallbackFn(req.Error))
		_ = r.Reject(denial)
		return
	}
	if request, entries, ok := checked.For(w); ok {
		if protocol.Policy != nil {
			deliver := reply
			reply = func(v ipc.Webview, cmd string, response ipc.InvokeResponse, success, failure ipc.CallbackFn) {
				if checked.Current(w) {
					deliver(v, cmd, response, success, failure)
				}
			}
		}
		w.invoke(request, entries, reply)
	}
}

// Dispatch accepts only a request authorized for this live view.
func (w *Webview) Dispatch(checked ipc.AuthorizedInvoke, respond func(ipc.ProtocolReply)) bool {
	req, entries, ok := checked.For(w)
	if !ok {
		return false
	}
	w.invokeResolved(req, entries, ipc.NewProtocolResolver(w, req, respond))
	return true
}

func (w *Webview) invoke(req ipc.InvokeRequest, entries []acl.ResolvedCommand, reply ipc.OwnedInvokeResponder) {
	w.invokeResolved(req, entries, ipc.NewInvokeResolver(w, reply, req.Command, ipc.CallbackFn(req.Callback), ipc.CallbackFn(req.Error)))
}

func (w *Webview) invokeResolved(req ipc.InvokeRequest, entries []acl.ResolvedCommand, resolver ipc.InvokeResolver) {
	// A synchronous Go panic must not unwind through the native callback.
	// The resolver consumes its first response, even if the handler then panics.
	defer func() {
		if recover() != nil {
			_ = resolver.Reject("Command handler panicked")
		}
	}()
	cmd := req.Command
	raw, isPlugin := strings.CutPrefix(cmd, "plugin:")
	host := w.manager().context.DesktopIPC
	if host != nil && req.Context != nil {
		req.Context = ipc.WithResolvedScopes(req.Context, entries)
	}
	var plugin string
	if isPlugin {
		var more bool
		plugin, cmd, _ = strings.Cut(raw, "|")
		cmd, _, more = strings.Cut(cmd, "|")
		if more && host != nil {
			// Whoever allowed the request has judged the whole name. The permissions of tauri name each command, but a
			// policy of the host can have a pattern that matches "plugin:window|destroy|x" although it denies "destroy".
			// So only the host gets a name with more parts, and no plugin here.
			if !host.Invoke(w, req, resolver, nil) {
				_ = resolver.Reject("Command " + req.Command + " not found")
			}
			return
		}
	} else if host != nil && host.Invoke(w, req, resolver, nil) {
		// A desktop command handles the authorized request directly.
		// Build a separate InvokeMessage only for the fallback handler.
		return
	}
	body := ipc.InvokeBody{JSON: req.Body.Data}
	if req.Body.Raw {
		body = ipc.InvokeBody{Kind: ipc.InvokeBodyRaw, Raw: req.Body.Data}
	}
	headers := make(http.Header, req.Headers.KeysLen())
	for name, value := range req.Headers.All() {
		headers.Add(name.String(), value.RawString())
	}
	call := ipc.Invoke{Context: req.Context, DocumentCurrent: req.Sender.IsCurrent, Message: ipc.NewInvokeMessage(w, cmd, body, headers), Resolver: resolver, ACL: entries, HasACL: entries != nil}
	var next func([]byte, ipc.InvokeResolver) bool
	if isPlugin && w.manager().HasPlugin(plugin) {
		next = func(args []byte, resolver ipc.InvokeResolver) bool {
			call := call
			call.Resolver = resolver
			if args != nil {
				call.Message = ipc.NewInvokeMessage(w, cmd, ipc.InvokeBody{JSON: args}, headers)
			}
			return w.manager().ExtendAPI(plugin, call)
		}
	}
	if isPlugin && host != nil && host.Invoke(w, req, resolver, next) {
		return
	}
	if isPlugin {
		if w.manager().ExtendAPI(plugin, call) {
			return
		}
		if runtime.GOOS == "android" || runtime.GOOS == "ios" {
			w.invokeMobile(runtime.GOOS, plugin, cmd, body, resolver)
			return
		}
	} else if w.manager().RunInvokeHandler(call) {
		return
	}
	_ = resolver.Reject("Command " + cmd + " not found")
}
func (w *Webview) SendChannel(id uint32, b ipc.ProtocolBody) error {
	ch := ipc.JavaScriptChannelID{Callback: ipc.CallbackFn(id)}.ChannelOn(w)
	defer ch.Close()
	if b.Raw {
		return ch.Send(ipc.InvokeResponseBody{Kind: ipc.InvokeResponseBodyRaw, Raw: b.Data})
	}
	return ch.Send(ipc.NewInvokeResponseBodyJSON(string(b.Data)))
}
func (w *Webview) FormatRaw(id uint32, s string) (string, error) {
	return ipc.FormatRaw(ipc.CallbackFn(id), s)
}
func (w *Webview) ListenJS(name event.EventName, target event.EventTarget, handler event.CallbackFn) (event.EventId, error) {
	m := w.manager()
	m.mu.RLock()
	document := w.document
	registered := m.webviews[w.Label()] == w
	m.mu.RUnlock()
	if !registered {
		return 0, errors.New("webview closed before listener registration")
	}
	l := m.listeners
	id := l.NextEventID()
	data, e := json.Marshal(target)
	if e != nil {
		return 0, e
	}
	if e = w.Eval(event.ListenJSScript(l.ListenersObjectName(), string(data), name, id, handler)); e != nil {
		return 0, e
	}
	// Eval can reenter the application. Do not publish an old callback
	// into the new page or a replacement view with the same label.
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.webviews[w.Label()] != w || document != w.document {
		return 0, errors.New("document changed during listener registration")
	}
	l.ListenJS(name, w.Label(), target, id)
	return id, nil
}
func (w *Webview) UnlistenJS(name event.EventName, id event.EventId) error {
	w.manager().listeners.UnlistenJS(name, id)
	return nil
}
func (w *Webview) EmitJS(args event.EmitArgs, ids []event.EventId) error {
	script, e := emitScript(w, args, ids)
	if e != nil {
		return e
	}
	return w.Eval(script)
}

func emitScript(w *Webview, args event.EmitArgs, ids []event.EventId) (string, error) {
	if ids == nil {
		ids = []event.EventId{}
	}
	data, e := json.Marshal(ids)
	if e != nil {
		return "", e
	}
	return event.EmitJSScript(w.manager().listeners.FunctionName(), args, string(data)), nil
}
func WebviewFromCommand(item ipc.CommandItem) (*Webview, error) {
	if item.Message != nil {
		if w, ok := item.Message.Webview().(*Webview); ok {
			return w, nil
		}
	}
	return nil, errors.New("command has no webview")
}

var _ ipc.ProtocolView = (*Webview)(nil)
var _ ipc.Webview = (*Webview)(nil)
var _ event.WebviewEmitter = (*Webview)(nil)

func webviewResult[T any](value T, err error) (T, error) { return value, wrapRuntimeErr(err) }

func (w *Webview) RunOnMainThread(f func()) error {
	return wrapRuntimeErr(w.Dispatcher().RunOnMainThread(f))
}
func (w *Webview) OpenDevtools()  { w.Dispatcher().OpenDevtools() }
func (w *Webview) CloseDevtools() { w.Dispatcher().CloseDevtools() }
func (w *Webview) IsDevtoolsOpen() bool {
	open, e := w.Dispatcher().IsDevtoolsOpen()
	return e == nil && open
}
func (w *Webview) Bounds() (rt.Rect, error) { return webviewResult(w.Dispatcher().Bounds()) }
func (w *Webview) Position() (dpi.PhysicalPosition, error) {
	return webviewResult(w.Dispatcher().Position())
}
func (w *Webview) Size() (dpi.PhysicalSize, error) { return webviewResult(w.Dispatcher().Size()) }
func (w *Webview) Navigate(url *url.URL) error     { return wrapRuntimeErr(w.Dispatcher().Navigate(url)) }
func (w *Webview) Reload() error                   { return wrapRuntimeErr(w.Dispatcher().Reload()) }
func (w *Webview) Print() error                    { return wrapRuntimeErr(w.Dispatcher().Print()) }
func (w *Webview) SetBounds(bounds rt.Rect) error {
	return wrapRuntimeErr(w.Dispatcher().SetBounds(bounds))
}
func (w *Webview) SetSize(size dpi.Size) error { return wrapRuntimeErr(w.Dispatcher().SetSize(size)) }
func (w *Webview) SetPosition(position dpi.Position) error {
	return wrapRuntimeErr(w.Dispatcher().SetPosition(position))
}
func (w *Webview) SetFocus() error          { return wrapRuntimeErr(w.Dispatcher().SetFocus()) }
func (w *Webview) Hide() error              { return wrapRuntimeErr(w.Dispatcher().Hide()) }
func (w *Webview) Show() error              { return wrapRuntimeErr(w.Dispatcher().Show()) }
func (w *Webview) Eval(script string) error { return wrapRuntimeErr(w.Dispatcher().EvalScript(script)) }
func (w *Webview) EvalWithCallback(script string, callback func(string)) error {
	return wrapRuntimeErr(w.Dispatcher().EvalScriptWithCallback(script, callback))
}
func (w *Webview) CookiesForURL(url *url.URL) ([]rt.Cookie, error) {
	return webviewCookies(w.Dispatcher().CookiesForURL(url))
}
func (w *Webview) Cookies() ([]rt.Cookie, error) { return webviewCookies(w.Dispatcher().Cookies()) }

func webviewCookies(values []rt.Cookie, err error) ([]rt.Cookie, error) {
	if err != nil {
		return nil, wrapRuntimeErr(err)
	}
	out := make([]rt.Cookie, len(values))
	for i, c := range values {
		out[i] = rt.CloneCookie(c)
	}
	return out, nil
}

func (w *Webview) SetCookie(cookie rt.Cookie) error {
	return wrapRuntimeErr(w.Dispatcher().SetCookie(rt.CloneCookie(cookie)))
}
func (w *Webview) DeleteCookie(cookie rt.Cookie) error {
	return wrapRuntimeErr(w.Dispatcher().DeleteCookie(rt.CloneCookie(cookie)))
}
func (w *Webview) SetAutoResize(autoResize bool) error {
	return wrapRuntimeErr(w.Dispatcher().SetAutoResize(autoResize))
}
func (w *Webview) SetZoom(scaleFactor float64) error {
	return wrapRuntimeErr(w.Dispatcher().SetZoom(scaleFactor))
}
func (w *Webview) SetBackgroundColor(color *tauriutils.Color) error {
	return wrapRuntimeErr(w.Dispatcher().SetBackgroundColor(color))
}
func (w *Webview) ClearAllBrowsingData() error {
	return wrapRuntimeErr(w.Dispatcher().ClearAllBrowsingData())
}
func (w *Webview) ActivityName() (string, error)    { return w.Window().ActivityName() }
func (w *Webview) SceneIdentifier() (string, error) { return w.Window().SceneIdentifier() }

// ClearDocumentListeners is the desktop adapter's navigation boundary. Native
// listeners are owned by the view. JS callbacks belong to just one document.
func (w *Webview) ClearDocumentListeners() bool {
	m := w.manager()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.webviews[w.Label()] != w {
		return false
	}
	w.document++
	m.listeners.RemoveWebviewJSListeners(w.Label())
	return true
}

// heck lowercases the first word and capitalizes the remaining words.
// Use the shared word boundaries and Unicode mappings for both parts.
func mobileCommand(s string) string {
	first, _, more := strings.Cut(heck.ToSnakeCase(s), "_")
	if !more {
		return first
	}
	_, rest, _ := strings.Cut(heck.ToTitleCase(s), " ")
	return first + strings.ReplaceAll(rest, " ", "")
}

func (w *Webview) invokeMobile(os, plugin, cmd string, body ipc.InvokeBody, resolver ipc.InvokeResolver) {
	var args map[string]any
	if body.Kind != ipc.InvokeBodyRaw && json.Unmarshal(body.JSON, &args) == nil {
		for _, val := range args {
			if s, ok := val.(string); ok {
				if id, e := ipc.ParseJavaScriptChannelID(s); e == nil {
					ch := id.ChannelOn(w)
					ch.Close()
				}
			}
		}
	}
	h := PluginHandle{plugin, w.AppHandle()}
	if err := h.runCommand(os, mobileCommand(cmd), body.IntoJSON(), func(ok bool, data json.RawMessage) {
		if ok {
			_ = resolver.ResolveAny(data)
		} else {
			_ = resolver.Reject(data)
		}
	}); err != nil {
		_ = resolver.Reject(err.Error())
	}
}

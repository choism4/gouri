// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/webview/webview_window.rs.

package tauri

import (
	"errors"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"runtime"
	"sync/atomic"
)

type windowViewOptions struct {
	manager Manager
	label   string
	win     *WindowBuilder
	view    *WebviewBuilder
}
type WebviewWindowBuilder struct {
	state *atomic.Pointer[windowViewOptions]
}

func ownWindowView(s *windowViewOptions) *WebviewWindowBuilder {
	b := &WebviewWindowBuilder{new(atomic.Pointer[windowViewOptions])}
	b.state.Store(s)
	return b
}
func NewWebviewWindowBuilder(m Manager, label string, u tauriutils.WebviewUrl) *WebviewWindowBuilder {
	return ownWindowView(&windowViewOptions{m, label, NewWindowBuilder(m, label), NewWebviewBuilder(label, u)})
}
func WebviewWindowBuilderFromConfig(m Manager, c *tauriutils.WindowConfig) (*WebviewWindowBuilder, error) {
	win, e := WindowBuilderFromConfig(m, c)
	if e != nil {
		return nil, e
	}
	view, e := WebviewBuilderFromConfig(c)
	if e != nil {
		win.Close()
		return nil, e
	}
	return ownWindowView(&windowViewOptions{m, c.Label, win, view}), nil
}
func (b *WebviewWindowBuilder) take() *windowViewOptions {
	if b == nil || b.state == nil {
		return nil
	}
	return b.state.Swap(nil)
}
func (b *WebviewWindowBuilder) Close() {
	if s := b.take(); s != nil {
		s.win.Close()
		s.view.Close()
	}
}
func (b *WebviewWindowBuilder) change(fn func(*windowViewOptions)) *WebviewWindowBuilder {
	s := b.take()
	if s == nil {
		return nil
	}
	fn(s)
	return ownWindowView(s)
}
func (b *WebviewWindowBuilder) Build() (*WebviewWindow, error) {
	s := b.take()
	if s == nil {
		return nil, errors.New("webview window builder already consumed")
	}
	defer s.win.Close()
	p, e := s.view.intoPendingWebview(s.manager, s.label)
	if e != nil {
		return nil, e
	}
	// buildWithWebview owns p even on failure. A runtime can keep it
	// inside the parent pending window after CreateWindow returns.
	defer p.cancel()
	win, d, e := s.win.buildWithWebview(p.PendingWebview)
	if e != nil {
		return nil, e
	}
	// The window builder publishes the view before window-created hooks.
	// Rust unwraps the first view. Report a missing attachment instead.
	// A synchronous listener can remove the view after attachment.
	// Destroy is only queued, and Destroyed names the window by its label.
	// So the window keeps its label until then, like every other one: a new
	// window with it would be taken for this one.
	fail := func(message string) (*WebviewWindow, error) {
		err := errors.New(message)
		if !win.isClosed() {
			destroyErr := win.Dispatcher().Destroy()
			if destroyErr == nil {
				return nil, err
			}
			err = errors.Join(err, destroyErr)
		}
		s.manager.manager().closeWindow(win)
		win.table.CloseAll()
		return nil, err
	}
	if d == nil {
		return fail("window created without its webview")
	}
	v := s.manager.GetWebview(d.Webview.Label)
	if win.isClosed() || s.manager.GetWindow(win.Label()) != win || v == nil || v.identity != p.identity || v.Window() != win {
		return fail("webview no longer attached to its window")
	}
	return pairWindowView(win, v), nil
}
func buildConfiguredWindow(app *App, cfg *tauriutils.WindowConfig) (*WebviewWindow, error) {
	b, e := WebviewWindowBuilderFromConfig(app, cfg)
	if e != nil {
		return nil, e
	}
	return b.Build()
}

// CreateWebviewWindowFromConfig implements webviewWindowCreator for
// plugin:webview|create_webview_window, matching tauri 2.12.7
// src/webview/plugin.rs: WebviewWindowBuilder::from_config(&app, &options)?.build().
func (h *AppHandle) CreateWebviewWindowFromConfig(cfg tauriutils.WindowConfig) error {
	b, err := WebviewWindowBuilderFromConfig(h, &cfg)
	if err != nil {
		return err
	}
	_, err = b.Build()
	return err
}
func (b *WebviewWindowBuilder) OnPageLoad(f func(*WebviewWindow, PageLoadPayload)) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		s.view = s.view.OnPageLoad(func(v *Webview, p PageLoadPayload) { f(pairWindowView(v.Window(), v), p) })
	})
}
func (b *WebviewWindowBuilder) OnDocumentTitleChanged(f func(*WebviewWindow, string)) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		s.view = s.view.OnDocumentTitleChanged(func(v *Webview, title string) { f(pairWindowView(v.Window(), v), title) })
	})
}
func (b *WebviewWindowBuilder) TrafficLightPosition(p dpi.Position) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		s.view = s.view.change(func(o *webviewOptions) { o.attrs = o.attrs.WithTrafficLightPosition(p) })
	})
}
func (b *WebviewWindowBuilder) WindowFeatures(features rt.NewWindowFeatures) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		if p := features.Position(); p != nil {
			s.win = s.win.Position(p.X, p.Y)
		}
		if size := features.Size(); size != nil {
			s.win = s.win.InnerSize(size.Width, size.Height)
		}
		op := features.Opener()
		switch runtime.GOOS {
		case "darwin":
			s.view = s.view.WithWebviewConfiguration(retainOpener(op.TargetConfiguration, s.manager.AppHandle().RunOnMainThread))
		case "windows":
			s.view = s.view.WithEnvironment(retainOpener(op.Environment, s.manager.AppHandle().RunOnMainThread))
		case "linux", "freebsd", "dragonfly", "netbsd", "openbsd":
			s.view = s.view.WithRelatedView(retainOpener(op.WebView, s.manager.AppHandle().RunOnMainThread))
		}
	})
}

// Native adapters clone a retained opener on its owner thread. Plain
// Go handles have no native release operation.
func retainOpener(ref any, onOwner func(func()) error) rt.NativeRef {
	if h, ok := ref.(interface{ CloneNativeRef() rt.NativeRef }); ok {
		return h.CloneNativeRef()
	}
	if h, ok := ref.(interface {
		Retain()
		Release()
	}); ok {
		h.Retain()
		return rt.NewNativeRef(ref, onOwner, h.Release)
	}
	return rt.NewNativeRef(ref, nil, nil)
}
func (b *WebviewWindowBuilder) Focus() *WebviewWindowBuilder { return b.Focused(true) }

// The window half remains the original window even if the view is reparented.
type WebviewWindow struct {
	managerRef
	Window  *Window
	Webview *Webview
}

func pairWindowView(win *Window, v *Webview) *WebviewWindow {
	return &WebviewWindow{managerRef{app: v.AppHandle(), table: v.ResourcesTable(), target: event.TargetOfWebviewWindow(v.Label())}, win, v}
}
func (w *WebviewWindow) AsRef() *Webview       { return w.Webview }
func (w *WebviewWindow) Clone() *WebviewWindow { return w }
func (w *WebviewWindow) Equal(other *WebviewWindow) bool {
	return other != nil && w.Webview.Equal(other.Webview)
}
func (w *WebviewWindow) DisplayHandle() (any, error) {
	return w.AppHandle().RuntimeHandle().DisplayHandle()
}
func (w *WebviewWindow) WindowHandle() (any, error) { return w.Window.WindowHandle() }
func WebviewWindowFromCommand(item ipc.CommandItem) (*WebviewWindow, error) {
	v, e := WebviewFromCommand(item)
	if e != nil {
		return nil, e
	}
	win := v.Window()
	if !win.isWebviewWindow() {
		return nil, errors.New("current webview is not a WebviewWindow")
	}
	return pairWindowView(win, v), nil
}
func ResolveWebviewWindowCommandScope[T any](w *WebviewWindow, plugin, command string, decode ipc.ScopeObject[T]) (*ResolvedScope[T], error) {
	return ResolveWebviewCommandScope(w.Webview, plugin, command, decode)
}
func (w *WebviewWindow) SetBackgroundColor(c *tauriutils.Color) error {
	if e := w.Window.SetBackgroundColor(c); e != nil {
		return e
	}
	return w.Webview.SetBackgroundColor(c)
}

func (b *WebviewWindowBuilder) OnMenuEvent(f func(*Window, MenuEvent)) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.OnMenuEvent(f) })
}
func (b *WebviewWindowBuilder) OnWebResourceRequest(f rt.WebResourceRequestHandler) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.OnWebResourceRequest(f) })
}
func (b *WebviewWindowBuilder) OnNavigation(f rt.NavigationHandler) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.OnNavigation(f) })
}
func (b *WebviewWindowBuilder) OnNewWindow(f func(*url.URL, rt.NewWindowFeatures) NewWindowResponse) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.OnNewWindow(f) })
}
func (b *WebviewWindowBuilder) OnDownload(f func(*Webview, rt.DownloadEvent) bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.OnDownload(f) })
}
func (b *WebviewWindowBuilder) OnPermissionRequest(f func(*Webview, rt.PermissionKind) rt.PermissionResponse) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.OnPermissionRequest(f) })
}
func (b *WebviewWindowBuilder) Menu(menu *Menu) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Menu(menu) })
}
func (b *WebviewWindowBuilder) Center() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Center() })
}
func (b *WebviewWindowBuilder) PreventOverflow() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.PreventOverflow() })
}
func (b *WebviewWindowBuilder) PreventOverflowWithMargin(margin dpi.Size) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.PreventOverflowWithMargin(margin) })
}
func (b *WebviewWindowBuilder) Maximizable(maximizable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Maximizable(maximizable) })
}
func (b *WebviewWindowBuilder) Minimizable(minimizable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Minimizable(minimizable) })
}
func (b *WebviewWindowBuilder) Closable(closable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Closable(closable) })
}
func (b *WebviewWindowBuilder) Fullscreen(fullscreen bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Fullscreen(fullscreen) })
}
func (b *WebviewWindowBuilder) Focused(focused bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Focused(focused); s.view = s.view.Focused(focused) })
}
func (b *WebviewWindowBuilder) Maximized(maximized bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Maximized(maximized) })
}
func (b *WebviewWindowBuilder) Decorations(decorations bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Decorations(decorations) })
}
func (b *WebviewWindowBuilder) AlwaysOnBottom(alwaysOnBottom bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.AlwaysOnBottom(alwaysOnBottom) })
}
func (b *WebviewWindowBuilder) AlwaysOnTop(alwaysOnTop bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.AlwaysOnTop(alwaysOnTop) })
}
func (b *WebviewWindowBuilder) VisibleOnAllWorkspaces(visible bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.VisibleOnAllWorkspaces(visible) })
}
func (b *WebviewWindowBuilder) Icon(icon image.Image) (*WebviewWindowBuilder, error) {
	s := b.take()
	if s == nil {
		return nil, errors.New("webview window builder already consumed")
	}
	win, e := s.win.Icon(icon)
	if e != nil {
		s.view.Close()
		return nil, e
	}
	s.win = win
	return ownWindowView(s), nil
}
func (b *WebviewWindowBuilder) SkipTaskbar(skip bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.SkipTaskbar(skip) })
}
func (b *WebviewWindowBuilder) WindowClassname(classname string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.WindowClassname(classname) })
}
func (b *WebviewWindowBuilder) NoRedirectionBitmap(enable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.NoRedirectionBitmap(enable) })
}
func (b *WebviewWindowBuilder) Shadow(enable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Shadow(enable) })
}
func (b *WebviewWindowBuilder) Parent(parent *WebviewWindow) (*WebviewWindowBuilder, error) {
	s := b.take()
	if s == nil {
		return nil, errors.New("webview window builder already consumed")
	}
	win, e := s.win.Parent(parent.Window)
	if e != nil {
		s.view.Close()
		return nil, e
	}
	s.win = win
	return ownWindowView(s), nil
}
func (b *WebviewWindowBuilder) Owner(owner *WebviewWindow) (*WebviewWindowBuilder, error) {
	s := b.take()
	if s == nil {
		return nil, errors.New("webview window builder already consumed")
	}
	win, e := s.win.Owner(owner.Window)
	if e != nil {
		s.view.Close()
		return nil, e
	}
	s.win = win
	return ownWindowView(s), nil
}
func (b *WebviewWindowBuilder) OwnerRaw(owner uintptr) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.OwnerRaw(owner) })
}
func (b *WebviewWindowBuilder) ParentRaw(parent uintptr) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.ParentRaw(parent) })
}
func (b *WebviewWindowBuilder) TransientFor(parent *WebviewWindow) (*WebviewWindowBuilder, error) {
	s := b.take()
	if s == nil {
		return nil, errors.New("webview window builder already consumed")
	}
	win, e := s.win.TransientFor(parent.Window)
	if e != nil {
		s.view.Close()
		return nil, e
	}
	s.win = win
	return ownWindowView(s), nil
}
func (b *WebviewWindowBuilder) TransientForRaw(parent any) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.TransientForRaw(parent) })
}
func (b *WebviewWindowBuilder) DragAndDrop(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.DragAndDrop(enabled) })
}
func (b *WebviewWindowBuilder) TitleBarStyle(style tauriutils.TitleBarStyle) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.TitleBarStyle(style) })
}
func (b *WebviewWindowBuilder) AllowLinkPreview(allowLinkPreview bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.AllowLinkPreview(allowLinkPreview) })
}
func (b *WebviewWindowBuilder) HiddenTitle(hidden bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.HiddenTitle(hidden) })
}
func (b *WebviewWindowBuilder) TabbingIdentifier(id string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.TabbingIdentifier(id) })
}
func (b *WebviewWindowBuilder) Effects(effects tauriutils.WindowEffectsConfig) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Effects(effects) })
}
func (b *WebviewWindowBuilder) Position(x, y float64) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Position(x, y) })
}
func (b *WebviewWindowBuilder) InnerSize(width, height float64) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.InnerSize(width, height) })
}
func (b *WebviewWindowBuilder) MinInnerSize(minWidth, minHeight float64) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.MinInnerSize(minWidth, minHeight) })
}
func (b *WebviewWindowBuilder) MaxInnerSize(maxWidth, maxHeight float64) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.MaxInnerSize(maxWidth, maxHeight) })
}
func (b *WebviewWindowBuilder) InnerSizeConstraints(constraints rt.WindowSizeConstraints) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.InnerSizeConstraints(constraints) })
}
func (b *WebviewWindowBuilder) Resizable(resizable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Resizable(resizable) })
}
func (b *WebviewWindowBuilder) Title(title string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Title(title) })
}
func (b *WebviewWindowBuilder) Focusable(focusable bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Focusable(focusable) })
}
func (b *WebviewWindowBuilder) Visible(visible bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Visible(visible) })
}
func (b *WebviewWindowBuilder) Theme(theme *tauriutils.Theme) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.Theme(theme) })
}
func (b *WebviewWindowBuilder) ContentProtected(protected bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.ContentProtected(protected) })
}
func (b *WebviewWindowBuilder) AcceptFirstMouse(accept bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.AcceptFirstMouse(accept) })
}
func (b *WebviewWindowBuilder) InitializationScript(script string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.InitializationScript(script) })
}
func (b *WebviewWindowBuilder) InitializationScriptForAllFrames(script string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.InitializationScriptForAllFrames(script) })
}
func (b *WebviewWindowBuilder) UserAgent(userAgent string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.UserAgent(userAgent) })
}
func (b *WebviewWindowBuilder) AdditionalBrowserArgs(additionalArgs string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.AdditionalBrowserArgs(additionalArgs) })
}
func (b *WebviewWindowBuilder) DataDirectory(dataDirectory string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.DataDirectory(dataDirectory) })
}
func (b *WebviewWindowBuilder) DisableDragDropHandler() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.DisableDragDropHandler() })
}
func (b *WebviewWindowBuilder) EnableClipboardAccess() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.EnableClipboardAccess() })
}
func (b *WebviewWindowBuilder) Incognito(incognito bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.Incognito(incognito) })
}
func (b *WebviewWindowBuilder) AutoResize() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.AutoResize() })
}
func (b *WebviewWindowBuilder) ProxyURL(url *url.URL) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.ProxyURL(url) })
}
func (b *WebviewWindowBuilder) Transparent(transparent bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		if runtime.GOOS != "ios" && runtime.GOOS != "android" {
			s.win = s.win.Transparent(transparent)
		}
		s.view = s.view.Transparent(transparent)
	})
}
func (b *WebviewWindowBuilder) ZoomHotkeysEnabled(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.ZoomHotkeysEnabled(enabled) })
}
func (b *WebviewWindowBuilder) BrowserExtensionsEnabled(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.BrowserExtensionsEnabled(enabled) })
}
func (b *WebviewWindowBuilder) BrowserAcceleratorKeys(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.BrowserAcceleratorKeys(enabled) })
}
func (b *WebviewWindowBuilder) ExtensionsPath(v string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.ExtensionsPath(v) })
}
func (b *WebviewWindowBuilder) DataStoreIdentifier(v [16]byte) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.DataStoreIdentifier(v) })
}
func (b *WebviewWindowBuilder) ProfileIdentifier(v [16]byte) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.ProfileIdentifier(v) })
}
func (b *WebviewWindowBuilder) UseHTTPSScheme(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.UseHTTPSScheme(enabled) })
}
func (b *WebviewWindowBuilder) Devtools(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.Devtools(enabled) })
}
func (b *WebviewWindowBuilder) BackgroundColor(color Color) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) {
		s.win = s.win.BackgroundColor(color)
		s.view = s.view.BackgroundColor(color)
	})
}
func (b *WebviewWindowBuilder) BackgroundThrottling(policy tauriutils.BackgroundThrottlingPolicy) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.BackgroundThrottling(policy) })
}
func (b *WebviewWindowBuilder) DisableJavaScript() *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.DisableJavaScript() })
}
func (b *WebviewWindowBuilder) ScrollBarStyle(style rt.ScrollBarStyle) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.ScrollBarStyle(style) })
}
func (b *WebviewWindowBuilder) GeneralAutofillEnabled(enabled bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.GeneralAutofillEnabled(enabled) })
}
func (b *WebviewWindowBuilder) WithInputAccessoryViewBuilder(v rt.InputAccessoryViewBuilder) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.WithInputAccessoryViewBuilder(v) })
}
func (b *WebviewWindowBuilder) LimitNavigationsToAppBoundDomains(limitNavigations bool) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.view = s.view.LimitNavigationsToAppBoundDomains(limitNavigations) })
}
func (b *WebviewWindowBuilder) WithEnvironment(v rt.NativeRef) *WebviewWindowBuilder {
	s := b.take()
	if s == nil {
		v.Release()
		return nil
	}
	s.view = s.view.WithEnvironment(v)
	return ownWindowView(s)
}
func (b *WebviewWindowBuilder) WithRelatedView(v rt.NativeRef) *WebviewWindowBuilder {
	s := b.take()
	if s == nil {
		v.Release()
		return nil
	}
	s.view = s.view.WithRelatedView(v)
	return ownWindowView(s)
}
func (b *WebviewWindowBuilder) WithWebviewConfiguration(v rt.NativeRef) *WebviewWindowBuilder {
	s := b.take()
	if s == nil {
		v.Release()
		return nil
	}
	s.view = s.view.WithWebviewConfiguration(v)
	return ownWindowView(s)
}
func (b *WebviewWindowBuilder) ActivityName(className string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.ActivityName(className) })
}
func (b *WebviewWindowBuilder) CreatedByActivityName(className string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.CreatedByActivityName(className) })
}
func (b *WebviewWindowBuilder) RequestedBySceneIdentifier(id string) *WebviewWindowBuilder {
	return b.change(func(s *windowViewOptions) { s.win = s.win.RequestedBySceneIdentifier(id) })
}
func (w *WebviewWindow) RunOnMainThread(f func()) error { return w.Webview.RunOnMainThread(f) }
func (w *WebviewWindow) Label() string                  { return w.Webview.Label() }
func (w *WebviewWindow) OnWindowEvent(f func(WindowEvent)) rt.WindowEventID {
	return w.Window.OnWindowEvent(f)
}
func (w *WebviewWindow) OnWebviewEvent(f func(WebviewEvent))    { w.Webview.OnWebviewEvent(f) }
func (w *WebviewWindow) OnMenuEvent(f func(*Window, MenuEvent)) { w.Window.OnMenuEvent(f) }
func (w *WebviewWindow) Menu() *Menu                            { return w.Window.Menu() }
func (w *WebviewWindow) SetMenu(menu *Menu) (*Menu, error)      { return w.Window.SetMenu(menu) }
func (w *WebviewWindow) RemoveMenu() (*Menu, error)             { return w.Window.RemoveMenu() }
func (w *WebviewWindow) HideMenu() error                        { return w.Window.HideMenu() }
func (w *WebviewWindow) ShowMenu() error                        { return w.Window.ShowMenu() }
func (w *WebviewWindow) IsMenuVisible() (bool, error)           { return w.Window.IsMenuVisible() }
func (w *WebviewWindow) PopupMenu(menu ContextMenu) error       { return w.Window.PopupMenu(menu) }
func (w *WebviewWindow) PopupMenuAt(menu ContextMenu, position dpi.Position) error {
	return w.Window.PopupMenuAt(menu, position)
}
func (w *WebviewWindow) ScaleFactor() (float64, error) { return w.Window.ScaleFactor() }
func (w *WebviewWindow) InnerPosition() (dpi.PhysicalPosition, error) {
	return w.Window.InnerPosition()
}
func (w *WebviewWindow) OuterPosition() (dpi.PhysicalPosition, error) {
	return w.Window.OuterPosition()
}
func (w *WebviewWindow) InnerSize() (dpi.PhysicalSize, error) { return w.Window.InnerSize() }
func (w *WebviewWindow) OuterSize() (dpi.PhysicalSize, error) { return w.Window.OuterSize() }
func (w *WebviewWindow) IsFullscreen() (bool, error)          { return w.Window.IsFullscreen() }
func (w *WebviewWindow) IsMinimized() (bool, error)           { return w.Window.IsMinimized() }
func (w *WebviewWindow) IsMaximized() (bool, error)           { return w.Window.IsMaximized() }
func (w *WebviewWindow) IsFocused() (bool, error)             { return w.Window.IsFocused() }
func (w *WebviewWindow) IsDecorated() (bool, error)           { return w.Window.IsDecorated() }
func (w *WebviewWindow) IsResizable() (bool, error)           { return w.Window.IsResizable() }
func (w *WebviewWindow) IsEnabled() (bool, error)             { return w.Window.IsEnabled() }
func (w *WebviewWindow) IsAlwaysOnTop() (bool, error)         { return w.Window.IsAlwaysOnTop() }
func (w *WebviewWindow) IsMaximizable() (bool, error)         { return w.Window.IsMaximizable() }
func (w *WebviewWindow) IsMinimizable() (bool, error)         { return w.Window.IsMinimizable() }
func (w *WebviewWindow) IsClosable() (bool, error)            { return w.Window.IsClosable() }
func (w *WebviewWindow) IsVisible() (bool, error)             { return w.Window.IsVisible() }
func (w *WebviewWindow) Title() (string, error)               { return w.Window.Title() }
func (w *WebviewWindow) CurrentMonitor() (*Monitor, error)    { return w.Window.CurrentMonitor() }
func (w *WebviewWindow) PrimaryMonitor() (*Monitor, error)    { return w.Window.PrimaryMonitor() }
func (w *WebviewWindow) MonitorFromPoint(x, y float64) (*Monitor, error) {
	return w.Window.MonitorFromPoint(x, y)
}
func (w *WebviewWindow) AvailableMonitors() ([]Monitor, error) { return w.Window.AvailableMonitors() }
func (w *WebviewWindow) NSWindow() (uintptr, error)            { return w.Window.NSWindow() }
func (w *WebviewWindow) NSView() (uintptr, error)              { return w.Window.NSView() }
func (w *WebviewWindow) HWND() (uintptr, error)                { return w.Window.HWND() }
func (w *WebviewWindow) GTKWindow() (any, error)               { return w.Window.GTKWindow() }
func (w *WebviewWindow) DefaultVBox() (any, error)             { return w.Window.DefaultVBox() }
func (w *WebviewWindow) ActivityName() (string, error)         { return w.Window.ActivityName() }
func (w *WebviewWindow) Theme() (tauriutils.Theme, error)      { return w.Window.Theme() }
func (w *WebviewWindow) CursorPosition() (dpi.PhysicalPositionF64, error) {
	return w.Webview.CursorPosition()
}
func (w *WebviewWindow) Center() error { return w.Window.Center() }
func (w *WebviewWindow) RequestUserAttention(requestType *rt.UserAttentionType) error {
	return w.Window.RequestUserAttention(requestType)
}
func (w *WebviewWindow) SetMaximizable(maximizable bool) error {
	return w.Window.SetMaximizable(maximizable)
}
func (w *WebviewWindow) SetMinimizable(minimizable bool) error {
	return w.Window.SetMinimizable(minimizable)
}
func (w *WebviewWindow) SetClosable(closable bool) error { return w.Window.SetClosable(closable) }
func (w *WebviewWindow) Maximize() error                 { return w.Window.Maximize() }
func (w *WebviewWindow) Unmaximize() error               { return w.Window.Unmaximize() }
func (w *WebviewWindow) Minimize() error                 { return w.Window.Minimize() }
func (w *WebviewWindow) Unminimize() error               { return w.Window.Unminimize() }
func (w *WebviewWindow) SetDecorations(decorations bool) error {
	return w.Window.SetDecorations(decorations)
}
func (w *WebviewWindow) SetShadow(enable bool) error { return w.Window.SetShadow(enable) }
func (w *WebviewWindow) SetEffects(effects *tauriutils.WindowEffectsConfig) error {
	return w.Window.SetEffects(effects)
}
func (w *WebviewWindow) SetAlwaysOnBottom(alwaysOnBottom bool) error {
	return w.Window.SetAlwaysOnBottom(alwaysOnBottom)
}
func (w *WebviewWindow) SetAlwaysOnTop(alwaysOnTop bool) error {
	return w.Window.SetAlwaysOnTop(alwaysOnTop)
}
func (w *WebviewWindow) SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) error {
	return w.Window.SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces)
}
func (w *WebviewWindow) SetFullscreen(fullscreen bool) error {
	return w.Window.SetFullscreen(fullscreen)
}
func (w *WebviewWindow) SetFullscreenOnMonitor(position dpi.PhysicalPositionF64) error {
	return w.Window.SetFullscreenOnMonitor(position)
}
func (w *WebviewWindow) SetSimpleFullscreen(enable bool) error {
	return w.Window.SetSimpleFullscreen(enable)
}
func (w *WebviewWindow) SetIcon(icon image.Image) error { return w.Window.SetIcon(icon) }
func (w *WebviewWindow) SetSkipTaskbar(skip bool) error { return w.Window.SetSkipTaskbar(skip) }
func (w *WebviewWindow) SetCursorGrab(grab bool) error  { return w.Window.SetCursorGrab(grab) }
func (w *WebviewWindow) SetCursorVisible(visible bool) error {
	return w.Window.SetCursorVisible(visible)
}
func (w *WebviewWindow) SetCursorIcon(icon rt.CursorIcon) error { return w.Window.SetCursorIcon(icon) }
func (w *WebviewWindow) SetCursorPosition(position dpi.Position) error {
	return w.Window.SetCursorPosition(position)
}
func (w *WebviewWindow) SetIgnoreCursorEvents(ignore bool) error {
	return w.Window.SetIgnoreCursorEvents(ignore)
}
func (w *WebviewWindow) StartDragging() error                   { return w.Window.StartDragging() }
func (w *WebviewWindow) SetOverlayIcon(icon *image.Image) error { return w.Window.SetOverlayIcon(icon) }
func (w *WebviewWindow) SetBadgeCount(count *int64) error       { return w.Window.SetBadgeCount(count) }
func (w *WebviewWindow) SetBadgeLabel(label *string) error      { return w.Window.SetBadgeLabel(label) }
func (w *WebviewWindow) SetProgressBar(progressState ProgressBarState) error {
	return w.Window.SetProgressBar(progressState)
}
func (w *WebviewWindow) SetTitleBarStyle(style tauriutils.TitleBarStyle) error {
	return w.Window.SetTitleBarStyle(style)
}
func (w *WebviewWindow) SetResizable(resizable bool) error { return w.Window.SetResizable(resizable) }
func (w *WebviewWindow) SetEnabled(enabled bool) error     { return w.Window.SetEnabled(enabled) }
func (w *WebviewWindow) SetTitle(title string) error       { return w.Window.SetTitle(title) }
func (w *WebviewWindow) Show() error                       { return w.Window.Show() }
func (w *WebviewWindow) Hide() error                       { return w.Window.Hide() }
func (w *WebviewWindow) Close() error                      { return w.Window.Close() }
func (w *WebviewWindow) Destroy() error                    { return w.Window.Destroy() }
func (w *WebviewWindow) SetContentProtected(protected bool) error {
	return w.Window.SetContentProtected(protected)
}
func (w *WebviewWindow) SetSize(size dpi.Size) error    { return w.Window.SetSize(size) }
func (w *WebviewWindow) SetMinSize(size dpi.Size) error { return w.Window.SetMinSize(size) }
func (w *WebviewWindow) SetMaxSize(size dpi.Size) error { return w.Window.SetMaxSize(size) }
func (w *WebviewWindow) SetSizeConstraints(constraints rt.WindowSizeConstraints) error {
	return w.Window.SetSizeConstraints(constraints)
}
func (w *WebviewWindow) SetPosition(position dpi.Position) error {
	return w.Window.SetPosition(position)
}
func (w *WebviewWindow) SetFocus() error                        { return w.Window.SetFocus() }
func (w *WebviewWindow) SetFocusable(focusable bool) error      { return w.Window.SetFocusable(focusable) }
func (w *WebviewWindow) SetTheme(theme *tauriutils.Theme) error { return w.Window.SetTheme(theme) }
func (w *WebviewWindow) Print() error                           { return w.Webview.Print() }
func (w *WebviewWindow) WithWebview(f func(PlatformWebview), dropped ...func()) error {
	return w.Webview.WithWebview(f, dropped...)
}
func (w *WebviewWindow) URL() (*url.URL, error)      { return w.Webview.URL() }
func (w *WebviewWindow) Navigate(url *url.URL) error { return w.Webview.Navigate(url) }
func (w *WebviewWindow) Reload() error               { return w.Webview.Reload() }
func (w *WebviewWindow) ConvertFileSrc(file string, scheme *string) (string, error) {
	return w.Webview.ConvertFileSrc(file, scheme)
}
func (w *WebviewWindow) OnMessage(req ipc.InvokeRequest, reply ipc.OwnedInvokeResponder) {
	w.Webview.OnMessage(req, reply)
}
func (w *WebviewWindow) Eval(script string) error { return w.Webview.Eval(script) }
func (w *WebviewWindow) EvalWithCallback(script string, callback func(string)) error {
	return w.Webview.EvalWithCallback(script, callback)
}
func (w *WebviewWindow) OpenDevtools()                     { w.Webview.OpenDevtools() }
func (w *WebviewWindow) CloseDevtools()                    { w.Webview.CloseDevtools() }
func (w *WebviewWindow) IsDevtoolsOpen() bool              { return w.Webview.IsDevtoolsOpen() }
func (w *WebviewWindow) SetZoom(scaleFactor float64) error { return w.Webview.SetZoom(scaleFactor) }
func (w *WebviewWindow) ClearAllBrowsingData() error       { return w.Webview.ClearAllBrowsingData() }
func (w *WebviewWindow) CookiesForURL(url *url.URL) ([]rt.Cookie, error) {
	return w.Webview.CookiesForURL(url)
}
func (w *WebviewWindow) Cookies() ([]rt.Cookie, error)       { return w.Webview.Cookies() }
func (w *WebviewWindow) SetCookie(cookie rt.Cookie) error    { return w.Webview.SetCookie(cookie) }
func (w *WebviewWindow) DeleteCookie(cookie rt.Cookie) error { return w.Webview.DeleteCookie(cookie) }
func (w *WebviewWindow) SceneIdentifier() (string, error)    { return w.Window.SceneIdentifier() }

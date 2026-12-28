// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/mod.rs, without what is in mod_create.go and mod_cookie.go. As Tauri
// has it, with the feature x11; what the feature devtools adds is there too. The spans of the feature tracing
// are not.

package webkitgtk

import (
	"fmt"
	"math"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// XlibWindowHandle is raw_window_handle::XlibWindowHandle: what wry.HasWindowHandle.WindowHandle returns for a
// window of X11.
type XlibWindowHandle struct{ Window uintptr }

// x11Data is X11Data.
type x11Data struct {
	destroyWindow bool
	isChild       bool
	x11Display    uintptr // of GDK
	x11Window     uintptr // made here for a child, else the window of the application
	gtkWindow     ID      // owned
}

// close is Drop for X11Data.
//
// Starting with wry 0.58.2, only a child created here belongs to the web view.
func (x *x11Data) close() {
	if x.destroyWindow {
		sys.X11DestroyWindow(x.x11Display, x.x11Window)
	}
	sys.WindowClose(x.gtkWindow)
	sys.Unref(take(&x.gtkWindow))
}

// pendingScripts are the scripts that wait for the first page: Arc<Mutex<Option<Vec<String>>>>.
type pendingScripts struct {
	mu      sync.Mutex
	scripts []string
	waiting bool // Some
}

// push adds a script, unless the first page has been committed.
func (p *pendingScripts) push(js string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.waiting {
		p.scripts = append(p.scripts, js)
	}
	return p.waiting
}

// take returns the scripts that waited. After that, Eval runs scripts at once.
func (p *pendingScripts) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	scripts := p.scripts
	p.scripts, p.waiting = nil, false
	return scripts
}

// InnerWebView is the InnerWebView of upstream. All methods but ID are for the thread of GTK and return
// wry.NotMainThreadError elsewhere, which Rust does not compile. After Close they return ErrWebViewClosed.
//
// Copies of the value are the same web view: what it owns is behind one pointer, so it is given back once.
// Rust forbids the copy. The zero value is a closed web view.
type InnerWebView struct{ *innerWebView }

type innerWebView struct {
	id              string
	webview         ID // owned
	isInspectorOpen bool
	pendingScripts  *pendingScripts
	isInFixedParent bool // wry 0.57 used only the initial parent
	fixedLayout     bool // wry 0.58 follows the current parent
	x11             *x11Data

	closed bool // not in upstream
}

var (
	_ wry.InnerWebView      = (*InnerWebView)(nil)
	_ wry.WebViewExtUnix    = (*InnerWebView)(nil)
	_ wry.WebViewBackend    = Backend{}
	_ wry.WebViewGTKBackend = Backend{}
)

// enter runs a method. The web view stays alive until it returns, also if the application closes it from
// inside.
func (w *InnerWebView) enter(fn func(webview ID) error) error {
	if err := ready(); err != nil {
		return err
	}
	if w.innerWebView == nil || w.closed {
		return ErrWebViewClosed
	}
	webview := sys.Ref(w.webview)
	defer sys.Unref(webview)
	return fn(webview)
}

// do is enter for a method that cannot fail.
func (w *InnerWebView) do(fn func(webview ID)) error {
	return w.enter(func(webview ID) error { fn(webview); return nil })
}

// Close is Drop for InnerWebView. Only the first call does anything, also if a later one comes from inside it.
func (w *InnerWebView) Close() error {
	if err := ready(); err != nil {
		return err
	}
	if w.innerWebView == nil || w.closed {
		return nil
	}
	w.closed = true
	delete(webviewIDs, w.webview)
	forgetSchemeRequests(w.webview)
	sys.WidgetDestroy(w.webview)
	sys.Unref(take(&w.webview))
	if x := w.x11; x != nil {
		w.x11 = nil
		x.close()
	}
	return nil
}

// RawWebView is WebViewExtUnix::webview. It returns an Owned, empty after Close.
func (w *InnerWebView) RawWebView() any {
	var o Owned
	_ = w.do(func(webview ID) { o = NewOwned(sys.Ref(webview)) })
	return o
}

// ID is id.
func (w *InnerWebView) ID() wry.WebViewID {
	if w.innerWebView == nil {
		return ""
	}
	return w.id
}

// Print is print. It runs the loop until the user has answered.
func (w *InnerWebView) Print() error { return w.do(call(webkit.ViewPrint)) }

// call is a method of sys as a function, looked up when it runs.
func call(method func(webkit, ID)) func(ID) { return func(id ID) { method(sys, id) } }

// URL is url.
func (w *InnerWebView) URL() (url string, err error) {
	err = w.do(func(webview ID) { url, _ = sys.ViewURI(webview) })
	return url, err
}

// Eval is eval. callback gets the result as JSON, or "" for a script that failed, or has a result without a form in
// JSON.
//
// Upstream quirk: a script that comes before the first page waits for it, and its callback is never called.
func (w *InnerWebView) Eval(js string, callback func(string)) error {
	return w.do(func(webview ID) {
		if w.pendingScripts.push(js) {
			return
		}
		sys.ViewRunJavaScript(webview, js, func(result string) {
			defer recoverCallback("run_javascript")
			if callback != nil {
				callback(result)
			}
		})
	})
}

// init adds a script to every page that is loaded from now on.
func (w *innerWebView) init(js string, forMainOnly bool) error {
	manager := sys.ViewUserContentManager(w.webview)
	if manager == 0 {
		return wry.InitScriptError{}
	}
	sys.ContentManagerAddScript(manager, js, forMainOnly)
	return nil
}

// OpenDevtools is open_devtools.
func (w *InnerWebView) OpenDevtools() {
	_ = w.do(func(webview ID) {
		if inspector := sys.ViewInspector(webview); inspector != 0 {
			sys.InspectorShow(inspector)
			// `bring-to-front` is not received in this case
			w.isInspectorOpen = true
		}
	})
}

// CloseDevtools is close_devtools.
func (w *InnerWebView) CloseDevtools() {
	_ = w.do(func(webview ID) {
		if inspector := sys.ViewInspector(webview); inspector != 0 {
			sys.InspectorClose(inspector)
		}
	})
}

// IsDevtoolsOpen is is_devtools_open.
func (w *InnerWebView) IsDevtoolsOpen() (open bool) {
	_ = w.do(func(ID) { open = w.isInspectorOpen })
	return open
}

// Zoom is zoom.
func (w *InnerWebView) Zoom(scaleFactor float64) error {
	return w.do(func(webview ID) { sys.ViewSetZoomLevel(webview, scaleFactor) })
}

// SetBackgroundColor is set_background_color.
func (w *InnerWebView) SetBackgroundColor(color wry.RGBA) error {
	return w.do(func(webview ID) { setBackgroundColor(webview, color) })
}

func setBackgroundColor(webview ID, c wry.RGBA) {
	sys.ViewSetBackgroundColor(webview, float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

// LoadURL is load_url.
func (w *InnerWebView) LoadURL(url string) error {
	return w.do(func(webview ID) { sys.ViewLoadURI(webview, url) })
}

// LoadURLWithHeaders is load_url_with_headers.
func (w *InnerWebView) LoadURLWithHeaders(url string, headers *wry.HeaderMap) error {
	return w.do(func(webview ID) { sys.ViewLoadRequest(webview, url, headerPairs(headers)) })
}

// LoadHTML is load_html.
func (w *InnerWebView) LoadHTML(html string) error {
	return w.do(func(webview ID) { sys.ViewLoadHTML(webview, html) })
}

// Reload is reload.
func (w *InnerWebView) Reload() error { return w.do(call(webkit.ViewReload)) }

// GoForward is go_forward.
func (w *InnerWebView) GoForward() error { return w.do(call(webkit.ViewGoForward)) }

// GoBack is go_back.
func (w *InnerWebView) GoBack() error { return w.do(call(webkit.ViewGoBack)) }

// CanGoForward is can_go_forward.
func (w *InnerWebView) CanGoForward() (can bool, err error) {
	err = w.do(func(webview ID) { can = sys.ViewCanGoForward(webview) })
	return can, err
}

// CanGoBack is can_go_back.
func (w *InnerWebView) CanGoBack() (can bool, err error) {
	err = w.do(func(webview ID) { can = sys.ViewCanGoBack(webview) })
	return can, err
}

// ClearAllBrowsingData is clear_all_browsing_data. It does not wait until the data is gone.
//
// Upstream quirk: the data belongs to the web context, so every web view of it loses its data.
func (w *InnerWebView) ClearAllBrowsingData() error {
	return w.do(func(webview ID) {
		if context := sys.ViewContext(webview); context != 0 {
			if manager := sys.ContextWebsiteDataManager(context); manager != 0 {
				sys.DataManagerClearAll(manager)
			}
		}
	})
}

// Bounds is bounds.
//
// Upstream quirks: with an X11 window the physical pixels are called logical ones, and a web view in a
// container is always at 0, 0.
func (w *InnerWebView) Bounds() (rect wry.Rect, err error) {
	rect = wry.DefaultRect()
	err = w.do(func(webview ID) {
		if x := w.x11; x != nil {
			if g, ok := sys.X11WindowGeometry(x.x11Display, x.x11Window); ok {
				rect.Position = tao.LogicalPosition{X: float64(g.X), Y: float64(g.Y)}
				rect.Size = wry.LogicalSize{Width: float64(g.Width), Height: float64(g.Height)}
			}
			return
		}
		if p := w.fixedParent(webview); p != 0 {
			x, y, width, height := sys.FixedBounds(p, webview)
			rect.Position = tao.LogicalPosition{X: float64(x), Y: float64(y)}
			rect.Size = wry.LogicalSize{Width: float64(width), Height: float64(height)}
			return
		}
		width, height := sys.WidgetAllocatedSize(webview)
		rect.Size = wry.LogicalSize{Width: float64(width), Height: float64(height)}
	})
	return rect, err
}

func (w *InnerWebView) fixedParent(webview ID) ID {
	if w.fixedLayout {
		if p := sys.WidgetParent(webview); p != 0 && sys.TypeName(p) == "GtkFixed" {
			return p
		}
	}
	return 0
}

// SetBounds is set_bounds.
//
// Upstream quirk: a web view in a container that is not a GtkFixed stays as it is.
func (w *InnerWebView) SetBounds(bounds wry.Rect) error {
	return w.enter(func(webview ID) error {
		x, y, width, height, err := toLogical(bounds, float64(sys.WidgetScaleFactor(webview)))
		if err != nil {
			return err
		}
		if x11 := w.x11; x11 != nil {
			window := sys.Ref(x11.gtkWindow)
			defer sys.Unref(window)
			sys.WindowMove(window, x, y)
			sys.WindowResize(window, width, height)
			sys.WidgetSizeAllocate(window, 0, 0, width, height)
		}
		if p := w.fixedParent(webview); p != 0 {
			sys.WidgetSetSizeRequest(webview, width, height)
			sys.FixedMove(p, webview, x, y)
		} else if !w.fixedLayout && w.isInFixedParent {
			sys.WidgetSizeAllocate(webview, x, y, width, height)
		}
		return nil
	})
}

// toLogical is to_logical::<i32> of both parts.
func toLogical(bounds wry.Rect, scaleFactor float64) (x, y, width, height int32, err error) {
	var position dpi.LogicalPositionI32
	switch p := bounds.Position.(type) {
	case tao.LogicalPosition:
		position = dpi.LogicalPosition(p).CastI32()
	case tao.PhysicalPosition:
		position, err = dpi.PhysicalPosition(p).ToLogicalI32(scaleFactor)
	default:
		err = fmt.Errorf("unknown position %T", p)
	}
	if err != nil {
		return 0, 0, 0, 0, err
	}
	var size dpi.LogicalSizeI32
	switch s := bounds.Size.(type) {
	case wry.LogicalSize:
		size = dpi.LogicalSize(s).CastI32()
	case wry.PhysicalSize:
		size, err = dpi.PhysicalSize(s).ToLogicalI32(scaleFactor)
	default:
		err = fmt.Errorf("unknown size %T", s)
	}
	return position.X, position.Y, size.Width, size.Height, err
}

func (w *innerWebView) setVisibleX11(visible bool) {
	if x := w.x11; x != nil && x.isChild {
		if visible {
			sys.X11MapWindow(x.x11Display, x.x11Window)
		} else {
			sys.X11UnmapWindow(x.x11Display, x.x11Window)
		}
	}
}

func (w *innerWebView) setVisibleGTK(visible bool) {
	if x := w.x11; x != nil && x.isChild {
		if visible {
			sys.WidgetShowAll(x.gtkWindow)
		} else {
			sys.WidgetHide(x.gtkWindow)
		}
	}
}

// SetVisible is set_visible.
func (w *InnerWebView) SetVisible(visible bool) error {
	return w.do(func(webview ID) {
		w.setVisibleX11(visible)
		if visible {
			sys.WidgetShowAll(webview)
		} else {
			sys.WidgetHide(webview)
		}
		w.setVisibleGTK(visible) // does nothing if the application has closed the web view meanwhile
	})
}

// Focus is focus.
func (w *InnerWebView) Focus() error { return w.do(call(webkit.WidgetGrabFocus)) }

// FocusParent is focus_parent.
func (w *InnerWebView) FocusParent() error { return w.do(call(webkit.ParentWindowFocus)) }

// ReparentWidget is reparent. The container is an Owned, or the address of the object; it is only borrowed.
//
// wry 0.58 keeps the position across fixed parents and drops the size request outside one.
func (w *InnerWebView) ReparentWidget(container any) error {
	return w.enter(func(webview ID) error {
		target := widget(container)
		if target == 0 || !sys.IsContainer(target) {
			return ErrNotAContainer
		}
		parent := sys.WidgetParent(webview)
		if parent == 0 || !sys.IsContainer(parent) {
			return nil
		}
		target = sys.Ref(target)
		defer sys.Unref(target)
		_, fixed := container.(FixedContainer)
		w.fixedLayout = w.fixedLayout || fixed
		var x, y int32
		old := w.fixedParent(webview)
		if old != 0 {
			x, y, _, _ = sys.FixedBounds(old, webview)
		}
		sys.ContainerRemove(parent, webview)
		if w.closed {
			return ErrWebViewClosed // the application closed it as it was taken out
		}
		kind := sys.TypeName(target)
		if old != 0 && kind != "GtkFixed" {
			sys.WidgetSetSizeRequest(webview, -1, -1)
		}
		switch kind {
		case "GtkBox":
			sys.BoxPackStart(target, webview)
		case "GtkFixed":
			sys.FixedPut(target, webview, x, y)
		default:
			sys.ContainerAdd(target, webview)
		}
		return nil
	})
}

// platformWebViewVersion is platform_webview_version.
func platformWebViewVersion() (string, error) {
	if sys == nil {
		return "", ErrNotLoaded
	}
	major, minor, patch := sys.Version()
	return fmt.Sprintf("%d.%d.%d", major, minor, patch), nil
}

// scaleFactorFromX11 is scale_factor_from_x11. Upstream crashes if there is no such window.
func scaleFactorFromX11(display, parent uintptr) (float64, error) {
	const baseDPI = 96
	g, ok := sys.X11WindowGeometry(display, parent)
	if !ok {
		return 0, ErrNoWindow
	}
	scaleFactor := float64(g.ScreenWidth) * 25.4 / float64(g.ScreenMillis) / baseDPI
	if math.IsNaN(scaleFactor) {
		scaleFactor = 0 // refused by dpi, as upstream
	}
	return scaleFactor, nil
}

// Backend is this package for wry.SetBackend.
type Backend struct{}

// New implements wry.WebViewBackend.
func (Backend) New(window wry.HasWindowHandle, attrs *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return result(New(window, attrs, platform))
}

// NewAsChild implements wry.WebViewBackend.
func (Backend) NewAsChild(window wry.HasWindowHandle, attrs *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return result(NewAsChild(window, attrs, platform))
}

// NewGTK implements wry.WebViewGTKBackend.
func (Backend) NewGTK(container any, attrs *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return result(NewGTK(container, attrs, platform))
}

func result(w *InnerWebView, err error) (wry.InnerWebView, error) {
	if err != nil {
		return nil, err // not a nil *InnerWebView in an interface
	}
	return w, nil
}

// WebViewVersion implements wry.WebViewBackend.
func (Backend) WebViewVersion() (string, error) { return platformWebViewVersion() }

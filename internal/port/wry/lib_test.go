// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests for lib.go (carries over upstream tests::should_get_webview_version
// via a fake backend and adds tests for defaults, conversions, header/URL
// handling, builder semantics, and WebView forwarding).

package wry

import (
	"errors"
	"math"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

type fakeWindowHandle struct{ h any }

func (f fakeWindowHandle) WindowHandle() (any, error) { return f.h, nil }

type fakeInnerWebView struct {
	id         WebViewID
	calls      []string
	evalNilCB  bool
	lastCBRes  string
	devtools   bool
	lastBounds Rect
	lastColor  RGBA
	lastHeader HeaderMap
}

func (f *fakeInnerWebView) log(s string)         { f.calls = append(f.calls, s) }
func (f *fakeInnerWebView) ID() WebViewID        { f.log("ID"); return f.id }
func (f *fakeInnerWebView) URL() (string, error) { f.log("URL"); return "https://example.com", nil }
func (f *fakeInnerWebView) Eval(js string, cb func(string)) error {
	f.log("Eval:" + js)
	f.evalNilCB = cb == nil
	if cb != nil {
		cb(`"ok"`)
	}
	return nil
}
func (f *fakeInnerWebView) Print() error { f.log("Print"); return nil }
func (f *fakeInnerWebView) CookiesForURL(u string) ([]*http.Cookie, error) {
	f.log("CookiesForURL:" + u)
	return nil, nil
}
func (f *fakeInnerWebView) Cookies() ([]*http.Cookie, error) { f.log("Cookies"); return nil, nil }
func (f *fakeInnerWebView) SetCookie(c *http.Cookie) error   { f.log("SetCookie:" + c.Name); return nil }
func (f *fakeInnerWebView) DeleteCookie(c *http.Cookie) error {
	f.log("DeleteCookie:" + c.Name)
	return nil
}
func (f *fakeInnerWebView) OpenDevtools()        { f.log("OpenDevtools"); f.devtools = true }
func (f *fakeInnerWebView) CloseDevtools()       { f.log("CloseDevtools"); f.devtools = false }
func (f *fakeInnerWebView) IsDevtoolsOpen() bool { f.log("IsDevtoolsOpen"); return f.devtools }
func (f *fakeInnerWebView) Zoom(s float64) error { f.log("Zoom"); return nil }
func (f *fakeInnerWebView) SetBackgroundColor(c RGBA) error {
	f.log("SetBackgroundColor")
	f.lastColor = c
	return nil
}
func (f *fakeInnerWebView) LoadURL(u string) error      { f.log("LoadURL:" + u); return nil }
func (f *fakeInnerWebView) Reload() error               { f.log("Reload"); return nil }
func (f *fakeInnerWebView) GoForward() error            { f.log("GoForward"); return nil }
func (f *fakeInnerWebView) GoBack() error               { f.log("GoBack"); return nil }
func (f *fakeInnerWebView) CanGoForward() (bool, error) { f.log("CanGoForward"); return true, nil }
func (f *fakeInnerWebView) CanGoBack() (bool, error)    { f.log("CanGoBack"); return false, nil }
func (f *fakeInnerWebView) LoadURLWithHeaders(u string, h HeaderMap) error {
	f.log("LoadURLWithHeaders:" + u)
	f.lastHeader = h
	return nil
}
func (f *fakeInnerWebView) LoadHTML(html string) error  { f.log("LoadHTML:" + html); return nil }
func (f *fakeInnerWebView) ClearAllBrowsingData() error { f.log("ClearAllBrowsingData"); return nil }
func (f *fakeInnerWebView) Bounds() (Rect, error)       { f.log("Bounds"); return f.lastBounds, nil }
func (f *fakeInnerWebView) SetBounds(r Rect) error      { f.log("SetBounds"); f.lastBounds = r; return nil }
func (f *fakeInnerWebView) SetVisible(v bool) error     { f.log("SetVisible"); return nil }
func (f *fakeInnerWebView) Focus() error                { f.log("Focus"); return nil }
func (f *fakeInnerWebView) FocusParent() error          { f.log("FocusParent"); return nil }

type fakeBackend struct {
	version    string
	versionErr error
	newCalls   int
	childCalls int
	lastAttrs  *WebViewAttributes
	lastPlat   *PlatformSpecificWebViewAttributes
	inner      *fakeInnerWebView
}

func (b *fakeBackend) New(_ HasWindowHandle, a *WebViewAttributes, p *PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	b.newCalls++
	b.lastAttrs = a
	b.lastPlat = p
	return b.inner, nil
}
func (b *fakeBackend) NewAsChild(_ HasWindowHandle, a *WebViewAttributes, p *PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	b.childCalls++
	b.lastAttrs = a
	b.lastPlat = p
	return b.inner, nil
}
func (b *fakeBackend) WebViewVersion() (string, error) {
	return b.version, b.versionErr
}

type fakeGTKBackend struct {
	fakeBackend
	gtkCalls int
}

func (b *fakeGTKBackend) NewGTK(_ any, a *WebViewAttributes, p *PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	b.gtkCalls++
	b.lastAttrs = a
	b.lastPlat = p
	return b.inner, nil
}

// Upstream test: tests::should_get_webview_version (run against a fake backend
// because slice 4 implements no platform backend).
func TestShouldGetWebViewVersion(t *testing.T) {
	prev := currentBackend()
	t.Cleanup(func() { SetBackend(prev) })

	SetBackend(nil)
	if _, err := WebViewVersion(); !errors.Is(err, errNoWebViewBackend) {
		t.Fatalf("expected errNoWebViewBackend, got %v", err)
	}

	SetBackend(&fakeBackend{version: "123.0.0.0"})
	got, err := WebViewVersion()
	if err != nil {
		t.Fatalf("WebViewVersion() unexpected error: %v", err)
	}
	if got != "123.0.0.0" {
		t.Fatalf("WebViewVersion() = %q, want 123.0.0.0", got)
	}
}

func TestSizeToPhysical(t *testing.T) {
	ps, err := (PhysicalSize{Width: 100, Height: 200}).ToPhysical(2.0)
	if err != nil || ps != (tao.PhysicalSize{Width: 100, Height: 200}) {
		t.Fatalf("PhysicalSize.ToPhysical = %v, %v", ps, err)
	}

	got, err := (LogicalSize{Width: 10.5, Height: 2.5}).ToPhysical(1.0)
	if err != nil || got != (tao.PhysicalSize{Width: 11, Height: 3}) {
		t.Fatalf("LogicalSize.ToPhysical rounding half away from zero = %v, %v", got, err)
	}

	// Saturation and NaN handling match Rust float->u32 casts after f64::round.
	sat, err := (LogicalSize{Width: math.NaN(), Height: -5}).ToPhysical(1.0)
	if err != nil || sat != (tao.PhysicalSize{Width: 0, Height: 0}) {
		t.Fatalf("NaN/negative saturation = %v, %v", sat, err)
	}
	hi, err := (LogicalSize{Width: 1e20, Height: math.Inf(1)}).ToPhysical(1.0)
	if err != nil || hi != (tao.PhysicalSize{Width: math.MaxUint32, Height: math.MaxUint32}) {
		t.Fatalf("overflow saturation = %v, %v", hi, err)
	}

	if _, err := (LogicalSize{Width: 1, Height: 1}).ToPhysical(0); err == nil {
		t.Fatal("expected error for zero scale factor")
	}
}

func TestHeaderMapSemantics(t *testing.T) {
	m := NewHeaderMap()
	if !m.IsEmpty() || m.Len() != 0 || m.KeysLen() != 0 {
		t.Fatal("expected new HeaderMap to be empty")
	}

	m.Insert("X-Custom", "first")
	m.Append("x-custom", "second")
	m.Insert("Content-Type", "text/plain")
	// Kelvin sign U+212A must NOT Unicode-fold to ASCII 'k'.
	m.Insert("\u212a-Key", "kelvin")

	if m.Len() != 4 || m.KeysLen() != 3 {
		t.Fatalf("Len=%d KeysLen=%d, want 4, 3", m.Len(), m.KeysLen())
	}
	if v, ok := m.Get("X-CUSTOM"); !ok || v != "first" {
		t.Fatalf("Get(X-CUSTOM) = %q, %v; want first, true", v, ok)
	}
	if !reflect.DeepEqual(m.GetAll("x-custom"), []string{"first", "second"}) {
		t.Fatalf("GetAll = %v", m.GetAll("x-custom"))
	}
	if !m.ContainsKey("\u212a-key") || m.ContainsKey("k-key") {
		t.Fatal("asciiLower must not Unicode-fold U+212A to 'k'")
	}

	cp := m.Clone()
	cp.Insert("x-custom", "mutated")
	if v, _ := m.Get("x-custom"); v != "first" {
		t.Fatalf("Clone did not isolate map: got %q", v)
	}

	// Entries are sorted by lowercased key with insertion order per key.
	entries := m.Entries()
	if len(entries) != 4 ||
		entries[0] != (HeaderEntry{Name: "content-type", Value: "text/plain"}) ||
		entries[1] != (HeaderEntry{Name: "x-custom", Value: "first"}) ||
		entries[2] != (HeaderEntry{Name: "x-custom", Value: "second"}) ||
		entries[3] != (HeaderEntry{Name: "\u212a-key", Value: "kelvin"}) {
		t.Fatalf("unexpected Entries: %+v", entries)
	}

	if v, ok := m.Remove("X-Custom"); !ok || v != "first" {
		t.Fatalf("Remove = %q, %v; want first, true", v, ok)
	}
	if m.ContainsKey("x-custom") {
		t.Fatal("expected x-custom removed")
	}

	// HeaderMapFromHTTP folds colliding keys deterministically (sorted key order).
	h := http.Header{
		"X-Foo": []string{"1", "2"},
		"x-foo": []string{"3"},
	}
	fromHTTP := HeaderMapFromHTTP(h)
	if !reflect.DeepEqual(fromHTTP.GetAll("x-foo"), []string{"1", "2", "3"}) {
		t.Fatalf("HeaderMapFromHTTP = %v", fromHTTP.GetAll("x-foo"))
	}
	roundTrip := fromHTTP.ToHTTPHeader()
	if !reflect.DeepEqual(roundTrip["X-Foo"], []string{"1", "2", "3"}) {
		t.Fatalf("ToHTTPHeader = %v", roundTrip)
	}

	var nilMap HeaderMap
	if nilMap.Clone() != nil || nilMap.ToHTTPHeader() != nil || HeaderMapFromHTTP(nil) != nil {
		t.Fatal("expected nil conversion helpers to preserve nil")
	}
}

func TestDefaults(t *testing.T) {
	dr := DefaultRect()
	wantZeroRect := Rect{
		Position: tao.LogicalPosition{X: 0, Y: 0},
		Size:     LogicalSize{Width: 0, Height: 0},
	}
	if dr != wantZeroRect {
		t.Fatalf("DefaultRect() = %+v, want %+v", dr, wantZeroRect)
	}

	a := DefaultWebViewAttributes()
	if a.ID != nil || a.Context != nil || a.UserAgent != nil || a.BackgroundColor != nil ||
		a.URL != nil || a.Headers != nil || a.HTML != nil || len(a.InitializationScripts) != 0 ||
		a.CustomProtocols == nil || len(a.CustomProtocols) != 0 ||
		a.IPCHandler != nil || a.DragDropHandler != nil || a.NavigationHandler != nil ||
		a.DownloadCompletedHandler != nil || a.NewWindowReqHandler != nil ||
		a.DocumentTitleChangedHandler != nil || a.OnPageLoadHandler != nil ||
		a.ProxyConfig != nil || a.BackgroundThrottling != nil || a.PermissionHandler != nil {
		t.Fatalf("unexpected non-nil/non-empty default field: %+v", a)
	}
	if !a.Visible || !a.Autoplay || !a.Focused || !a.GeneralAutofillEnabled {
		t.Fatalf("expected visible/autoplay/focused/general_autofill_enabled true: %+v", a)
	}
	if a.Transparent || a.Clipboard || a.Devtools || a.ZoomHotkeysEnabled ||
		a.AcceptFirstMouse || a.BackForwardNavigationGesture || a.Incognito || a.JavaScriptDisabled {
		t.Fatalf("expected false default boolean flag set: %+v", a)
	}
	if a.DownloadStartedHandler == nil || !a.DownloadStartedHandler("https://example.com/f", nil) {
		t.Fatal("default DownloadStartedHandler must be non-nil and return true")
	}
	wantBounds := Rect{
		Position: tao.LogicalPosition{X: 0, Y: 0},
		Size:     LogicalSize{Width: 200, Height: 200},
	}
	if a.Bounds == nil || *a.Bounds != wantBounds {
		t.Fatalf("default Bounds = %+v, want %+v", a.Bounds, wantBounds)
	}

	p := DefaultPlatformSpecificWebViewAttributes()
	if !p.AllowLinkPreview || !p.BrowserAcceleratorKeys || !p.DefaultContextMenus {
		t.Fatalf("expected AllowLinkPreview/BrowserAcceleratorKeys/DefaultContextMenus true: %+v", p)
	}
	if p.UseHTTPS || p.ScrollBarStyle != ScrollBarStyleDefault ||
		p.BrowserExtensionsEnabled || p.LimitNavigationsToAppBoundDomains {
		t.Fatalf("unexpected platform default: %+v", p)
	}
}

func TestRequestAsyncResponderOnce(t *testing.T) {
	var calls atomic.Int32
	r := NewRequestAsyncResponder(func(resp Response[[]byte]) {
		calls.Add(1)
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Respond(Response[[]byte]{Status: 200})
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("responder called %d times, want 1", calls.Load())
	}
	var nilResp *RequestAsyncResponder
	nilResp.Respond(Response[[]byte]{Status: 200})
}

func TestBuilderURLHeadersAndScripts(t *testing.T) {
	h := NewHeaderMap()
	h.Insert("X-Token", "secret")

	b := NewWebViewBuilder().WithURLAndHeaders("https://example.com", h)
	h.Insert("X-Token", "mutated")
	if v, _ := b.Attributes().Headers.Get("x-token"); v != "secret" {
		t.Fatalf("WithURLAndHeaders did not clone headers: got %q", v)
	}

	// WithURL clears any previously set headers.
	b.WithURL("https://other.example")
	if *b.Attributes().URL != "https://other.example" || b.Attributes().Headers != nil {
		t.Fatalf("WithURL should reset Headers to nil, got url=%q headers=%v", *b.Attributes().URL, b.Attributes().Headers)
	}

	b.WithHeaders(h)
	if *b.Attributes().URL != "https://other.example" {
		t.Fatal("WithHeaders should not modify URL")
	}
	if v, _ := b.Attributes().Headers.Get("x-token"); v != "mutated" {
		t.Fatalf("WithHeaders got %q, want mutated", v)
	}

	// Empty initialization scripts are ignored.
	b.WithInitializationScript("").
		WithInitializationScript("window.a = 1;").
		WithInitializationScriptForMainOnly("", false).
		WithInitializationScriptForMainOnly("window.b = 2;", false)

	scripts := b.Attributes().InitializationScripts
	if len(scripts) != 2 ||
		scripts[0] != (InitializationScript{Script: "window.a = 1;", ForMainFrameOnly: true}) ||
		scripts[1] != (InitializationScript{Script: "window.b = 2;", ForMainFrameOnly: false}) {
		t.Fatalf("unexpected initialization scripts: %+v", scripts)
	}
}

func TestBuilderCustomProtocolDuplicatesAndFirstErrorWins(t *testing.T) {
	prevCheck := checkContextProtocol
	t.Cleanup(func() { checkContextProtocol = prevCheck })
	checkContextProtocol = func() bool { return false }

	var called []string
	b := NewWebViewBuilder().
		WithCustomProtocol("foo", func(id WebViewID, _ Request[[]byte]) Response[[]byte] {
			called = append(called, "first:"+id)
			return Response[[]byte]{Status: 200, Body: []byte("one")}
		}).
		WithCustomProtocol("foo", func(id WebViewID, _ Request[[]byte]) Response[[]byte] {
			called = append(called, "second:"+id)
			return Response[[]byte]{Status: 200, Body: []byte("two")}
		}).
		WithAsynchronousCustomProtocol("bar", func(id WebViewID, _ Request[[]byte], r *RequestAsyncResponder) {
			called = append(called, "bar1:"+id)
			r.Respond(Response[[]byte]{Status: 200})
		}).
		WithAsynchronousCustomProtocol("bar", func(id WebViewID, _ Request[[]byte], r *RequestAsyncResponder) {
			called = append(called, "bar2:"+id)
			r.Respond(Response[[]byte]{Status: 200})
		})

	// First handler stays registered.
	var gotBody []byte
	b.Attributes().CustomProtocols["foo"]("id1", Request[[]byte]{}, NewRequestAsyncResponder(func(r Response[[]byte]) {
		gotBody = r.Body
	}))
	if string(gotBody) != "one" || !reflect.DeepEqual(called, []string{"first:id1"}) {
		t.Fatalf("expected first handler to stay registered: body=%q called=%v", gotBody, called)
	}

	// First error wins on Build / BuildAsChild / BuildGTK.
	fb := &fakeGTKBackend{fakeBackend: fakeBackend{inner: &fakeInnerWebView{id: "x"}}}
	_, err := b.BuildWith(fb, fakeWindowHandle{})
	var dup DuplicateCustomProtocolError
	if !errors.As(err, &dup) || dup.Name != "foo" {
		t.Fatalf("BuildWith err = %T %v, want DuplicateCustomProtocolError{foo}", err, err)
	}
	if _, err := b.BuildAsChildWith(fb, fakeWindowHandle{}); !errors.As(err, &dup) || dup.Name != "foo" {
		t.Fatalf("BuildAsChildWith err = %v", err)
	}
	if _, err := b.BuildGTKWith(fb, nil); !errors.As(err, &dup) || dup.Name != "foo" {
		t.Fatalf("BuildGTKWith err = %v", err)
	}
	if fb.newCalls != 0 || fb.childCalls != 0 || fb.gtkCalls != 0 {
		t.Fatal("backend must not be called when builder has recorded error")
	}

	// Context duplicate on Unix desktop records DuplicateCustomProtocolError (upstream quirk).
	checkContextProtocol = func() bool { return true }
	ctx := NewWebContext(nil)
	if err := ctx.RegisterCustomProtocol("shared"); err != nil {
		t.Fatal(err)
	}
	bCtx := NewWebViewBuilderWithWebContext(ctx).
		WithCustomProtocol("shared", func(WebViewID, Request[[]byte]) Response[[]byte] {
			return Response[[]byte]{}
		})
	_, err = bCtx.BuildWith(fb, fakeWindowHandle{})
	if !errors.As(err, &dup) || dup.Name != "shared" {
		t.Fatalf("expected DuplicateCustomProtocolError{shared}, got %T %v", err, err)
	}

	// On non-Unix, context duplicate is not checked by builder.
	checkContextProtocol = func() bool { return false }
	bNonUnix := NewWebViewBuilderWithWebContext(ctx).
		WithCustomProtocol("shared", func(WebViewID, Request[[]byte]) Response[[]byte] {
			return Response[[]byte]{Status: 204}
		})
	if _, err := bNonUnix.BuildWith(fb, fakeWindowHandle{}); err != nil {
		t.Fatalf("unexpected error on non-Unix: %v", err)
	}
}

func TestBuilderAssetLoaderAndExtensions(t *testing.T) {
	b := NewWebViewBuilder().
		WithID("main").
		WithBackForwardNavigationGestures(true).
		WithTransparent(true).
		WithBackgroundColor(RGBA{R: 1, G: 2, B: 3, A: 255}).
		WithVisible(false).
		WithAutoplay(false).
		WithHTML("<h1>hi</h1>").
		WithUserAgent("ua").
		WithDevtools(true).
		WithHotkeysZoom(true).
		WithClipboard(true).
		WithAcceptFirstMouse(true).
		WithIncognito(true).
		WithProxyConfig(ProxyConfigSocks5{Endpoint: ProxyEndpoint{Host: "127.0.0.1", Port: "1080"}}).
		WithFocused(false).
		WithBounds(DefaultRect()).
		WithBackgroundThrottling(BackgroundThrottlingSuspend).
		WithJavaScriptDisabled().
		WithGeneralAutofillEnabled(false).
		WithDataStoreIdentifier([16]byte{1, 2, 3}).
		WithTrafficLightInset(tao.LogicalPosition{X: 10, Y: 12}).
		WithAllowLinkPreview(false).
		WithWebViewConfiguration("cfg").
		WithLimitNavigationsToAppBoundDomains(true).
		WithAdditionalBrowserArgs("--flag").
		WithBrowserAcceleratorKeys(false).
		WithDefaultContextMenus(false).
		WithTheme(ThemeDark).
		WithHTTPSScheme(true).
		WithScrollBarStyle(ScrollBarStyleFluentOverlay).
		WithBrowserExtensionsEnabled(true).
		WithExtensionsPath("/ext").
		WithEnvironment("env").
		WithProfileName("prof").
		WithRelatedView("rel").
		WithAssetLoader("app")

	a := b.Attributes()
	p := b.PlatformAttributes()
	if *a.ID != "main" || !a.BackForwardNavigationGesture || !a.Transparent ||
		*a.BackgroundColor != (RGBA{1, 2, 3, 255}) || a.Visible || a.Autoplay ||
		*a.HTML != "<h1>hi</h1>" || *a.UserAgent != "ua" || !a.Devtools ||
		!a.ZoomHotkeysEnabled || !a.Clipboard || !a.AcceptFirstMouse || !a.Incognito ||
		a.Focused || *a.Bounds != DefaultRect() ||
		*a.BackgroundThrottling != BackgroundThrottlingSuspend ||
		!a.JavaScriptDisabled || a.GeneralAutofillEnabled {
		t.Fatalf("builder attributes mismatch: %+v", a)
	}
	if p.DataStoreIdentifier[0] != 1 || p.AllowLinkPreview ||
		p.WebViewConfiguration != "cfg" || !p.LimitNavigationsToAppBoundDomains ||
		*p.AdditionalBrowserArgs != "--flag" || p.BrowserAcceleratorKeys ||
		p.DefaultContextMenus || *p.Theme != ThemeDark || !p.UseHTTPS ||
		p.ScrollBarStyle != ScrollBarStyleFluentOverlay || !p.BrowserExtensionsEnabled ||
		*p.ExtensionPath != "/ext" || p.Environment != "env" || *p.ProfileName != "prof" ||
		p.RelatedView != "rel" || *p.AssetLoaderDomain != "app.assets" {
		t.Fatalf("platform attributes mismatch: %+v", p)
	}

	var got Response[[]byte]
	a.CustomProtocols["app"]("main", Request[[]byte]{}, NewRequestAsyncResponder(func(r Response[[]byte]) {
		got = r
	}))
	if len(got.Body) != 0 {
		t.Fatalf("asset loader expected empty response body, got %v", got)
	}
}

func TestWebViewForwardsAllMethods(t *testing.T) {
	inner := &fakeInnerWebView{id: "w1"}
	w := NewWebView(inner)
	if w.Inner() != inner {
		t.Fatal("Inner mismatch")
	}
	if w.ID() != "w1" {
		t.Fatal("ID mismatch")
	}
	_, _ = w.URL()
	_ = w.EvaluateScript("1+1")
	if !inner.evalNilCB {
		t.Fatal("EvaluateScript should pass nil callback")
	}
	var cbGot string
	_ = w.EvaluateScriptWithCallback("2+2", func(s string) { cbGot = s })
	if cbGot != `"ok"` {
		t.Fatalf("EvaluateScriptWithCallback got %q", cbGot)
	}
	_ = w.Print()
	_, _ = w.CookiesForURL("https://example.com")
	_, _ = w.Cookies()
	_ = w.SetCookie(&http.Cookie{Name: "a"})
	_ = w.DeleteCookie(&http.Cookie{Name: "a"})
	w.OpenDevtools()
	if !w.IsDevtoolsOpen() {
		t.Fatal("expected devtools open")
	}
	w.CloseDevtools()
	_ = w.Zoom(1.5)
	_ = w.SetBackgroundColor(RGBA{R: 255})
	_ = w.LoadURL("https://a.test")
	_ = w.Reload()
	_ = w.GoForward()
	_ = w.GoBack()
	_, _ = w.CanGoForward()
	_, _ = w.CanGoBack()
	_ = w.LoadURLWithHeaders("https://b.test", NewHeaderMap())
	_ = w.LoadHTML("<p>ok</p>")
	_ = w.ClearAllBrowsingData()
	_ = w.SetBounds(DefaultRect())
	_, _ = w.Bounds()
	_ = w.SetVisible(true)
	_ = w.Focus()
	_ = w.FocusParent()

	wantCalls := []string{
		"ID",
		"URL",
		"Eval:1+1",
		"Eval:2+2",
		"Print",
		"CookiesForURL:https://example.com",
		"Cookies",
		"SetCookie:a",
		"DeleteCookie:a",
		"OpenDevtools",
		"IsDevtoolsOpen",
		"CloseDevtools",
		"Zoom",
		"SetBackgroundColor",
		"LoadURL:https://a.test",
		"Reload",
		"GoForward",
		"GoBack",
		"CanGoForward",
		"CanGoBack",
		"LoadURLWithHeaders:https://b.test",
		"LoadHTML:<p>ok</p>",
		"ClearAllBrowsingData",
		"SetBounds",
		"Bounds",
		"SetVisible",
		"Focus",
		"FocusParent",
	}
	if !reflect.DeepEqual(inner.calls, wantCalls) {
		t.Fatalf("forwarded calls mismatch:\ngot:  %v\nwant: %v", inner.calls, wantCalls)
	}
}

func TestEnumsAndDragDropVariants(t *testing.T) {
	if ThemeDark != 0 || ThemeLight != 1 || ThemeAuto != 2 {
		t.Fatal("Theme enum order mismatch")
	}
	if PageLoadStarted != 0 || PageLoadFinished != 1 {
		t.Fatal("PageLoadEvent enum order mismatch")
	}
	if BackgroundThrottlingDisabled != 0 || BackgroundThrottlingSuspend != 1 || BackgroundThrottlingThrottle != 2 {
		t.Fatal("BackgroundThrottlingPolicy enum order mismatch")
	}
	if DefaultMemoryUsageLevel() != MemoryUsageLevelNormal || MemoryUsageLevelNormal != 0 || MemoryUsageLevelLow != 1 {
		t.Fatal("MemoryUsageLevel mismatch")
	}
	if DefaultScrollBarStyle() != ScrollBarStyleDefault || ScrollBarStyleDefault != 0 || ScrollBarStyleFluentOverlay != 1 {
		t.Fatal("ScrollBarStyle mismatch")
	}

	events := []DragDropEvent{
		DragDropEnter{Paths: []string{"/a"}, Position: [2]int32{1, 2}},
		DragDropOver{Position: [2]int32{3, 4}},
		DragDropDrop{Paths: []string{"/b"}, Position: [2]int32{5, 6}},
		DragDropLeave{},
	}
	if len(events) != 4 {
		t.Fatal("unexpected DragDropEvent count")
	}
	responses := []NewWindowResponse{
		NewWindowResponseAllow{},
		NewWindowResponseCreate{WebView: "wv"},
		NewWindowResponseDeny{},
	}
	if len(responses) != 3 {
		t.Fatal("unexpected NewWindowResponse count")
	}
}

func TestBuildGTKRequiresGTKBackend(t *testing.T) {
	fb := &fakeBackend{inner: &fakeInnerWebView{id: "g"}}
	if _, err := NewWebViewBuilder().BuildGTKWith(fb, nil); !errors.Is(err, errNoWebViewBackend) {
		t.Fatalf("expected errNoWebViewBackend, got %v", err)
	}
	gtkFB := &fakeGTKBackend{fakeBackend: *fb}
	w, err := NewWebViewBuilder().BuildGTKWith(gtkFB, "vbox")
	if err != nil || w == nil || gtkFB.gtkCalls != 1 {
		t.Fatalf("BuildGTKWith = %v, %v, calls=%d", w, err, gtkFB.gtkCalls)
	}
}

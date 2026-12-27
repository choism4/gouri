// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests for lib.go and lib_http.go (carries over upstream test
// tests::should_get_webview_version via a fake backend and adds tests for
// defaults, builder ownership/consumption, HTTP validation, cookies,
// conversions, optional backend interfaces, and WebView forwarding).

package wry

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
)

type fakeWindowHandle struct{ h any }

func (f fakeWindowHandle) WindowHandle() (any, error) { return f.h, nil }

type fakeInnerWebView struct {
	id         WebViewID
	calls      []string
	evalNilCB  bool
	devtools   bool
	lastBounds Rect
	lastColor  RGBA
	lastHeader *HeaderMap
	lastCookie *Cookie
	cookies    []Cookie
	closed     int
	closeErr   error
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
func (f *fakeInnerWebView) CookiesForURL(u string) ([]Cookie, error) {
	f.log("CookiesForURL:" + u)
	return f.cookies, nil
}
func (f *fakeInnerWebView) Cookies() ([]Cookie, error) { f.log("Cookies"); return f.cookies, nil }
func (f *fakeInnerWebView) SetCookie(c *Cookie) error {
	f.log("SetCookie:" + c.Name)
	cp := *c
	f.lastCookie = &cp
	return nil
}
func (f *fakeInnerWebView) DeleteCookie(c *Cookie) error {
	f.log("DeleteCookie:" + c.Name)
	cp := *c
	f.lastCookie = &cp
	return nil
}
func (f *fakeInnerWebView) OpenDevtools()        { f.log("OpenDevtools"); f.devtools = true }
func (f *fakeInnerWebView) CloseDevtools()       { f.log("CloseDevtools"); f.devtools = false }
func (f *fakeInnerWebView) IsDevtoolsOpen() bool { f.log("IsDevtoolsOpen"); return f.devtools }
func (f *fakeInnerWebView) Zoom(float64) error   { f.log("Zoom"); return nil }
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
func (f *fakeInnerWebView) LoadURLWithHeaders(u string, h *HeaderMap) error {
	f.log("LoadURLWithHeaders:" + u)
	f.lastHeader = h
	return nil
}
func (f *fakeInnerWebView) LoadHTML(html string) error  { f.log("LoadHTML:" + html); return nil }
func (f *fakeInnerWebView) ClearAllBrowsingData() error { f.log("ClearAllBrowsingData"); return nil }
func (f *fakeInnerWebView) Bounds() (Rect, error)       { f.log("Bounds"); return f.lastBounds, nil }
func (f *fakeInnerWebView) SetBounds(r Rect) error      { f.log("SetBounds"); f.lastBounds = r; return nil }
func (f *fakeInnerWebView) SetVisible(bool) error       { f.log("SetVisible"); return nil }
func (f *fakeInnerWebView) Focus() error                { f.log("Focus"); return nil }
func (f *fakeInnerWebView) FocusParent() error          { f.log("FocusParent"); return nil }
func (f *fakeInnerWebView) Close() error                { f.log("Close"); f.closed++; return f.closeErr }

type fakeBackend struct {
	version    string
	versionErr error
	newErr     error
	childErr   error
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
	if b.newErr != nil {
		return nil, b.newErr
	}
	return b.inner, nil
}
func (b *fakeBackend) NewAsChild(_ HasWindowHandle, a *WebViewAttributes, p *PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	b.childCalls++
	b.lastAttrs = a
	b.lastPlat = p
	if b.childErr != nil {
		return nil, b.childErr
	}
	return b.inner, nil
}
func (b *fakeBackend) WebViewVersion() (string, error) {
	return b.version, b.versionErr
}

type fakeGTKBackend struct {
	fakeBackend
	gtkErr     error
	gtkCalls   int
	lastWidget any
}

func (b *fakeGTKBackend) NewGTK(widget any, a *WebViewAttributes, p *PlatformSpecificWebViewAttributes) (InnerWebView, error) {
	b.gtkCalls++
	b.lastWidget = widget
	b.lastAttrs = a
	b.lastPlat = p
	if b.gtkErr != nil {
		return nil, b.gtkErr
	}
	return b.inner, nil
}

type fakeDarwinDataStoreBackend struct {
	fakeBackend
	ids       [][16]byte
	fetchErr  error
	removeErr error
	removed   [16]byte
}

func (b *fakeDarwinDataStoreBackend) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	if b.fetchErr != nil {
		return b.fetchErr
	}
	if cb != nil {
		cb(b.ids)
	}
	return nil
}

func (b *fakeDarwinDataStoreBackend) RemoveDataStore(uuid [16]byte, cb func(error)) {
	b.removed = uuid
	if cb != nil {
		cb(b.removeErr)
	}
}

type testExtKey struct{ tag string }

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

	// Non-unit scale factor catches missing width or height scaling.
	scaled, err := (LogicalSize{Width: 100.5, Height: 50.25}).ToPhysical(2.0)
	if err != nil || scaled != (tao.PhysicalSize{Width: 201, Height: 101}) {
		t.Fatalf("LogicalSize.ToPhysical(2.0) = %v, %v; want {201 101}", scaled, err)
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

func TestHeaderNameValueAndMapValidation(t *testing.T) {
	// Verify exact error strings match http 1.5.0.
	if got := ErrInvalidHeaderName.Error(); got != "invalid HTTP header name" {
		t.Fatalf("ErrInvalidHeaderName = %q, want %q", got, "invalid HTTP header name")
	}
	if got := ErrInvalidHeaderValue.Error(); got != "failed to parse header value" {
		t.Fatalf("ErrInvalidHeaderValue = %q, want %q", got, "failed to parse header value")
	}
	if got := ErrHeaderValueToStr.Error(); got != "failed to convert header to a str" {
		t.Fatalf("ErrHeaderValueToStr = %q, want %q", got, "failed to convert header to a str")
	}
	if got := ErrMaxSizeReached.Error(); got != "max size reached" {
		t.Fatalf("ErrMaxSizeReached = %q, want %q", got, "max size reached")
	}

	// Invalid names rejected per http 1.5.0 HEADER_CHARS.
	for _, bad := range []string{"", "bad name", "bad:name", "\u212a-key", "café", strings.Repeat("a", 65536)} {
		if _, err := ParseHeaderName(bad); !errors.Is(err, ErrInvalidHeaderName) {
			t.Fatalf("ParseHeaderName(%q) err = %v, want ErrInvalidHeaderName", bad, err)
		}
	}
	// Valid max length and ASCII lowercasing.
	maxName, err := ParseHeaderName(strings.Repeat("A", 65535))
	if err != nil || len(maxName.String()) != 65535 || maxName.String()[0] != 'a' {
		t.Fatalf("max-length ParseHeaderName failed: err=%v len=%d", err, len(maxName.String()))
	}

	// HeaderValue accepts visible ASCII (including space 0x20 and tilde 0x7e), HTAB, and obs-text >= 128; rejects CTL and DEL.
	for _, okStr := range []string{"ok\tvalue", " ", "~", "azAZ09~"} {
		val, err := ParseHeaderValue(okStr)
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", okStr, err)
		}
		if s, err := val.ToStr(); err != nil || s != okStr {
			t.Fatalf("ToStr(%q) = %q, %v", okStr, s, err)
		}
	}
	if got := MustHeaderValue("~"); !got.Equal(MustHeaderValue("~")) {
		t.Fatal("MustHeaderValue tilde check failed")
	}
	for _, bad := range [][]byte{[]byte("a\nb"), []byte("a\rb"), {0}, {127}} {
		if _, err := ParseHeaderValueBytes(bad); !errors.Is(err, ErrInvalidHeaderValue) {
			t.Fatalf("ParseHeaderValueBytes(%v) err = %v, want ErrInvalidHeaderValue", bad, err)
		}
	}
	obsVal, err := ParseHeaderValueBytes([]byte{'o', 'k', 0x80})
	if err != nil {
		t.Fatalf("obs-text should be accepted by ParseHeaderValueBytes: %v", err)
	}
	if _, err := obsVal.ToStr(); !errors.Is(err, ErrHeaderValueToStr) {
		t.Fatalf("obs-text ToStr() err = %v, want ErrHeaderValueToStr", err)
	}
	obsVal.SetSensitive(true)
	if !obsVal.IsSensitive() || !obsVal.Clone().IsSensitive() {
		t.Fatal("sensitive flag not preserved")
	}

	m := NewHeaderMap()
	if !m.IsEmpty() || m.Len() != 0 || m.KeysLen() != 0 {
		t.Fatal("expected new HeaderMap to be empty")
	}

	name := MustParseHeaderName("X-Custom")
	if _, existed := m.Insert(name, MustHeaderValue("first")); existed {
		t.Fatal("first Insert should return existed=false")
	}
	if !m.Append(name, MustHeaderValue("second")) {
		t.Fatal("Append on existing key should return true")
	}
	if gotAll := m.GetAll(name); len(gotAll) != 2 || !gotAll[0].Equal(MustHeaderValue("first")) || !gotAll[1].Equal(MustHeaderValue("second")) {
		t.Fatalf("GetAll mismatch: %v", gotAll)
	}
	if gotAllStr := m.GetAllStr("X-CUSTOM"); len(gotAllStr) != 2 || !gotAllStr[1].Equal(MustHeaderValue("second")) {
		t.Fatalf("GetAllStr mismatch: %v", gotAllStr)
	}
	if m.GetAllStr("bad name") != nil {
		t.Fatal("GetAllStr should return nil for invalid name")
	}
	if m.Append(MustParseHeaderName("X-New"), MustHeaderValue("only")) {
		t.Fatal("Append on new key should return false")
	}
	if entries := m.Iter(); len(entries) != 3 {
		t.Fatalf("Iter() len = %d, want 3", len(entries))
	}
	prev, existed := m.Insert(name, MustHeaderValue("replaced"))
	if !existed || !prev.Equal(MustHeaderValue("first")) {
		t.Fatalf("Insert replacing multi-value should return first value 'first', got %q, %v", prev.Bytes(), existed)
	}
	if m.Len() != 2 || m.KeysLen() != 2 {
		t.Fatalf("Len=%d KeysLen=%d, want 2, 2", m.Len(), m.KeysLen())
	}
	if v, ok := m.GetStr("x-CUSTOM"); !ok || !v.Equal(MustHeaderValue("replaced")) {
		t.Fatalf("case-insensitive GetStr failed: %q, %v", v.Bytes(), ok)
	}
	if _, ok := m.GetStr("\u212a-invalid"); ok {
		t.Fatal("GetStr must return false for invalid name")
	}
	if !m.ContainsKeyStr("X-NEW") || m.ContainsKeyStr("bad name") {
		t.Fatal("ContainsKeyStr mismatch")
	}

	cp := m.Clone()
	cp.Insert(name, MustHeaderValue("mutated"))
	if v, _ := m.Get(name); !v.Equal(MustHeaderValue("replaced")) {
		t.Fatal("Clone did not isolate HeaderMap")
	}

	removed, ok := m.RemoveStr("X-Custom")
	if !ok || !removed.Equal(MustHeaderValue("replaced")) || m.ContainsKey(name) {
		t.Fatalf("RemoveStr failed: %q %v", removed.Bytes(), ok)
	}

	// Verify literal 24,576 usable key limit (http 1.5.0 usable_capacity(1<<15) = 24576).
	// Upstream reserves before lookup, so even replacing or appending to an existing
	// key at capacity fails with ErrMaxSizeReached without modifying the map.
	const wantMaxKeys = 24576
	full := NewHeaderMap()
	for i := 0; i < wantMaxKeys; i++ {
		if _, _, err := full.TryInsert(MustParseHeaderName(fmt.Sprintf("x-%d", i)), MustHeaderValue("v")); err != nil {
			t.Fatalf("unexpected ErrMaxSizeReached at key %d: %v", i, err)
		}
	}
	if full.KeysLen() != wantMaxKeys || full.Len() != wantMaxKeys {
		t.Fatalf("full map KeysLen=%d Len=%d, want %d", full.KeysLen(), full.Len(), wantMaxKeys)
	}
	if _, _, err := full.TryInsert(MustParseHeaderName("x-overflow"), MustHeaderValue("v")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached on TryInsert(new), got %v", err)
	}
	if _, err := full.TryAppend(MustParseHeaderName("x-overflow"), MustHeaderValue("v")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached on TryAppend(new), got %v", err)
	}
	if _, _, err := full.TryInsert(MustParseHeaderName("x-0"), MustHeaderValue("v2")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached on TryInsert(existing), got %v", err)
	}
	if _, err := full.TryAppend(MustParseHeaderName("x-0"), MustHeaderValue("v3")); !errors.Is(err, ErrMaxSizeReached) {
		t.Fatalf("expected ErrMaxSizeReached on TryAppend(existing), got %v", err)
	}
	if vals := full.GetAllStr("x-0"); len(vals) != 1 || !vals[0].Equal(MustHeaderValue("v")) {
		t.Fatalf("x-0 modified on failed capacity operations: %v", vals)
	}
	// Removing one key restores capacity.
	if _, ok := full.RemoveStr("x-1"); !ok {
		t.Fatal("expected x-1 removed")
	}
	if prev, existed, err := full.TryInsert(MustParseHeaderName("x-0"), MustHeaderValue("v2")); err != nil || !existed || !prev.Equal(MustHeaderValue("v")) {
		t.Fatalf("TryInsert(existing) after remove failed: prev=%q existed=%v err=%v", prev.Bytes(), existed, err)
	}

	// net/http conversion validates names/values and preserves obs-text error.
	if _, err := HeaderMapFromHTTP(http.Header{"Bad Key": {"v"}}); !errors.Is(err, ErrInvalidHeaderName) {
		t.Fatalf("HeaderMapFromHTTP invalid key err = %v", err)
	}
	if _, err := HeaderMapFromHTTP(http.Header{"X-Bad": {"a\nb"}}); !errors.Is(err, ErrInvalidHeaderValue) {
		t.Fatalf("HeaderMapFromHTTP invalid value err = %v", err)
	}
	fromHTTP, err := HeaderMapFromHTTP(http.Header{"X-Foo": {"1", "2"}})
	if err != nil {
		t.Fatalf("HeaderMapFromHTTP unexpected error: %v", err)
	}
	toHTTP, err := HeaderMapToHTTP(fromHTTP)
	if err != nil || !reflect.DeepEqual(toHTTP["X-Foo"], []string{"1", "2"}) {
		t.Fatalf("HeaderMapToHTTP = %v, %v", toHTTP, err)
	}
	obsMap := NewHeaderMap()
	obsMap.Insert(MustParseHeaderName("X-Obs"), obsVal)
	if _, err := HeaderMapToHTTP(obsMap); !errors.Is(err, ErrHeaderValueToStr) {
		t.Fatalf("HeaderMapToHTTP obs-text err = %v, want ErrHeaderValueToStr", err)
	}

	var nilMap *HeaderMap
	if nilMap.Clone() != nil {
		t.Fatal("expected nil Clone")
	}
	if h, err := HeaderMapToHTTP(nilMap); h != nil || err != nil {
		t.Fatalf("expected nil, nil from nil HeaderMapToHTTP, got %v, %v", h, err)
	}
	if h, err := HeaderMapFromHTTP(nil); h != nil || err != nil {
		t.Fatalf("expected nil, nil from HeaderMapFromHTTP(nil), got %v, %v", h, err)
	}
}

func TestVersionAndExtensionsPreservedByResponder(t *testing.T) {
	if HTTPVersion09.String() != "HTTP/0.9" ||
		HTTPVersion10.String() != "HTTP/1.0" ||
		HTTPVersion11.String() != "HTTP/1.1" ||
		HTTPVersion2.String() != "HTTP/2.0" ||
		HTTPVersion3.String() != "HTTP/3.0" ||
		DefaultHTTPVersion() != HTTPVersion11 {
		t.Fatal("HTTP Version constants or String() mismatch")
	}

	ext := NewExtensions()
	ext.Insert(testExtKey{tag: "trace"})
	extClone := ext.Clone()
	ext.Insert(testExtKey{tag: "changed"})
	if tv, ok := GetExtension[testExtKey](extClone); !ok || tv.tag != "trace" {
		t.Fatalf("Extensions.Clone did not isolate map: %+v, %v", tv, ok)
	}
	ext.Insert(testExtKey{tag: "trace"})
	headers := NewHeaderMap()
	headers.Insert(MustParseHeaderName("Content-Type"), MustHeaderValue("text/plain"))

	var got Response[[]byte]
	r := NewRequestAsyncResponder(func(resp Response[[]byte]) {
		got = resp
	})
	r.Respond(Response[[]byte]{
		Status:     porthttp.StatusCreated,
		Version:    HTTPVersion2,
		Headers:    headers,
		Extensions: ext,
		Body:       []byte("hello"),
	})

	if got.Status != porthttp.StatusCreated || got.Version != HTTPVersion2 || string(got.Body) != "hello" {
		t.Fatalf("response parts mismatch: %+v", got)
	}
	if v, ok := got.Headers.GetStr("content-type"); !ok || !v.Equal(MustHeaderValue("text/plain")) {
		t.Fatalf("response header missing: %v, %v", v, ok)
	}
	if tv, ok := GetExtension[testExtKey](got.Extensions); !ok || tv.tag != "trace" {
		t.Fatalf("response extension lost: %+v, %v", tv, ok)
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

	// Explicit debug vs release devtools default.
	if !NewWebViewAttributes(true).Devtools {
		t.Fatal("expected NewWebViewAttributes(true).Devtools == true")
	}
	if NewWebViewAttributes(false).Devtools {
		t.Fatal("expected NewWebViewAttributes(false).Devtools == false")
	}
	if !NewWebViewBuilderWithDefaults(true).Attributes().Devtools {
		t.Fatal("expected NewWebViewBuilderWithDefaults(true).Devtools == true")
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
	r := NewRequestAsyncResponder(func(Response[[]byte]) {
		calls.Add(1)
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Respond(DefaultResponse([]byte(nil)))
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("responder called %d times, want 1", calls.Load())
	}
	var nilResp *RequestAsyncResponder
	nilResp.Respond(DefaultResponse([]byte(nil)))
}

func TestBuilderOwnershipConsumptionAndDistinctBuildPaths(t *testing.T) {
	ctxNormal := NewWebContext(nil)
	dirChild := "/child-data"
	ctxChild := NewWebContext(&dirChild)

	normalBounds := Rect{Position: tao.LogicalPosition{X: 1, Y: 2}, Size: LogicalSize{Width: 300, Height: 400}}

	h := NewHeaderMap()
	h.Insert(MustParseHeaderName("X-Token"), MustHeaderValue("secret"))

	bNormal := NewWebViewBuilderWithWebContext(ctxNormal).
		WithID("normal").
		WithHTTPSScheme(false).
		WithBounds(normalBounds).
		WithURLAndHeaders("https://normal.example", h).
		WithInitializationScript("window.n = 1;").
		WithDataStoreIdentifier([16]byte{7, 8, 9}).
		WithAssetLoader("normal")
	snapNormal := bNormal.Attributes()
	snapNormalPlat := bNormal.PlatformAttributes()

	fbNormal := &fakeBackend{inner: &fakeInnerWebView{id: "normal"}}
	if _, err := bNormal.BuildWith(fbNormal, fakeWindowHandle{}); err != nil {
		t.Fatalf("BuildWith failed: %v", err)
	}
	if fbNormal.newCalls != 1 || fbNormal.childCalls != 0 {
		t.Fatalf("BuildWith calls new=%d child=%d, want 1, 0", fbNormal.newCalls, fbNormal.childCalls)
	}
	// Verify builder storage was cleared upon consume (kills removing attribute clearing mutation).
	cleared := bNormal.Attributes()
	clearedPlat := bNormal.PlatformAttributes()
	if cleared.ID != nil || cleared.Bounds != nil || cleared.Headers != nil ||
		cleared.InitializationScripts != nil || cleared.CustomProtocols != nil ||
		clearedPlat.DataStoreIdentifier != nil || clearedPlat.AssetLoaderDomain != nil {
		t.Fatalf("consumed builder storage was not cleared: attrs=%+v plat=%+v", cleared, clearedPlat)
	}

	// Mutating the builder and prior snapshots after Build must not affect built state.
	bNormal.WithID("mutated").WithHTTPSScheme(true).WithBounds(DefaultRect()).WithInitializationScript("window.n = 2;")
	*snapNormal.ID = "snap-mutated"
	*snapNormal.Bounds = DefaultRect()
	snapNormal.InitializationScripts[0].Script = "mutated"
	snapNormal.Headers.Insert(MustParseHeaderName("X-Token"), MustHeaderValue("leaked"))
	snapNormalPlat.DataStoreIdentifier[0] = 99
	*snapNormalPlat.AssetLoaderDomain = "mutated.assets"

	if *fbNormal.lastAttrs.ID != "normal" || fbNormal.lastPlat.UseHTTPS ||
		*fbNormal.lastAttrs.Bounds != normalBounds ||
		fbNormal.lastAttrs.Context != ctxNormal ||
		fbNormal.lastPlat.DataStoreIdentifier[0] != 7 ||
		*fbNormal.lastPlat.AssetLoaderDomain != "normal.assets" ||
		len(fbNormal.lastAttrs.InitializationScripts) != 1 ||
		fbNormal.lastAttrs.InitializationScripts[0].Script != "window.n = 1;" {
		t.Fatalf("built normal webview state was mutated: attrs=%+v plat=%+v", fbNormal.lastAttrs, fbNormal.lastPlat)
	}
	if tok, ok := fbNormal.lastAttrs.Headers.GetStr("x-token"); !ok || !tok.Equal(MustHeaderValue("secret")) {
		t.Fatalf("built headers mutated: %v, %v", tok, ok)
	}
	// Builder is consumed and cannot be built again.
	if _, err := bNormal.BuildWith(fbNormal, fakeWindowHandle{}); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("second BuildWith err = %v, want errBuilderConsumed", err)
	}

	// Child build uses NewAsChild (NOT New) with distinct context, bounds, and pointer inputs.
	proxyPtr := &ProxyConfigHTTP{Endpoint: ProxyEndpoint{Host: "one", Port: "8080"}}
	sizePtr := &LogicalSize{Width: 100, Height: 80}
	posPtr := &tao.LogicalPosition{X: 20, Y: 10}
	insetPtr := &tao.LogicalPosition{X: 20, Y: 5}
	bChild := NewWebViewBuilderWithWebContext(ctxChild).
		WithID("child").
		WithHTTPSScheme(true).
		WithProxyConfig(proxyPtr).
		WithBounds(Rect{Position: posPtr, Size: sizePtr}).
		WithTrafficLightInset(insetPtr)

	// Mutating original pointers BEFORE build must not affect snapshot or built child.
	proxyPtr.Endpoint.Host = "two"
	sizePtr.Width = 222
	posPtr.X = 33
	insetPtr.X = 33

	snapChild := bChild.Attributes()
	snapChildPlat := bChild.PlatformAttributes()
	if gotProxy, ok := snapChild.ProxyConfig.(ProxyConfigHTTP); !ok || gotProxy.Endpoint.Host != "one" {
		t.Fatalf("snapshot ProxyConfig aliased pointer input: %#v", snapChild.ProxyConfig)
	}
	if gotSize, ok := snapChild.Bounds.Size.(LogicalSize); !ok || gotSize.Width != 100 {
		t.Fatalf("snapshot Bounds.Size aliased pointer input: %#v", snapChild.Bounds.Size)
	}
	if gotPos, ok := snapChild.Bounds.Position.(tao.LogicalPosition); !ok || gotPos.X != 20 {
		t.Fatalf("snapshot Bounds.Position aliased pointer input: %#v", snapChild.Bounds.Position)
	}
	if gotInset, ok := snapChildPlat.TrafficLightInset.(tao.LogicalPosition); !ok || gotInset.X != 20 {
		t.Fatalf("snapshot TrafficLightInset aliased pointer input: %#v", snapChildPlat.TrafficLightInset)
	}

	fbChild := &fakeBackend{inner: &fakeInnerWebView{id: "child"}}
	if _, err := bChild.BuildAsChildWith(fbChild, fakeWindowHandle{}); err != nil {
		t.Fatalf("BuildAsChildWith failed: %v", err)
	}
	if fbChild.childCalls != 1 || fbChild.newCalls != 0 {
		t.Fatalf("BuildAsChildWith calls new=%d child=%d, want 0, 1", fbChild.newCalls, fbChild.childCalls)
	}
	bChild.WithID("other").WithHTTPSScheme(false)
	wantChildBounds := Rect{Position: tao.LogicalPosition{X: 20, Y: 10}, Size: LogicalSize{Width: 100, Height: 80}}
	if *fbChild.lastAttrs.ID != "child" || !fbChild.lastPlat.UseHTTPS ||
		*fbChild.lastAttrs.Bounds != wantChildBounds || fbChild.lastAttrs.Context != ctxChild {
		t.Fatalf("built child webview state mismatch: attrs=%+v plat=%+v", fbChild.lastAttrs, fbChild.lastPlat)
	}
	if gotProxy, ok := fbChild.lastAttrs.ProxyConfig.(ProxyConfigHTTP); !ok || gotProxy.Endpoint.Host != "one" {
		t.Fatalf("built child ProxyConfig mismatch: %#v", fbChild.lastAttrs.ProxyConfig)
	}
	if gotInset, ok := fbChild.lastPlat.TrafficLightInset.(tao.LogicalPosition); !ok || gotInset.X != 20 {
		t.Fatalf("built child TrafficLightInset mismatch: %#v", fbChild.lastPlat.TrafficLightInset)
	}
	if fbChild.lastAttrs.Context == fbNormal.lastAttrs.Context {
		t.Fatal("normal and child contexts must remain distinct")
	}
	if _, err := bChild.BuildAsChildWith(fbChild, fakeWindowHandle{}); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("second BuildAsChildWith err = %v, want errBuilderConsumed", err)
	}

	// Verify SOCKS5, PhysicalPosition, and PhysicalSize pointer normalization.
	socksPtr := &ProxyConfigSocks5{Endpoint: ProxyEndpoint{Host: "s1", Port: "1080"}}
	physSizePtr := &PhysicalSize{Width: 64, Height: 48}
	physPosPtr := &tao.PhysicalPosition{X: 5, Y: 6}
	physInsetPtr := &tao.PhysicalPosition{X: 7, Y: 8}
	bPhys := NewWebViewBuilder().
		WithProxyConfig(socksPtr).
		WithBounds(Rect{Position: physPosPtr, Size: physSizePtr}).
		WithTrafficLightInset(physInsetPtr)
	socksPtr.Endpoint.Host = "s2"
	physSizePtr.Width = 999
	physPosPtr.X = 99
	physInsetPtr.X = 88
	snapPhys := bPhys.Attributes()
	snapPhysPlat := bPhys.PlatformAttributes()
	if gp, ok := snapPhys.ProxyConfig.(ProxyConfigSocks5); !ok || gp.Endpoint.Host != "s1" {
		t.Fatalf("SOCKS5 pointer aliased: %#v", snapPhys.ProxyConfig)
	}
	if gs, ok := snapPhys.Bounds.Size.(PhysicalSize); !ok || gs.Width != 64 {
		t.Fatalf("PhysicalSize pointer aliased: %#v", snapPhys.Bounds.Size)
	}
	if gpos, ok := snapPhys.Bounds.Position.(tao.PhysicalPosition); !ok || gpos.X != 5 {
		t.Fatalf("PhysicalPosition pointer aliased: %#v", snapPhys.Bounds.Position)
	}
	if gi, ok := snapPhysPlat.TrafficLightInset.(tao.PhysicalPosition); !ok || gi.X != 7 {
		t.Fatalf("PhysicalPosition inset pointer aliased: %#v", snapPhysPlat.TrafficLightInset)
	}

	// GTK build uses NewGTK, isolates CustomProtocols map, and consumes the builder.
	bGTK := NewWebViewBuilderWithWebContext(ctxNormal).
		WithID("gtk").
		WithCustomProtocol("p1", func(WebViewID, Request[[]byte]) Response[[]byte] {
			return DefaultResponse([]byte("p1"))
		})
	snapGTK := bGTK.Attributes()
	fbGTK := &fakeGTKBackend{fakeBackend: fakeBackend{inner: &fakeInnerWebView{id: "gtk"}}}
	if _, err := bGTK.BuildGTKWith(fbGTK, "box"); err != nil {
		t.Fatalf("BuildGTKWith failed: %v", err)
	}
	if fbGTK.gtkCalls != 1 || fbGTK.newCalls != 0 || fbGTK.childCalls != 0 {
		t.Fatalf("BuildGTKWith calls gtk=%d new=%d child=%d, want 1, 0, 0", fbGTK.gtkCalls, fbGTK.newCalls, fbGTK.childCalls)
	}
	bGTK.WithID("gtk-mutated").WithCustomProtocol("p2", func(WebViewID, Request[[]byte]) Response[[]byte] {
		return DefaultResponse([]byte("p2"))
	})
	delete(snapGTK.CustomProtocols, "p1")
	if *fbGTK.lastAttrs.ID != "gtk" || fbGTK.lastAttrs.Context != ctxNormal ||
		len(fbGTK.lastAttrs.CustomProtocols) != 1 || fbGTK.lastAttrs.CustomProtocols["p1"] == nil {
		t.Fatalf("built gtk webview state was mutated: attrs=%+v", fbGTK.lastAttrs)
	}
	if _, err := bGTK.BuildGTKWith(fbGTK, "box"); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("second BuildGTKWith err = %v, want errBuilderConsumed", err)
	}
}

func TestBuilderURLHeadersAndScripts(t *testing.T) {
	h := NewHeaderMap()
	h.Insert(MustParseHeaderName("X-Token"), MustHeaderValue("secret"))

	b := NewWebViewBuilder().WithURLAndHeaders("https://example.com", h)
	h.Insert(MustParseHeaderName("X-Token"), MustHeaderValue("mutated"))
	if v, _ := b.Attributes().Headers.GetStr("x-token"); !v.Equal(MustHeaderValue("secret")) {
		t.Fatalf("WithURLAndHeaders did not clone headers: got %q", v.Bytes())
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
	if v, _ := b.Attributes().Headers.GetStr("x-token"); !v.Equal(MustHeaderValue("mutated")) {
		t.Fatalf("WithHeaders got %q, want mutated", v.Bytes())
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
			return DefaultResponse([]byte("one"))
		}).
		WithCustomProtocol("foo", func(id WebViewID, _ Request[[]byte]) Response[[]byte] {
			called = append(called, "second:"+id)
			return DefaultResponse([]byte("two"))
		}).
		WithAsynchronousCustomProtocol("bar", func(id WebViewID, _ Request[[]byte], r *RequestAsyncResponder) {
			called = append(called, "bar1:"+id)
			r.Respond(DefaultResponse([]byte(nil)))
		}).
		WithAsynchronousCustomProtocol("bar", func(id WebViewID, _ Request[[]byte], r *RequestAsyncResponder) {
			called = append(called, "bar2:"+id)
			r.Respond(DefaultResponse([]byte(nil)))
		})

	// First handler stays registered.
	var gotBody []byte
	b.Attributes().CustomProtocols["foo"]("id1", Request[[]byte]{}, NewRequestAsyncResponder(func(r Response[[]byte]) {
		gotBody = r.Body
	}))
	if string(gotBody) != "one" || !reflect.DeepEqual(called, []string{"first:id1"}) {
		t.Fatalf("expected first handler to stay registered: body=%q called=%v", gotBody, called)
	}

	// First error wins; builder is consumed on build attempt.
	fb := &fakeGTKBackend{fakeBackend: fakeBackend{inner: &fakeInnerWebView{id: "x"}}}
	_, err := b.BuildWith(fb, fakeWindowHandle{})
	var dup DuplicateCustomProtocolError
	if !errors.As(err, &dup) || dup.Name != "foo" {
		t.Fatalf("BuildWith err = %T %v, want DuplicateCustomProtocolError{foo}", err, err)
	}
	if _, err := b.BuildAsChildWith(fb, fakeWindowHandle{}); !errors.Is(err, errBuilderConsumed) {
		t.Fatalf("consumed BuildAsChildWith err = %v, want errBuilderConsumed", err)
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
			return DefaultResponse([]byte(nil))
		})
	_, err = bCtx.BuildWith(fb, fakeWindowHandle{})
	if !errors.As(err, &dup) || dup.Name != "shared" {
		t.Fatalf("expected DuplicateCustomProtocolError{shared}, got %T %v", err, err)
	}
	// Async custom protocol also records DuplicateCustomProtocolError on Unix context duplicate.
	bAsyncCtx := NewWebViewBuilderWithWebContext(ctx).
		WithAsynchronousCustomProtocol("shared", func(WebViewID, Request[[]byte], *RequestAsyncResponder) {})
	_, err = bAsyncCtx.BuildWith(fb, fakeWindowHandle{})
	if !errors.As(err, &dup) || dup.Name != "shared" {
		t.Fatalf("expected async DuplicateCustomProtocolError{shared}, got %T %v", err, err)
	}

	// On non-Unix, context duplicate is not checked by builder.
	checkContextProtocol = func() bool { return false }
	bNonUnix := NewWebViewBuilderWithWebContext(ctx).
		WithCustomProtocol("shared", func(WebViewID, Request[[]byte]) Response[[]byte] {
			return DefaultResponse([]byte(nil))
		})
	if _, err := bNonUnix.BuildWith(fb, fakeWindowHandle{}); err != nil {
		t.Fatalf("unexpected error on non-Unix: %v", err)
	}
}

func TestBuilderAssetLoaderAndExtensions(t *testing.T) {
	wantProxy := ProxyConfigSocks5{Endpoint: ProxyEndpoint{Host: "127.0.0.1", Port: "1080"}}
	wantInset := tao.LogicalPosition{X: 10, Y: 12}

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
		WithProxyConfig(wantProxy).
		WithFocused(false).
		WithBounds(DefaultRect()).
		WithBackgroundThrottling(BackgroundThrottlingSuspend).
		WithJavaScriptDisabled().
		WithGeneralAutofillEnabled(false).
		WithDataStoreIdentifier([16]byte{1, 2, 3}).
		WithTrafficLightInset(wantInset).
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
		// Register custom protocol first to verify WithAssetLoader overwrites it without error.
		WithCustomProtocol("app", func(WebViewID, Request[[]byte]) Response[[]byte] {
			return Response[[]byte]{Status: porthttp.StatusNotFound, Body: []byte("old")}
		}).
		WithAssetLoader("app")

	a := b.Attributes()
	p := b.PlatformAttributes()
	if *a.ID != "main" || !a.BackForwardNavigationGesture || !a.Transparent ||
		*a.BackgroundColor != (RGBA{1, 2, 3, 255}) || a.Visible || a.Autoplay ||
		*a.HTML != "<h1>hi</h1>" || *a.UserAgent != "ua" || !a.Devtools ||
		!a.ZoomHotkeysEnabled || !a.Clipboard || !a.AcceptFirstMouse || !a.Incognito ||
		a.Focused || *a.Bounds != DefaultRect() ||
		*a.BackgroundThrottling != BackgroundThrottlingSuspend ||
		!a.JavaScriptDisabled || a.GeneralAutofillEnabled ||
		a.ProxyConfig != wantProxy {
		t.Fatalf("builder attributes mismatch: %+v", a)
	}
	if p.DataStoreIdentifier[0] != 1 || p.TrafficLightInset != wantInset || p.AllowLinkPreview ||
		p.WebViewConfiguration != "cfg" || !p.LimitNavigationsToAppBoundDomains ||
		*p.AdditionalBrowserArgs != "--flag" || p.BrowserAcceleratorKeys ||
		p.DefaultContextMenus || *p.Theme != ThemeDark || !p.UseHTTPS ||
		p.ScrollBarStyle != ScrollBarStyleFluentOverlay || !p.BrowserExtensionsEnabled ||
		*p.ExtensionPath != "/ext" || p.Environment != "env" || *p.ProfileName != "prof" ||
		p.RelatedView != "rel" || *p.AssetLoaderDomain != "app.assets" {
		t.Fatalf("platform attributes mismatch: %+v", p)
	}

	// Verify asset loader overwrote "app", responds exactly once with 200 OK, empty headers and body.
	var invoked int
	var got Response[[]byte]
	a.CustomProtocols["app"]("main", Request[[]byte]{}, NewRequestAsyncResponder(func(r Response[[]byte]) {
		invoked++
		got = r
	}))
	if invoked != 1 {
		t.Fatalf("asset loader responder invoked %d times, want 1", invoked)
	}
	if got.Status != porthttp.StatusOK || got.Version != HTTPVersion11 || !got.Headers.IsEmpty() || len(got.Body) != 0 {
		t.Fatalf("asset loader response = %+v, want 200 OK HTTP/1.1 empty headers/body", got)
	}
}

func TestCookiePresencePreserved(t *testing.T) {
	inner := &fakeInnerWebView{id: "c1"}
	w := NewWebView(inner)

	f := false
	tr := true
	exp := time.Unix(1700000000, 0).UTC()
	// Value exceeding Go time.Duration's ~292-year limit preserves full i64 seconds.
	maxAge := CookieDuration{Seconds: 10_000_000_000, Nanos: 500}
	sameSite := SameSiteLax
	doubleDotDomain := "..crates.io"
	singleDotDomain := ".crates.io"
	plainDomain := "crates.io"

	cases := []struct {
		name     string
		secure   *bool
		httpOnly *bool
		part     *bool
	}{
		{"omitted", nil, nil, nil},
		{"explicit_false", &f, &f, &f},
		{"explicit_true", &tr, &tr, &tr},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Cookie{
				Name:        "session",
				Value:       "abc",
				Expires:     &exp,
				MaxAge:      &maxAge,
				Domain:      &doubleDotDomain,
				Secure:      tc.secure,
				HTTPOnly:    tc.httpOnly,
				SameSite:    &sameSite,
				Partitioned: tc.part,
			}
			if err := w.SetCookie(c); err != nil {
				t.Fatalf("SetCookie failed: %v", err)
			}
			got := inner.lastCookie
			if (got.Secure == nil) != (tc.secure == nil) || (tc.secure != nil && *got.Secure != *tc.secure) {
				t.Fatalf("SetCookie Secure mismatch: got %v, want %v", got.Secure, tc.secure)
			}
			if (got.HTTPOnly == nil) != (tc.httpOnly == nil) || (tc.httpOnly != nil && *got.HTTPOnly != *tc.httpOnly) {
				t.Fatalf("SetCookie HTTPOnly mismatch: got %v, want %v", got.HTTPOnly, tc.httpOnly)
			}
			if (got.Partitioned == nil) != (tc.part == nil) || (tc.part != nil && *got.Partitioned != *tc.part) {
				t.Fatalf("SetCookie Partitioned mismatch: got %v, want %v", got.Partitioned, tc.part)
			}
			if got.MaxAge == nil || got.MaxAge.WholeSeconds() != 10_000_000_000 {
				t.Fatalf("MaxAge lost range: %+v", got.MaxAge)
			}

			// Verify DeleteCookie preserves HTTPOnly, Secure, and Partitioned too.
			inner.lastCookie = nil
			if err := w.DeleteCookie(c); err != nil {
				t.Fatalf("DeleteCookie failed: %v", err)
			}
			del := inner.lastCookie
			if (del.Secure == nil) != (tc.secure == nil) || (tc.secure != nil && *del.Secure != *tc.secure) {
				t.Fatalf("DeleteCookie Secure mismatch: got %v, want %v", del.Secure, tc.secure)
			}
			if (del.HTTPOnly == nil) != (tc.httpOnly == nil) || (tc.httpOnly != nil && *del.HTTPOnly != *tc.httpOnly) {
				t.Fatalf("DeleteCookie HTTPOnly mismatch: got %v, want %v", del.HTTPOnly, tc.httpOnly)
			}
			if (del.Partitioned == nil) != (tc.part == nil) || (tc.part != nil && *del.Partitioned != *tc.part) {
				t.Fatalf("DeleteCookie Partitioned mismatch: got %v, want %v", del.Partitioned, tc.part)
			}
		})
	}

	// Negative durations preserve sign (time 0.3.45 Duration::whole_seconds).
	if neg := (CookieDuration{Seconds: -42, Nanos: 0}).WholeSeconds(); neg != -42 {
		t.Fatalf("negative CookieDuration.WholeSeconds() = %d, want -42", neg)
	}
	// Leading domain dot strips at most one dot (cookie 0.18.3 src/lib.rs:777-784).
	if got := (&Cookie{Domain: &plainDomain}).DomainNormalized(); got == nil || *got != "crates.io" {
		t.Fatalf("DomainNormalized(plain) = %v", got)
	}
	if got := (&Cookie{Domain: &singleDotDomain}).DomainNormalized(); got == nil || *got != "crates.io" {
		t.Fatalf("DomainNormalized(single) = %v", got)
	}
	if got := (&Cookie{Domain: &doubleDotDomain}).DomainNormalized(); got == nil || *got != ".crates.io" {
		t.Fatalf("DomainNormalized(double) = %v, want .crates.io", got)
	}
	if got := (&Cookie{}).DomainNormalized(); got != nil {
		t.Fatalf("DomainNormalized(nil) = %v, want nil", got)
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
	_ = w.SetCookie(&Cookie{Name: "a"})
	_ = w.DeleteCookie(&Cookie{Name: "a"})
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
	wantCloseErr := errors.New("close failed")
	inner.closeErr = wantCloseErr
	if err := w.Close(); !errors.Is(err, wantCloseErr) {
		t.Fatalf("Close() err = %v, want %v", err, wantCloseErr)
	}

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
		"Close",
	}
	if !reflect.DeepEqual(inner.calls, wantCalls) {
		t.Fatalf("forwarded calls mismatch:\ngot:  %v\nwant: %v", inner.calls, wantCalls)
	}
	if inner.closed != 1 {
		t.Fatalf("Close called %d times, want 1", inner.closed)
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
	if SameSiteStrict != 0 || SameSiteLax != 1 || SameSiteNone != 2 {
		t.Fatal("SameSite enum order mismatch")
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

type gtkTestView struct {
	*fakeInnerWebView
	widget any
	err    error
}

func (v *gtkTestView) RawWebView() any                 { return v.fakeInnerWebView }
func (v *gtkTestView) ReparentWidget(widget any) error { v.widget = widget; return v.err }

func TestWebViewExtUnix(t *testing.T) {
	inner := &gtkTestView{fakeInnerWebView: &fakeInnerWebView{}, err: errors.New("move failed")}
	var view WebViewExtUnix = NewWebView(inner)
	if view.RawWebView() != inner.fakeInnerWebView {
		t.Fatal("wrong underlying web view")
	}
	widget := new(int)
	if err := view.ReparentWidget(widget); err != inner.err || inner.widget != widget {
		t.Fatalf("forwarded target %v, error %v", inner.widget, err)
	}
	other := NewWebView(inner.fakeInnerWebView)
	if other.RawWebView() != nil || other.ReparentWidget(widget) != errNoWebViewBackend {
		t.Fatal("unexpected GTK support")
	}
}

func TestNewGTKAndDarwinDataStoreBackend(t *testing.T) {
	prev := currentBackend()
	t.Cleanup(func() { SetBackend(prev) })

	fb := &fakeBackend{inner: &fakeInnerWebView{id: "g"}}
	if _, err := NewGTKWith(fb, "vbox"); !errors.Is(err, errNoWebViewBackend) {
		t.Fatalf("expected errNoWebViewBackend, got %v", err)
	}
	gtkFB := &fakeGTKBackend{fakeBackend: *fb}
	w, err := NewGTKWith(gtkFB, "vbox")
	if err != nil || w == nil || gtkFB.gtkCalls != 1 || gtkFB.lastWidget != "vbox" {
		t.Fatalf("NewGTKWith = %v, %v, calls=%d widget=%v", w, err, gtkFB.gtkCalls, gtkFB.lastWidget)
	}
	if !gtkFB.lastAttrs.Visible || !gtkFB.lastAttrs.Autoplay || gtkFB.lastAttrs.Devtools {
		t.Fatalf("NewGTKWith should use release default attributes: %+v", gtkFB.lastAttrs)
	}

	// Registered backend wrappers (Build, BuildAsChild, BuildGTK, NewGTK).
	SetBackend(gtkFB)
	if _, err := NewWebViewBuilder().Build(fakeWindowHandle{}); err != nil || gtkFB.newCalls != 1 {
		t.Fatalf("registered Build failed: err=%v newCalls=%d", err, gtkFB.newCalls)
	}
	if _, err := NewWebViewBuilder().BuildAsChild(fakeWindowHandle{}); err != nil || gtkFB.childCalls != 1 {
		t.Fatalf("registered BuildAsChild failed: err=%v childCalls=%d", err, gtkFB.childCalls)
	}
	if _, err := NewWebViewBuilder().BuildGTK("fixed"); err != nil || gtkFB.gtkCalls != 2 {
		t.Fatalf("registered BuildGTK failed: err=%v gtkCalls=%d", err, gtkFB.gtkCalls)
	}
	if _, err := NewGTK("win"); err != nil || gtkFB.gtkCalls != 3 || gtkFB.lastAttrs.Devtools {
		t.Fatalf("registered NewGTK failed or wrong devtools default: err=%v gtkCalls=%d devtools=%v", err, gtkFB.gtkCalls, gtkFB.lastAttrs.Devtools)
	}

	// Backend failure propagation on New, NewAsChild, NewGTK.
	wantErr := errors.New("backend boom")
	errFB := &fakeGTKBackend{
		fakeBackend: fakeBackend{newErr: wantErr, childErr: wantErr},
		gtkErr:      wantErr,
	}
	if _, err := NewWebViewBuilder().BuildWith(errFB, fakeWindowHandle{}); !errors.Is(err, wantErr) {
		t.Fatalf("BuildWith did not propagate backend error: %v", err)
	}
	if _, err := NewWebViewBuilder().BuildAsChildWith(errFB, fakeWindowHandle{}); !errors.Is(err, wantErr) {
		t.Fatalf("BuildAsChildWith did not propagate backend error: %v", err)
	}
	if _, err := NewWebViewBuilder().BuildGTKWith(errFB, "box"); !errors.Is(err, wantErr) {
		t.Fatalf("BuildGTKWith did not propagate backend error: %v", err)
	}

	// Darwin data store fallback when backend doesn't implement DarwinDataStoreBackend.
	if err := FetchDataStoreIdentifiersWith(fb, nil); !errors.Is(err, errNoWebViewBackend) {
		t.Fatalf("FetchDataStoreIdentifiersWith err = %v", err)
	}
	var rmErr error
	RemoveDataStoreWith(fb, [16]byte{9}, func(err error) { rmErr = err })
	if !errors.Is(rmErr, errNoWebViewBackend) {
		t.Fatalf("RemoveDataStoreWith fallback err = %v", rmErr)
	}

	// Registered Darwin data store wrappers forward when implemented.
	wantID := [16]byte{1, 2, 3, 4}
	ds := &fakeDarwinDataStoreBackend{ids: [][16]byte{wantID}, removeErr: DataStoreInUseError{}}
	SetBackend(ds)
	var gotIDs [][16]byte
	if err := FetchDataStoreIdentifiers(func(ids [][16]byte) { gotIDs = ids }); err != nil {
		t.Fatalf("FetchDataStoreIdentifiers failed: %v", err)
	}
	if !reflect.DeepEqual(gotIDs, [][16]byte{wantID}) {
		t.Fatalf("gotIDs = %v, want %v", gotIDs, [][16]byte{wantID})
	}
	rmErr = nil
	RemoveDataStore(wantID, func(err error) { rmErr = err })
	if ds.removed != wantID || !errors.Is(rmErr, DataStoreInUseError{}) {
		t.Fatalf("RemoveDataStore removed=%v err=%v", ds.removed, rmErr)
	}
}

func TestBuilderCallbackSetters(t *testing.T) {
	var hits []string
	b := NewWebViewBuilder().
		WithIPCHandler(func(Request[string]) { hits = append(hits, "ipc") }).
		WithDragDropHandler(func(DragDropEvent) bool { hits = append(hits, "dnd"); return true }).
		WithNavigationHandler(func(string) bool { hits = append(hits, "nav"); return true }).
		WithPermissionHandler(func(PermissionKind) PermissionResponse { hits = append(hits, "perm"); return PermissionResponseAllow }).
		WithDownloadStartedHandler(func(string, *string) bool { hits = append(hits, "dl_start"); return false }).
		WithDownloadCompletedHandler(func(string, *string, bool) { hits = append(hits, "dl_done") }).
		WithNewWindowReqHandler(func(string, NewWindowFeatures) NewWindowResponse {
			hits = append(hits, "newwin")
			return NewWindowResponseDeny{}
		}).
		WithDocumentTitleChangedHandler(func(string) { hits = append(hits, "title") }).
		WithOnPageLoadHandler(func(PageLoadEvent, string) { hits = append(hits, "load") }).
		WithOnWebContentProcessTerminateHandler(func() { hits = append(hits, "term") }).
		WithInputAccessoryViewBuilder(func(any) any { hits = append(hits, "accessory"); return "view" }).
		OnWebViewCreated(func(any) error { hits = append(hits, "created"); return nil })

	a := b.Attributes()
	p := b.PlatformAttributes()
	a.IPCHandler(Request[string]{})
	a.DragDropHandler(DragDropLeave{})
	a.NavigationHandler("https://example.com")
	a.PermissionHandler(PermissionKindCamera)
	a.DownloadStartedHandler("https://example.com/a", nil)
	a.DownloadCompletedHandler("https://example.com/a", nil, true)
	a.NewWindowReqHandler("https://example.com", NewWindowFeatures{})
	a.DocumentTitleChangedHandler("T")
	a.OnPageLoadHandler(PageLoadStarted, "https://example.com")
	p.OnWebContentProcessTerminateHandler()
	p.InputAccessoryViewBuilder("wv")
	_ = p.OnWebViewCreated("ctx")

	want := []string{"ipc", "dnd", "nav", "perm", "dl_start", "dl_done", "newwin", "title", "load", "term", "accessory", "created"}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("callback hits = %v, want %v", hits, want)
	}
}

type androidHandleBackend struct {
	InnerWebView
	id int32
}

func (v *androidHandleBackend) Handle() any { return v.id }
func TestAndroidHandleForwarding(t *testing.T) {
	for _, id := range []int32{-9, 0, 34} {
		v := NewWebView(&androidHandleBackend{id: id})
		if got := v.Handle(); got != id {
			t.Fatalf("handle = %v, want %d", got, id)
		}
	}
	if NewWebView(&fakeInnerWebView{}).Handle() != nil {
		t.Fatal("unexpected Android handle")
	}
}

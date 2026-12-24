// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// startPhone is startFake for iOS 17.5. There is no AppKit, so a call to it panics.
func startPhone(t testing.TB) *fake {
	f := startFake(t)
	f.phone, f.os = true, [3]int{17, 5, 0}
	mac, ui, half = nil, f, uiKit{}
	return f
}

func newPhone(t *testing.T) *fake {
	t.Helper()
	f := startPhone(t)
	t.Cleanup(func() {
		for _, e := range f.end() {
			t.Error(e)
		}
	})
	return f
}

func (f *fake) ConfigurationSetLimitsNavigationsToAppBoundDomains(c ID, on bool) {
	f.set("ConfigurationSetLimitsNavigationsToAppBoundDomains", c, func(o *object) { o.appBound = on }, on)
}
func (f *fake) ColorWithRGBA(r, g, b, a float64) ID {
	id := f.made("ColorWithRGBA", "color")
	if id != 0 {
		f.objects[id].rgba = []float64{r, g, b, a}
	}
	return id
}
func (f *fake) SystemBackgroundColor() ID { return f.made("SystemBackgroundColor", "system color") }
func (f *fake) ViewSetOpaque(v ID, on bool) {
	f.set("ViewSetOpaque", v, func(o *object) { o.opaque = on }, on)
}
func (f *fake) ViewSetBackgroundColor(v, color ID) {
	f.set("ViewSetBackgroundColor", v, func(o *object) { f.replace(&o.background, color) }, color)
}
func (f *fake) WebViewScrollView(w ID) ID {
	defer f.on("WebViewScrollView", w)()
	return f.object("scroll view")
}
func (f *fake) ScrollViewSetBounces(s ID, on bool) {
	f.set("ScrollViewSetBounces", s, func(o *object) { o.bounces = on }, on)
}
func (f *fake) WindowBecomeFirstResponder(w ID) {
	f.set("WindowBecomeFirstResponder", w, func(o *object) { o.first = w })
}
func (f *fake) WebViewSuperInputAccessoryView(w ID) ID {
	defer f.on("WebViewSuperInputAccessoryView", w)()
	return f.object("accessory of WebKit")
}

func TestUIKitCreateOrder(t *testing.T) {
	f := newPhone(t)
	v, w := f.webview(func(o *options) {
		o.URL, o.UserAgent, o.Devtools = ptr("tauri://localhost/"), ptr("agent"), true
		o.JavaScriptDisabled, o.LimitNavigationsToAppBoundDomains, o.AllowLinkPreview = true, true, false
		o.IPCHandler = func(wry.Request[string]) {}
		o.DocumentTitleChangedHandler = func(string) {}
		o.CustomProtocols["tauri"] = func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}
	})
	checkCalls(t, f.log,
		"NewConfiguration", "DefaultDataStore", "ConfigurationSetWebsiteDataStore configuration store",
		"Alloc scheme handler", "Init scheme handler", "ConfigurationSetURLSchemeHandler configuration scheme handler tauri",
		"ConfigurationUserContentController configuration", "Alloc webview", "ConfigurationPreferences configuration",
		"ConfigurationSetLimitsNavigationsToAppBoundDomains configuration true",
		"setValue:forKey: preferences allowsPictureInPictureMediaPlayback true",
		"ConfigurationDisallowContentJavaScript configuration",
		"setValue:forKey: configuration allowsInlineMediaPlayback true",
		"ConfigurationSetMediaTypes configuration 0",
		"PreferencesSetElementFullscreenEnabled preferences true",
		"InitWryWebView webview configuration", "SystemBackgroundColor", "ViewSetOpaque webview false",
		"ViewSetBackgroundColor view system color", "ViewSetBackgroundColor webview system color",
		"ViewSetAutoresizingMask webview 18", "WebViewScrollView webview", "ScrollViewSetBounces scroll view false",
		"WebViewSetInspectable webview true", "setValue:forKey: preferences developerExtrasEnabled true",
		"Alloc message delegate", "Init message delegate", "AddScriptMessageHandler controller message delegate ipc",
		"Alloc title observer", "Init title observer", "WebViewObserveTitle webview title observer",
		"Alloc download delegate", "Init download delegate", "Alloc navigation delegate", "Init navigation delegate",
		"WebViewSetNavigationDelegate webview navigation delegate",
		"Alloc ui delegate", "Init ui delegate", "WebViewSetUIDelegate webview ui delegate",
		"AddUserScript controller", "WebViewSetCustomUserAgent webview agent", "WebViewLoadRequest webview request",
		"WebViewSetAllowsLinkPreview webview false", "ViewAddSubview view webview",
	)
	// The view of the application is the parent, and WebKit keeps its own insets for the safe area.
	if web := f.o(v.webview); web.superview != w.view || web.frame != f.o(w.view).frame || web.linkPreview || v.parentView != 0 {
		t.Errorf("%+v", web)
	}
}

func TestUIKitVersions(t *testing.T) {
	for _, test := range []struct {
		os                           [3]int
		bound, stores, publicFullscr bool
	}{
		{[3]int{13, 7, 0}, false, false, false},
		{[3]int{14, 0, 0}, true, false, false},
		{[3]int{15, 3, 0}, true, false, false},
		{[3]int{15, 4, 0}, true, false, true},
		{[3]int{16, 0, 0}, true, false, true},
		{[3]int{17, 0, 0}, true, true, true},
	} {
		t.Run(fmt.Sprint(test.os), func(t *testing.T) {
			f := newPhone(t)
			f.os = test.os
			f.webview(func(o *options) {
				o.LimitNavigationsToAppBoundDomains, o.DataStoreIdentifier = true, &[16]byte{7}
				o.BackgroundThrottling = ptr(wry.BackgroundThrottlingDisabled)
			})
			for entry, want := range map[string]bool{
				"ConfigurationSetLimitsNavigations":                       test.bound,
				"DataStoreForIdentifier":                                  test.stores,
				"setValue:forKey: preferences inactiveSchedulingPolicy 2": test.stores,
				"PreferencesSetElementFullscreenEnabled":                  test.publicFullscr,
				"setValue:forKey: preferences fullScreenEnabled":          !test.publicFullscr,
			} {
				if got := position(f.log, entry) >= 0; got != want {
					t.Errorf("%s: %v", entry, got)
				}
			}
		})
	}
	f := newPhone(t)
	f.webview()
	if position(f.log, "ConfigurationSetLimitsNavigations") >= 0 {
		t.Error("limited without being asked")
	}
}

func TestUIKitBackground(t *testing.T) {
	for _, child := range []bool{false, true} {
		f := newPhone(t)
		w := f.window()
		v, err := f.make(w, child, func(o *options) { o.BackgroundColor = &wry.RGBA{R: 255, G: 51, B: 0, A: 102} })
		if err != nil {
			t.Fatal(err)
		}
		check := func(want ...float64) {
			t.Helper()
			web, parent := f.o(v.webview), f.o(w.view)
			if web.opaque || !slices.Equal(f.o(web.background).rgba, want) {
				t.Errorf("child %v: web view %v, not %v", child, f.o(web.background), want)
			}
			if child && parent.background != 0 || !child && parent.background != web.background {
				t.Errorf("child %v: parent %#x, web view %#x", child, parent.background, web.background)
			}
		}
		check(1, 0.2, 0, 0.4)
		if err := v.SetBackgroundColor(wry.RGBA{G: 255, B: 153, A: 255}); err != nil {
			t.Fatal(err)
		}
		check(0, 1, 0.6, 1)
		v.Close()
		w.close()
	}
}

func TestUIKitMethods(t *testing.T) {
	f := newPhone(t)
	v, w := f.webview()
	web := f.o(v.webview)
	web.frame = NSRect{Origin: NSPoint{X: 10, Y: 20}, Size: NSSize{Width: 300, Height: 400}}
	before := *web
	calls := len(f.log)
	if err := errors.Join(v.SetBounds(wry.Rect{}), v.Focus(), v.Print()); err != nil {
		t.Error(err)
	}
	v.OpenDevtools()
	v.CloseDevtools()
	if v.IsDevtoolsOpen() || web.frame != before.frame || len(f.log) != calls {
		t.Errorf("calls %v", f.log[calls:])
	}
	// Upstream quirk: y is turned around, 600-20-400.
	if bounds, err := v.Bounds(); err != nil || bounds.Position != (tao.LogicalPosition{X: 10, Y: 180}) ||
		bounds.Size != (wry.LogicalSize{Width: 300, Height: 400}) {
		t.Errorf("%+v, %v", bounds, err)
	}
	if err := v.FocusParent(); err != nil || w.o().first != w.id {
		t.Errorf("first responder %#x, %v", w.o().first, err)
	}
	if err := v.Zoom(1.5); err != nil || web.zoom != 1.5 {
		t.Errorf("zoom %v, %v", web.zoom, err)
	}
	// Rotation is the autoresizing mask; a window without a scene has no window for the view.
	f.o(w.view).window = 0
	if err := v.FocusParent(); err != nil {
		t.Error(err)
	}
	f.o(w.view).window = w.id
}

func TestUIKitHandles(t *testing.T) {
	a := attributes()
	for _, start := range platforms {
		f := start(t)
		var other any = UIKitWindowHandle{UIView: 0x10}
		if f.phone {
			other = AppKitWindowHandle{NSView: 0x10}
		}
		for _, handle := range []any{nil, other, UIKitWindowHandle{}, AppKitWindowHandle{}} {
			_, err := New(handleOf{handle}, &a.WebViewAttributes, &a.PlatformSpecificWebViewAttributes)
			if !errors.Is(err, wry.UnsupportedWindowHandleError{}) {
				t.Errorf("iOS %v, %#v: %v", f.phone, handle, err)
			}
		}
		for _, e := range f.end() {
			t.Error(e)
		}
	}
}

type handleOf struct{ handle any }

func (h handleOf) WindowHandle() (any, error) { return h.handle, nil }

func TestUIKitInputAccessoryView(t *testing.T) {
	f := newPhone(t)
	ask := func(builder wry.InputAccessoryViewBuilder) (kind string) {
		v, w := f.webview(func(o *options) { o.InputAccessoryViewBuilder = builder })
		f.AutoreleasePool(func() {
			if view := webviewInputAccessoryView(v.webview); view != 0 {
				kind = f.live(view, "accessory").kind // alive until the pool of the caller ends
			}
		})
		v.Close()
		w.close()
		return kind
	}
	if kind := ask(nil); kind != "accessory of WebKit" {
		t.Errorf("without a builder: %q", kind)
	}
	if kind := ask(func(any) any { return nil }); kind != "" {
		t.Errorf("removed: %q", kind)
	}
	if kind := ask(func(any) any { return "a string" }); kind != "" || position(f.log, "log: wry: the input accessory view must") < 0 {
		t.Errorf("no Owned: %q", kind)
	}
	if kind := ask(func(any) any { panic("on purpose") }); kind != "" {
		t.Errorf("panic: %q", kind)
	}
	// One view that the application keeps, for each time UIKit asks.
	mine := NewOwned(f.object("mine"))
	for range 2 {
		if kind := ask(func(any) any { return mine.Clone() }); kind != "mine" {
			t.Errorf("kept view: %q", kind)
		}
	}
	mine.Release()
}

// TestUIKitCloseInsideAccessory: the builder gets the web view, and may close it.
func TestUIKitCloseInsideAccessory(t *testing.T) {
	f := newPhone(t)
	var v *InnerWebView
	var got any
	var mine Owned
	v, _ = f.webview(func(o *options) {
		o.InputAccessoryViewBuilder = func(webview any) any {
			got = webview
			v.Close()
			mine = NewOwned(f.object("mine"))
			return mine
		}
	})
	id := v.webview
	f.AutoreleasePool(func() {
		if view := webviewInputAccessoryView(id); f.live(view, "accessory").kind != "mine" {
			t.Errorf("%#x", view)
		}
	})
	if mine.Get() != 0 {
		t.Error("the application still has the reference it gave away")
	}
	if got != id || f.o(id).refs != 0 {
		t.Errorf("the builder got %v, not %v; %d references", got, id, f.o(id).refs)
	}
}

func TestUIKitFailureOfEachObject(t *testing.T) {
	for _, name := range []string{"NewConfiguration", "Alloc webview", "InitWryWebView", "Alloc navigation delegate", "Init ui delegate"} {
		f := newPhone(t)
		w := f.window()
		f.fail[name] = true
		if v, err := f.make(w, false, everything); v != nil || !errors.Is(err, ErrNativeObject) {
			t.Errorf("%s: %v, %v", name, v, err)
		}
		w.close()
	}
}

// TestUIKitSceneGoneAndBack is an application whose scene is destroyed and connected again: a new window, a new
// web view, and the same addresses.
func TestUIKitSceneGoneAndBack(t *testing.T) { addressesUsedAgain(t, newPhone(t)) }

// TestUIKitSceneGoneFirst closes the web view after its window.
func TestUIKitSceneGoneFirst(t *testing.T) {
	f := newPhone(t)
	var got []request
	v, w := f.webview(everything, asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/")
	w.close()
	_, _ = v.Bounds()
	_ = v.FocusParent()
	if err := v.Close(); err != nil {
		t.Error(err)
	}
	got[0].r.Respond(response(t, 200, "late"))
	if state := f.o(task).state; state != "stopped" {
		t.Errorf("the task is %q", state)
	}
	f.drop(task)
}

// TestUIKitCommand is a command of a page: the address of the page in Origin, the body, and the answer.
func TestUIKitCommand(t *testing.T) {
	f := newPhone(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	for _, stream := range []bool{false, true} {
		task := f.start(v.webview, "tauri://localhost/echo", func(o *object) {
			o.method, o.headers = "POST", [][2]string{{"Origin", "tauri://localhost"}}
			if stream {
				o.stream = f.object("stream")
				f.o(o.stream).reads = []int{3, 2, 0}
			} else {
				o.body, o.hasBody = []byte("xxxxx"), true
			}
		})
		r := got[len(got)-1]
		if origin, _ := r.Headers.GetStr("origin"); string(origin.Bytes()) != "tauri://localhost" || string(r.Body) != "xxxxx" {
			t.Errorf("stream %v: origin %q, body %q", stream, origin.Bytes(), r.Body)
		}
		r.r.Respond(response(t, 200, "answer"))
		if o := f.o(task); o.state != "finished" || string(o.body) != "answer" {
			t.Errorf("stream %v: %+v", stream, o)
		}
		f.drop(task)
	}
}

package wkwebview

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

type options struct {
	wry.WebViewAttributes
	wry.PlatformSpecificWebViewAttributes
}

func attributes(change ...func(*options)) *options {
	o := &options{wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()}
	id := "main"
	o.ID = &id
	for _, fn := range change {
		fn(o)
	}
	return o
}

func ptr[T any](v T) *T { return &v }

func (f *fake) make(w *window, child bool, change ...func(*options)) (*InnerWebView, error) {
	o := attributes(change...)
	if child {
		return NewAsChild(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
	}
	return New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
}

// webview makes a window with a web view, and closes both at the end of the test.
func (f *fake) webview(change ...func(*options)) (*InnerWebView, *window) {
	f.t.Helper()
	w := f.window()
	v, err := f.make(w, false, change...)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { f.onCall = nil; v.Close(); w.close() })
	return v, w
}

func (f *fake) o(id ID) *object { return f.objects[id] }

func serve(name string, fn wry.CustomProtocolHandler) func(*options) {
	return func(o *options) { o.CustomProtocols[name] = fn }
}

func position(log []string, entry string) int {
	return slices.IndexFunc(log, func(s string) bool { return strings.HasPrefix(s, entry) })
}

func checkOrder(t *testing.T, log []string, entries ...string) {
	t.Helper()
	last := -1
	for _, entry := range entries {
		i := position(log[last+1:], entry)
		if i < 0 {
			t.Errorf("no %q after %d in\n%s", entry, last, strings.Join(log, "\n"))
			return
		}
		last += 1 + i
	}
}

// checkCalls compares all calls, so that one too many is noticed as well.
func checkCalls(t *testing.T, log []string, want ...string) {
	t.Helper()
	for i := range max(len(log), len(want)) {
		if i >= len(log) || i >= len(want) || log[i] != want[i] {
			t.Errorf("call %d differs:\n%s\n\nnot\n%s", i, strings.Join(log[min(i, len(log)):], "\n"), strings.Join(want[min(i, len(want)):], "\n"))
			return
		}
	}
}

// TestCreateOrderOfAChild has every option that TestCreateOrder leaves out, and none that it has.
func TestCreateOrderOfAChild(t *testing.T) {
	f := newFake(t)
	f.os = [3]int{12, 2, 0}
	w := f.window()
	defer w.close()
	v, err := f.make(w, true, func(o *options) {
		o.Incognito, o.JavaScriptDisabled, o.Autoplay, o.Visible = true, true, false, false
		o.BackgroundColor, o.HTML = &wry.RGBA{}, ptr("<p>")
		o.DownloadStartedHandler, o.DownloadCompletedHandler = nil, nil
		o.DocumentTitleChangedHandler = func(string) {}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	checkCalls(t, f.log,
		"NewConfiguration", "NonPersistentDataStore", "ConfigurationSetWebsiteDataStore configuration private store",
		"ConfigurationUserContentController configuration", "Alloc webview", "ConfigurationPreferences configuration",
		"setValue:forKey: preferences allowsPictureInPictureMediaPlayback true",
		"ConfigurationDisallowContentJavaScript configuration", "setValue:forKey: configuration drawsBackground false",
		"setValue:forKey: preferences fullScreenEnabled true",
		"ViewWindow view", "InitWryWebView webview configuration", "WebViewSetUnderPageBackgroundColor webview",
		"ViewSetAutoresizingMask webview 8", "WebViewSetAllowsBackForwardNavigationGestures webview false",
		"setValue:forKey: preferences tabFocusesLinks true", "WebViewSetHidden webview true",
		"Alloc title observer", "Init title observer", "WebViewObserveTitle webview title observer",
		"Alloc navigation delegate", "Init navigation delegate", "WebViewSetNavigationDelegate webview navigation delegate",
		"Alloc ui delegate", "Init ui delegate", "WebViewSetUIDelegate webview ui delegate",
		"ViewWindow view", "WindowSetTitlebarSeparatorStyleNone window",
		"WebViewLoadHTMLString webview", "WebViewSetAllowsLinkPreview webview true", "ViewAddSubview view webview",
	)
}

func TestWebKitGlobalDeclarations(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(func(o *options) {
		o.Extension.WebKitGlobals = "globals"
		o.IPCHandler = func(wry.Request[string]) {}
		o.InitializationScripts = []wry.InitializationScript{{Script: "app", ForMainFrameOnly: true}}
	})
	scripts := f.o(v.manager).scripts
	if len(scripts) != 3 || scripts[0] != (userScript{"globals", true}) ||
		!strings.Contains(scripts[1].source, "messageHandlers.ipc") ||
		scripts[2] != (userScript{"app", true}) {
		t.Errorf("WebKit initialization order: %v", scripts)
	}
}

func TestCreateOrder(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(func(o *options) {
		o.URL, o.UserAgent, o.Devtools = ptr("tauri://localhost/"), ptr("agent"), true
		o.IPCHandler = func(wry.Request[string]) {}
		o.CustomProtocols["tauri"] = func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}
		o.InitializationScripts = []wry.InitializationScript{{Script: "one", ForMainFrameOnly: true}, {Script: "two"}}
	})
	checkCalls(t, f.log,
		"NewConfiguration", "DefaultDataStore", "ConfigurationSetWebsiteDataStore configuration store",
		"Alloc scheme handler", "Init scheme handler", "ConfigurationSetURLSchemeHandler configuration scheme handler tauri",
		"ConfigurationUserContentController configuration", "Alloc webview", "ConfigurationPreferences configuration",
		"setValue:forKey: preferences allowsPictureInPictureMediaPlayback true",
		"ConfigurationSetMediaTypes configuration 0",
		"PreferencesSetElementFullscreenEnabled preferences true",
		"ViewWindow view", "InitWryWebView webview configuration",
		"ViewSetAutoresizingMask webview 18", "WebViewSetAllowsBackForwardNavigationGestures webview false",
		"setValue:forKey: preferences tabFocusesLinks true",
		"WebViewSetInspectable webview true", "setValue:forKey: preferences developerExtrasEnabled true",
		"Alloc message delegate", "Init message delegate", "AddScriptMessageHandler controller message delegate ipc",
		"Alloc download delegate", "Init download delegate", "Alloc navigation delegate", "Init navigation delegate", "WebViewSetNavigationDelegate webview navigation delegate",
		"Alloc ui delegate", "Init ui delegate", "WebViewSetUIDelegate webview ui delegate",
		"ViewWindow view", "WindowSetTitlebarSeparatorStyleNone window",
		"AddUserScript controller", "AddUserScript controller", "AddUserScript controller",
		"WebViewSetCustomUserAgent webview agent", "WebViewLoadRequest webview request", "WebViewSetAllowsLinkPreview webview true",
		"ViewWindow view", "Alloc parent", "Init parent", "ViewSetAutoresizingMask parent 18", "ViewAddSubview parent webview",
		"WindowSetContentView window parent", "WindowMakeFirstResponder window webview", "AppActivate",
	)
	web := f.o(v.webview)
	config := f.o(web.config)
	if config.controller != v.manager || f.o(config.preferences).kind != "preferences" {
		t.Error("the web view does not share the controller and the preferences of the configuration")
	}
	scripts := f.o(v.manager).scripts
	if len(scripts) != 3 || !strings.Contains(scripts[0].source, "messageHandlers.ipc") || !scripts[0].mainOnly ||
		scripts[1] != (userScript{"one", true}) || scripts[2] != (userScript{"two", false}) {
		t.Errorf("scripts %v", scripts)
	}
	if web.url != "tauri://localhost/" || web.agent != "agent" || !web.linkPreview || web.hidden {
		t.Errorf("web view %+v", web)
	}
	if w.o().first != v.webview || f.activated != "activate" || w.o().separator {
		t.Errorf("window %+v, %q", w.o(), f.activated)
	}
}

func TestCreateOptions(t *testing.T) {
	keys := func(f *fake, v *InnerWebView) map[string]any { return f.o(f.o(f.o(v.webview).config).preferences).keys }
	for name, c := range map[string]struct {
		os     [3]int
		change func(*options)
		check  func(t *testing.T, f *fake, v *InnerWebView, w *window)
	}{
		"macOS 12.2": {[3]int{12, 2, 0}, func(o *options) {
			o.BackgroundThrottling = ptr(wry.BackgroundThrottlingDisabled)
			o.DataStoreIdentifier = &[16]byte{7}
		}, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			k := keys(f, v)
			if k["fullScreenEnabled"] != true || k["elementFullscreenEnabled"] != nil || k["inactiveSchedulingPolicy"] != nil {
				t.Errorf("keys %v", k)
			}
			if f.o(v.dataStore).kind != "store" || f.activated != "ignoring other apps" {
				t.Errorf("%s, %q", f.o(v.dataStore).kind, f.activated)
			}
		}},
		"macOS 12.3": {[3]int{12, 3, 0}, func(*options) {}, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			if k := keys(f, v); k["elementFullscreenEnabled"] != true || k["fullScreenEnabled"] != nil {
				t.Errorf("keys %v", k)
			}
		}},
		"macOS 14": {[3]int{14, 0, 0}, func(o *options) {
			o.BackgroundThrottling = ptr(wry.BackgroundThrottlingDisabled)
			o.DataStoreIdentifier = &[16]byte{7}
		}, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			if keys(f, v)["inactiveSchedulingPolicy"] != int32(2) || f.o(v.dataStore).kind != "store 7" || f.o(f.o(v.webview).config).store != v.dataStore ||
				f.activated != "activate" {
				t.Errorf("keys %v, %s", keys(f, v), f.o(v.dataStore).kind)
			}
		}},
		"macOS 11": {[3]int{11, 7, 0}, func(o *options) { o.BackgroundColor = &wry.RGBA{R: 255} }, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			if err := v.SetBackgroundColor(wry.RGBA{G: 255}); err != nil || f.o(v.webview).under != [4]float64{} || f.o(v.webview).keys["drawsBackground"] != false {
				t.Errorf("%v, %v", f.o(v.webview).under, err)
			}
		}},
		"macOS 12.0": {[3]int{12, 0, 0}, func(o *options) { o.BackgroundColor = &wry.RGBA{R: 255} }, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			if f.o(v.webview).under != [4]float64{1} {
				t.Errorf("created with %v", f.o(v.webview).under)
			}
			if err := v.SetBackgroundColor(wry.RGBA{G: 255}); err != nil || f.o(v.webview).under != [4]float64{0, 1} {
				t.Errorf("%v, %v", f.o(v.webview).under, err)
			}
		}},
		"macOS 13.0": {[3]int{13, 0, 0}, func(o *options) {
			o.BackgroundThrottling = ptr(wry.BackgroundThrottlingDisabled)
			o.DataStoreIdentifier = &[16]byte{7}
		}, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			k := keys(f, v)
			if k["elementFullscreenEnabled"] != true || k["fullScreenEnabled"] != nil || k["inactiveSchedulingPolicy"] != nil ||
				f.o(v.dataStore).kind != "store" || f.activated != "ignoring other apps" {
				t.Errorf("keys %v, %s, %q", k, f.o(v.dataStore).kind, f.activated)
			}
		}},
		"suspend": {[3]int{15}, func(o *options) { o.BackgroundThrottling = ptr(wry.BackgroundThrottlingSuspend) },
			func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
				if keys(f, v)["inactiveSchedulingPolicy"] != int32(0) {
					t.Errorf("keys %v", keys(f, v))
				}
			}},
		"throttle": {[3]int{15}, func(o *options) { o.BackgroundThrottling = ptr(wry.BackgroundThrottlingThrottle) },
			func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
				if keys(f, v)["inactiveSchedulingPolicy"] != int32(1) {
					t.Errorf("keys %v", keys(f, v))
				}
			}},
		"incognito wins": {[3]int{15}, func(o *options) { o.Incognito, o.DataStoreIdentifier = true, &[16]byte{7} },
			func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
				if f.o(v.dataStore).kind != "private store" {
					t.Error(f.o(v.dataStore).kind)
				}
			}},
		"hidden": {[3]int{15}, func(o *options) { o.Visible = false }, func(t *testing.T, f *fake, v *InnerWebView, w *window) {
			if !f.o(v.webview).hidden || w.o().first != 0 || f.activated != "" {
				t.Error("a hidden web view takes the focus")
			}
		}},
		"unfocused": {[3]int{15}, func(o *options) { o.Focused = false }, func(t *testing.T, f *fake, v *InnerWebView, w *window) {
			if f.o(v.webview).hidden || w.o().first != 0 || f.activated != "" {
				t.Error("an unfocused web view takes the focus")
			}
		}},
		"color": {[3]int{15}, func(o *options) { o.BackgroundColor = &wry.RGBA{R: 255, G: 51, B: 0, A: 102} },
			func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
				if f.o(v.webview).under != [4]float64{1, 0.2, 0, 0.4} || position(f.log, "setValue:forKey: configuration drawsBackground false") < 0 {
					t.Error(f.o(v.webview).under)
				}
			}},
		"no script, no autoplay, html, gestures, no preview": {[3]int{15}, func(o *options) {
			o.JavaScriptDisabled, o.Autoplay, o.HTML, o.BackForwardNavigationGesture = true, false, ptr("<p>"), true
			o.AllowLinkPreview, o.Transparent = false, true
		}, func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
			web := f.o(v.webview)
			if config := f.o(web.config); !config.noScript || config.media != 7 || web.html != "<p>" || !web.gestures || web.linkPreview {
				t.Errorf("%+v", web)
			}
			if position(f.log, "setValue:forKey: configuration drawsBackground false") < 0 {
				t.Error("not transparent")
			}
		}},
		"url wins over html": {[3]int{15}, func(o *options) { o.HTML, o.URL = ptr("<p>"), ptr("a:b") },
			func(t *testing.T, f *fake, v *InnerWebView, _ *window) {
				if web := f.o(v.webview); web.html != "" || web.url != "a:b" {
					t.Errorf("%+v", web)
				}
			}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.os = c.os
			v, w := f.webview(c.change)
			c.check(t, f, v, w)
		})
	}
}

func TestIDsAreCounted(t *testing.T) {
	f := newFake(t)
	noID := func(o *options) { o.ID = nil }
	a, _ := f.webview(noID)
	b, _ := f.webview(noID)
	if a.ID() == b.ID() || a.ID() == "" {
		t.Errorf("%q and %q", a.ID(), b.ID())
	}
}

func TestFrame(t *testing.T) {
	bounds := func(r wry.Rect) func(*options) { return func(o *options) { o.Bounds = &r } }
	logical := wry.Rect{Position: tao.LogicalPosition{X: 10.5, Y: 20.4}, Size: wry.LogicalSize{Width: 99.5, Height: 50.2}}
	physical := wry.Rect{Position: tao.PhysicalPosition{X: 21, Y: 41}, Size: wry.PhysicalSize{Width: 201, Height: 100}}
	for name, c := range map[string]struct {
		child, flipped bool
		change         func(*options)
		want           NSRect
	}{
		"fills the window":               {false, false, func(*options) {}, NSRect{}},
		"quirk: a position all the same": {false, false, bounds(logical), NSRect{Origin: NSPoint{X: 11, Y: -20}}},
		"child":                          {true, false, bounds(logical), NSRect{NSPoint{11, 600 - 20 - 100 + 50}, NSSize{100, 50}}},
		"child in a flipped view":        {true, true, bounds(logical), NSRect{NSPoint{11, 20}, NSSize{100, 50}}},
		"physical child":                 {true, true, bounds(physical), NSRect{NSPoint{11, 21}, NSSize{101, 50}}},
		"child without bounds":           {true, false, func(o *options) { o.Bounds = nil }, NSRect{Size: NSSize{800, 600}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.close()
			f.o(w.view).flipped = c.flipped
			v, err := f.make(w, c.child, c.change)
			if err != nil {
				t.Fatal(err)
			}
			defer v.Close()
			if got := f.o(v.webview).frame; got != c.want {
				t.Errorf("%v, not %v", got, c.want)
			}
		})
	}
}

func TestChildWebView(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	v, err := f.make(w, true)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	web := f.o(v.webview)
	if web.superview != w.view || web.mask != nsViewMinYMargin || w.o().content != w.view || w.o().first != 0 {
		t.Errorf("%+v", web)
	}
	if f.activated != "activate" {
		t.Error("a visible child does not activate the application")
	}
	rect := wry.Rect{Position: tao.LogicalPosition{X: 5, Y: 6}, Size: wry.LogicalSize{Width: 70, Height: 80}}
	for range 2 {
		if err := v.SetBounds(rect); err != nil {
			t.Fatal(err)
		}
		if got, err := v.Bounds(); err != nil || got != rect {
			t.Errorf("%v, %v", got, err)
		}
		f.o(w.view).flipped = true
	}
	f.o(w.view).flipped = true
	for _, c := range []struct {
		bounds wry.Rect
		want   NSRect
	}{
		{wry.Rect{Position: tao.LogicalPosition{X: 5.5, Y: 6.4}, Size: wry.LogicalSize{Width: 70.5, Height: 80.4}}, NSRect{NSPoint{6, 6}, NSSize{71, 80}}},
		{wry.Rect{Position: tao.PhysicalPosition{X: 11, Y: 12}, Size: wry.PhysicalSize{Width: 141, Height: 160}}, NSRect{NSPoint{6, 6}, NSSize{71, 80}}},
		{wry.Rect{Position: tao.LogicalPosition{X: -5.5, Y: -6.4}, Size: wry.LogicalSize{}}, NSRect{Origin: NSPoint{-6, -6}}},
	} {
		if err := v.SetBounds(c.bounds); err != nil || web.frame != c.want {
			t.Errorf("%v: %v, %v", c.bounds, web.frame, err)
		}
	}
	if webviewPerformKeyEquivalent(v.webview, w.view) {
		t.Error("a child takes key equivalents")
	}
	if err := v.SetTrafficLightInset(tao.LogicalPosition{X: 1, Y: 1}); err != nil || position(f.log, "ViewSetFrameOrigin") >= 0 {
		t.Errorf("a child moves the traffic lights, %v", err)
	}
	if err := v.FocusParent(); err != nil || w.o().first != w.view {
		t.Errorf("FocusParent: %v", err)
	}
	if err := v.Focus(); err != nil || w.o().first != v.webview {
		t.Errorf("Focus: %v", err)
	}
}

// TestQuirkFocusParentOfAFullWebView: the view of the window is no longer in the window.
func TestQuirkFocusParentOfAFullWebView(t *testing.T) {
	f := newFake(t)
	v, w := f.webview()
	if err := v.FocusParent(); err != nil || w.o().first != v.webview {
		t.Errorf("the focus is on %d, %v", w.o().first, err)
	}
	if position(f.log, "WindowMakeFirstResponder window view") < 0 {
		t.Error("AppKit is not asked")
	}
}

func TestErrors(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	for name, c := range map[string]struct {
		window wry.HasWindowHandle
		change func(*options)
		want   error
	}{
		"no window":       {nil, func(*options) {}, wry.UnsupportedWindowHandleError{}},
		"other handle":    {handle{1, nil}, func(*options) {}, wry.UnsupportedWindowHandleError{}},
		"empty handle":    {handle{AppKitWindowHandle{}, nil}, func(*options) {}, wry.UnsupportedWindowHandleError{}},
		"no handle":       {handle{nil, errTest}, func(*options) {}, errTest},
		"configuration":   {w, func(o *options) { o.WebViewConfiguration = 1 }, ErrInvalidConfiguration},
		"no longer owned": {w, func(o *options) { o.WebViewConfiguration = Owned{} }, ErrInvalidConfiguration},
		"throttling":      {w, func(o *options) { o.BackgroundThrottling = ptr(wry.BackgroundThrottlingPolicy(9)) }, nil},
		"url":             {w, func(o *options) { o.URL = ptr("a b") }, nil},
		"position":        {w, func(o *options) { o.Bounds = &wry.Rect{} }, nil},
	} {
		o := attributes(c.change)
		v, err := New(c.window, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		if err == nil || v != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %v, %v", name, v, err)
		}
	}
	if w.o().content != w.view {
		t.Error("the content of the window has been replaced")
	}
	var inner wry.InnerWebView
	if inner, _ = (Backend{}).New(handle{nil, errTest}, &attributes().WebViewAttributes, &attributes().PlatformSpecificWebViewAttributes); inner != nil {
		t.Error("a nil *InnerWebView in the interface")
	}
}

var errTest = errors.New("test")

type handle struct {
	value any
	err   error
}

func (h handle) WindowHandle() (any, error) { return h.value, h.err }

// viewHandle is a handle of tauri-runtime-wry, which this package knows by its method.
type viewHandle uintptr

func (h viewHandle) NSView() uintptr { return uintptr(h) }

func TestHandleOfTheRuntime(t *testing.T) {
	if view, err := nsViewOf(handle{viewHandle(7), nil}); view != 7 || err != nil {
		t.Error(view, err)
	}
	if _, err := nsViewOf(handle{viewHandle(0), nil}); !errors.Is(err, wry.UnsupportedWindowHandleError{}) {
		t.Error(err)
	}
}

// everything makes a web view with all options that add an object.
func everything(o *options) {
	o.IPCHandler = func(wry.Request[string]) {}
	o.DocumentTitleChangedHandler = func(string) {}
	o.URL = ptr("tauri://localhost/")
	o.TrafficLightInset = tao.LogicalPosition{X: 9, Y: 9}
	o.CustomProtocols["tauri"] = func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}
	o.CustomProtocols["asset"] = o.CustomProtocols["tauri"]
	o.InitializationScripts = []wry.InitializationScript{{Script: "a"}}
	o.BackgroundColor = &wry.RGBA{}
	o.Devtools = true
	o.BackgroundThrottling = ptr(wry.BackgroundThrottlingDisabled)
	o.UserAgent = ptr("agent")
	o.Visible = true
}

// TestFailureOfEachObject lets every object that can be missing be missing. The fake finds what is left over.
func TestFailureOfEachObject(t *testing.T) {
	for _, name := range []string{
		"NewConfiguration", "DefaultDataStore", "ConfigurationUserContentController", "ConfigurationPreferences",
		"Alloc scheme handler", "Init scheme handler", "Alloc webview", "InitWryWebView", "ViewWindow",
		"Alloc message delegate", "Init message delegate", "Alloc title observer", "Init title observer",
		"Alloc download delegate", "Init download delegate", "Alloc navigation delegate", "Init navigation delegate",
		"Alloc ui delegate", "Init ui delegate", "Alloc parent", "Init parent",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.close()
			f.fail[name] = true
			v, err := f.make(w, false, everything)
			if v != nil || !errors.Is(err, ErrNativeObject) && !errors.Is(err, ErrWindowClosed) {
				t.Errorf("%v, %v", v, err)
			}
			if w.o().content != w.view {
				t.Error("the content of the window has been replaced")
			}
		})
	}
}

// TestWindowClosesDuringCreation closes the window from inside each native call of the constructor. The
// result is an error or a web view that can be closed, nothing is attached to the closed window, and
// nothing is left over.
func TestWindowClosesDuringCreation(t *testing.T) {
	for i := range 4 {
		child, start := i%2 == 1, platforms[i/2]
		// n is 0 for a run that is left alone, which counts the calls.
		total := 0
		for n := 0; n <= total; n++ {
			f := start(t)
			w := f.window()
			f.onCall = func(call int, _ string) {
				if n == 0 {
					total = call
				} else if call == n {
					w.close()
				}
			}
			v, err := f.make(w, child, everything)
			f.onCall = nil
			if n == 0 && err != nil || n > 0 && !errors.Is(err, ErrWindowClosed) {
				t.Errorf("iOS %v, child %v, closed in call %d: %v", f.phone, child, n, err)
			}
			if v != nil {
				v.Close()
			}
			w.close()
			for _, e := range f.end() {
				t.Errorf("iOS %v, child %v, closed in call %d: %s", f.phone, child, n, e)
			}
		}
		if total < 30 {
			t.Errorf("only %d calls", total)
		}
	}
}

type liveContentWindow struct{ *window }

func (w liveContentWindow) WindowHandle() (any, error) {
	if w.closed {
		return nil, errors.New("the window is closed")
	}
	return AppKitWindowHandle{NSView: w.o().content}, nil
}

// Regression: on macOS, tao's Window.NSView returns the live contentView, which
// inject replaces with WryWebViewParent. Creation must still accept the window
// after WindowSetContentView and still reject once it closes.
func TestInjectReplacedContentViewStaysOpen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	o := attributes(everything)
	v, err := New(liveContentWindow{w}, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
	if err != nil {
		t.Fatalf("New with live contentView failed: %v", err)
	}
	if w.o().content != v.parentView {
		v.Close()
		t.Fatalf("contentView = %v, want parentView %v", w.o().content, v.parentView)
	}
	v.Close()
	w.close()
	for _, e := range f.end() {
		t.Errorf("%s", e)
	}
}

// platforms begin a test as macOS and as iOS.
var platforms = []func(testing.TB) *fake{startFake, startPhone}

// methods are all of InnerWebView that need the main thread.
var methods = map[string]func(*InnerWebView) error{
	"URL":                  func(v *InnerWebView) error { _, err := v.URL(); return err },
	"Eval":                 func(v *InnerWebView) error { return v.Eval("1", func(string) {}) },
	"Print":                func(v *InnerWebView) error { return v.Print() },
	"PrintWithOptions":     func(v *InnerWebView) error { return v.PrintWithOptions(nil) },
	"CookiesForURL":        func(v *InnerWebView) error { _, err := v.CookiesForURL("https://a"); return err },
	"Cookies":              func(v *InnerWebView) error { _, err := v.Cookies(); return err },
	"SetCookie":            func(v *InnerWebView) error { return v.SetCookie(&wry.Cookie{}) },
	"DeleteCookie":         func(v *InnerWebView) error { return v.DeleteCookie(&wry.Cookie{}) },
	"Zoom":                 func(v *InnerWebView) error { return v.Zoom(2) },
	"SetBackgroundColor":   func(v *InnerWebView) error { return v.SetBackgroundColor(wry.RGBA{}) },
	"LoadURL":              func(v *InnerWebView) error { return v.LoadURL("a:b") },
	"LoadHTML":             func(v *InnerWebView) error { return v.LoadHTML("a") },
	"Reload":               func(v *InnerWebView) error { return v.Reload() },
	"GoForward":            func(v *InnerWebView) error { return v.GoForward() },
	"GoBack":               func(v *InnerWebView) error { return v.GoBack() },
	"CanGoForward":         func(v *InnerWebView) error { _, err := v.CanGoForward(); return err },
	"CanGoBack":            func(v *InnerWebView) error { _, err := v.CanGoBack(); return err },
	"ClearAllBrowsingData": func(v *InnerWebView) error { return v.ClearAllBrowsingData() },
	"Bounds":               func(v *InnerWebView) error { _, err := v.Bounds(); return err },
	"SetBounds": func(v *InnerWebView) error {
		return v.SetBounds(wry.Rect{Position: tao.LogicalPosition{X: 1, Y: 1}, Size: wry.LogicalSize{Width: 10, Height: 10}})
	},
	"SetVisible":           func(v *InnerWebView) error { return v.SetVisible(true) },
	"Focus":                func(v *InnerWebView) error { return v.Focus() },
	"FocusParent":          func(v *InnerWebView) error { return v.FocusParent() },
	"SetTrafficLightInset": func(v *InnerWebView) error { return v.SetTrafficLightInset(tao.LogicalPosition{X: 1, Y: 1}) },
}

// getters return an Owned, or nothing.
var getters = map[string]func(*InnerWebView) any{
	"RawWebView": (*InnerWebView).RawWebView, "Manager": (*InnerWebView).Manager, "NSWindow": (*InnerWebView).NSWindow,
}

// TestWebViewClosesInsideEachMethod closes the web view, or the window under it, from inside each native
// call of each method.
func TestWebViewClosesInsideEachMethod(t *testing.T) {
	for name, method := range methods {
		for i := range 4 {
			child, start := i%2 == 1, platforms[i/2]
			for _, what := range []string{"web view", "window", "both"} {
				for n := 1; n < 20; n++ {
					f := start(t)
					w := f.window()
					v, err := f.make(w, child, everything)
					if err != nil {
						t.Fatal(err)
					}
					v.pendingScripts.take()
					reached := false
					f.calls, f.created = 0, true
					f.onCall = func(call int, _ string) {
						if call == n {
							reached = true
							if what != "window" {
								v.Close()
							}
							if what != "web view" {
								w.close()
							}
						}
					}
					_ = method(v)
					f.onCall = nil
					v.Close()
					w.close()
					for _, e := range f.end() {
						t.Errorf("%s, iOS %v, child %v, %s closed in call %d: %s", name, f.phone, child, what, n, e)
					}
					if !reached {
						break
					}
				}
			}
		}
	}
}

func TestAfterClose(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(everything)
	for range 2 {
		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
	}
	before := len(f.log)
	for name, method := range methods {
		if err := method(v); !errors.Is(err, ErrWebViewClosed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, get := range getters {
		if o := get(v).(Owned); o.Get() != 0 {
			t.Errorf("%s returns an object", name)
		}
	}
	v.OpenDevtools()
	v.CloseDevtools()
	if v.IsDevtoolsOpen() || v.ID() != "main" {
		t.Error("devtools or id")
	}
	if len(f.log) != before {
		t.Errorf("calls after Close: %v", f.log[before:])
	}
}

func TestOffTheMainThread(t *testing.T) {
	f := newFake(t)
	v, w := f.webview()
	f.threads = true
	before := len(f.log)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for name, method := range methods {
			if err := method(v); !errors.Is(err, wry.NotMainThreadError{}) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := v.Close(); !errors.Is(err, wry.NotMainThreadError{}) {
			t.Error(err)
		}
		if _, err := f.make(w, false); !errors.Is(err, wry.NotMainThreadError{}) {
			t.Error(err)
		}
		if err := (Backend{}).FetchDataStoreIdentifiers(nil); !errors.Is(err, wry.NotMainThreadError{}) {
			t.Error(err)
		}
		(Backend{}).RemoveDataStore([16]byte{}, func(err error) {
			if !errors.Is(err, wry.NotMainThreadError{}) {
				t.Error(err)
			}
		})
	}()
	<-done
	if len(f.log) != before {
		t.Errorf("calls: %v", f.log[before:])
	}
}

// TestCloseInsideClose: AppKit can call the window delegate from any message of Close.
func TestCloseInsideClose(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(everything)
	n := 0
	f.onCall = func(int, string) {
		if n++; n > 100 {
			t.Fatal("Close runs again from inside itself")
		}
		v.Close()
	}
	v.Close()
	f.onCall = nil
	w.close()
}

// TestCopies has two Go values for one web view. What it owns is given back once, also after its addresses belong
// to something else.
func TestCopies(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(everything)
	c := *v
	webview := v.webview
	f.recycle = true
	v.Close()
	// Everything that was deallocated is replaced, so a second release would find a living object.
	var others []ID
	for len(f.freed) > 0 {
		others = append(others, f.object("replacement"))
	}
	if !slices.Contains(others, webview) {
		t.Fatal("the address of the web view is not used again")
	}
	before := len(f.log)
	if err := c.Close(); err != nil {
		t.Error(err)
	}
	for name, method := range methods {
		if err := method(&c); !errors.Is(err, ErrWebViewClosed) {
			t.Errorf("%s of the copy: %v", name, err)
		}
	}
	for name, get := range getters {
		if get(&c).(Owned).Get() != 0 {
			t.Errorf("%s of the copy returns an object", name)
		}
	}
	if len(f.log) != before {
		t.Errorf("calls after Close: %v", f.log[before:])
	}
	for _, id := range others {
		if f.o(id).refs != 1 {
			t.Errorf("a replacement has %d references", f.o(id).refs)
		}
		f.drop(id)
	}
	f.recycle = false
	w.close()

	// The other way around, and the zero value.
	v, _ = f.webview(everything)
	c = *v
	c.Close()
	if err := v.Reload(); !errors.Is(err, ErrWebViewClosed) {
		t.Error(err)
	}
	var zero InnerWebView
	if err := zero.Reload(); !errors.Is(err, ErrWebViewClosed) || zero.Close() != nil || zero.ID() != "" {
		t.Error("the zero value", err)
	}
}

// TestAddressesUsedAgain makes and closes web views whose objects all get the addresses of those before.
func TestAddressesUsedAgain(t *testing.T) { addressesUsedAgain(t, newFake(t)) }

func addressesUsedAgain(t *testing.T, f *fake) {
	f.recycle = true
	var last request
	for i := range 4 {
		var got []request
		var body string
		v, w := f.webview(everything, func(o *options) {
			o.IPCHandler = func(r wry.Request[string]) { body = r.Body }
			asynchronous(&got)(o)
		})
		task := f.start(v.webview, "tauri://localhost/")
		if last.r != nil {
			last.r.Respond(response(t, 200, "late")) // to the web view before
		}
		if f.o(task).state != "" {
			t.Fatal("a late answer reached a new task")
		}
		if i%2 == 0 {
			got[0].r.Respond(response(t, 200, "x"))
		} else {
			last = got[0]
		}
		if f.post(v.webview, "m", "a:b", true); body != "m" || len(webviews) != 1 || len(messageDelegates) != 1 {
			t.Errorf("round %d: message %q, %d web views", i, body, len(webviews))
		}
		v.Close()
		w.close()
		f.drop(task)
	}
}

// TestForeignMessageHandler is a configuration whose controller has a handler that this package did not add.
// Upstream catches the exception and the web view has no messages; the old handler stays.
func TestForeignMessageHandler(t *testing.T) {
	f := newFake(t)
	config := f.NewConfiguration()
	controller := f.ConfigurationUserContentController(config)
	defer f.drop(controller)
	var got []string
	foreign := newWryWebViewDelegate(controller, 0, func(r wry.Request[string]) { got = append(got, r.Body) })
	defer f.drop(foreign)
	v, _ := f.webview(func(o *options) {
		o.WebViewConfiguration = NewOwned(config)
		o.IPCHandler = func(wry.Request[string]) { t.Error("a message") }
	})
	if v.ipcHandlerDelegate == 0 || f.o(controller).messages["ipc"] != foreign || f.o(v.ipcHandlerDelegate).refs != 1 {
		t.Error("the handler was replaced")
	}
	if position(f.log, "log: wry: the content controller has a message handler") < 0 {
		t.Error("nothing is logged")
	}
	f.post(v.webview, "1", "a:b", true)
	if !slices.Equal(got, []string{"1"}) {
		t.Errorf("the old handler got %q", got)
	}
	// Closing removes the handler by its name, also when it is not the one of the web view.
	v.Close()
	if handler := f.o(controller).messages["ipc"]; handler != 0 {
		t.Errorf("the handler %#x is left", handler)
	}
}

// TestErrorBeforeInit fails after the web view has been allocated. The fake refuses to release it uninitialized.
func TestErrorBeforeInit(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	for name, change := range map[string]func(*options){
		"position": func(o *options) { o.Bounds = &wry.Rect{} },
		"size":     func(o *options) { o.Bounds = &wry.Rect{Position: tao.LogicalPosition{}} },
	} {
		f.log = nil
		if v, err := f.make(w, true, change); err == nil || v != nil {
			t.Errorf("%s: %v", name, err)
		}
		checkOrder(t, f.log, "Alloc webview", "InitWryWebView webview configuration")
	}
}

func TestDropOrder(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(everything)
	webview := v.webview
	f.log = nil
	v.Close()
	checkOrder(t, f.log, "RemoveScriptMessageHandler controller ipc", "ViewRemoveFromSuperview webview")
	if f.o(webview).refs != 0 {
		t.Error("the web view is not deallocated")
	}
	if content := f.o(w.o().content); content.kind != "parent" || len(content.owns) != 0 {
		t.Errorf("the window has %+v", content)
	}
}

// TestSharedController is a popup on the configuration of its opener.
func TestSharedController(t *testing.T) {
	for _, openerFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("opener closed first %v", openerFirst), func(t *testing.T) {
			f := newFake(t)
			got := []string{}
			opener, _ := f.webview(func(o *options) {
				o.IPCHandler = func(r wry.Request[string]) { got = append(got, "opener "+r.Body) }
				o.InitializationScripts = []wry.InitializationScript{{Script: "opener"}}
				o.CustomProtocols["tauri"] = func(id string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
					got = append(got, "tauri of "+id)
					r.Respond(wry.DefaultResponse[[]byte](nil))
				}
			})
			config := NewOwned(f.Retain(f.o(opener.webview).config))
			f.o(config.Get()).kind = "configuration"
			f.o(config.Get()).keys = map[string]any{}
			popup, _ := f.webview(func(o *options) {
				o.ID = ptr("popup")
				o.WebViewConfiguration = config
				o.IPCHandler = func(r wry.Request[string]) { got = append(got, "popup "+r.Body) }
				o.InitializationScripts = []wry.InitializationScript{{Script: "popup"}}
				o.CustomProtocols["tauri"] = func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) { t.Error("the popup serves tauri") }
				o.Incognito = true // ignored: the store is that of the configuration
			})
			if config.Get() != 0 {
				t.Error("the configuration is not used up")
			}
			if popup.manager != opener.manager || popup.dataStore != opener.dataStore || popup.ipcHandlerDelegate != 0 {
				t.Error("the popup does not share the controller and the store")
			}
			if n := len(f.o(opener.manager).scripts); n != 2 {
				t.Errorf("%d scripts", n)
			}
			f.post(popup.webview, "1", "tauri://localhost/", true)
			task := f.start(popup.webview, "tauri://localhost/")
			f.drop(task)

			first, second := popup, opener
			if openerFirst {
				first, second = opener, popup
			}
			first.Close()
			if !f.post(second.webview, "2", "tauri://localhost/", true) {
				t.Error("closing one web view takes the messages of the other")
			}
			if want := []string{"opener 1", "tauri of main", "opener 2"}; !slices.Equal(got, want) {
				t.Errorf("%q, not %q", got, want)
			}
			if openerFirst {
				// An upstream quirk: nobody removes the handler any more.
				controller := second.manager
				second.Close()
				if f.o(controller).messages["ipc"] == 0 {
					t.Error("the handler has been removed")
				}
				removeIPCHandler(controller) // so that nothing is left over
			}
		})
	}
}

// A wry 0.58 popup can be the last user of its opener's controller. The
// controller must then be usable by a later webview with its own handler.
func TestLastPopupClosesWry058(t *testing.T) {
	for _, withHandler := range []bool{false, true} {
		t.Run(fmt.Sprintf("handler=%v", withHandler), func(t *testing.T) {
			f := newFake(t)
			var got []string
			opener, _ := f.webview(func(o *options) {
				o.Extension.Wry058 = true
				if withHandler {
					o.IPCHandler = func(r wry.Request[string]) { got = append(got, "old "+r.Body) }
				}
			})
			controller := f.Retain(opener.manager)
			defer f.drop(controller)
			cfg := f.Retain(f.o(opener.webview).config)
			defer f.drop(cfg)
			open := func(id string) *InnerWebView {
				f.o(cfg).kind = "configuration"
				f.o(cfg).keys = map[string]any{}
				view, _ := f.webview(func(o *options) {
					o.Extension.Wry058 = true
					o.ID = &id
					o.WebViewConfiguration = NewOwned(f.Retain(cfg))
					o.IPCHandler = func(r wry.Request[string]) { got = append(got, id+" "+r.Body) }
				})
				return view
			}
			first, last := open("first"), open("last")
			opener.Close()
			first.Close()
			if active := f.o(controller).messages["ipc"] != 0; active != withHandler {
				t.Fatalf("handler while a popup is open = %v", active)
			}
			if withHandler {
				f.post(last.webview, "live", "tauri://localhost/", true)
			}
			last.Close()
			if f.o(controller).messages["ipc"] != 0 {
				t.Error("opener's handler survived the last popup")
				removeIPCHandler(controller)
			}
			if removed := position(f.log, "RemoveScriptMessageHandler") >= 0; removed != withHandler {
				t.Fatalf("removed handler = %v, installed = %v", removed, withHandler)
			}
			next := open("next")
			f.post(next.webview, "new", "tauri://localhost/", true)
			next.Close()
			want := []string{"next new"}
			if withHandler {
				want = append([]string{"old live"}, want...)
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// TestSecondMessageHandler is a third web view on a controller whose opener was closed first. Upstream
// catches the exception of WebKit, and the old handler goes on.
func TestSecondMessageHandler(t *testing.T) {
	f := newFake(t)
	var got []string
	v, _ := f.webview(func(o *options) {
		o.IPCHandler = func(r wry.Request[string]) { got = append(got, "first "+r.Body) }
	})
	d := newWryWebViewDelegate(v.manager, v.webview, func(r wry.Request[string]) { got = append(got, "second "+r.Body) })
	if d == 0 {
		t.Fatal("no delegate")
	}
	f.post(v.webview, "1", "a:b", true)
	f.drop(d)
	f.post(v.webview, "2", "a:b", true)
	if want := []string{"first 1", "first 2"}; !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
}

func TestMessages(t *testing.T) {
	f := newFake(t)
	var got []string
	v, _ := f.webview(func(o *options) {
		o.IPCHandler = func(r wry.Request[string]) {
			got = append(got, r.URI.String()+" "+r.Body)
			if r.Body == "panic" {
				panic("on purpose")
			}
		}
	})
	for _, m := range []struct {
		body, url string
		text      bool
	}{
		{"one", "tauri://localhost/a", true}, {"cut\x00off", "http://x/", true}, {"no text", "http://x/", false},
		{"no url", "", true}, {"bad url", "a b", true}, {"panic", "http://x/", true}, {"last", "http://x/", true},
	} {
		f.post(v.webview, m.body, m.url, m.text)
	}
	want := []string{"tauri://localhost/a one", "http://x/ cut", "http://x/ panic", "http://x/ last"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
}

func TestCloseInsideCallbacks(t *testing.T) {
	f := newFake(t)
	var v *InnerWebView
	calls := 0
	shut := func() { calls++; v.Close() }
	change := func(o *options) {
		o.IPCHandler = func(wry.Request[string]) { shut() }
		o.DocumentTitleChangedHandler = func(string) { shut() }
		o.CustomProtocols["tauri"] = func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
			shut()
			r.Respond(wry.DefaultResponse([]byte("late")))
		}
	}
	v, _ = f.webview(change)
	f.post(v.webview, "x", "a:b", true)
	v, _ = f.webview(change)
	f.setTitle(v.webview, "x")
	v, _ = f.webview(change)
	task := f.start(v.webview, "tauri://localhost/")
	if state := f.o(task).state; state != "stopped" {
		t.Errorf("the task is %q", state)
	}
	f.drop(task)
	if calls != 3 {
		t.Errorf("%d calls", calls)
	}
}

func TestTitle(t *testing.T) {
	f := newFake(t)
	var got []string
	v, _ := f.webview(func(o *options) { o.DocumentTitleChangedHandler = func(s string) { got = append(got, s) } })
	f.setTitle(v.webview, "one")
	titleObserveValue(v.documentTitleChangedObserver, "URL", v.webview)
	titleObserveValue(v.documentTitleChangedObserver, "title", 0)
	f.setTitle(v.webview, "")
	if !slices.Equal(got, []string{"one", ""}) {
		t.Errorf("%q", got)
	}
}

func TestEval(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview()
	var got []string
	callback := func(s string) { got = append(got, s) }
	// An upstream quirk: the callback of a script that waits is forgotten.
	if err := errors.Join(v.Eval("early", callback), v.Eval("early 2", nil)); err != nil || len(f.evaluated) != 0 {
		t.Fatalf("%v, %d scripts", err, len(f.evaluated))
	}
	if scripts := v.pendingScripts.take(); !slices.Equal(scripts, []string{"early", "early 2"}) {
		t.Errorf("waiting: %q", scripts)
	}
	if err := errors.Join(v.Eval("a", callback), v.Eval("b", nil)); err != nil || len(f.evaluated) != 2 || f.evaluated[1] != nil {
		t.Fatalf("%v, %d scripts", err, len(f.evaluated))
	}
	good, bad := f.object("value"), f.object("value")
	f.json[good] = "[1]"
	for _, value := range []ID{good, bad, 0} {
		f.evaluated[0](value)
	}
	f.drop(good)
	f.drop(bad)
	if !slices.Equal(got, []string{"[1]", "", ""}) {
		t.Errorf("%q", got)
	}
	if err := v.Eval("c", func(string) { panic("on purpose") }); err != nil {
		t.Fatal(err)
	}
	f.evaluated[2](0)
}

func TestSmallMethods(t *testing.T) {
	f := newFake(t)
	v, w := f.webview()
	web := f.o(v.webview)
	web.back, web.forward = true, true
	if back, err := v.CanGoBack(); !back || err != nil {
		t.Error("CanGoBack", err)
	}
	if forward, err := v.CanGoForward(); !forward || err != nil {
		t.Error("CanGoForward", err)
	}
	headers := wry.NewHeaderMap()
	headers.Append(wry.MustParseHeaderName("X-A"), wry.MustHeaderValue("1"))
	headers.Append(wry.MustParseHeaderName("X-A"), wry.MustHeaderValue("2"))
	opaque, err := wry.ParseHeaderValueBytes([]byte{0xe9})
	if err != nil {
		t.Fatal(err)
	}
	headers.Insert(wry.MustParseHeaderName("X-B"), opaque)
	if err := errors.Join(v.GoBack(), v.GoForward(), v.Reload(), v.Zoom(1.5), v.SetVisible(false), v.LoadHTML("<b>"),
		v.LoadURLWithHeaders("https://x/", headers), v.ClearAllBrowsingData(),
		v.PrintWithOptions(&wry.PrintOptions{Margins: wry.PrintMargin{Top: 1, Right: 2, Bottom: 3, Left: 4.5}}),
		v.SetBackgroundColor(wry.RGBA{B: 255})); err != nil {
		t.Fatal(err)
	}
	if web.back || web.forward || web.zoom != 1.5 || !web.hidden || web.html != "<b>" || web.url != "https://x/" ||
		!reflect.DeepEqual(web.headers, [][2]string{{"x-a", "1"}, {"x-a", "2"}, {"x-b", ""}}) ||
		web.under != [4]float64{0, 0, 1, 0} || web.keys["drawsBackground"] != false {
		t.Errorf("%+v", web)
	}
	if f.margins != [4]float64{1, 2, 3, 4.5} || f.printed != 1 || position(f.log, "DataStoreRemoveAllData store") < 0 {
		t.Error("print or browsing data", f.margins, f.printed)
	}
	if err := v.LoadURL("a b"); err == nil {
		t.Error("an invalid URL loads")
	}
	if url, err := v.URL(); url != "https://x/" || err != nil {
		t.Errorf("%q, %v", url, err)
	}
	f.fail["URLAbsoluteString"] = true
	if _, err := v.URL(); err == nil {
		t.Error("no absolute URL")
	}
	web.url = ""
	if _, err := v.URL(); err == nil {
		t.Error("a web view without a page has a URL")
	}

	v.OpenDevtools()
	if !v.IsDevtoolsOpen() {
		t.Error("closed")
	}
	v.CloseDevtools()
	if v.IsDevtoolsOpen() {
		t.Error("open")
	}

	f.os = [3]int{10, 15, 0}
	if err := errors.Join(v.Print(), v.SetBackgroundColor(wry.RGBA{R: 255})); err != nil || f.printed != 1 || web.under != [4]float64{0, 0, 1, 0} {
		t.Errorf("an old system: %v", err)
	}

	for name, want := range map[string]ID{"RawWebView": v.webview, "Manager": v.manager, "NSWindow": w.id} {
		o := getters[name](v).(Owned)
		again := o.Clone()
		if o.Get() != want || again.Get() != want {
			t.Errorf("%s: %d", name, o.Get())
		}
		cp := o
		cp.Release()
		o.Release()
		if o.Get() != 0 || again.Get() != want {
			t.Errorf("%s after Release", name)
		}
		again.Release()
	}
}

func TestBoundsOfAFullWebView(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview()
	f.log = nil
	if err := v.SetBounds(wry.Rect{Position: tao.LogicalPosition{X: 5}, Size: wry.LogicalSize{Width: 1, Height: 1}}); err != nil || len(f.log) != 0 {
		t.Errorf("SetBounds: %v, %v", err, f.log)
	}
}

func TestReparent(t *testing.T) {
	f := newFake(t)
	v, first := f.webview()
	other := f.window()
	defer other.close()
	if err := v.ReparentNSWindow(1); !errors.Is(err, wry.UnsupportedWindowHandleError{}) {
		t.Error(err)
	}
	if err := v.ReparentNSWindow(other.id); err != nil {
		t.Fatal(err)
	}
	if f.o(v.webview).superview != other.view || len(f.o(first.o().content).owns) != 0 {
		t.Error("the web view has not moved")
	}
	if err := v.Focus(); err != nil || other.o().first != v.webview {
		t.Error("focus", err)
	}
	v.Close()
	if len(f.o(other.view).owns) != 0 {
		t.Error("the web view stays in the other window")
	}
}

func TestTrafficLights(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(func(o *options) { o.TrafficLightInset = tao.PhysicalPosition{X: 24, Y: 32} })
	check := func(when string, x, height float64) {
		t.Helper()
		o := w.o()
		for i, b := range []NSWindowButton{nsWindowCloseButton, nsWindowMiniaturizeButton, nsWindowZoomButton} {
			if got := f.o(o.buttons[b]).frame.Origin; got != (NSPoint{X: x + 20*float64(i), Y: 6}) {
				t.Errorf("%s: button %d is at %v", when, i, got)
			}
		}
		if bar := f.o(o.buttons[101]).frame; bar.Size.Height != height || bar.Origin.Y != 600-height {
			t.Errorf("%s: the title bar is %v", when, bar)
		}
	}
	check("created", 12, 16+16)
	if err := v.SetTrafficLightInset(tao.LogicalPosition{X: 5, Y: 6}); err != nil {
		t.Fatal(err)
	}
	check("set", 5, 16+6)

	// AppKit lays the title bar out again, and draws.
	f.o(w.o().buttons[nsWindowCloseButton]).frame.Origin.X = 7
	f.o(w.o().buttons[nsWindowMiniaturizeButton]).frame.Origin.X = 27
	parentDrawRect(v.parentView)
	check("drawn", 5, 16+6)

	// A window without a zoom button, then one without the others.
	for _, b := range []NSWindowButton{nsWindowZoomButton, nsWindowMiniaturizeButton, nsWindowCloseButton} {
		f.drop(w.o().buttons[b])
		delete(w.o().buttons, b)
		parentDrawRect(v.parentView)
	}
	other, _ := f.webview(func(o *options) { o.ID = ptr("other") })
	f.log = nil
	parentDrawRect(other.parentView)
	if len(f.log) != 0 {
		t.Errorf("drawing without an inset: %v", f.log)
	}
	parentKeyDown(other.parentView, w.view)
	if f.menuKeys != 1 {
		t.Error("keys do not reach the menu")
	}
}

func TestWebViewCallbacks(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(func(o *options) { o.AcceptFirstMouse = true })
	plain, _ := f.webview(func(o *options) { o.ID = ptr("plain") })
	if !webviewPerformKeyEquivalent(v.webview, w.view) || position(f.log, "WebViewSuperPerformKeyEquivalent webview view") < 0 {
		t.Error("performKeyEquivalent")
	}
	if !webviewAcceptsFirstMouse(v.webview) || webviewAcceptsFirstMouse(plain.webview) {
		t.Error("acceptsFirstMouse")
	}
}

func TestSameIDTwice(t *testing.T) {
	f := newFake(t)
	served := ""
	protocol := func(name string) func(*options) {
		return serve("tauri", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
			served += name
			r.Respond(wry.DefaultResponse[[]byte](nil))
		})
	}
	first, _ := f.webview(protocol("1"))
	second, _ := f.webview(protocol("2"))
	f.drop(f.start(first.webview, "tauri://localhost/"))
	f.drop(f.start(second.webview, "tauri://localhost/"))
	first.Close()
	task := f.start(second.webview, "tauri://localhost/")
	if served != "22" || f.o(task).state != "" {
		t.Errorf("served by %q, then the task is %q", served, f.o(task).state)
	}
	f.drop(task)
}

func TestSchemes(t *testing.T) {
	none := func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}
	for _, scheme := range []string{"", "http", "HTTPS", "file", "1a", "a_b", "a b", "é", "-a"} {
		t.Run(scheme, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.close()
			_, err := f.make(w, false, serve("ok", none), serve(scheme, none))
			var register wry.URLSchemeRegisterError
			if !errors.As(err, &register) || register.Scheme != scheme {
				t.Errorf("%v", err)
			}
		})
	}
	f := newFake(t)
	w := f.window()
	defer w.close()
	if _, err := f.make(w, false, serve("tauri", none), serve("TAURI", none)); err == nil {
		t.Error("one scheme in two cases")
	}
	f.webview(serve("a+b-c.d1", none), serve("Tauri", none))
}

func TestVersionAndStores(t *testing.T) {
	f := newFake(t)
	var b wry.WebViewBackend = Backend{}
	if v, err := b.WebViewVersion(); v != "1.com.apple.WebKit" || err != nil {
		t.Errorf("%q, %v", v, err)
	}
	f.bundle = errTest
	if _, err := b.WebViewVersion(); !errors.Is(err, errTest) {
		t.Error(err)
	}
	stores := b.(wry.DarwinDataStoreBackend)
	f.stores = [][16]byte{{1}, {2}}
	fetched, removed := 0, []error{}
	if err := stores.FetchDataStoreIdentifiers(func(ids [][16]byte) {
		fetched++
		if !reflect.DeepEqual(ids, f.stores) {
			t.Error(ids)
		}
	}); err != nil {
		t.Fatal(err)
	}
	remove := func() {
		stores.RemoveDataStore([16]byte{1}, func(err error) { removed = append(removed, err) })
		f.drain()
	}
	remove()
	f.storeInUse = true
	remove()
	f.noStores = true
	remove()
	if fetched != 1 || len(removed) != 3 || removed[0] != nil || !errors.Is(removed[1], wry.DataStoreInUseError{}) || removed[2] == nil {
		t.Errorf("%d, %v", fetched, removed)
	}
	if err := stores.FetchDataStoreIdentifiers(nil); err == nil {
		t.Error("an old system has stores")
	}

	for _, build := range []func(wry.HasWindowHandle, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error){b.New, b.NewAsChild} {
		w := f.window()
		defer w.close()
		o := attributes()
		v, err := build(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		if err != nil {
			t.Fatal(err)
		}
		v.Close()
	}
}

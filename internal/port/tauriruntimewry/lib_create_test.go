// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"errors"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// Every attribute and handler of the contract gets to wry, on the systems that upstream has it on.
func TestWebviewAttributes(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		defer r.Close()
		r.context.devtools = true
		w := pendingWindow(t, s, "main", true)
		p := w.Webview
		released := 0
		ref := func(name string) tauriruntime.NativeRef {
			return tauriruntime.NewNativeRef(name, nil, func() { released++ })
		}
		store := [16]byte{1}
		p.WebviewAttributes = tauriruntime.WebviewAttributes{
			UserAgent:                         ptr("agent"),
			InitializationScripts:             []tauriruntime.InitializationScript{{Script: "a", ForMainFrameOnly: true}, {Script: "b"}},
			DataDirectory:                     ptr("/data"),
			Clipboard:                         true,
			AcceptFirstMouse:                  true,
			AdditionalBrowserArgs:             ptr("--x"),
			Incognito:                         true,
			Transparent:                       true,
			Focus:                             true,
			ProxyURL:                          mustURL(t, "socks5://h:1"),
			ZoomHotkeysEnabled:                true,
			BrowserExtensionsEnabled:          true,
			ExtensionsPath:                    ptr("/ext"),
			DataStoreIdentifier:               &store,
			UseHTTPSScheme:                    true,
			Devtools:                          ptr(false),
			BackgroundColor:                   &tauriutils.Color{R: 1, A: 2},
			TrafficLightPosition:              dpi.PhysicalPosition{X: 3},
			BackgroundThrottling:              ptr(tauriutils.BackgroundThrottlingThrottle),
			JavaScriptDisabled:                true,
			AllowLinkPreview:                  true,
			ScrollBarStyle:                    tauriruntime.ScrollBarStyleFluentOverlay,
			InputAccessoryViewBuilder:         func(any) any { return "view" },
			LimitNavigationsToAppBoundDomains: true,
			Environment:                       ref("environment"),
			RelatedView:                       ref("view"),
			WebviewConfiguration:              ref("configuration"),
		}
		p.OnWebviewCreated = func(c tauriruntime.CreationContext) error {
			s.add("created %v", c.Webview)
			return nil
		}
		p.OnWebContentProcessTerminateHandler = func() { s.add("terminated") }
		if _, err := r.CreateWindow(w, nil); err != nil {
			t.Fatal(err)
		}
		s.take()
		a, q := s.webviews[0].attributes, s.webviews[0].platform
		mac, windows, linux, ios, android := s.os == OSMacOS, s.os == OSWindows, s.os == OSLinux, s.os == OSIOS, s.os == OSAndroid
		for name, ok := range map[string]bool{
			"id":             *a.ID == "main",
			"url":            *a.URL == "https://example.com/",
			"user agent":     *a.UserAgent == "agent",
			"scripts":        len(a.InitializationScripts) == 2 && a.InitializationScripts[0].ForMainFrameOnly && !a.InitializationScripts[1].ForMainFrameOnly,
			"context":        *a.Context.DataDirectory() == "/data",
			"flags":          a.Clipboard && a.AcceptFirstMouse && a.Incognito && a.Transparent && a.Focused && a.ZoomHotkeysEnabled && a.JavaScriptDisabled,
			"autofill":       !a.GeneralAutofillEnabled,
			"no drag drop":   a.DragDropHandler == nil,
			"proxy":          a.ProxyConfig == wry.ProxyConfigSocks5{Endpoint: wry.ProxyEndpoint{Host: "h", Port: "1"}},
			"devtools":       !a.Devtools,
			"background":     *a.BackgroundColor == wry.RGBA{R: 1, A: 2},
			"throttling":     *a.BackgroundThrottling == wry.BackgroundThrottlingThrottle,
			"no bounds":      s.webviews[0].bounds == nil || *s.webviews[0].bounds == *wry.DefaultWebViewAttributes().Bounds,
			"https":          q.UseHTTPS == (windows || android),
			"browser args":   (q.AdditionalBrowserArgs != nil) == windows,
			"theme":          (q.Theme != nil) == windows,
			"scroll bar":     (q.ScrollBarStyle == wry.ScrollBarStyleFluentOverlay) == windows,
			"extensions":     q.BrowserExtensionsEnabled == windows,
			"accelerators":   q.BrowserAcceleratorKeys == !windows,
			"extension path": (q.ExtensionPath != nil) == (windows || linux),
			"data store":     (q.DataStoreIdentifier != nil) == (mac || ios),
			"legacy profile": q.ProfileName == nil,
			"terminate":      (q.OnWebContentProcessTerminateHandler != nil) == (mac || ios),
			"app bound":      q.LimitNavigationsToAppBoundDomains == ios,
			"accessory view": (q.InputAccessoryViewBuilder != nil) == ios,
			"traffic light":  (q.TrafficLightInset == tao.PhysicalPosition{X: 3}) == mac,
			"created":        (q.OnWebViewCreated != nil) == android,
			"configuration":  (q.WebViewConfiguration == "configuration") == mac,
			"environment":    (q.Environment == "environment") == windows,
			"related view":   (q.RelatedView == "view") == linux,
		} {
			if !ok {
				t.Errorf("%s is wrong", name)
			}
		}
		// Only the macOS and Windows backends consume their native references.
		want := 2
		if ios || android || linux {
			want = 3
		}
		if released != want {
			t.Errorf("%d references are released, want %d", released, want)
		}
		if android {
			_ = q.OnWebViewCreated("view")
			s.want(t, "created view")
		}
		if mac || ios {
			q.OnWebContentProcessTerminateHandler()
			s.want(t, "terminated")
		}
	})
}

func TestWebviewHandlers(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	defer r.Close()
	w := pendingWindow(t, s, "main", true)
	p := w.Webview
	p.URL = "about:blank"
	allow := false
	var response tauriruntime.NewWindowResponse
	p.NavigationHandler = func(u *url.URL) bool { s.add("navigate %s", u); return allow }
	p.NewWindowHandler = func(u *url.URL, f tauriruntime.NewWindowFeatures) tauriruntime.NewWindowResponse {
		s.add("new window %s %v %v %v", u, *f.Size(), f.Position(), f.Opener().WebView)
		return response
	}
	p.DocumentTitleChangedHandler = func(title string) { s.add("title %s", title) }
	p.PermissionRequestHandler = func(kind tauriruntime.PermissionKind) tauriruntime.PermissionResponse {
		return tauriruntime.PermissionResponseDeny
	}
	p.DownloadHandler = func(e tauriruntime.DownloadEvent) bool {
		switch e := e.(type) {
		case tauriruntime.DownloadEventRequested:
			s.add("download %s %s", e.URL, *e.Destination)
			*e.Destination = "there"
		case tauriruntime.DownloadEventFinished:
			s.add("downloaded %s %s %t", e.URL, *e.Path, e.Success)
		}
		return true
	}
	p.OnPageLoadHandler = func(u *url.URL, e tauriruntime.PageLoadEvent) { s.add("load %s %d", u, e) }
	p.RegisterUriSchemeProtocol("app", func(label string, request http.Request[[]byte], respond func(http.Response[[]byte])) {
		s.add("protocol %s %s", label, request.Body)
		respond(http.NewResponse([]byte("answer")))
	})
	if _, err := r.CreateWindow(w, nil); err != nil {
		t.Fatal(err)
	}
	s.take()
	a := s.webviews[0].attributes
	if a.URL != nil {
		t.Errorf("about:blank is no URL to load: %q", *a.URL)
	}
	if a.NavigationHandler("https://a.b/") || !a.NavigationHandler("not a URL") {
		t.Error("the navigation handler")
	}
	a.DocumentTitleChangedHandler("t")
	if got := a.PermissionHandler(wry.PermissionKind(0)); got != wry.PermissionResponseDeny {
		t.Error(got)
	}
	path := "here"
	if !a.DownloadStartedHandler("https://a.b/f", &path) || path != "there" || a.DownloadStartedHandler("no URL", &path) {
		t.Error("the download handler")
	}
	a.DownloadCompletedHandler("https://a.b/f", &path, true)
	a.DownloadCompletedHandler("no URL", &path, true)
	a.OnPageLoadHandler(wry.PageLoadFinished, "https://a.b/")
	a.OnPageLoadHandler(wry.PageLoadStarted, "no URL")
	a.CustomProtocols["app"]("main", http.NewRequest([]byte("question")), wry.NewRequestAsyncResponder(func(r http.Response[[]byte]) {
		s.add("respond %s", r.Body)
	}))
	s.want(t, "navigate https://a.b/", "title t", "download https://a.b/f here", "downloaded https://a.b/f there true",
		"load https://a.b/ 1", "protocol main question", "respond answer")

	features := wry.NewWindowFeatures{Size: &wry.LogicalSize{Width: 1, Height: 2}, Opener: wry.NewWindowOpener{WebView: "opener"}}
	line := "new window about:blank {1 2} <nil> opener"
	for i, c := range []struct {
		response tauriruntime.NewWindowResponse
		want     wry.NewWindowResponse
	}{
		{nil, wry.NewWindowResponseDeny{}},
		{tauriruntime.NewWindowResponseDeny{}, wry.NewWindowResponseDeny{}},
		{tauriruntime.NewWindowResponseAllow{}, wry.NewWindowResponseAllow{}},
		{tauriruntime.NewWindowResponseCreate{WindowID: 0}, wry.NewWindowResponseCreate{WebView: s.webviews[0]}},
		{tauriruntime.NewWindowResponseCreate{WindowID: 9}, wry.NewWindowResponseDeny{}},
	} {
		response = c.response
		if got := a.NewWindowReqHandler("", features); got != c.want {
			t.Errorf("%d: %v", i, got)
		}
		s.want(t, line)
	}
	if got := a.NewWindowReqHandler("no URL", features); got != (wry.NewWindowResponseDeny{}) {
		t.Error(got)
	}
	s.want(t)

	// Without a handler the webview is loaded again when its process ends.
	s.webviews[0].platform.OnWebContentProcessTerminateHandler()
	s.want(t, "webview main reload ")
}

func TestWebContexts(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, w := openWindow(t, s)
	add := func(label string, dir *string) tauriruntime.DetachedWebview {
		t.Helper()
		p := pendingWebview(t, label)
		p.WebviewAttributes.DataDirectory = dir
		v, err := r.CreateWebview(w.ID, p)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a := add("a", ptr("/x/y"))
	b := add("b", ptr("/x//./y/")) // the same path
	s.want(t, "context new /x/y", "context /x/y automation false", "webview a new child in 100", "webview b new child in 100")
	contexts := r.context.mainThread.WebContext.contexts
	if err := a.Dispatcher.Close(); err != nil || len(contexts) != 2 {
		t.Errorf("%v, %d contexts", err, len(contexts))
	}
	if err := b.Dispatcher.Close(); err != nil || len(contexts) != 1 {
		t.Errorf("%v, %d contexts", err, len(contexts))
	}
}

// Only the first context of all can be automated, and it is never dropped, as upstream.
func TestAutomation(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	t.Setenv("TAURI_WEBVIEW_AUTOMATION", "true")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	defer r.Close()
	var first tauriruntime.DetachedWindow
	for _, label := range []string{"a", "b"} {
		p := pendingWindow(t, s, label, true)
		p.Webview.WebviewAttributes.DataDirectory = ptr("/" + label)
		w, err := r.CreateWindow(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if label == "a" {
			first = w
		}
	}
	log := s.take()
	if !slices.Contains(log, "context /a automation true") || !slices.Contains(log, "context /b automation false") {
		t.Error(log)
	}
	if err := first.Webview.Webview.Dispatcher.Close(); err != nil || len(r.context.mainThread.WebContext.contexts) != 2 {
		t.Errorf("%v, %d contexts", err, len(r.context.mainThread.WebContext.contexts))
	}
}

// On Linux a context takes a scheme once, and stays when its last webview is gone.
func TestProtocolsOnLinux(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSLinux)
	r := newRuntime(t, s)
	defer r.Close()
	for i, label := range []string{"a", "b"} {
		p := pendingWindow(t, s, label, true)
		p.Webview.RegisterUriSchemeProtocol("app", func(string, http.Request[[]byte], func(http.Response[[]byte])) {})
		w, err := r.CreateWindow(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(s.webviews[i].attributes.CustomProtocols); n != 1-i {
			t.Errorf("%s has %d protocols", label, n)
		}
		_ = w.Webview.Webview.Dispatcher.Close()
	}
	if n := len(r.context.mainThread.WebContext.contexts); n != 1 {
		t.Errorf("%d contexts", n)
	}
}

func TestCreationErrors(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		defer r.Close()
		s.take()
		cause := errors.New("no")
		create := func(change func(*tauriruntime.PendingWindow)) error {
			p := pendingWindow(t, s, "main", true)
			if change != nil {
				change(p)
			}
			_, err := r.CreateWindow(p, nil)
			if err == nil {
				t.Error("no error")
			}
			if len(r.context.mainThread.windows.windows) != 0 {
				t.Error("a window that failed is stored")
			}
			return err
		}
		s.windowErr = cause
		if err := create(nil); err != (tauriruntime.CreateWindowError{}) {
			t.Error(err)
		}
		s.want(t)
		s.windowErr, s.webviewErr = nil, cause
		if err := create(nil); err != (tauriruntime.CreateWebviewError{Err: cause}) {
			t.Error(err)
		}
		if log := s.take(); log[len(log)-1] != "window 100 close " {
			t.Error(log)
		}
		s.webviewErr = nil
		released := false
		if err := create(func(p *tauriruntime.PendingWindow) {
			p.Webview.WebviewAttributes.ProxyURL = mustURL(t, "ftp://x/")
			p.Webview.WebviewAttributes.WebviewConfiguration = tauriruntime.NewNativeRef("c", nil, func() { released = true })
		}); err != (tauriruntime.InvalidProxyURLError{}) || !released {
			t.Error(err, released)
		}
		p := pendingWindow(t, s, "main", false)
		p.WindowBuilder = nil
		if _, err := r.CreateWindow(p, nil); err == nil {
			t.Error("a builder of somebody else")
		}
		if _, err := r.CreateWindow(p, nil); err != (tauriruntime.AlreadyUsedError{What: "pending window"}) {
			t.Error(err)
		}
	})
}

func TestMissingWebviewRuntime(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		for _, debug := range []bool{true, false} {
			s.versionErr = errors.New("missing")
			made, err := Type{System: s, DebugAssertions: debug}.New(tauriruntime.RuntimeInitArgs{})
			if err != nil {
				t.Fatal(err)
			}
			r := made.(*Wry)
			_, err = r.CreateWindow(pendingWindow(t, s, "main", true), nil)
			if s.os == OSMacOS { // it is tried anyway
				if err != nil {
					t.Error(err)
				}
			} else if err != (tauriruntime.WebviewRuntimeNotInstalledError{}) {
				t.Error(err)
			}
			if got := slices.Contains(s.take(), "runtime missing"); got != (s.os == OSWindows && !debug) {
				t.Errorf("dialog %t", got)
			}
			r.Close()
			s.loop.closed = false
		}
	})
}

func TestInitArguments(t *testing.T) {
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		args := tauriruntime.RuntimeInitArgs{AppID: ptr("id"), MsgHook: func(uintptr) bool { return false }}
		wanted := map[OS]string{OSWindows: "new event loop app=- hook=true any=%", OSLinux: "new event loop app=id hook=false any=%"}[s.os]
		r, err := Type{System: s}.NewAnyThread(args)
		if wanted == "" {
			if err != (tauriruntime.UnsupportedError{}) {
				t.Error(err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		s.want(t, wanted[:len(wanted)-1]+"true", "close event loop")
	})
}

func TestPlacement(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	type b = tauriruntime.WindowBuilder
	center := dpi.LogicalPosition{X: 560, Y: 260} // 800x600 in 1920x1040 below 40
	for _, c := range []struct {
		name     string
		os       OS
		build    func(b) b
		size     dpi.Size
		position dpi.Position
	}{
		{"center", OSMacOS, func(w b) b { return w.Center() }, nil, center},
		{"center on mobile", OSIOS, func(w b) b { return w.Center() }, nil, nil},
		// The shadow of 16 is added to the width and the title bar of 31 to the height.
		{"center on Windows", OSWindows, func(w b) b { return w.Center() }, nil, dpi.LogicalPosition{X: 552, Y: 244}},
		{"center on the second monitor", OSLinux, func(w b) b { return w.Position(1920, 100).InnerSize(1000, 500).Center() },
			dpi.LogicalSize{Width: 1000, Height: 500}, dpi.LogicalPosition{X: 1420, Y: 300}},
		{"it fits", OSLinux, func(w b) b { return w.PreventOverflow() }, nil, nil},
		{"too wide", OSLinux, func(w b) b { return w.InnerSize(3000, 500).PreventOverflow() }, dpi.PhysicalSize{Width: 1920, Height: 500}, nil},
		{"too high on Windows", OSWindows, func(w b) b { return w.InnerSize(300, 5000).PreventOverflow().Center() },
			dpi.PhysicalSize{Width: 300, Height: 1009}, dpi.LogicalPosition{X: 802, Y: 40}},
		{"with a margin", OSLinux, func(w b) b {
			return w.InnerSize(1900, 500).PreventOverflowWithMargin(dpi.LogicalSize{Width: 120, Height: 0})
		}, dpi.PhysicalSize{Width: 1800, Height: 500}, nil},
		{"constraints", OSLinux, func(w b) b { return w.InnerSize(5000, 500).MaxInnerSize(1000, 1000).Center() },
			dpi.LogicalSize{Width: 5000, Height: 500}, dpi.LogicalPosition{X: 460, Y: 310}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newFakeSystem(c.os)
			r := newRuntime(t, s)
			defer r.Close()
			p := pendingWindow(t, s, "main", false)
			p.WindowBuilder = c.build(p.WindowBuilder)
			if _, err := r.CreateWindow(p, nil); err != nil {
				t.Fatal(err)
			}
			a := s.windows[0].attributes
			if a.InnerSize != c.size || a.Position != c.position {
				t.Errorf("size %v at %v, want %v at %v", a.InnerSize, a.Position, c.size, c.position)
			}
		})
	}
}

func TestFullscreenAndPosition(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		defer r.Close()
		for _, fullscreen := range []bool{true, false} {
			p := pendingWindow(t, s, "main", false)
			p.WindowBuilder = p.WindowBuilder.Position(2000, 5).Fullscreen(fullscreen)
			s.take()
			if _, err := r.CreateWindow(p, nil); err != nil {
				t.Fatal(err)
			}
			w := s.windows[len(s.windows)-1]
			monitor := w.attributes.Fullscreen != nil && w.attributes.Fullscreen.Monitor != nil
			if monitor != (fullscreen && (s.os == OSMacOS || s.os == OSLinux)) {
				t.Errorf("a monitor: %t", monitor)
			}
			moved := slices.ContainsFunc(s.take(), func(l string) bool { return len(l) > 24 && l[11:25] == "outer position" })
			if moved != (!fullscreen && s.os == OSMacOS) {
				t.Errorf("fullscreen %t, moved %t", fullscreen, moved)
			}
		}
	})
}

func TestTabbing(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	type b = tauriruntime.WindowBuilder
	for i, c := range []struct {
		os    OS
		build func(b) b
		want  bool
	}{
		{OSMacOS, func(w b) b { return w }, false},
		{OSMacOS, func(w b) b { return w.TabbingIdentifier("t") }, true},
		{OSMacOS, func(w b) b { return w.TabbingIdentifier("t").Transparent(true) }, false},
		{OSMacOS, func(w b) b { return w.TabbingIdentifier("t").Decorations(false) }, false},
		{OSLinux, func(w b) b { return w }, true},
	} {
		s := newFakeSystem(c.os)
		r := newRuntime(t, s)
		p := pendingWindow(t, s, "main", false)
		p.WindowBuilder = c.build(p.WindowBuilder)
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
		if got := s.windows[0].platform.AutomaticTabbing; got != c.want {
			t.Errorf("%d: %t", i, got)
		}
		r.Close()
	}
}

func TestBackgroundThrottling(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	w, err := r.CreateWindow(pendingWindow(t, s, "main", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	for policy, want := range map[tauriutils.BackgroundThrottlingPolicy]wry.BackgroundThrottlingPolicy{
		tauriutils.BackgroundThrottlingDisabled: wry.BackgroundThrottlingDisabled,
		tauriutils.BackgroundThrottlingSuspend:  wry.BackgroundThrottlingSuspend,
		tauriutils.BackgroundThrottlingThrottle: wry.BackgroundThrottlingThrottle,
	} {
		p := pendingWebview(t, "child")
		p.WebviewAttributes.BackgroundThrottling = &policy
		if _, err := r.CreateWebview(w.ID, p); err != nil {
			t.Fatal(err)
		}
		if got := s.webviews[len(s.webviews)-1].attributes.BackgroundThrottling; got == nil || *got != want {
			t.Errorf("%v: got %v", policy, got)
		}
	}
}

func TestGTKRelatedViewOnBuildFailure(t *testing.T) {
	guitest.Headless(t, "The in-memory GTK backend refuses the build before creating a web view.")
	s := newFakeSystem(OSLinux)
	r := newRuntime(t, s)
	defer r.Close()
	p := pendingWindow(t, s, "main", true)
	releases := 0
	p.Webview.WebviewAttributes.RelatedView = tauriruntime.NewNativeRef("related", nil, func() { releases++ })
	s.webviewErr = errors.New("refused")
	if _, err := r.CreateWindow(p, nil); !errors.Is(err, s.webviewErr) || releases != 1 {
		t.Fatalf("error %v, releases %d", err, releases)
	}
}

func TestProfileIdentifier(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r := newRuntime(t, s)
		defer r.Close()
		w := pendingWindow(t, s, "main", true)
		id := [16]byte{0x0a, 0xff, 15: 0xc8}
		w.Webview.WebviewAttributes.ProfileIdentifier = &id
		w.Webview.WebviewAttributes.DataStoreIdentifier = &[16]byte{1}
		if _, err := r.CreateWindow(w, nil); err != nil {
			t.Fatal(err)
		}
		q := s.webviews[0].platform
		if s.os == OSWindows {
			if q.ProfileName == nil || *q.ProfileName != "0aff00000000000000000000000000c8" {
				t.Fatalf("bad WebView2 profile name %v", q.ProfileName)
			}
		} else if q.ProfileName != nil {
			t.Error("unexpected WebView2 profile")
		}
		if s.os == OSMacOS || s.os == OSIOS {
			if q.DataStoreIdentifier == nil || *q.DataStoreIdentifier != id {
				t.Error("profileIdentifier should take precedence")
			}
		} else if q.DataStoreIdentifier != nil {
			t.Error("unexpected Apple data store")
		}
	})
}

//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func TestNativeWebviewDispatch(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build(); err != nil {
		t.Fatal(err)
	}
	h := appHandle{app.Handle()}
	w, ok := h.GetWebviewWindow("editor")
	if !ok {
		t.Fatal("missing editor window")
	}
	v, ok := h.GetWebview("editor")
	if !ok {
		t.Fatal("missing editor webview")
	}
	views := []NativeWebview{w, v}
	for _, view := range views {
		called, dropped := 0, 0
		drop := func() { dropped++ }
		if err := view.WithWebview(func(PlatformWebview) { called++ }, drop); err != nil || called != 1 || dropped != 0 {
			t.Fatalf("%T callback %d, dropped %d, err %v", view, called, dropped, err)
		}
		if err := view.WithWebview(nil, drop, nil, drop); err == nil || dropped != 2 {
			t.Fatalf("%T nil callback dropped %d, err %v", view, dropped, err)
		}
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	for _, view := range views {
		called, dropped := 0, 0
		err := view.WithWebview(func(PlatformWebview) { called++ }, func() { dropped++ })
		if called != 0 || dropped != 1 {
			t.Fatalf("%T closed callback %d, dropped %d, err %v", view, called, dropped, err)
		}
	}
}

func TestWebviewWindowDocument(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).
		OnNavigation(func(u *url.URL) bool { return u.String() != "https://example.com/blocked" }).Build()
	if err != nil {
		t.Fatal(err)
	}
	h := appHandle{app.Handle()}
	w, ok := h.GetWebviewWindow("editor")
	if !ok {
		t.Fatal("missing editor window")
	}
	v, ok := h.GetWebview("editor")
	if !ok {
		t.Fatal("missing editor webview")
	}

	if err := w.Navigate("relative.html"); err == nil {
		t.Fatal("accepted relative URL")
	}
	if err := w.Navigate("tauri://localhost#문서 2"); err != nil {
		t.Fatal(err)
	}
	if got, err := v.URL(); err != nil || got != "tauri://localhost#%EB%AC%B8%EC%84%9C%202" {
		t.Fatal(got, err)
	}
	if err := v.Navigate("https://example.com/ok"); err != nil {
		t.Fatal(err)
	}
	if err := w.Navigate("https://example.com/blocked"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.URL(); err != nil || got != "https://example.com/ok" {
		t.Fatal(got, err)
	}
	var result string
	if err := w.EvalWithCallback("null", func(s string) { result = s }); err != nil || result != "null" {
		t.Fatalf("callback result %q, error %v", result, err)
	}
	if err := w.EvalWithCallback("1", nil); err == nil {
		t.Fatal("accepted a missing callback")
	}
	if err := w.Print(); err != nil {
		t.Fatal(err)
	}
	if err := pair.SetCookie(rt.Cookie{Name: "test", Value: "value"}); err != nil {
		t.Fatal(err)
	}
	if err := w.ClearAllBrowsingData(); err != nil {
		t.Fatal(err)
	}
	if got, err := pair.Cookies(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := w.URL(); err == nil || got != "" {
		t.Fatalf("closed webview returned %q, %v", got, err)
	}
}

func TestWindowControls(t *testing.T) {
	fake := &runtimetest.Fake{}
	app, err := tauri.AdapterBuilderForTest(fake).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	_, err = tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
	if err != nil {
		t.Fatal(err)
	}
	handle := appHandle{app.Handle()}
	win, ok := handle.GetWindow("editor")
	if !ok {
		t.Fatal("missing parent")
	}
	pair, ok := handle.GetWebviewWindow("editor")
	if !ok {
		t.Fatal("missing webview window")
	}
	v, ok := handle.GetWebview("editor")
	if !ok {
		t.Fatal("missing webview")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	limits := WindowSizeConstraints{MinWidth: LogicalUnit(16.5), MaxHeight: PhysicalUnit(100)}
	if a, err := limits.MinWidth.ToPhysicalI32(2); err != nil || a.Value != 33 {
		t.Fatal(a, err)
	}
	if b, err := limits.MaxHeight.ToPhysicalI32(2); err != nil || b.Value != 100 {
		t.Fatal(b, err)
	}
	icon := NewImage([]byte{1, 2, 3, 255}, 1, 1)
	if SetWindowIcon(win, nil) == nil || SetWindowIcon(nil, icon) == nil || SetWindowOverlayIcon(nil, nil) == nil || SetWindowIcon(win, NewImage(nil, 1, 1)) == nil {
		t.Fatal("expected icon or owner error")
	}
	check(SetWindowIcon(v, icon))
	for _, w := range []WindowControls{win, pair} {
		check(w.SetSizeConstraints(limits))
		check(w.SetSimpleFullscreen(true))
		if full, err := win.IsFullscreen(); err != nil || !full {
			t.Fatal("parent", full, err)
		}
		check(w.SetSimpleFullscreen(false))
		if full, err := pair.IsFullscreen(); err != nil || full {
			t.Fatal("webview window", full, err)
		}
		check(SetWindowIcon(w, icon))
		fake.TakeLog()
		attention := UserAttentionTypeInformational
		count := int64(9)
		status := ProgressBarStatusIndeterminate
		check(w.SetCursorIcon(ParseCursorIcon("Crosshair")))
		check(w.SetCursorGrab(false))
		check(w.RequestUserAttention(&attention))
		check(w.RequestUserAttention(nil))
		check(w.SetBadgeCount(&count))
		check(w.SetBadgeCount(nil))
		check(w.SetProgressBar(ProgressBarState{Status: &status}))
		check(SetWindowOverlayIcon(w, icon))
		check(SetWindowOverlayIcon(w, nil))
		want := []string{"editor: set cursor icon 1", "editor: set cursor grab false", "editor: request user attention 1", "editor: request no user attention", "editor: set badge count 9", "editor: set no badge count", "editor: set progress bar", "editor: set overlay icon true", "editor: set overlay icon false"}
		if got := fake.TakeLog(); !slices.Equal(got, want) {
			t.Fatalf("%T controls: got %q, want %q", w, got, want)
		}
	}
}

func TestWindowDisplaySnapshots(t *testing.T) {
	for _, version := range []string{"2.5.1", "2.6.0", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, TauriCrateVersion: version})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			handle := appHandle{app.Handle()}
			first, err := NewWindowBuilder(handle, "parent").Build()
			if err != nil {
				t.Fatal(err)
			}
			_, err = tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
			if err != nil {
				t.Fatal(err)
			}
			parent, ok := handle.GetWindow("editor")
			if !ok {
				t.Fatal("expected a parent")
			}
			view, ok := handle.GetWebview("editor")
			if !ok {
				t.Fatal("expected a webview")
			}
			if got, err := NewWindowBuilder(handle, "orphan").TransientFor(nil).Parent(parent).Build(); err == nil || got != nil {
				t.Fatalf("a later parent hid an earlier error: %v, %v", got, err)
			}
			if view.Window() != parent || parent != handle.Windows()["editor"] || parent == first {
				t.Fatal("wrong parent identity")
			}
			pair, ok := handle.GetWebviewWindow("editor")
			if !ok {
				t.Fatal("expected a pair")
			}
			for _, w := range []WindowControls{first, parent, pair, view.Window()} {
				m, err := w.CurrentMonitor()
				if err != nil || m == nil || m.Name == nil || *m.Name != "fake" || (m.WorkArea == nil) != (version == "2.5.1") {
					t.Fatal("current", m, err)
				}
				*m.Name = "ignored"
				if m.WorkArea != nil {
					m.WorkArea.Size.Width = 99
				}
				p, err := w.PrimaryMonitor()
				if err != nil || p == nil || p.Name == nil || *p.Name != "fake" || p.WorkArea != nil && p.WorkArea.Size.Width != 1920 {
					t.Fatal("primary", p, err)
				}
				ms, err := w.AvailableMonitors()
				if err != nil || len(ms) != 1 || !reflect.DeepEqual(ms[0], *p) {
					t.Fatal("available", ms, err)
				}
				q, err := w.MonitorFromPoint(10.25, 34.75)
				if err != nil || !reflect.DeepEqual(p, q) {
					t.Fatal("point", q, err)
				}
				if q, err := w.MonitorFromPoint(-20000, 0); err != nil || q != nil {
					t.Fatal("no match", q, err)
				}
			}
		})
	}
}

func TestCommandWindowBuilders(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	editor, err := tauri.NewWebviewWindowBuilder(app.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
	if err != nil {
		t.Fatal(err)
	}
	h := appHandle{app.Handle()}
	pair, _ := h.GetWebviewWindow("editor")
	v, _ := h.GetWebview("editor")
	w, _ := h.GetWindow("editor")
	for _, source := range []any{h, v, w, pair} {
		got, ok := GetWebviewWindow(source, "editor")
		if !ok || got.(*ManagedWebviewWindow).Webview != editor.Webview {
			t.Errorf("lost editor for %T", source)
		}
		if _, ok := GetWebviewWindow(source, "missing"); ok {
			t.Error("unknown window resolved")
		}
		if _, err := NewWebviewWindowBuilder(source, "new", "index.html").Build(); err == nil {
			t.Error("foreign manager could create a host window")
		}
	}
	for _, source := range []any{nil, (*ManagedWebviewWindow)(nil), struct{}{}} {
		if _, ok := GetWebviewWindow(source, "editor"); ok {
			t.Errorf("unexpected window for %T", source)
		}
		if _, err := WebviewWindowBuilderFromConfigIndex(source, 0).BuildOptional(); err == nil {
			t.Errorf("unexpected application for %T", source)
		}
	}
}

func TestWebviewReparentFromCommand(t *testing.T) {
	for _, unstable := range []bool{false, true} {
		app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, TauriConfigSource: []byte(`{"identifier":"org.example.layout"}`), Unstable: unstable})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Close()
		h := appHandle{app.Handle()}
		for _, label := range []string{"source", "target"} {
			if _, err := tauri.NewWebviewWindowBuilder(app.Handle(), label, tauriutils.DefaultWebviewUrl()).Build(); err != nil {
				t.Fatal(err)
			}
		}
		src, _ := h.GetWindow("source")
		dest, _ := h.GetWindow("target")
		v, _ := h.GetWebview("source")
		err = v.Reparent(dest)
		if !unstable {
			if err == nil || err.Error() != "cannot reparent when using a WebviewWindow" {
				t.Errorf("stable reparent = %v", err)
			}
			if v.WindowLabel() != "source" || len(WindowWebviews(src)) != 1 || len(WebviewsForWindow(dest)) != 1 {
				t.Error("denied move changed a parent")
			}
			continue
		}
		if err != nil || v.WindowLabel() != "target" {
			t.Errorf("move = %s, %v", v.WindowLabel(), err)
		}
		for _, views := range [][]Webview{WebviewsForWindow(src), WindowWebviews(src)} {
			if views == nil || len(views) != 0 {
				t.Errorf("original window children = %#v", views)
			}
		}
		if len(WebviewsForWindow(dest)) != 2 || len(WindowWebviews(dest)) != 2 {
			t.Fatal("missing destination child")
		}
	}
}

func TestReparentIntoPairedWindow(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, TauriConfigSource: []byte(`{"identifier":"org.example.layout"}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := appHandle{app.Handle()}
	if _, err := tauri.NewWebviewWindowBuilder(app.Handle(), "main", tauriutils.DefaultWebviewUrl()).Build(); err != nil {
		t.Fatal(err)
	}
	if _, err := tauri.NewWindowBuilder(app.Handle(), "frame").Build(); err != nil {
		t.Fatal(err)
	}
	w, _ := h.GetWindow("frame")
	main, _ := h.GetWindow("main")
	child, err := NewWebviewBuilder("side", "index.html").Build(w, LogicalPosition{}, LogicalSize{Width: 120, Height: 90})
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Reparent(main); err == nil || err.Error() != "cannot reparent when using a WebviewWindow" || child.WindowLabel() != "frame" {
		t.Errorf("moved a child to a paired window without unstable support: %s, %v", child.WindowLabel(), err)
	}
}

func TestWebviewCookieHandles(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err = tauri.NewWebviewWindowBuilder(app.Handle(), "prefs", tauriutils.DefaultWebviewUrl()).Build(); err != nil {
		t.Fatal(err)
	}
	h := appHandle{app.Handle()}
	view, ok := h.GetWebview("prefs")
	if !ok {
		t.Fatal("missing view")
	}
	win, ok := h.GetWebviewWindow("prefs")
	if !ok {
		t.Fatal("missing window")
	}
	for _, store := range []WebviewCookies{view, win} {
		got, err := store.Cookies()
		if err != nil || got == nil || len(got) != 0 {
			t.Fatal(got, err)
		}
		if _, err := store.CookiesForURL("relative"); err == nil {
			t.Error("accepted a relative URL")
		}
	}
	pref := func() Cookie {
		host, path := ".ui.example.invalid", "/docs"
		expiry := time.Unix(1893456000, 0).UTC()
		maxAge := CookieDuration{Seconds: 3600, Nanos: 23}
		secure, only, part := true, false, false
		site := SameSiteStrict
		return Cookie{Name: "theme", Value: "blue", Domain: &host, Path: &path, Expires: &expiry, MaxAge: &maxAge, Secure: &secure, HTTPOnly: &only, Partitioned: &part, SameSite: &site}
	}
	change := func(c Cookie) {
		*c.Domain = "changed.invalid"
		*c.Path = "/"
		*c.Secure = false
		*c.HTTPOnly = true
		*c.MaxAge = CookieDuration{}
		*c.Expires = time.Time{}
		*c.SameSite = SameSiteLax
		*c.Partitioned = true
	}
	c := pref()
	if err := view.SetCookie(c); err != nil {
		t.Fatal(err)
	}
	change(c)
	got, err := win.CookiesForURL("https://ui.example.invalid/docs/start")
	if err != nil || !reflect.DeepEqual(got, []Cookie{pref()}) {
		t.Fatal("cookie was not copied on write", err)
	}
	change(got[0])
	got, err = view.Cookies()
	if err != nil || !reflect.DeepEqual(got, []Cookie{pref()}) {
		t.Fatal("cookie was not copied on read", err)
	}
	if err := win.DeleteCookie(got[0]); err != nil {
		t.Fatal(err)
	}
	if got, err := view.CookiesForURL("https://ui.example.invalid/docs"); err != nil || got == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	plain := Cookie{Name: "language", Value: "ko"}
	if err := win.SetCookie(plain); err != nil {
		t.Fatal(err)
	}
	if got, err = win.Cookies(); err != nil || !reflect.DeepEqual(got, []Cookie{plain}) {
		t.Fatal("omitted attributes changed", err)
	}
	if err := view.DeleteCookie(plain); err != nil {
		t.Fatal(err)
	}
}

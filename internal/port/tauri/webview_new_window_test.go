// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func TestPreparedWebviewWindowOwnership(t *testing.T) {
	guitest.Headless(t, "prepares the webview using the in-memory runtime")
	for version, want := range map[string]bool{"2.12.7": false, "2.13.0": true, "2.13.1": true} {
		t.Run(version, func(t *testing.T) {
			app, err := fakeBuilder().Build(&Context{TauriCrateVersion: version})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			p, err := NewWebviewBuilder("view", tauriutils.DefaultWebviewUrl()).intoPendingWebview(app, "main")
			if err != nil {
				t.Fatal(err)
			}
			defer p.cancel()
			defer p.Close()
			if p.Extension.Wry058 != want {
				t.Fatalf("wry 0.58 window ownership = %v, want %v", p.Extension.Wry058, want)
			}
		})
	}
}

func TestConfiguredNewWindow(t *testing.T) {
	guitest.Headless(t, "uses an in-memory runtime, including for child windows")
	if mobileOS {
		t.Skip("new windows are desktop-only")
	}
	app, err := fakeBuilder().Build(&Context{TauriCrateVersion: "2.13.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	parse := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	allowed, other := parse("https://example.org/page"), parse("https://elsewhere.test/")
	pending := func(action string, urls []string, custom bool) *rt.PendingWebview {
		t.Helper()
		cfg := tauriutils.DefaultWindowConfig()
		cfg.Label = "source"
		cfg.OnNewWindow = tauriutils.OnNewWindow{Action: action, URLs: urls}
		b, err := WebviewBuilderFromConfig(&cfg)
		if err != nil {
			t.Fatal(err)
		}
		if custom {
			b = b.OnNewWindow(func(*url.URL, rt.NewWindowFeatures) NewWindowResponse { return NewWindowDeny{} })
		}
		view, err := b.pending(app)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(view.Close)
		return view
	}
	if pending(tauriutils.NewWindowDeny, nil, false).NewWindowHandler != nil {
		t.Fatal("unexpected handler for deny")
	}
	features := rt.NewWindowFeatures{}
	urls := []string{"https://example.org"}
	matches, err := (tauriutils.OnNewWindow{URLs: urls}).URLMatcher(false)
	if err != nil {
		t.Fatal(err)
	}
	navigation := createdWindowNavigationHandler(matches)
	if !navigation(parse("about:blank")) || !navigation(allowed) || navigation(other) {
		t.Fatal("created window navigation did not follow its scope")
	}
	allow := pending(tauriutils.NewWindowAllowDefault, urls, false).NewWindowHandler
	if allow(allowed, features) != (rt.NewWindowResponseAllow{}) || allow(other, features) != (rt.NewWindowResponseDeny{}) {
		t.Fatal("default window ignored the URL scope")
	}
	for _, handler := range []rt.NewWindowHandler{
		pending(tauriutils.NewWindowAllowDefault, []string{}, false).NewWindowHandler,
		pending(tauriutils.NewWindowAllowDefault, nil, true).NewWindowHandler,
	} {
		if handler(allowed, features) != (rt.NewWindowResponseDeny{}) {
			t.Fatal("expected denial")
		}
	}
	create := pending(tauriutils.NewWindowAllowTauri, urls, false).NewWindowHandler
	if create(other, features) != (rt.NewWindowResponseDeny{}) {
		t.Fatal("out-of-scope window created")
	}
	for _, label := range []string{"source-created-0", "source-created-1"} {
		created, ok := create(allowed, features).(rt.NewWindowResponseCreate)
		w := app.GetWebviewWindow(label)
		if !ok || w == nil || w.Window.detached.ID != created.WindowID {
			t.Fatalf("missing window %s", label)
		}
		if title, err := w.Title(); err != nil || title != allowed.String() {
			t.Errorf("title %q, %v", title, err)
		}
	}
}

func TestReusingClosedWindowLabels(t *testing.T) {
	guitest.Headless(t, "the test runtime has no native windows")
	if mobileOS {
		t.Skip("new windows are desktop-only")
	}
	for _, tc := range []struct{ version, label string }{{"2.13.0", "opener-created-1"}, {"2.13.1", "opener-created-0"}} {
		t.Run(tc.version, func(t *testing.T) {
			app, err := fakeBuilder().Build(&Context{TauriCrateVersion: tc.version})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			create, err := configNewWindowHandler(app.AppHandle(), "opener", tauriutils.OnNewWindow{Action: tauriutils.NewWindowAllowTauri})
			if err != nil {
				t.Fatal(err)
			}
			target, err := url.Parse("https://example.org/page")
			if err != nil {
				t.Fatal(err)
			}
			open := func(label string) *Window {
				t.Helper()
				response, ok := create(target, rt.NewWindowFeatures{}).(rt.NewWindowResponseCreate)
				w := app.GetWindow(label)
				if !ok || w == nil || w.detached.ID != response.WindowID {
					t.Fatalf("expected %s, got %v", label, app.Windows())
				}
				return w
			}
			first := open("opener-created-0")
			if err := first.Destroy(); err != nil {
				t.Fatal(err)
			}
			app.manager().closeWindow(first)
			open(tc.label)
		})
	}
}

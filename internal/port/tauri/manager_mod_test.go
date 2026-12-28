// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/mod.rs.

package tauri

import (
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestStringReplaceWithCallback(t *testing.T) {
	for _, c := range []struct{ src, pattern, want string }{
		{"tauri is awesome, tauri is amazing", "tauri", "1 is awesome, 2 is amazing"},
		{"한글", "", "1한2글3"}, {"aaaaa", "aa", "12a"}, {"abc", "x", "abc"},
	} {
		n := 0
		if got := replaceWithCallback(c.src, c.pattern, func() string { n++; return strconv.Itoa(n) }); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestCheckGetURL(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	dev := "http://localhost:4000"
	ctx := &Context{}
	ctx.Config.Build.DevURL = &dev
	m, err := newAppManager(ctx, fakeBuilder().owner.Load())
	if err != nil {
		t.Fatal(err)
	}
	check := func(https bool, want string) {
		t.Helper()
		got, e := m.AppURL(https)
		if e != nil || got.String() != want {
			t.Fatalf("got %v, %v, want %s", got, e, want)
		}
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "android" {
		check(false, "http://tauri.localhost/")
		check(true, "https://tauri.localhost/")
	} else {
		check(false, "tauri://localhost")
		check(true, "tauri://localhost")
	}
	for _, version := range []string{"2.13.0", "2.13.1"} {
		m.context.TauriCrateVersion = version
		if mappedScheme {
			check(false, "http://tauri.localhost/")
			check(true, "https://tauri.localhost/")
		} else {
			check(false, "tauri://localhost/")
			check(true, "tauri://localhost/")
		}
	}
	m.context.Config.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistURL, URL: "https://example.org/site"}
	check(false, "https://example.org/site")
	m.context.Dev = true
	check(false, "http://localhost:4000/")
}

type eventSource interface {
	Emitter
	Listener
}

func setupEvents(t *testing.T, anyTarget bool) (*App, []eventSource, *[]string) {
	t.Helper()
	app, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label = "main-webview-window"
	ww, err := configuredMock(app, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	win, view, err := fakePair(app, "main-window", "main-webview")
	if err != nil {
		t.Fatal(err)
	}
	sources := []eventSource{app, win, view, ww}
	var got []string
	for i, src := range sources {
		id := []string{"app", "window", "webview", "webview_window"}[i]
		register := func(name string, listen func(string, func(event.Event)) (event.EventId, error)) {
			_, err := listen("event", func(e event.Event) {
				if e.Payload() != `"global-payload"` {
					t.Errorf("unexpected payload %q", e.Payload())
				}
				got = append(got, name)
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		register(id, src.Listen)
		if anyTarget {
			register(id+"_any", src.ListenAny)
		}
	}
	return app, sources, &got
}

func TestManagerEmit(t *testing.T) {
	guitest.Headless(t, "event delivery uses only windows of runtimetest.Fake")
	_, sources, got := setupEvents(t, true)
	want := []string{"app", "app_any", "window", "window_any", "webview", "webview_any", "webview_window", "webview_window_any"}
	slices.Sort(want)
	for _, src := range sources {
		*got = nil
		if e := src.Emit("event", "global-payload"); e != nil {
			t.Fatal(e)
		}
		slices.Sort(*got)
		if !slices.Equal(*got, want) {
			t.Fatalf("%T got %v", src, *got)
		}
	}
}

func TestManagerEmitTo(t *testing.T) {
	guitest.Headless(t, "event delivery uses only windows of runtimetest.Fake")
	app, sources, got := setupEvents(t, false)
	for i, src := range sources {
		check := func(target event.EventTarget, id string) {
			t.Helper()
			*got = nil
			if err := src.EmitTo(target, "event", "global-payload"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*got, []string{id}) {
				t.Fatalf("%T to %v got %v", src, target, *got)
			}
		}
		check(event.TargetOfApp(), "app")
		check(event.TargetOfLabeled("main-window"), "window")
		check(event.TargetOfLabeled("main-webview"), "webview")
		check(event.TargetOfLabeled("main-webview-window"), "webview_window")
		cfg := tauriutils.DefaultWindowConfig()
		cfg.Label = "other" + strconv.Itoa(i)
		other, e := configuredMock(app, &cfg)
		if e != nil {
			t.Fatal(e)
		}
		_, e = other.Listen("event", func(e event.Event) {
			if e.Payload() != `"global-payload"` {
				t.Error("wrong payload")
			}
			*got = append(*got, cfg.Label)
		})
		if e != nil {
			t.Fatal(e)
		}
		check(event.TargetOfLabeled(cfg.Label), cfg.Label)
	}
}

func TestAssetReplacementPerInvalidByte(t *testing.T) {
	if got := decodeAssetPath("/%ff%ff"); got != "��" {
		t.Fatal(got)
	}
	m := &AppManager{context: &Context{Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/index.html": {0xff, 0xff}}, nil, nil)}}
	asset, err := m.GetAsset("/", false)
	if err != nil || string(asset.Bytes) != "��" {
		t.Fatal(err, asset.Bytes)
	}
}

func TestNonceScopeFollowsTauriVersion(t *testing.T) {
	for _, version := range []string{"2.12.7", "2.13.0", "2.13.1", "2.13.1+build"} {
		t.Run(version, func(t *testing.T) {
			ctx := &Context{TauriCrateVersion: version}
			manager := &AppManager{context: ctx}
			script, style := tauriutils.ScriptNonceToken, tauriutils.StyleNonceToken
			html := []byte(strings.Join([]string{script, style, script, style}, " "))
			policy := tauriutils.Csp{IsPolicy: true, Policy: "default-src 'self'"}
			shared := version == "2.13.1" || version == "2.13.1+build"
			var previous string
			for range 2 {
				data, header := manager.setCSP(html, policy, nil, false)
				ids := strings.Fields(string(data))
				if len(ids) != 4 || header == nil || ids[0] == previous || ids[0] == ids[1] || (ids[0] == ids[2]) != shared || (ids[1] == ids[3]) != shared {
					t.Fatal("nonce scope differs from the imported app")
				}
				for _, id := range ids {
					if strings.Count(*header, "'nonce-"+id+"'") != 1 {
						t.Fatal("response header and page disagree")
					}
				}
				previous = ids[0]
			}
		})
	}
}

func TestEmitToLabelListenersByVersion(t *testing.T) {
	guitest.Headless(t, "only the manager's event registry is used")
	anyTarget, appTarget := event.TargetOfAny(), event.TargetOfApp()
	label, other := event.TargetOfLabeled("main"), event.TargetOfLabeled("other")
	win, view, combined := event.TargetOfWindow("main"), event.TargetOfWebview("main"), event.TargetOfWebviewWindow("main")
	all := []event.EventTarget{anyTarget, appTarget, label, other, win, view, combined}

	for _, version := range []string{"2.0.0", "2.0.6+build", "2.1.0", "2.13.1", ""} {
		t.Run(version, func(t *testing.T) {
			app, err := fakeBuilder().Build(&Context{TauriCrateVersion: version})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			name, err := event.NewEventName("update")
			if err != nil {
				t.Fatal(err)
			}
			var got []event.EventTarget
			for _, listener := range all {
				app.manager().listeners.Listen(name, listener, func(event.Event) {
					got = append(got, listener)
				})
			}
			for _, tc := range []struct {
				target event.EventTarget
				want   []event.EventTarget
			}{
				{anyTarget, all},
				{appTarget, []event.EventTarget{anyTarget, appTarget}},
				{label, []event.EventTarget{anyTarget, win, view, combined}},
				{win, []event.EventTarget{anyTarget, win}},
				{view, []event.EventTarget{anyTarget, view}},
				{combined, []event.EventTarget{anyTarget, combined}},
			} {
				want := tc.want
				if !strings.HasPrefix(version, "2.0.") && tc.target.Label == "main" {
					want = append(want, label)
				}
				for _, emit := range []func() error{
					func() error { return app.EmitTo(tc.target, "update", 1) },
					func() error { return app.EmitStrTo(tc.target, "update", "1") },
				} {
					got = nil
					if err := emit(); err != nil {
						t.Fatal(err)
					}
					if len(got) != len(want) || slices.ContainsFunc(want, func(listener event.EventTarget) bool { return !slices.Contains(got, listener) }) {
						t.Errorf("emit to %v delivered to %v, want %v", tc.target, got, want)
					}
				}
			}
		})
	}
}

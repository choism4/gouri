// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

var errTest = errors.New("test")

func isUsed(err error) bool { return errors.Is(err, rt.AlreadyUsedError{What: "window builder"}) }

// TestWindowBuilderGenerations: a setter leaves the handle empty that it was called on, with all its
// copies, and nothing done with them reaches the handle that it returned.
func TestWindowBuilderGenerations(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, parent, _, factory, _ := newTestWindowEnv(t, "main")
	icon := image.NewOwned([]byte{0, 0, 0, 255}, 1, 1)
	for name, set := range map[string]func(b *WindowBuilder) *WindowBuilder{
		"Title":       func(b *WindowBuilder) *WindowBuilder { return b.Title("x") },
		"OnMenuEvent": func(b *WindowBuilder) *WindowBuilder { return b.OnMenuEvent(func(*Window, MenuEvent) {}) },
		"Effects":     func(b *WindowBuilder) *WindowBuilder { return b.Effects(tauriutils.WindowEffectsConfig{}) },
		"Icon":        func(b *WindowBuilder) *WindowBuilder { n, _ := b.Icon(icon); return n },
		"Parent":      func(b *WindowBuilder) *WindowBuilder { n, _ := b.Parent(parent); return n },
	} {
		menu := newTestMenu(t, "builder")
		first := NewWindowBuilder(app, "new-"+strings.ToLower(name))
		b := first.Menu(menu)
		copied := *b
		next := set(b)
		b.Close()
		copied.Close()
		first.Close()
		if factory.lastBuilder.closed != 0 {
			t.Fatalf("%s: Close of an old handle closed the builder", name)
		}
		wantMenus(t, "builder", 2)
		if _, err := copied.Title("y").Build(); !isUsed(err) {
			t.Errorf("%s: a setter of an old handle: %v", name, err)
		}
		if _, err := b.Icon(icon); !isUsed(err) {
			t.Errorf("%s: Icon of an old handle: %v", name, err)
		}
		if _, err := b.Build(); !isUsed(err) {
			t.Errorf("%s: Build of an old handle: %v", name, err)
		}
		win, err := next.Build()
		if err != nil {
			t.Fatalf("%s: the new handle: %v", name, err)
		}
		if _, err := next.Build(); !isUsed(err) {
			t.Errorf("%s: Build again: %v", name, err)
		}
		wantMenus(t, "builder", 3) // the caller, the window and the stash
		app.manager().OnWindowClose(win.Label())
		app.manager().Menu.clear()
		wantMenus(t, "builder", 1)
		menu.Close()
	}
	var none *WindowBuilder
	none.Close()
	(&WindowBuilder{}).Close()
	if _, err := (&WindowBuilder{}).Title("x").Build(); err == nil || isUsed(err) {
		t.Errorf("an empty builder: %v", err)
	}
}

// TestWindowBuilderFailuresDrop: a setter that fails drops the runtime builder, the menu and the
// callback, and so does one that panics.
func TestWindowBuilderFailuresDrop(t *testing.T) {
	saveWindowGOOS(t, "windows")
	icon := image.NewOwned([]byte{0, 0, 0, 255}, 1, 1)
	for name, fail := range map[string]func(b *WindowBuilder, rtb *fakeRTBuilder, parent *Window) error{
		"icon": func(b *WindowBuilder, rtb *fakeRTBuilder, _ *Window) error {
			rtb.iconErr = errTest
			_, err := b.Icon(icon)
			return err
		},
		"no parent":     func(b *WindowBuilder, _ *fakeRTBuilder, _ *Window) error { _, err := b.Parent(nil); return err },
		"parent handle": func(b *WindowBuilder, _ *fakeRTBuilder, w *Window) error { _, err := b.Parent(w); return err },
		"panic": func(b *WindowBuilder, _ *fakeRTBuilder, _ *Window) (err error) {
			defer func() { err, _ = recover().(error) }()
			b.mutate(func(*windowBuilderState) { panic(errTest) })
			return nil
		},
		"close": func(b *WindowBuilder, _ *fakeRTBuilder, _ *Window) error { b.Close(); b.Close(); return errTest },
	} {
		app, parent, disp, factory, _ := newTestWindowEnv(t, "main")
		disp.handle = nil
		menu := newTestMenu(t, "failing")
		b := NewWindowBuilder(app, "new").Menu(menu)
		wantMenus(t, "failing", 2)
		if err := fail(b, factory.lastBuilder, parent); err == nil {
			t.Errorf("%s: no error", name)
		}
		if n := factory.lastBuilder.closed; n != 1 {
			t.Errorf("%s: the runtime builder was closed %d times", name, n)
		}
		wantMenus(t, "failing", 1)
		if _, err := b.Build(); !isUsed(err) {
			t.Errorf("%s: Build afterwards: %v", name, err)
		}
		menu.Close()
	}
}

// loopRuntime is the runtime of an application that does not run yet.
type loopRuntime struct {
	rt.Runtime
	created int
}

func (r *loopRuntime) CreateWindow(p *rt.PendingWindow, _ func(rt.RawWindow)) (rt.DetachedWindow, error) {
	r.created++
	return rt.DetachedWindow{Label: p.Label, Dispatcher: &fakeRTDispatcher{}}, nil
}
func (r *loopRuntime) RunReturn(func(rt.RunEvent)) (int32, error) { return 0, nil }
func (r *loopRuntime) Close()                                     {}

// TestWindowBuilderRuntimeOfManager: the window is made by the runtime until the application runs, by
// the window if that is the manager, and else by the handle.
func TestWindowBuilderRuntimeOfManager(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, win, disp, _, handle := newTestWindowEnv(t, "main")
	loop := &loopRuntime{}
	before := &App{managerRef: app.managerRef, appLoop: &appLoop{runtime: loop}}
	view := &Webview{managerRef: app.managerRef, window: win}
	both := &WebviewWindow{managerRef: app.managerRef, Window: win, Webview: view}
	dispatched := func() int {
		n := 0
		for _, c := range disp.calls {
			if c == "CreateWindow" {
				n++
			}
		}
		return n
	}
	want := [3]int{}
	for i, tc := range []struct {
		name    string
		manager Manager
		by      int // the runtime, the window or the handle
	}{
		{"app", before, 0}, {"window", win, 1}, {"webview-window", both, 1}, {"webview", view, 2}, {"handle", app, 2}, {"app-running", before, 2},
	} {
		if i == 5 {
			if _, err := before.RunReturn(nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := NewWindowBuilder(tc.manager, tc.name).Build(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		want[tc.by]++
		if got := [3]int{loop.created, dispatched(), handle.createCalls}; got != want {
			t.Errorf("%s: windows made by the runtime, the window and the handle: %v, want %v", tc.name, got, want)
		}
	}
}

// TestWindowBuilderInheritsParent: on mobile the new window belongs to the activity or the scene of
// the window that makes it, unless the caller names one.
func TestWindowBuilderInheritsParent(t *testing.T) {
	config := func(change func(*tauriutils.WindowConfig)) *tauriutils.WindowConfig {
		cfg := tauriutils.DefaultWindowConfig()
		cfg.Label = "new"
		change(&cfg)
		return &cfg
	}
	for _, tc := range []struct {
		os, inherited string
		set           func(*WindowBuilder) *WindowBuilder
		config        *tauriutils.WindowConfig
		explicit      string
	}{
		{"android", `CreatedByActivityName("MainActivity")`, func(b *WindowBuilder) *WindowBuilder { return b.CreatedByActivityName("Mine") },
			config(func(c *tauriutils.WindowConfig) { c.CreatedByActivityName = ptr("Mine") }), `CreatedByActivityName("Mine")`},
		{"ios", `RequestedBySceneIdentifier("scene-1")`, func(b *WindowBuilder) *WindowBuilder { return b.RequestedBySceneIdentifier("mine") },
			config(func(c *tauriutils.WindowConfig) { c.RequestedBySceneIdentifier = ptr("mine") }), `RequestedBySceneIdentifier("mine")`},
		{"linux", "", nil, nil, ""},
	} {
		t.Run(tc.os, func(t *testing.T) {
			saveWindowGOOS(t, tc.os)
			app, win, disp, factory, _ := newTestWindowEnv(t, "main")
			build := func(m Manager, set func(*WindowBuilder) *WindowBuilder) []string {
				t.Helper()
				b := NewWindowBuilder(m, "new")
				if set != nil {
					b = set(b)
				}
				w, err := b.Build()
				if err != nil {
					t.Fatal(err)
				}
				app.manager().OnWindowClose(w.Label())
				return factory.lastBuilder.calls
			}
			want := []string{}
			if tc.inherited != "" {
				want = append(want, tc.inherited)
			}
			view := &Webview{managerRef: win.managerRef, window: win}
			for name, m := range map[string]Manager{"window": win, "webview": view, "webview window": &WebviewWindow{managerRef: win.managerRef, Window: win, Webview: view}} {
				if got := build(m, nil); !slices.Equal(got, want) {
					t.Errorf("from a %s: %v, want %v", name, got, want)
				}
			}
			if got := build(app, nil); len(got) != 0 {
				t.Errorf("the application has no window to inherit from: %v", got)
			}
			if tc.set == nil {
				return
			}
			if got := build(win, tc.set); !slices.Equal(got, []string{tc.explicit}) {
				t.Errorf("set by the caller: %v", got)
			}
			b, err := WindowBuilderFromConfig(win, tc.config)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.Build(); err != nil || len(factory.lastBuilder.calls) != 0 {
				t.Errorf("set by the configuration: %v, %v", factory.lastBuilder.calls, err)
			}
			disp.err = errTest
			if _, err := NewWindowBuilder(win, "other").Build(); !errors.Is(err, errTest) || factory.lastBuilder.closed != 1 {
				t.Errorf("the parent does not answer: %v, builder closed %d times", err, factory.lastBuilder.closed)
			}
		})
	}
}

func (w *Window) stashed(id string) bool {
	m := &w.manager().Menu
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stash[id] != nil
}

// TestWindowMenuOwners counts the handles of a menu on its way through windows and the application.
func TestWindowMenuOwners(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, first, _, _, _ := newTestWindowEnv(t, "first")
	second, err := app.manager().AttachWindow(app, rt.DetachedWindow{ID: 8, Label: "second", Dispatcher: &fakeRTDispatcher{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	menu := newTestMenu(t, "m")
	for _, w := range []*Window{first, second} {
		if prev, err := w.SetMenu(menu); err != nil || prev != nil {
			t.Fatal(prev, err)
		}
	}
	wantMenus(t, "m", 4) // the caller, two windows and the stash
	removed, err := first.RemoveMenu()
	if err != nil || removed == nil {
		t.Fatal(removed, err)
	}
	removed.Close()
	if !second.stashed("m") {
		t.Fatal("the menu of the second window is not in the stash any more, so its accelerators are dead")
	}
	wantMenus(t, "m", 3)
	if !slices.Equal(testMenus.calls, []string{"init first", "init second", "remove first"}) {
		t.Errorf("native calls %v", testMenus.calls)
	}
	if removed, err = second.RemoveMenu(); err != nil {
		t.Fatal(err)
	}
	removed.Close()
	if second.stashed("m") {
		t.Error("nobody uses the menu, but it is in the stash")
	}
	wantMenus(t, "m", 1)

	// The application's menu goes to a new window, which has one handle and marks it.
	if menu.ID() != "m" {
		t.Fatal(menu.ID())
	}
	app.manager().Menu.insert(menu)
	app.manager().Menu.menu = menu.Clone()
	win, err := NewWindowBuilder(app, "third").Build()
	if err != nil {
		t.Fatal(err)
	}
	wantMenus(t, "m", 4) // the caller, the application, the window and the stash
	if !win.hasAppWideMenu() {
		t.Error("the menu of the application is not marked")
	}
	if removed, err = win.RemoveMenu(); err != nil {
		t.Fatal(err)
	}
	removed.Close()
	if !win.stashed("m") {
		t.Error("the application still uses the menu")
	}
	app.manager().Menu.clear()
	wantMenus(t, "m", 1)
	menu.Close()
}

// TestWindowMenuFailures: whatever the main thread does, no handle is lost or closed twice.
func TestWindowMenuFailures(t *testing.T) {
	saveWindowGOOS(t, "windows")
	calls := map[string]func(*Window) error{
		"set":     func(w *Window) error { p, err := w.SetMenu(nil); closeMenu(p); return err },
		"remove":  func(w *Window) error { p, err := w.RemoveMenu(); closeMenu(p); return err },
		"hide":    (*Window).HideMenu,
		"show":    (*Window).ShowMenu,
		"visible": func(w *Window) error { _, err := w.IsMenuVisible(); return err },
		"theme":   func(w *Window) error { return w.SetTheme(nil) },
	}
	for name, call := range calls {
		_, win, disp, _, _ := newTestWindowEnv(t, "main")
		menu := newTestMenu(t, "m")
		if _, err := win.SetMenu(menu); err != nil {
			t.Fatal(err)
		}
		disp.runMainErr = errTest
		if err := call(win); !errors.Is(err, errTest) {
			t.Errorf("%s: %v", name, err)
		}
		left := 3
		if name == "set" || name == "remove" {
			left = 1
		}
		wantMenus(t, "m", left)
		win.manager().OnWindowClose("main")
		win.manager().Menu.clear()
		wantMenus(t, "m", 1)
		menu.Close()
	}

	// A new menu that cannot be installed gives back all handles of both.
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	old, next := newTestMenu(t, "old"), newTestMenu(t, "next")
	if _, err := win.SetMenu(old); err != nil {
		t.Fatal(err)
	}
	n := 0
	disp.mainHook = func(f func()) error {
		if n++; n == 2 { // after the removal of the old one
			return errTest
		}
		f()
		return nil
	}
	if prev, err := win.SetMenu(next); prev != nil || !errors.Is(err, errTest) {
		t.Fatal(prev, err)
	}
	wantMenus(t, "old", 1)
	wantMenus(t, "next", 1)
	old.Close()
	next.Close()
}

// TestWindowCloseReleasesMenu: a closed window owns no menu and takes none. Its listener belongs to the
// label and stays: a new window has it until it sets its own, and a closed one can still replace it.
func TestWindowCloseReleasesMenu(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, win, disp, _, _ := newTestWindowEnv(t, "main")
	m := app.manager()
	menu := newTestMenu(t, "m")
	if _, err := win.SetMenu(menu); err != nil {
		t.Fatal(err)
	}
	var ran []string
	listener := func(name string, want **Window) func(*Window, MenuEvent) {
		return func(w *Window, _ MenuEvent) {
			if w != *want {
				t.Errorf("the listener %s got another window", name)
			}
			ran = append(ran, name)
		}
	}
	var reborn *Window
	win.OnMenuEvent(listener("first", &reborn))
	m.OnWindowClose("main")
	m.OnWindowClose("main")
	wantMenus(t, "m", 2)                     // the caller and the stash, which upstream keeps as well
	m.Menu.dispatch(app, MenuEvent{ID: "m"}) // no window has the label
	reborn, err := m.AttachWindow(app, rt.DetachedWindow{ID: 9, Label: "main", Dispatcher: disp}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Menu.dispatch(app, MenuEvent{ID: "m"})
	win.OnMenuEvent(listener("closed", &reborn))
	m.Menu.dispatch(app, MenuEvent{ID: "m"})
	reborn.OnMenuEvent(listener("own", &reborn))
	m.closeWindow(win)
	win.releaseMenu()
	if m.GetWindow("main") != reborn {
		t.Error("the second close of a window removed the new one with its label")
	}
	m.Menu.dispatch(app, MenuEvent{ID: "m"})
	if want := []string{"first", "closed", "own"}; !slices.Equal(ran, want) {
		t.Errorf("listeners %v, want %v", ran, want)
	}
	if _, err := win.SetMenu(menu); err == nil {
		t.Error("a closed window took a menu")
	}
	wantMenus(t, "m", 1)

	// Closed on the main thread, while the menu is installed.
	testMenus.hook = func(call string) {
		if call == "init main" {
			m.OnWindowClose("main")
		}
	}
	if _, err := reborn.SetMenu(menu); err == nil {
		t.Error("the window was closed inside SetMenu, which says nothing")
	}
	testMenus.hook = nil
	wantMenus(t, "m", 1)
	menu.Close()
}

// TestMainThreadJobs: the answer and the drop of what a closure owns do not wait for a collection.
func TestMainThreadJobs(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, win, disp, _, _ := newTestWindowEnv(t, "main")
	menu := newTestMenu(t, "m")
	if _, err := win.SetMenu(menu); err != nil {
		t.Fatal(err)
	}
	testMenus.shown = true
	if shown, err := win.IsMenuVisible(); !shown || err != nil {
		t.Fatal(shown, err)
	}
	wantMenus(t, "m", 3)

	var mu sync.Mutex
	var queue []func()
	disp.mainHook = func(f func()) error {
		mu.Lock()
		defer mu.Unlock()
		queue = append(queue, f)
		return nil
	}
	loop := &loopRuntime{}
	running := &App{managerRef: app.managerRef, appLoop: &appLoop{runtime: loop}}
	answers := make(chan bool, 4)
	for range cap(answers) {
		go func() {
			shown, err := win.IsMenuVisible()
			answers <- shown || err != nil
		}()
	}
	waitForJobs(t, win.manager(), cap(answers))
	if err := win.HideMenu(); err != nil {
		t.Fatal(err)
	}
	wantMenus(t, "m", 3+cap(answers)+1)
	select {
	case <-answers:
		t.Fatal("an answer while the event loop may still run the closure")
	default:
	}
	if _, err := running.RunReturn(nil); err != nil { // the loop runs and ends, with the queue as it is
		t.Fatal(err)
	}
	for range cap(answers) {
		select {
		case wrong := <-answers:
			if wrong {
				t.Error("a closure that did not run gives true or an error")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("IsMenuVisible still waits after the end of the event loop")
		}
	}
	wantMenus(t, "m", 3)
	testMenus.calls = nil
	for _, f := range queue {
		f()
	}
	if len(testMenus.calls) != 0 {
		t.Errorf("a dropped closure ran later: %v", testMenus.calls)
	}
	// A runtime that takes closures after its end cannot make anybody wait either.
	if shown, err := win.IsMenuVisible(); shown || err != nil {
		t.Error(shown, err)
	}
	wantMenus(t, "m", 3)

	// A closure that panics has dropped what it owns, and the waiter is awake.
	disp.mainHook = func(f func()) error {
		defer func() { _ = recover() }()
		f()
		return nil
	}
	testMenus.hook = func(string) { panic(errTest) }
	if shown, err := win.IsMenuVisible(); shown || err != nil {
		t.Error(shown, err)
	}
	testMenus.hook = nil
	wantMenus(t, "m", 3)
	menu.Close()

	// Close of an application that never ran is the end as well.
	app, win, disp, _, _ = newTestWindowEnv(t, "main")
	released := 0
	disp.dropMain = true
	if err := win.manager().jobs.run(disp.RunOnMainThread, func() { t.Error("ran") }, func() { released++ }); err != nil {
		t.Fatal(err)
	}
	(&App{managerRef: app.managerRef, appLoop: &appLoop{runtime: loop}}).Close()
	if released != 1 {
		t.Errorf("released %d times", released)
	}
}

type trackedReference struct{ released *int }

func (r trackedReference) Release()     { *r.released++ }
func (trackedReference) String() string { return "reference" }

// TestWindowParentReference: the reference to the GTK window of the parent is given back after its use.
func TestWindowParentReference(t *testing.T) {
	saveWindowGOOS(t, "linux")
	_, win, disp, factory, _ := newTestWindowEnv(t, "main")
	released := 0
	disp.gtkWin = trackedReference{&released}
	b, err := NewWindowBuilder(win, "new").Parent(win)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !slices.Contains(factory.lastBuilder.calls, "TransientFor(reference)") || released != 1 {
		t.Errorf("calls %v, released %d times", factory.lastBuilder.calls, released)
	}
}

// TestWindowMenuCalls: what the menu is asked for, and that only Windows gives it the theme.
func TestWindowMenuCalls(t *testing.T) {
	for _, system := range []string{"linux", "windows"} {
		t.Run(system, func(t *testing.T) {
			saveWindowGOOS(t, system)
			_, win, disp, _, _ := newTestWindowEnv(t, "main")
			menu := newTestMenu(t, "m")
			defer menu.Close()
			theme := tauriutils.ThemeDark
			if _, err := win.SetMenu(menu); err != nil {
				t.Fatal(err)
			}
			for _, call := range []func() error{win.HideMenu, win.ShowMenu, func() error { return win.SetTheme(&theme) }} {
				if err := call(); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{"init main", "hide main", "show main"}
			if system == "windows" {
				want = append(want, "theme main")
			}
			if !slices.Equal(testMenus.calls, want) {
				t.Errorf("calls %v, want %v", testMenus.calls, want)
			}
			if asked := slices.Contains(disp.calls, "Theme"); asked != (system == "windows") {
				t.Errorf("asked for the theme: %t", asked)
			}
		})
	}
}

// TestWindowBuilderSecondMenu: a second menu releases the first.
func TestWindowBuilderSecondMenu(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, _, _, _, _ := newTestWindowEnv(t, "main")
	first, second := newTestMenu(t, "first"), newTestMenu(t, "second")
	b := NewWindowBuilder(app, "new").Menu(first).Menu(second)
	wantMenus(t, "first", 1)
	wantMenus(t, "second", 2)
	b.Close()
	wantMenus(t, "second", 1)
	first.Close()
	second.Close()
}

// TestWindowBuildGivesTheWebviewAway: from the moment the pending window has the webview, Build does not
// close it any more, also if somebody else has taken it from there.
func TestWindowBuildGivesTheWebviewAway(t *testing.T) {
	saveWindowGOOS(t, "linux")
	saveBuildHooks(t)
	app, _, _, _, _ := newTestWindowEnv(t, "main")
	released := 0
	attributes := rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
	attributes.Environment = rt.NewNativeRef("environment", nil, func() { released++ })
	view, err := rt.NewPendingWebview(attributes, "view")
	if err != nil {
		t.Fatal(err)
	}
	prepareWindowFn = func(_ *AppManager, p *rt.PendingWindow) error {
		if p.Webview != view {
			t.Error("the pending window has another webview")
		}
		p.Webview = nil
		return errTest
	}
	if _, _, err := NewWindowBuilder(app, "new").buildWithWebview(view); !errors.Is(err, errTest) {
		t.Fatal(err)
	}
	if released != 0 {
		t.Error("Build closed a webview that is not its own")
	}
	view.Close()
	if released != 1 {
		t.Errorf("released %d times", released)
	}
}

// TestWindowBuildEffectsAndEvent: the effects of a configuration reach the system, and then the window
// says that it is there.
func TestWindowBuildEffectsAndEvent(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, _, _, _, _ := newTestWindowEnv(t, "main")
	var log []string
	before := windowEffectsHook
	t.Cleanup(func() { windowEffectsHook = before })
	windowEffectsHook = func(w *Window, effects *tauriutils.WindowEffectsConfig) error {
		log = append(log, fmt.Sprint("effects ", w.Label(), " ", effects.Effects))
		return nil
	}
	if _, err := app.ListenAny("tauri://window-created", func(e event.Event) { log = append(log, "created "+e.Payload()) }); err != nil {
		t.Fatal(err)
	}
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label = "new"
	cfg.WindowEffects = &tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectBlur}}
	b, err := WindowBuilderFromConfig(app, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	want := []string{fmt.Sprint("effects new ", cfg.WindowEffects.Effects), `created {"label":"new"}`}
	if !slices.Equal(log, want) {
		t.Errorf("%q, want %q", log, want)
	}
}

// takingRuntime does what a runtime has to do: it takes the pending window and its webview, and from
// then on closes what it does not use.
type takingRuntime struct {
	*fakeRuntimeHandle
	err     error
	window  *fakeRTDispatcher
	created func()
}

func (r *takingRuntime) CreateWindow(p *rt.PendingWindow, _ func(rt.RawWindow)) (rt.DetachedWindow, error) {
	own, err := p.Take()
	if err != nil {
		return rt.DetachedWindow{}, err
	}
	view, err := own.Webview.Take()
	if err != nil {
		return rt.DetachedWindow{}, err
	}
	own.WindowBuilder.Close()
	view.WebviewAttributes.Close()
	if r.err != nil {
		return rt.DetachedWindow{}, r.err
	}
	var dispatcher rt.WindowDispatch
	if r.window != nil {
		dispatcher = r.window
	}
	return rt.DetachedWindow{ID: 5, Label: own.Label, Dispatcher: dispatcher, Webview: &rt.DetachedWindowWebview{
		Webview: rt.DetachedWebview{Label: view.Label, Dispatcher: fakeWebviewDispatch{}},
	}}, nil
}

type fakeWebviewDispatch struct{ rt.WebviewDispatch }

func (fakeWebviewDispatch) OnWebviewEvent(func(rt.WebviewEvent)) rt.WebviewEventID { return 1 }
func (fakeWebviewDispatch) RunOnMainThread(f func()) error                         { f(); return nil }

// TestWindowBuildWithTakingRuntime: the native objects of a pending webview are released once, whether
// the build fails before the runtime takes them, in the runtime or after it.
func TestWindowBuildWithTakingRuntime(t *testing.T) {
	saveWindowGOOS(t, "linux")
	dropped := 0 // resources of a window that is given up after a plugin saw it
	attachFails := func(*testing.T, *takingRuntime, *AppManager) {
		attachWebviewFn = func(_ *AppManager, w *Window, _ rt.DetachedWebview, _ bool) (*Webview, error) {
			w.table.Add(trackedResource{func() { dropped++ }})
			return nil, errTest
		}
	}
	for _, tc := range []struct {
		name     string
		label    string
		change   func(t *testing.T, r *takingRuntime, m *AppManager)
		err      error
		destroys int
		closed   bool // the window is made, but a callback destroyed it
	}{
		{name: "made", label: "new"},
		{name: "bad label", label: "a b", err: rt.InvalidWindowLabelError{}},
		{name: "label in use", label: "main", err: &Error{Kind: ErrKindWindowLabelAlreadyExists, Arg0: "main"}},
		{name: "runtime", label: "new", err: errTest, change: func(_ *testing.T, r *takingRuntime, _ *AppManager) { r.err = errTest }},
		{name: "menu", label: "new", err: errTest, change: func(*testing.T, *takingRuntime, *AppManager) {
			prepareWindowMenuHandlerFn = func(*MenuManager, *WindowMenu, *tauriutils.Theme) (func(rt.RawWindow), error) { return nil, errTest }
		}},
		{name: "no dispatcher", label: "new", err: rt.InvalidArgumentError{What: "window dispatcher is nil"}, change: func(_ *testing.T, r *takingRuntime, _ *AppManager) { r.window = nil }},
		{name: "attach webview", label: "new", err: errTest, destroys: 1, change: attachFails},
		{name: "attach webview and destroy", label: "new", err: errTest, destroys: 1, change: func(t *testing.T, r *takingRuntime, m *AppManager) {
			attachFails(t, r, m)
			r.window.err = errTest
		}},
		{name: "destroyed in a callback", label: "new", closed: true, change: func(_ *testing.T, r *takingRuntime, m *AppManager) {
			m.plugins.replace("destroyer", &Plugin{Name: "destroyer", WindowCreated: func(w *Window) { m.OnWindowClose(w.Label()) }})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saveBuildHooks(t)
			app, _, _, factory, handle := newTestWindowEnv(t, "main")
			m := app.manager()
			runtime := &takingRuntime{fakeRuntimeHandle: handle, window: &fakeRTDispatcher{}}
			window := runtime.window
			app.handle = runtime
			// The webview slice brings the real one.
			attachWebviewFn = func(m *AppManager, w *Window, d rt.DetachedWebview, _ bool) (*Webview, error) {
				v := &Webview{managerRef: managerRef{app: app, table: resources.NewTable(), target: event.TargetOfWebview(d.Label)}, detached: d, window: w}
				m.mu.Lock()
				m.webviews[d.Label] = v
				m.mu.Unlock()
				return v, nil
			}
			if tc.change != nil {
				tc.change(t, runtime, m)
			}
			released := 0
			attributes := rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl())
			attributes.Environment = rt.NewNativeRef("environment", nil, func() { released++ })
			view, err := rt.NewPendingWebview(attributes, "view")
			if err != nil {
				t.Fatal(err)
			}
			menu := newTestMenu(t, "m")
			win, _, err := NewWindowBuilder(app, tc.label).Menu(menu).OnMenuEvent(func(*Window, MenuEvent) {}).buildWithWebview(view)
			if tc.err == nil && err != nil || tc.err != nil && (err == nil || !strings.Contains(err.Error(), tc.err.Error())) {
				t.Fatalf("error %v, want %v", err, tc.err)
			}
			if released != 1 || factory.lastBuilder.closed != 1 || window.destroyCount != tc.destroys {
				t.Errorf("environment released %d times, builder closed %d times, window destroyed %d times", released, factory.lastBuilder.closed, window.destroyCount)
			}
			made := tc.err == nil && !tc.closed
			if got := m.GetWebview("view") != nil; got != made {
				t.Errorf("webview registered: %t", got)
			}
			if got := m.Menu.windows["new"] != nil; got != (tc.err == nil) { // also for a window that is gone by now
				t.Errorf("listener registered: %t", got)
			}
			if made {
				wantMenus(t, "m", 3)
				m.OnWindowClose("new")
			} else if tc.err != nil && win != nil {
				t.Error("a window and an error")
			}
			// A window that is being destroyed keeps its label, its menu and its resources until it is gone.
			dying := tc.err != nil && tc.destroys != 0 && window.err == nil
			if left := m.GetWindow("new") != nil; tc.err != nil && left != dying {
				t.Errorf("the label is taken: %t", left)
			}
			if dying {
				if dropped != 0 {
					t.Error("resources released before the Destroyed event")
				}
				m.OnWindowClose("new") // the run callback does it before the window hears of it
				window.lastEvCb(rt.WindowEventDestroyed{})
				if m.GetWindow("new") != nil {
					t.Error("still there after the Destroyed event")
				}
			}
			// A window that was there leaves its menu in the stash, as when it is closed.
			if _, left := m.Menu.stash["m"]; tc.err != nil && left != (tc.destroys != 0) {
				t.Errorf("menu in the stash: %t", left)
			}
			m.Menu.clear()
			wantMenus(t, "m", 1)
			menu.Close()
		})
	}
	if dropped != 2 {
		t.Errorf("the resources of the two windows without a webview were released %d times", dropped)
	}
}

// TestWebviewCloseKeepsSuccessor: the second close of a webview leaves the one that has its label.
func TestWebviewCloseKeepsSuccessor(t *testing.T) {
	app, win, _, _, _ := newTestWindowEnv(t, "main")
	m := app.manager()
	made := func() *Webview {
		v := &Webview{managerRef: managerRef{app: app, table: resources.NewTable(), target: event.TargetOfWebview("view")}, detached: rt.DetachedWebview{Label: "view"}, window: win}
		m.mu.Lock()
		m.webviews["view"] = v
		m.mu.Unlock()
		return v
	}
	old := made()
	m.closeWebview(old)
	if m.GetWebview("view") != nil {
		t.Fatal("a closed webview is still registered")
	}
	dropped := 0
	next := made()
	next.table.Add(trackedResource{func() { dropped++ }})
	m.closeWebview(old)
	if m.GetWebview("view") != next || dropped != 0 {
		t.Error("the second close of a webview removed the new one with its label")
	}
	m.closeWebview(next)
	if m.GetWebview("view") != nil || dropped != 1 {
		t.Errorf("the new webview was closed, its resource was released %d times", dropped)
	}
}

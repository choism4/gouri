// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"encoding/json"
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// Translated from src/tray/mod.rs, tests::tray_event_json_serialization.
func TestTrayEventJSONSerialization(t *testing.T) {
	event := TrayIconEvent{
		Type: TrayIconEventClick, Button: MouseButtonLeft, ButtonState: MouseButtonStateDown, ID: "id",
		Rect: trayRect(trayicon.Rect{}),
	}
	text, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{
		"type": "Click", "button": "Left", "buttonState": "Down", "id": "id",
		"position": {"x": 0.0, "y": 0.0},
		"rect": {"size": {"Physical": {"width": 0, "height": 0}}, "position": {"Physical": {"x": 0, "y": 0}}}
	}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s", text)
	}
}

// What the setters do on each system, by the cfg attributes in src/tray/mod.rs.
func TestTraySettersOfEachSystem(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	const icon = "set_icon 1x1:[1, 0, 0, 255]"
	for _, x := range []struct {
		os   muda.TargetOS
		want []string
	}{
		{muda.TargetOSMacOS, []string{"set_icon_as_template true", "set_icon_with_as_template 1x1:[1, 0, 0, 255] true", "set_show_menu_on_left_click false"}},
		{muda.TargetOSWindows, []string{icon, "set_show_menu_on_left_click false"}},
		{muda.TargetOSLinux, []string{icon}},
	} {
		s := newMenuApp(t, x.os)
		tray := need[*TrayIcon](t)(NewTrayIconBuilderWithID("t").TempDirPath("first").Build(s.app))
		s.menus.take()
		if err := errors.Join(tray.SetTempDirPath(ref("dir")), tray.SetIconAsTemplate(true), tray.SetIconWithAsTemplate(ref(seed(1)), true),
			tray.SetShowMenuOnLeftClick(false)); err != nil {
			t.Error(err)
		}
		want := ""
		for _, line := range x.want {
			want += `  tray "t" ` + line + "\n"
		}
		if got := s.menus.take(); got != want {
			t.Errorf("%v:\n%s\nwant\n%s", x.os, got, want)
		}
		dirs := []string{"first"}
		if x.os == muda.TargetOSLinux {
			dirs = append(dirs, `Some("dir")`)
		}
		if !slices.Equal(s.menus.tempDirs, dirs) {
			t.Errorf("%v: %q, want %q", x.os, s.menus.tempDirs, dirs)
		}
		s.menus.noRect = true
		if r, err := tray.Rect(); r != nil || err != nil {
			t.Error("a place from nowhere", r, err)
		}
		tray.Close()
		s.end()
	}
}

func TestTrayHandles(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	var none *TrayIcon
	none.Close()
	for _, tray := range []*TrayIcon{none, new(TrayIcon)} {
		if tray.Clone() != nil || tray.ID() != "" {
			t.Error("nothing has a clone or an id")
		}
	}
	new(TrayIcon).Close()
	wantKind(t, "the zero value", new(TrayIcon).SetVisible(true), ErrKindTray, trayicon.ErrClosed)
	wantKind(t, "the zero value", new(TrayIcon).SetShowMenuOnLeftClick(true), ErrKindTray, trayicon.ErrClosed)

	s := newMenuApp(t, muda.TargetOSMacOS)
	// An icon that is not valid changes nothing, and the builder has a copy of the pixels.
	pixels := []byte{1, 0, 0, 255}
	b := NewTrayIconBuilderWithID("t").Icon(image.New(pixels, 1, 1)).Icon(image.NewOwned([]byte{1, 2}, 1, 1)).Icon(image.NewOwned(make([]byte, 8), 1, 1))
	pixels[0] = 9
	dropped := 0
	b.setListener(func(*TrayIcon, TrayIconEvent) {}, func() { dropped++ })
	tray := need[*TrayIcon](t)(b.Build(s.app))
	if out := s.menus.take(); !strings.Contains(out, "icon=1x1:[1, 0, 0, 255] ") {
		t.Error(out)
	}
	if dropped != 0 {
		t.Error("the listener is released too early")
	}
	for range 2 {
		tray.OnTrayIconEvent(func(*TrayIcon, TrayIconEvent) {})
	}
	if dropped != 1 {
		t.Errorf("the listener is released %d times", dropped)
	}
	tray.Close()
	s.end()
}

func trayCalls(tray *TrayIcon) map[string]error {
	_, rect := tray.Rect()
	red := seed(1)
	return map[string]error{
		"rect": rect, "icon": tray.SetIcon(&red), "menu": tray.SetMenu(nil), "tooltip": tray.SetTooltip(nil), "title": tray.SetTitle(nil),
		"visible": tray.SetVisible(true), "template": tray.SetIconAsTemplate(true), "both": tray.SetIconWithAsTemplate(&red, true),
		"left click": tray.SetShowMenuOnLeftClick(true),
	}
}

func TestTrayAfterTheLoop(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	tray := need[*TrayIcon](t)(NewTrayIconBuilderWithID("t").Build(s.app))
	for name, err := range trayCalls(tray) {
		if err != nil {
			t.Error(name, err)
		}
	}
	s.main.end()
	s.menus.take()
	for name, err := range trayCalls(tray) {
		wantKind(t, name, err, ErrKindRuntime, rt.FailedToSendMessageError{})
	}
	_, err := NewTrayIconBuilder().Icon(seed(1)).Build(s.app)
	wantKind(t, "build", err, ErrKindRuntime, rt.FailedToSendMessageError{})
	s.app.RemoveTrayByID("t").Close()
	tray.Close()
	if out := s.menus.take(); out != "" || !slices.Equal(openObjects(s.menus), []string{"tray 1"}) {
		t.Errorf("%s%v are open", out, openObjects(s.menus))
	}
	for name, err := range trayCalls(tray) {
		if name != "icon" && name != "both" { // these make an icon first
			wantKind(t, name, err, ErrKindTray, trayicon.ErrClosed)
		}
	}
	if tray.Clone() != nil || tray.ID() != "t" {
		t.Error("the closed one has a clone, or no id")
	}
}

func openObjects(s *headless) (names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range s.open {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// The table of the application keeps a tray icon until it is removed, and every other owner can.
func TestTrayOwners(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	menu := need[*Menu](t)(NewMenu(s.app))
	b := NewTrayIconBuilderWithID("t").Menu(menu)
	if b.ID() != "t" {
		t.Error(b.ID())
	}
	tray := need[*TrayIcon](t)(b.Build(s.app))
	if _, err := b.Build(s.app); !errors.Is(err, errMoved) {
		t.Error("built twice:", err)
	}
	menu.Close() // the tray icon still has the native menu
	clone := tray.Clone()
	tray.Close()
	tray.Close()
	if tray.Clone() != nil {
		t.Error("a closed one has a clone")
	}
	removed := s.app.RemoveTrayByID("t")
	if s.app.TrayByID("t") != nil || s.app.RemoveTrayByID("t") != nil {
		t.Error("still in the list")
	}
	removed.Close()
	s.main.do(func() {})
	if out := s.menus.take(); strings.Contains(out, "drop") {
		t.Error("an owner is left, but it is gone:", out)
	}
	if err := clone.SetTitle(ref("x")); err != nil {
		t.Error(err)
	}
	clone.Close()
	s.main.do(func() {})
	if want := "  tray \"t\" set_title Some(\"x\")\n  tray \"t\" drop\n  #1 destroy with\n"; s.menus.take() != want {
		t.Error("not dropped with the last owner")
	}

	// A builder that is given up or fails releases what it holds.
	menu = need[*Menu](t)(NewMenu(s.app))
	other := need[*Submenu](t)(NewSubmenu(s.app, "S", true))
	NewTrayIconBuilder().Menu(menu).Menu(other).Close()
	other.Close()
	_, err := NewTrayIconBuilder().Menu(menu).Menu(other).Build(s.app)
	wantKind(t, "a closed menu", err, ErrKindMenu, muda.ErrClosed)
	tray = need[*TrayIcon](t)(NewTrayIconBuilder().Build(s.app))
	wantKind(t, "a closed menu", tray.SetMenu(other), ErrKindMenu, muda.ErrClosed)
	wantKind(t, "a bad icon", tray.SetIcon(ref(image.NewOwned([]byte{1}, 1, 1))), ErrKindInvalidIcon, nil)
	if tray.AppHandle() != s.app.AppHandle() {
		t.Error("another application")
	}
	tray.Close()
	menu.Close()
	s.end()
}

func TestTrayEvents(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	var got []string
	event := func(id string) {
		s.main.do(func() {
			s.app.dispatch(rt.RunEventUserEvent{Event: trayIconEventFrom(trayicon.TrayIconEvent{
				Kind: trayicon.TrayIconEventEnter, Id: trayicon.NewTrayIconId(id), Position: dpi.PhysicalPositionF64{X: 1},
			})}, nil)
		})
	}
	log := func(what string) func(*TrayIcon, TrayIconEvent) {
		return func(tray *TrayIcon, e TrayIconEvent) { got = append(got, what+" "+tray.ID()+" "+string(e.Type)) }
	}
	s.app.OnTrayIconEvent(func(_ *AppHandle, e TrayIconEvent) { got = append(got, "app "+e.ID) })
	a := need[*TrayIcon](t)(NewTrayIconBuilderWithID("a").OnTrayIconEvent(log("first")).OnMenuEvent(func(_ *AppHandle, e MenuEvent) {
		got = append(got, "menu "+e.ID)
	}).Build(s.app))
	event("a")
	event("b")
	a.OnTrayIconEvent(log("second"))
	event("a")
	a.OnMenuEvent(func(_ *AppHandle, e MenuEvent) { got = append(got, "menu again "+e.ID) })
	s.main.do(func() { s.app.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: "x"}}, nil) })
	if want := []string{"app a", "first a Enter", "app b", "app a", "second a Enter", "menu x", "menu again x"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// The handler may remove its own tray icon.
	a.OnTrayIconEvent(func(tray *TrayIcon, _ TrayIconEvent) {
		s.app.RemoveTrayByID(tray.ID()).Close()
		tray.Close()
		a.Close()
	})
	event("a")
	got = nil
	event("a")
	if want := []string{"app a"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	s.end()
}

// The channel of the command new gets the events until another listener takes the id.
func TestTrayChannels(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	create := func(channel string) {
		t.Helper()
		answer, ok := s.invoke("tray|new", `{"options":{"id":"t"},"handler":"__CHANNEL__:`+channel+`"}`)
		if !ok || answer.IsErr {
			t.Fatal(ok, string(answer.Err.Value))
		}
	}
	send := func() {
		s.main.do(func() {
			s.app.dispatch(rt.RunEventUserEvent{Event: TrayIconEvent{Type: TrayIconEventLeave, ID: "t", Rect: trayRect(trayicon.Rect{})}}, nil)
		})
	}
	check := func(what string, want ...string) {
		t.Helper()
		scripts := s.evals.take()
		if len(scripts) != len(want) {
			t.Fatalf("%s: %q", what, scripts)
		}
		for i, script := range scripts {
			for _, part := range strings.Split(want[i], " & ") {
				if !strings.Contains(script, part) {
					t.Errorf("%s: %s has no %s", what, script, part)
				}
			}
		}
	}
	create("5")
	send()
	check("an event", `runCallback(5, & {"type":"Leave","id":"t","position":{"x":0.0,"y":0.0},"rect":`)
	create("6")
	check("another tray icon with the id", "runCallback(5, & end: true")
	send()
	check("an event", "runCallback(6, & index: 0")
	tray := s.app.TrayByID("t")
	tray.OnTrayIconEvent(func(*TrayIcon, TrayIconEvent) {})
	tray.Close()
	check("another listener", "runCallback(6, & end: true")
	// A tray icon that cannot be made gives up the channel.
	if answer, _ := s.invoke("tray|new", `{"options":{"menu":[1,"Menu"]},"handler":"__CHANNEL__:7"}`); !answer.IsErr {
		t.Error("made with a menu that is not there")
	}
	check("no tray icon", "runCallback(7, & end: true")
	s.end()
}

// Two commands that make the same tray icon at once: the channel that is left gets the events, and only the
// others have ended.
func TestTrayChannelsAtOnce(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	m := &s.app.manager().Tray
	const listeners = 4
	for range 500 {
		var ended [listeners]atomic.Int64
		var wait sync.WaitGroup
		start := make(chan struct{})
		called := -1
		for i := range listeners {
			wait.Go(func() {
				<-start
				m.Register("t", 0, func(*TrayIcon, TrayIconEvent) { called = i }, func() { ended[i].Add(1) })
			})
		}
		close(start)
		wait.Wait()
		m.mu.Lock()
		left := m.handlers["t"]
		m.mu.Unlock()
		left.f(nil, TrayIconEvent{})
		for i := range ended {
			if n := ended[i].Load(); (i == called) != (n == 0) || n > 1 {
				t.Fatalf("listener %d is left, and %d was released %d times", called, i, n)
			}
		}
	}
	m.mu.Lock()
	m.icons = nil
	m.mu.Unlock()
	s.end()
}

// A listener that is replaced during its call is released after it.
func TestTrayListenerReplacedDuringItsCall(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	var got []string
	b := NewTrayIconBuilderWithID("t")
	b.setListener(func(tray *TrayIcon, _ TrayIconEvent) {
		tray.OnTrayIconEvent(func(*TrayIcon, TrayIconEvent) { got = append(got, "second") })
		got = append(got, "first")
	}, func() { got = append(got, "released") })
	need[*TrayIcon](t)(b.Build(s.app)).Close()
	for range 2 {
		s.main.do(func() {
			s.app.dispatch(rt.RunEventUserEvent{Event: TrayIconEvent{Type: TrayIconEventLeave, ID: "t"}}, nil)
		})
	}
	if want := []string{"first", "released", "second"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	s.end()
}

func TestTrayListenerLivesWithIcon213(t *testing.T) {
	guitest.Headless(t, "in-memory tray and menu events")
	s := newMenuApp(t, muda.TargetOSMacOS)
	defer s.end()
	s.app.manager().context.TauriCrateVersion = "2.13.1"
	var got []string
	send := func() {
		s.main.do(func() {
			s.app.dispatch(rt.RunEventUserEvent{Event: TrayIconEvent{Type: TrayIconEventLeave, ID: "t"}}, nil)
		})
	}
	b := NewTrayIconBuilderWithID("t").OnMenuEvent(func(_ *AppHandle, e MenuEvent) { got = append(got, "menu "+e.ID) })
	b.setListener(func(*TrayIcon, TrayIconEvent) { got = append(got, "old") }, func() { got = append(got, "released") })
	retained := need[*TrayIcon](t)(b.Build(s.app))
	send()
	s.app.RemoveTrayByID("t").Close()
	again := NewTrayIconBuilderWithID("t")
	again.setListener(func(tray *TrayIcon, _ TrayIconEvent) {
		tray.OnTrayIconEvent(func(*TrayIcon, TrayIconEvent) { got = append(got, "next") })
		got = append(got, "new")
	}, func() { got = append(got, "replaced") })
	need[*TrayIcon](t)(again.Build(s.app)).Close()
	send()
	retained.Close()
	retained.Close()
	send()
	s.main.do(func() {
		s.app.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: "x"}}, nil)
	})
	if want := []string{"old", "new", "replaced", "released", "next", "menu x"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// Through 2.12 listeners outlive the tray icon: a new one with the id has them again.
func TestTrayListenerOutlivesItsIcon(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	var got []string
	send := func() {
		s.main.do(func() {
			s.app.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: "x"}}, nil)
			s.app.dispatch(rt.RunEventUserEvent{Event: TrayIconEvent{Type: TrayIconEventLeave, ID: "t"}}, nil)
		})
	}
	b := NewTrayIconBuilderWithID("t").OnMenuEvent(func(_ *AppHandle, e MenuEvent) { got = append(got, "menu "+e.ID) })
	b.setListener(func(tray *TrayIcon, _ TrayIconEvent) { got = append(got, "tray "+tray.ID()) }, func() { got = append(got, "released") })
	need[*TrayIcon](t)(b.Build(s.app)).Close()
	s.app.RemoveTrayByID("t").Close()
	send()
	need[*TrayIcon](t)(NewTrayIconBuilderWithID("t").Build(s.app)).Close()
	send()
	if want := []string{"menu x", "menu x", "tray t"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	s.end()
}

func TestCorePluginsIncludeTrayUnconditionally(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory")
	b, err := NewBuilder(&runtimetest.Fake{}).EnableMacOSDefaultMenu(false)
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	want := []string{"path", "event", "window", "webview", "app", "resources", "image"}
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		want = append(want, "menu", "tray")
	}
	for _, name := range want {
		if !slices.ContainsFunc(app.manager().plugins.snapshot(), func(p *Plugin) bool { return p.Name == name }) {
			t.Errorf("core plugin %q is not registered", name)
		}
	}
}

func TestTrayCommands213(t *testing.T) {
	guitest.Headless(t, "tray commands use an in-memory platform")
	for _, target := range []muda.TargetOS{muda.TargetOSMacOS, muda.TargetOSWindows, muda.TargetOSLinux} {
		s := newMenuApp(t, target)
		b := NewTrayIconBuilderWithID("status").IconTemplated(seed(1)).NativeIcon(NativeIconFolder).AutosaveName("org.example.status").ShowMenuOnRightClick(false)
		if b.icon != nil || b.attrs.NativeIcon == nil || *b.attrs.NativeIcon != NativeIconFolder || !b.attrs.IconIsTemplate || b.attrs.MenuOnRightClick || *b.attrs.AutosaveName != "org.example.status" {
			t.Fatal("tray options")
		}
		tray := need[*TrayIcon](t)(b.Build(s.app))
		s.menus.take()
		checkTemplate := func(enabled bool) {
			t.Helper()
			if v, err := tray.IconIsTemplate(); err != nil || v != (enabled && target == muda.TargetOSMacOS) {
				t.Fatalf("template flag on %v: %t, %v", target, v, err)
			}
		}
		// tray-icon 0.27's with_native_icon only replaces the image.
		// set_native_icon also changes the stored template flag.
		checkTemplate(true)
		if err := tray.SetNativeIcon(ref(NativeIconAdd)); err != nil {
			t.Fatal(err)
		}
		checkTemplate(false)
		err := errors.Join(tray.SetIconTemplated(ref(seed(1))), tray.SetShowMenuOnRightClick(false), tray.ShowMenu())
		checkTemplate(true)
		if err != nil {
			t.Error(err)
		}
		got := s.menus.take()
		check := func(part string, want bool) {
			if strings.Contains(got, part) != want {
				t.Errorf("%v %q should contain %q = %t", target, got, part, want)
			}
		}
		check("set_native_icon list-add-symbolic", true)
		check("set_show_menu_on_right_click false", target != muda.TargetOSLinux)
		check("show_menu\n", true)
		check("set_icon_with_as_template 1x1:[1, 0, 0, 255] true", target == muda.TargetOSMacOS)
		check("set_icon 1x1:[1, 0, 0, 255]", target != muda.TargetOSMacOS)
		tray.Close()
		s.end()
	}
}

func TestVersionedTrayOptions(t *testing.T) {
	guitest.Headless(t, "tray commands use an in-memory platform")
	const nine = `[null,null,null,null,null,null,null,null,null]`
	const thirteen = `[null,null,null,null,null,null,null,null,null,null,null,null,null]`
	for _, version := range []string{"2.12.7", "2.13.1"} {
		t.Run(version, func(t *testing.T) {
			s := newMenuApp(t, muda.TargetOSLinux)
			defer s.end()
			s.app.manager().context.TauriCrateVersion = version
			for _, test := range []struct{ options, legacy, modern string }{
				{`{"id":"compat","nativeIcon":12}`, "", "expected string or map"},
				{`{"id":"older","iconIsTemplate":"bad"}`, "", "expected a boolean"},
				{nine, "", "invalid length 9, expected struct TrayIconOptions with 13 elements"},
				{thirteen, "invalid length 13, expected fewer elements in array", ""},
				{`[false]`, "expected a string", "expected a string"},
				{`[null,false]`, "expected a tuple of size 2", "expected a tuple of size 2"},
			} {
				answer, ok := s.invoke("tray|new", `{"handler":"__CHANNEL__:0","options":`+test.options+`}`)
				want := test.legacy
				if version == "2.13.1" {
					want = test.modern
				}
				if !ok || answer.IsErr != (want != "") {
					t.Fatalf("options %s: wanted %q, got %s", test.options, want, answer.Err.Value)
				}
				if want != "" {
					var msg string
					if err := json.Unmarshal(answer.Err.Value, &msg); err != nil || !strings.HasSuffix(msg, want) {
						t.Fatalf("options %s: got %s, want %q", test.options, answer.Err.Value, want)
					}
				}
			}
		})
	}
}

type observingReleases struct {
	rt.RuntimeHandle
	posted chan struct{}
}

func (h observingReleases) ReleaseOnMainThread(f func()) error {
	err := h.RuntimeHandle.ReleaseOnMainThread(f)
	if err == nil {
		select {
		case h.posted <- struct{}{}:
		default:
		}
	}
	return err
}

func TestTauri13ExitWaitsForTrayRelease(t *testing.T) {
	guitest.Headless(t, "the tray and its event queue use in-memory native objects")
	s := newMenuApp(t, muda.TargetOSWindows)
	s.app.manager().context.TauriCrateVersion = "2.13.1"
	tray := need[*TrayIcon](t)(NewTrayIconBuilderWithID("t").Build(s.app))
	tray.Close() // only the application table still owns it
	h := s.app.app
	posted := make(chan struct{}, 2)
	h.handle = observingReleases{RuntimeHandle: h.handle, posted: posted}
	s.main.hold(true)
	defer s.main.hold(false)
	returned := make(chan struct{})
	go func() { h.CleanupBeforeExit(); close(returned) }()
	// Both the native release and a signal after it must be queued.
	for range 2 {
		select {
		case <-posted:
		case <-returned:
			t.Fatal("exit returned before the tray release ran")
		case <-time.After(5 * time.Second):
			t.Fatal("missing main-thread release")
		}
	}
	select {
	case <-returned:
		t.Fatal("exit did not wait for the native release")
	default:
	}
	// Ending the loop drops ordinary messages but must run queued releases.
	s.main.end()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("exit stranded at event loop shutdown")
	}
	s.menus.mu.Lock()
	if len(s.menus.open) != 0 {
		t.Errorf("still open after cleanup: %v", s.menus.open)
	}
	s.menus.mu.Unlock()
	s.end()
}

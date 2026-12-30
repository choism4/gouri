// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func wantKind(t testing.TB, what string, err error, kind ErrorKind, cause error) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Kind != kind || (cause != nil && !errors.Is(err, cause)) {
		t.Errorf("%s: %#v, want %v with %v", what, err, kind, cause)
	}
}

// need returns v, or ends the test.
func need[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// everyCall calls each method that needs the main thread.
func everyCall(s *menuApp, menu *Menu, sub *Submenu, item *MenuItem, check *CheckMenuItem, icon *IconMenuItem, sep *PredefinedMenuItem) map[string]error {
	w := s.app.GetWindow("main")
	red := seed(1)
	errs := map[string]error{}
	first := func(_ any, err error) error { return err }
	_, _, removed := menu.RemoveAt(0)
	errs["remove at"] = removed
	for name, err := range map[string]error{
		"append": menu.Append(item), "prepend": sub.Prepend(item), "insert": menu.Insert(item, 0), "remove": menu.Remove(item),
		"popup": menu.Popup(w), "popup at": sub.PopupAt(w, dpi.LogicalPosition{X: 1}),
		"text": first(item.Text()), "set text": item.SetText("x"), "enabled": first(item.IsEnabled()), "set enabled": item.SetEnabled(true),
		"accelerator": item.SetAccelerator(nil), "submenu text": first(sub.Text()), "submenu set text": sub.SetText("y"),
		"submenu enabled": first(sub.IsEnabled()), "submenu set enabled": sub.SetEnabled(true), "submenu icon": sub.SetIcon(&red),
		"submenu native icon": sub.SetNativeIcon(nil), "checked": first(check.IsChecked()), "set checked": check.SetChecked(true),
		"icon": icon.SetIcon(&red), "native icon": icon.SetNativeIcon(ref(NativeIconAdd)), "predefined text": first(sep.Text()),
		"predefined set text": sep.SetText("z"),
	} {
		errs[name] = err
	}
	return errs
}

type allItems struct {
	menu  *Menu
	sub   *Submenu
	item  *MenuItem
	check *CheckMenuItem
	icon  *IconMenuItem
	sep   *PredefinedMenuItem
}

func newAllItems(t testing.TB, m Manager) allItems {
	return allItems{
		need[*Menu](t)(NewMenu(m)), need[*Submenu](t)(NewSubmenu(m, "S", true)), need[*MenuItem](t)(NewMenuItem(m, "I", true, nil)),
		need[*CheckMenuItem](t)(NewCheckMenuItem(m, "C", true, false, nil)),
		need[*IconMenuItem](t)(NewIconMenuItemWithNativeIcon(m, "N", true, nil, nil)), need[*PredefinedMenuItem](t)(NewCopy(m, nil)),
	}
}

func (a allItems) each() []IsMenuItem { return []IsMenuItem{a.sub, a.item, a.check, a.icon, a.sep} }

func (a allItems) close() {
	a.menu.Close()
	for _, item := range a.each() {
		item.Close()
	}
}

func (a allItems) calls(s *menuApp) map[string]error {
	return everyCall(s, a.menu, a.sub, a.item, a.check, a.icon, a.sep)
}

func TestMenuAfterTheLoop(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	a := newAllItems(t, s.app)
	for name, err := range a.calls(s) {
		if err != nil {
			t.Error(name, err)
		}
	}
	held := len(s.menus.open)
	s.menus.take()
	s.main.end()
	for name, err := range a.calls(s) {
		wantKind(t, name, err, ErrKindRuntime, rt.FailedToSendMessageError{})
	}
	if _, err := NewMenu(s.app); err == nil {
		t.Error("made a menu")
	}
	// From here they cannot reach the main thread any more, so the native objects are left.
	a.close()
	if out := s.menus.take(); out != "" || len(s.menus.open) != held {
		t.Errorf("%s%v are open, want %d", out, s.menus.open, held)
	}
}

// On the main thread the native objects are released after the end of the loop too, and so is what is queued
// for it when the loop ends.
func TestReleaseAtTheEnd(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	for _, where := range []string{"on the main thread", "queued"} {
		t.Run(where, func(t *testing.T) {
			s := newMenuApp(t, muda.TargetOSMacOS)
			a := newAllItems(t, s.app)
			tray := need[*TrayIcon](t)(NewTrayIconBuilderWithID("t").Build(s.app))
			context := need[nativeObject](t)(a.menu.innerContextOwned())
			release := func() {
				a.close()
				context.Close()
				s.app.RemoveTrayByID("t").Close()
				tray.Close()
			}
			if where == "queued" {
				s.main.hold(true)
				release()
				if len(s.menus.open) == 0 {
					t.Error("released on another thread")
				}
				s.main.end()
			} else {
				s.main.do(func() { s.main.end(); release() })
				<-s.main.gone
			}
			s.end()
		})
	}
}

// What is queued when the loop ends never runs, and whoever waits for it gets an error.
func TestMenuCallQueuedAtTheEnd(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	item := need[*MenuItem](t)(NewMenuItem(s.app, "A", true, nil))
	s.menus.take()
	s.main.hold(true)
	failed := make(chan error)
	go func() { failed <- item.SetText("B") }()
	for {
		s.main.mu.Lock()
		n := len(s.main.queue)
		s.main.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	s.main.end()
	wantKind(t, "queued", <-failed, ErrKindFailedToReceiveMessage, nil)
	if out := s.menus.take(); out != "" {
		t.Error(out)
	}
}

// A function that panics on the main thread leaves nobody waiting.
func TestMainThreadPanic(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	caught := make(chan any, 1)
	h := &AppHandle{handle: panicHandle{s.main, caught}}
	_, err := runMainThread(h, func() int { panic("menu") })
	wantKind(t, "panic", err, ErrKindFailedToReceiveMessage, nil)
	if v := <-caught; v != "menu" {
		t.Error(v)
	}
	if v, err := runMainThread(h, func() int { return 5 }); v != 5 || err != nil {
		t.Error(v, err)
	}
}

type panicHandle struct {
	*mainThread
	caught chan any
}

func (h panicHandle) RunOnMainThread(f func()) error {
	return h.mainThread.RunOnMainThread(func() {
		defer func() {
			if v := recover(); v != nil {
				h.caught <- v
			}
		}()
		f()
	})
}

func TestMenuBusyAndClosed(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	a := newAllItems(t, s.app)
	if err := a.menu.Append(a.item); err != nil {
		t.Fatal(err)
	}
	var busy error
	s.menus.during.call, s.menus.during.f = "#1 attach", func() { busy = a.menu.Append(a.check) }
	if err := a.menu.Append(a.icon); err != nil {
		t.Fatal(err)
	}
	wantKind(t, "append inside append", busy, ErrKindMenu, muda.ErrBusy)
	s.menus.during.call, s.menus.during.f = "#1 remove", func() { _, _, busy = a.menu.RemoveAt(0) }
	if err := errors.Join(a.menu.Append(a.sep), a.menu.Remove(a.sep)); err != nil {
		t.Fatal(err)
	}
	wantKind(t, "remove inside remove", busy, ErrKindMenu, muda.ErrBusy)
	items := need[[]MenuItemKind](t)(a.menu.Items())
	var ids []string
	for _, item := range items {
		ids = append(ids, item.ID())
		item.Close()
	}
	if want := []string{a.item.ID(), a.icon.ID()}; !slices.Equal(ids, want) {
		t.Errorf("%v, want %v", ids, want)
	}

	id := a.item.ID()
	a.close()
	a.close() // does nothing
	for name, err := range a.calls(s) {
		wantKind(t, name, err, ErrKindMenu, muda.ErrClosed)
	}
	if a.item.ID() != id || a.item.AppHandle() != s.app.AppHandle() {
		t.Error("a closed item has lost its id or its application")
	}
	if a.menu.Clone() != nil || a.sub.Clone() != nil || a.item.Clone() != nil || a.check.Clone() != nil || a.icon.Clone() != nil || a.sep.Clone() != nil {
		t.Error("a closed one has a clone")
	}
	for _, item := range a.each() {
		if k := item.Kind(); k.ID() != "" || k.Clone().ID() != "" {
			t.Errorf("the kind of a closed item is %q", k.ID())
		}
	}
	_, err := a.menu.Items()
	wantKind(t, "items", err, ErrKindMenu, muda.ErrClosed)
	_, err = a.menu.SetAsAppMenu()
	wantKind(t, "app menu", err, ErrKindMenu, muda.ErrClosed)
	_, err = a.menu.SetAsWindowMenu(nil)
	wantKind(t, "window menu", err, ErrKindMenu, muda.ErrClosed)
	wantKind(t, "init", a.menu.initForApp(), ErrKindMenu, muda.ErrClosed)
	wantKind(t, "windows menu", a.sub.SetAsWindowsMenuForNSApp(), ErrKindMenu, muda.ErrClosed)
	menu := need[*Menu](t)(NewMenu(s.app))
	wantKind(t, "append a closed item", menu.Append(a.item), ErrKindMenu, muda.ErrClosed)
	wantKind(t, "remove a closed item", menu.Remove(a.item), ErrKindMenu, muda.ErrClosed)
	wantKind(t, "append nothing", menu.Append(MenuItemKind{}), ErrKindMenu, muda.ErrClosed)
	menu.Close()
	s.end()
}

func TestMenuPositions(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	menu, item := need[*Menu](t)(NewMenu(s.app)), need[*MenuItem](t)(NewMenuItemWithID(s.app, "a", "A", true, nil))
	wantKind(t, "past the end", menu.Insert(item, 1), ErrKindMenu, muda.ErrInvalidPosition)
	wantKind(t, "negative", menu.Insert(item, -1), ErrKindMenu, muda.ErrInvalidPosition)
	if _, ok, err := menu.RemoveAt(-1); ok || err != nil {
		t.Error(ok, err)
	}
	// Remove takes every item with the id.
	if err := menu.AppendItems(item, item); err != nil {
		t.Fatal(err)
	}
	if err := menu.Remove(item); err != nil {
		t.Fatal(err)
	}
	if items := need[[]MenuItemKind](t)(menu.Items()); len(items) != 0 {
		t.Error(items)
	}
	if _, ok, err := menu.RemoveAt(0); ok || err != nil {
		t.Error(ok, err)
	}
	wantKind(t, "past the end of the list", menu.Insert(item, 1), ErrKindMenu, muda.ErrInvalidPosition)
	menu.Close()
	item.Close()
	s.end()
}

func TestMenuItemKind(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	a := newAllItems(t, s.app)
	first := func(ok bool, err error, not string) string {
		switch {
		case ok && err == nil:
			return "yes"
		case !ok && err != nil && err.Error() == "Not "+not:
			return "no"
		}
		return "different"
	}
	for i, item := range a.each() {
		k := item.Kind()
		_, ok1 := k.AsSubmenu()
		_, err1 := k.AsSubmenuUnchecked()
		_, ok2 := k.AsMenuItem()
		_, err2 := k.AsMenuItemUnchecked()
		_, ok3 := k.AsCheckMenuItem()
		_, err3 := k.AsCheckMenuItemUnchecked()
		_, ok4 := k.AsIconMenuItem()
		_, err4 := k.AsIconMenuItemUnchecked()
		_, ok5 := k.AsPredefinedMenuItem()
		_, err5 := k.AsPredefinedMenuItemUnchecked()
		got := []string{
			first(ok1, err1, "a Submenu"), first(ok2, err2, "a MenuItem"), first(ok3, err3, "a CheckMenuItem"),
			first(ok4, err4, "an IconMenuItem"), first(ok5, err5, "a PredefinedMenuItem"),
		}
		want := []string{"no", "no", "no", "no", "no"}
		want[i] = "yes"
		if !slices.Equal(got, want) || k.ID() != item.ID() {
			t.Errorf("%s: %v", item.ID(), got)
		}
		k.Close()
	}
	a.close()
	s.end()
}

func TestMenuBuilders(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	b := NewMenuBuilderWithID(s.app, "m").Text("a", "A")
	menu := need[*Menu](t)(b.Build())
	if _, err := b.Build(); !errors.Is(err, errMoved) {
		t.Error("built twice:", err)
	}
	if b.Text("b", "B").ID("c"); len(b.items) != 0 || *b.id != "m" {
		t.Error("a builder that is used takes an item")
	}
	menu.Close()
	sub := NewSubmenuBuilder(s.app, "S").Separator()
	need[*Submenu](t)(sub.Build()).Close()
	if _, err := sub.Build(); !errors.Is(err, errMoved) {
		t.Error("built twice:", err)
	}
	NewMenuBuilder(s.app).Text("a", "A").Copy().Close()
	// The first error is what Build returns.
	bad := image.NewOwned([]byte{1, 2}, 1, 1)
	_, err := NewMenuBuilder(s.app).Text("a", "A").Icon("b", "B", bad).Item(MenuItemKind{}).Build()
	wantKind(t, "bad icon", err, ErrKindInvalidIcon, nil)
	_, err = NewSubmenuBuilder(s.app, "S").Item(MenuItemKind{}).Build()
	wantKind(t, "closed item", err, ErrKindMenu, muda.ErrClosed)
	_, err = NewMenuWithItems(s.app, MenuItemKind{})
	wantKind(t, "closed item", err, ErrKindMenu, muda.ErrClosed)
	need[*Submenu](t)(NewSubmenuWithItems(s.app, "S", true)).Close()
	need[*Submenu](t)(NewSubmenuWithIDAndItems(s.app, "s", "S", true)).Close()
	need[*Submenu](t)(NewSubmenuWithIcon(s.app, "S", true, nil)).Close()
	need[*Submenu](t)(NewSubmenuWithNativeIcon(s.app, "S", true, nil)).Close()
	need[*Submenu](t)(NewSubmenuWithIDAndIcon(s.app, "s", "S", true, ref(seed(2)))).Close()
	need[*Submenu](t)(NewSubmenuWithIDAndNativeIcon(s.app, "s", "S", true, ref(NativeIconAdd))).Close()
	need[*IconMenuItem](t)(NewIconMenuItem(s.app, "I", true, nil, nil)).Close()
	need[*MenuItem](t)(NewMenuItemBuilder("A").Build(s.app)).Close()

	full := fullAbout()
	built := NewAboutMetadataBuilder().Name(full.Name).Version(full.Version).ShortVersion(full.ShortVersion).Authors(full.Authors).
		Comments(full.Comments).Copyright(full.Copyright).License(full.License).Website(full.Website).WebsiteLabel(full.WebsiteLabel).
		Credits(full.Credits).Icon(full.Icon).Build()
	got, want := need[*PredefinedMenuItem](t)(NewAbout(s.app, nil, &built)), need[*PredefinedMenuItem](t)(NewAbout(s.app, nil, full))
	s.main.do(func() {
		if g, w := textOfNative(got), textOfNative(want); g != w || !strings.Contains(g, "About(n|1|s|c|(c)|l|w|wl|cr authors=a|b icon=1x1") {
			t.Errorf("%s, want %s", g, w)
		}
	})
	got.Close()
	want.Close()
	s.end()
}

// textOfNative is aboutText of the native item.
func textOfNative(item IsMenuItem) string {
	k := nativeItem(item).Kind()
	defer k.Close()
	return aboutText(k)
}

// The menus of Menu::default for each system, from src/menu/menu.rs. That of macOS is in the recording.
func TestDefaultMenu(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	for _, x := range []struct {
		os   muda.TargetOS
		want string
	}{
		{muda.TargetOSWindows, "File(CloseWindow Quit) Edit(Undo Redo Separator Cut Copy Paste SelectAll) Window(Minimize Maximize CloseWindow) Help(About(test|0.1.0|-|-|co|-|-|-|- authors=pub icon=none))"},
		{muda.TargetOSLinux, "Edit(Undo Redo Separator Cut Copy Paste SelectAll) Window(Minimize Maximize CloseWindow) Help(About(test|0.1.0|-|-|co|-|-|-|- authors=pub icon=none))"},
		{muda.TargetOSMacOS, "test(About(test|0.1.0|-|-|co|-|-|-|- authors=pub icon=none) Separator Services Separator Hide HideOthers Separator Quit) File(CloseWindow) Edit(Undo Redo Separator Cut Copy Paste SelectAll) View(Fullscreen) Window(Minimize Maximize Separator CloseWindow) Help()"},
	} {
		s := newMenuApp(t, x.os)
		s.app.Config().Bundle.Copyright, s.app.Config().Bundle.Publisher = ref("co"), ref("pub")
		menu := need[*Menu](t)(DefaultMenu(s.app.AppHandle()))
		var texts []string
		for _, k := range need[[]MenuItemKind](t)(menu.Items()) {
			sub, _ := k.AsSubmenu()
			var names []string
			for _, item := range need[[]MenuItemKind](t)(sub.Items()) {
				s.main.do(func() { names = append(names, strings.TrimSpace(textOfNative(item))) })
				item.Close()
			}
			texts = append(texts, need[string](t)(sub.Text())+"("+strings.Join(names, " ")+")")
			k.Close()
		}
		if got := strings.Join(texts, " "); got != x.want {
			t.Errorf("%v:\n got %s\nwant %s", x.os, got, x.want)
		}
		menu.Close()
		s.end()
	}
	s := newMenuApp(t, muda.TargetOSLinux)
	s.main.end()
	if _, err := DefaultMenu(s.app.AppHandle()); err == nil {
		t.Error("a menu without a main thread")
	}
}

// headlessWindows also has the menus of windows.
type headlessWindows struct {
	*headless
	fail    error
	visible bool
}

func (s *headlessWindows) initForWindow(menu *muda.Menu, w rt.RawWindow, theme muda.MenuTheme) error {
	s.native(menuNumber(menu), "init for %d theme=%v", w.HWND, theme)
	return s.fail
}
func (s *headlessWindows) removeForWindow(menu *muda.Menu, w *Window) error {
	s.native(menuNumber(menu), "remove for %s", w.Label())
	return s.fail
}
func (s *headlessWindows) hideForWindow(menu *muda.Menu, w *Window) error {
	s.native(menuNumber(menu), "hide for %s", w.Label())
	return s.fail
}
func (s *headlessWindows) showForWindow(menu *muda.Menu, w *Window) error {
	s.native(menuNumber(menu), "show for %s", w.Label())
	return s.fail
}
func (s *headlessWindows) isVisibleOnWindow(menu *muda.Menu, w *Window) bool {
	s.native(menuNumber(menu), "visible on %s", w.Label())
	return s.visible
}
func (s *headlessWindows) setThemeForWindow(menu *muda.Menu, w *Window, theme muda.MenuTheme) error {
	s.native(menuNumber(menu), "theme for %s: %v", w.Label(), theme)
	return s.fail
}
func (s *headlessWindows) withWindow(_ *Window, f func(rt.RawWindow) error) error {
	if s.fail != nil {
		return s.fail
	}
	return f(rt.RawWindow{HWND: 7})
}
func (s *headlessWindows) haccel(*muda.Menu) uintptr           { return 8 }
func (s *headlessWindows) hpopupmenu(muda.ContextMenu) uintptr { return 9 }

func TestWindowMenus(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSWindows)
	windows := &headlessWindows{headless: s.menus}
	Manage(s.app, menuSystemState{windows}) // the first one stays
	menu, sub := need[*Menu](t)(NewMenu(s.app)), need[*Submenu](t)(NewSubmenu(s.app, "S", true))
	w := s.app.GetWindow("main")
	s.main.do(func() {
		if err := menu.initForWindow(rt.RawWindow{HWND: 5}, nil); !errors.Is(err, errors.ErrUnsupported) {
			t.Error("a system without menus of windows:", err)
		}
		if menu.haccel() != 0 {
			t.Error("a table of accelerators from nowhere")
		}
	})
	if _, err := menu.HPopupMenu(); !errors.Is(err, errors.ErrUnsupported) {
		t.Error("popup menu:", err)
	}
	menu.inner.system, sub.inner.system = windows, windows
	s.main.do(func() {
		if err := menu.initForWindow(rt.RawWindow{HWND: 5}, ref(tauriutils.ThemeDark)); err != nil {
			t.Error(err)
		}
		menu.initForWindowNative(w, ref(tauriutils.ThemeLight))
		menu.initForWindowNative(w, nil)
		menu.hideForWindowNative(w)
		menu.showForWindowNative(w)
		menu.setThemeForWindowNative(w, ref(tauriutils.ThemeDark))
		menu.removeForWindowNative(w)
		if menu.isVisibleOnWindowNative(w) {
			t.Error("visible")
		}
		windows.visible = true
		if !menu.isVisibleOnWindowNative(w) || menu.haccel() != 8 {
			t.Error("not visible, or no accelerators")
		}
		windows.fail = errors.New("nope")
		wantKind(t, "init", menu.initForWindow(rt.RawWindow{}, nil), ErrKindMenu, windows.fail)
		menu.initForWindowNative(w, nil) // only the log has the error
	})
	dark, light, auto := muda.MenuThemeDark, muda.MenuThemeLight, muda.MenuThemeAuto
	want := "#1 init for 5 theme=" + themeName(dark) + "|#1 init for 7 theme=" + themeName(light) + "|#1 init for 7 theme=" + themeName(auto) +
		"|#1 hide for main|#1 show for main|#1 theme for main: " + themeName(dark) + "|#1 remove for main|#1 visible on main|#1 visible on main|#1 init for 0 theme=" + themeName(auto)
	out := strings.ReplaceAll(strings.TrimSpace(s.menus.take()), "\n  ", "|")
	if _, out, _ = strings.Cut(out, "submenu emit "); out[strings.Index(out, "|")+1:] != want {
		t.Errorf(" got %s\nwant %s", out, want)
	}
	for _, m := range []ContextMenu{menu, sub} {
		if h := need[uintptr](t)(m.HPopupMenu()); h != 9 {
			t.Error(h)
		}
	}
	s.menus.os = muda.TargetOSLinux
	if _, err := menu.HPopupMenu(); !errors.Is(err, errors.ErrUnsupported) {
		t.Error("an HMENU on Linux:", err)
	}
	s.menus.os = muda.TargetOSWindows
	// There is no menu of the application. Upstream has the methods on macOS only, and its commands do nothing.
	for _, set := range []func() error{sub.SetAsHelpMenuForNSApp, sub.SetAsWindowsMenuForNSApp} {
		if err := set(); !errors.Is(err, errors.ErrUnsupported) {
			t.Error(err)
		}
	}
	for _, name := range []string{"help", "windows"} {
		answer, ok := s.invoke("menu|set_as_"+name+"_menu_for_nsapp", `{"rid":1}`)
		if !ok || answer.IsErr || answer.Ok.JSON != "null" {
			t.Error(name, ok, answer)
		}
	}
	menu.Close()
	sub.Close()
	s.end()
}

func themeName(theme muda.MenuTheme) string { return strconv.Itoa(int(theme)) }

// The menu of the application on macOS, with the submenus that AppKit fills.
func TestApplicationMenu(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	window := need[*Submenu](t)(NewSubmenuWithID(s.app, WindowSubmenuID, "W", true))
	other := need[*MenuItem](t)(NewMenuItemWithID(s.app, HelpSubmenuID, "not a submenu", true, nil))
	menu := need[*Menu](t)(NewMenuWithItems(s.app, window, other))
	s.menus.take()
	s.main.do(func() {
		if err := errors.Join(menu.initForApp(), menu.removeForApp()); err != nil {
			t.Error(err)
		}
	})
	if out, want := s.menus.take(), "  #3 init for the application\n  #1 set as the windows menu\n  #3 remove for the application\n"; out != want {
		t.Errorf(" got %s\nwant %s", out, want)
	}
	for _, x := range []closer{window, other, menu} {
		x.Close()
	}
	s.end()
}

// What was to install or remove the menu when the event loop ended gives up the menu without doing it.
func TestApplicationMenuQueuedAtTheEnd(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	for _, install := range []bool{true, false} {
		t.Run(fmt.Sprint(install), func(t *testing.T) {
			s := newMenuApp(t, muda.TargetOSMacOS)
			menu := need[*Menu](t)(NewMenu(s.app))
			s.menus.take()
			s.main.hold(true)
			if err := s.app.AppHandle().nativeAppMenu(menu, install); err != nil {
				t.Fatal(err)
			}
			menu.Close()
			s.main.end()
			s.app.manager().jobs.end() // as Run and RunReturn do
			if n := menu.inner.refs.Load(); n != 0 {
				t.Errorf("%d owners are left", n)
			}
			if out := s.menus.take(); strings.Contains(out, "application") {
				t.Error(out)
			}
		})
	}
}

// Exactly three commands are async functions upstream. They leave the caller, here the main thread, at once
// and come back to it later; every other command has answered when the handler returns.
func TestAsyncCommands(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	saveWindowGOOS(t, "darwin")
	s := newMenuApp(t, muda.TargetOSMacOS)
	async := []string{"popup", "set_as_app_menu", "set_as_window_menu"}
	for plugin, commands := range map[string]map[string]command{"menu": menuCommands, "tray": trayCommands} {
		for name := range commands {
			for _, arguments := range []string{`{}`, `{"rid":4000000,"kind":"Menu"}`} {
				answer := make(chan ipc.InvokeResponse, 1)
				responder := func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
					if later := !s.main.here(); later != (plugin == "menu" && slices.Contains(async, name)) {
						t.Errorf("%s|%s %s: answered from another goroutine: %t", plugin, name, arguments, later)
					}
					answer <- r
				}
				s.main.do(func() {
					commandHandler(commands)(ipc.Invoke{
						Message:  ipc.NewInvokeMessage(s.view, name, ipc.NewInvokeBodyJSON(json.RawMessage(arguments)), nil),
						Resolver: ipc.NewInvokeResolver(s.view, responder, name, 0, 1),
					})
				})
				<-answer
			}
		}
	}
	s.end()
}

type testReference struct {
	number uintptr
	log    *[]string
}

func (r testReference) Get() uintptr { return r.number }
func (r testReference) Release()     { *r.log = append(*r.log, fmt.Sprint("release ", r.number)) }

// gtkAnswers is the window of a runtime for GTK.
type gtkAnswers struct {
	rt.WindowDispatch
	window, box       any
	windowErr, boxErr error
	log               *[]string
}

func (d gtkAnswers) GTKWindow() (any, error) {
	*d.log = append(*d.log, "window")
	return d.window, d.windowErr
}

func (d gtkAnswers) DefaultVBox() (any, error) {
	*d.log = append(*d.log, "box")
	return d.box, d.boxErr
}

// Only what puts a menu bar into the window asks for its box, and every reference is released once.
func TestLendGTK(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSLinux)
	w := s.app.GetWindow("main")
	before := w.detached.Dispatcher
	var log []string
	window, box := testReference{7, &log}, testReference{8, &log}
	use := func(p uintptr) error { log = append(log, fmt.Sprint("use ", p)); return errHeadless }
	popup := func() error { return lendGTKWindow(w, true, use) }
	hide := func() error { return lendGTKWindow(w, false, use) }
	bar := func() error { return lendGTKBox(w, func(a, b uintptr) error { return errors.Join(use(a), use(b)) }) }
	for _, tc := range []struct {
		name string
		call func() error
		d    gtkAnswers
		want string
		err  error
	}{
		{"popup", popup, gtkAnswers{window: window, boxErr: errMoved}, "window,use 7,release 7", errHeadless},
		{"popup without a window", popup, gtkAnswers{windowErr: errMoved}, "window", nil},
		{"popup with a number", popup, gtkAnswers{window: uintptr(7)}, "window", errors.ErrUnsupported},
		{"popup with an empty reference", popup, gtkAnswers{window: testReference{0, &log}}, "window,release 0", errors.ErrUnsupported},
		{"hide", hide, gtkAnswers{window: window, boxErr: errMoved}, "window,use 7,release 7", errHeadless},
		{"hide without a window", hide, gtkAnswers{windowErr: errMoved}, "window", errMoved},
		{"menu bar", bar, gtkAnswers{window: window, box: box}, "window,box,use 7,use 8,release 8,release 7", errHeadless},
		{"menu bar without a box", bar, gtkAnswers{window: window, boxErr: errMoved}, "window,box,release 7", errMoved},
	} {
		log = nil
		tc.d.WindowDispatch, tc.d.log = before, &log
		w.detached.Dispatcher = tc.d
		if err := tc.call(); !errors.Is(err, tc.err) || strings.Join(log, ",") != tc.want {
			t.Errorf("%s: %v, %v", tc.name, err, log)
		}
	}
	w.detached.Dispatcher = before
	s.end()
}

var channelIndex = regexp.MustCompile(`message: (.*?), index: (\d+)`)

// A menu event goes to the channel of its item until that is replaced or the item is released.
func TestMenuChannels(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	menu := func(id string) {
		s.main.do(func() { s.app.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: id}}, nil) })
	}
	var app, window []string
	s.app.OnMenuEvent(func(_ *AppHandle, e MenuEvent) { app = append(app, e.ID) })
	s.app.manager().Menu.windows["main"] = func(w *Window, e MenuEvent) { window = append(window, w.Label()+" "+e.ID) }
	create := func(text string) string {
		answer, ok := s.invoke("menu|new", text)
		if !ok || answer.IsErr {
			t.Fatal(ok, string(answer.Err.Value))
		}
		var out []any
		if err := json.Unmarshal([]byte(answer.Ok.JSON), &out); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out[0])
		return string(b)
	}
	check := func(what string, want ...string) {
		t.Helper()
		var got []string
		for _, script := range s.evals.take() {
			callback := regexp.MustCompile(`runCallback\((\d+)`).FindStringSubmatch(script)
			text := script
			if m := channelIndex.FindStringSubmatch(script); m != nil && callback != nil {
				text = callback[1] + ":" + m[2] + " " + m[1]
			} else if callback != nil && strings.Contains(script, "end: true") {
				text = callback[1] + " end"
			}
			got = append(got, text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	if answer, _ := s.invoke("menu|new", `{"kind":"Predefined","handler":"__CHANNEL__:10"}`); !answer.IsErr {
		t.Error("made a predefined item of no kind")
	}
	check("not made", "10 end")
	a := create(`{"kind":"MenuItem","options":{"id":"a","text":"A"},"handler":"__CHANNEL__:11"}`)
	menu("a")
	menu("a")
	menu("b")
	check("two events", `11:0 "a"`, `11:1 "a"`)
	create(`{"kind":"MenuItem","options":{"id":"a","text":"again"},"handler":"__CHANNEL__:12"}`)
	check("replaced", "11 end")
	menu("a")
	check("the new one", `12:0 "a"`)
	m := create(`{"kind":"Menu","options":{"items":[{"id":"c","text":"C","handler":"__CHANNEL__:13"},{"id":"d","text":"D","checked":true,"handler":"__CHANNEL__:14"},{"id":"e","text":"E","icon":"Add","handler":"__CHANNEL__:15"}]},"handler":"__CHANNEL__:16"}`)
	for _, id := range []string{"c", "d", "e"} {
		menu(id)
	}
	check("items of a menu", `13:0 "c"`, `14:0 "d"`, `15:0 "e"`)
	close := func(rid string) {
		var n uint32
		if err := json.Unmarshal([]byte(rid), &n); err != nil {
			t.Fatal(err)
		}
		if err := s.view.ResourcesTable().Close(n); err != nil {
			t.Fatal(err)
		}
	}
	// As upstream the first item of an id that is released takes the channel, also that of another item.
	close(a)
	check("released", "12 end")
	menu("a")
	close(m)
	menu("c")
	var ends []string
	for _, script := range s.evals.take() {
		if !strings.Contains(script, "end: true") {
			t.Error(script)
		}
		ends = append(ends, script)
	}
	if len(ends) != 4 {
		t.Errorf("%d channels have ended, want 4: %q", len(ends), ends)
	}
	if want := []string{"a", "a", "b", "a", "c", "d", "e", "a", "c"}; !slices.Equal(app, want) || len(window) != len(want) || window[0] != "main a" {
		t.Errorf("%v and %v, want %v", app, window, want)
	}
	s.end()
}

// A handler may release the item of its event.
func TestMenuReleasedInsideItsEvent(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	item := need[*MenuItem](t)(NewMenuItemWithID(s.app, "a", "A", true, nil))
	menuChannelsOf(s.app).insert("a", ipc.NewChannel(func(ipc.InvokeResponseBody) error { item.Close(); return nil }))
	s.main.do(func() { s.app.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: "a"}}, nil) })
	if len(menuChannelsOf(s.app).byID) != 0 {
		t.Error("the channel is left")
	}
	s.end()
}

// permitted are the commands of the plugin in the default permission of the crate.
func permitted(t *testing.T, plugin string) []string {
	data, err := os.ReadFile("testdata/menutray/permissions/" + plugin + ".md")
	if err != nil {
		t.Fatal(err)
	}
	list, _, _ := strings.Cut(string(data), "## Permission Table")
	var names []string
	for _, m := range regexp.MustCompile("(?m)^- `allow-(.*)`$").FindAllStringSubmatch(list, -1) {
		names = append(names, strings.ReplaceAll(m[1], "-", "_"))
	}
	slices.Sort(names)
	return names
}

func TestMenuTrayPermissions(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	for _, x := range []struct {
		make     func() (*Plugin, error)
		name     string
		commands map[string]command
		n        int
	}{{menuPlugin, "menu", menuCommands, 22}, {trayPlugin, "tray", trayCommands, 16}} {
		want := permitted(t, x.name)
		if x.name == "tray" {
			// Keep all 2.12 commands and compare the complete set against
			// crates/tauri/permissions/tray in tauri-v2.13.1.
			for _, old := range want {
				if _, ok := x.commands[old]; !ok {
					t.Errorf("missing legacy command %q", old)
				}
			}
			want = permitted(t, "tray-2.13")
		}
		if got := slices.Sorted(maps.Keys(x.commands)); !slices.Equal(got, want) || len(want) != x.n {
			t.Errorf("%s: %v, want %v", x.name, got, want)
		}
		p := need[*Plugin](t)(x.make())
		if p.Name != x.name {
			t.Error(p.Name)
		}
		view := newMenuApp(t, muda.TargetOSLinux).view
		if p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(view, "nothing", ipc.DefaultInvokeBody(), nil)}) {
			t.Error("a command that is not there")
		}
	}
}

// Every goroutine may use and give up its own owner while the main thread works.
func TestMenuOwnersFromManyGoroutines(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	menu := need[*Menu](t)(NewMenu(s.app))
	item := need[*MenuItem](t)(NewMenuItem(s.app, "A", true, nil))
	var wg sync.WaitGroup
	for range 8 {
		m, i := menu.Clone(), item.Clone()
		wg.Go(func() {
			defer m.Close()
			defer i.Close()
			for range 20 {
				if err := m.Append(i); err != nil {
					t.Error(err)
				}
				if k, ok := m.Get(i.ID()); ok {
					k.Close()
				}
				if k, _, err := m.RemoveAt(0); err != nil {
					t.Error(err)
				} else {
					k.Close()
				}
			}
		})
	}
	menu.Close()
	item.Close()
	wg.Wait()
	s.end()
}

// Translated from src/menu/plugin.rs, tests::new_rejects_invalid_input_without_panicking.
func TestNewRejectsInvalidInputWithoutPanicking(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	newItem := func(kind ItemKind, text string) error {
		var options NewOptions[predefined]
		if err := json.Unmarshal([]byte(text), &options); err != nil {
			t.Fatal(err)
		}
		_, err := newMenuCommand(s.view, kind, &options, ipc.NewChannel(func(ipc.InvokeResponseBody) error { return nil }))
		return err
	}
	// predefined item without the `item` option
	if err := newItem(itemKindPredefined, `{}`); err == nil || !strings.Contains(err.Error(), "`item` option") {
		t.Errorf("unexpected error: %v", err)
	}
	// submenu icon whose buffer does not match its dimensions, and an icon menu item with it
	for _, kind := range []ItemKind{itemKindSubmenu, itemKindIcon} {
		if newItem(kind, `{"icon": {"rgba": [1, 2, 3], "width": 100, "height": 100}}`) == nil {
			t.Error(kind, " takes an invalid icon")
		}
	}
	s.end()
}

func TestMenuResourceNames(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	a := newAllItems(t, s.app)
	tray := need[*TrayIcon](t)(NewTrayIconBuilder().Build(s.app))
	var got []string
	for _, r := range []resources.Resource{a.menu, a.sub, a.item, a.check, a.icon, a.sep, tray} {
		got = append(got, r.ResourceName())
		r.Close()
	}
	want := []string{
		"tauri::menu::Menu", "tauri::menu::Submenu", "tauri::menu::MenuItem", "tauri::menu::CheckMenuItem",
		"tauri::menu::IconMenuItem", "tauri::menu::PredefinedMenuItem", "tauri::tray::TrayIcon",
	}
	if !slices.Equal(got, want) {
		t.Error(got)
	}
	if NativeIconUserGuest.String() != "UserGuest" || NativeIcon(200).String() != "NativeIcon(200)" || ref(NativeIcon(200)).inner() != nil {
		t.Error("the names of the native icons")
	}
	s.end()
}

// The system can fail to make a menu, and what was made before is released.
func TestMenuThatCannotBeMade(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	for failAt := 1; failAt <= 28; failAt++ {
		s := newMenuApp(t, muda.TargetOSMacOS)
		s.menus.failAt = failAt
		menu, err := DefaultMenu(s.app.AppHandle())
		switch failAt { // the submenus and the menu; the others are items
		case 5, 6, 15, 17, 25, 27, 28:
			wantKind(t, fmt.Sprint("number ", failAt), err, ErrKindMenu, errHeadless)
			if menu != nil {
				t.Error("an error and a menu")
			}
		default:
			if err != nil {
				t.Error(failAt, err)
			} else {
				menu.Close()
			}
		}
		s.end()
	}
}

// Another owner is not affected by a second Close, and what never was a menu has no native object.
func TestMenuHandles(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	a := newAllItems(t, s.app)
	b := allItems{a.menu.Clone(), a.sub.Clone(), a.item.Clone(), a.check.Clone(), a.icon.Clone(), a.sep.Clone()}
	a.close()
	a.close()
	for name, err := range b.calls(s) {
		if err != nil {
			t.Error(name, err)
		}
	}
	b.close()
	zero := allItems{new(Menu), new(Submenu), new(MenuItem), new(CheckMenuItem), new(IconMenuItem), new(PredefinedMenuItem)}
	for name, err := range zero.calls(s) {
		wantKind(t, name, err, ErrKindMenu, muda.ErrClosed)
	}
	zero.close()
	for _, item := range zero.each() {
		if item.ID() != "" || item.Kind().ID() != "" {
			t.Error("the zero value has an id")
		}
	}
	if zero.menu.AppHandle() != nil {
		t.Error("the zero value has an application")
	}
	var none allItems
	if none.menu.Clone() != nil || none.sub.Clone() != nil || none.item.Clone() != nil || none.check.Clone() != nil || none.icon.Clone() != nil || none.sep.Clone() != nil {
		t.Error("nothing has a clone")
	}
	s.end()
}

// oddHandle has a cursor that cannot be found, which does not mean that the loop has ended.
type oddHandle struct{ *mainThread }

func (h oddHandle) CursorPosition() (p dpi.PhysicalPositionF64, err error) {
	return p, rt.FailedToGetCursorPositionError{}
}

func TestMainThreadWaits(t *testing.T) {
	main := newMainThread(t)
	h := &AppHandle{handle: oddHandle{main}}
	main.hold(true)
	time.AfterFunc(20*time.Millisecond, func() { main.hold(false) })
	v, err := runMainThread(h, func() int { time.Sleep(20 * time.Millisecond); return 5 })
	if v != 5 || err != nil {
		t.Error(v, err)
	}
	// While f runs, the end of the loop does not stop it.
	h.handle = main
	v, err = runMainThread(h, func() int {
		time.Sleep(20 * time.Millisecond)
		go main.end()
		time.Sleep(20 * time.Millisecond)
		return 6
	})
	if v != 6 || err != nil {
		t.Error(v, err)
	}
}

func TestMenuFailures(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake has only windows in memory, and the menus are not shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	s.menus.fail = errHeadless
	_, err := NewSubmenuWithIDAndIcon(s.app, "s", "S", true, ref(seed(1)))
	wantKind(t, "a submenu without its icon", err, ErrKindMenu, errHeadless)
	_, err = NewTrayIconBuilder().Icon(seed(1)).Build(s.app)
	wantKind(t, "a tray icon", err, ErrKindTray, errHeadless)
	s.menus.fail = nil

	menu := need[*Menu](t)(NewMenu(s.app))
	if v, err := addMenu(s.view, menu, errHeadless); v != nil || err != errHeadless || menu.Clone() != nil {
		t.Error("a menu that comes with an error is not released:", v, err)
	}

	// A closed owner is of no use, although another one keeps the item.
	item := need[*MenuItem](t)(NewMenuItem(s.app, "A", true, nil))
	other := item.Clone()
	item.Close()
	wantKind(t, "a closed owner", item.SetText("B"), ErrKindMenu, muda.ErrClosed)
	if err := other.SetText("C"); err != nil || item.Clone() != nil {
		t.Error("the other owner:", err)
	}
	other.Close()

	known, missing := &Error{Kind: ErrKindAnyhow}, MissingSliceError{"x"}
	for _, wrap := range []func(error) error{menuError, trayError, menuRuntimeError} {
		if wrap(nil) != nil || wrap(known) != error(known) {
			t.Error("a known error is changed")
		}
	}
	if menuError(missing) != error(missing) || trayError(missing) != error(missing) {
		t.Error("an unfinished slice looks like an error of the system")
	}

	if popupError(false, errHeadless) != nil || popupError(true, errHeadless) != errHeadless {
		t.Error("only a window without a native handle goes without an error")
	}

	// A webview of another kind.
	answer := make(chan ipc.InvokeResponse, 1)
	commandHandler(menuCommands)(ipc.Invoke{
		Message:  ipc.NewInvokeMessage(nil, "create_default", ipc.DefaultInvokeBody(), nil),
		Resolver: ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { answer <- r }, "", 0, 1),
	})
	if r := <-answer; !r.IsErr {
		t.Error("a command without a webview")
	}
	s.end()
}

func TestMenuSchemaComesFromEachApp(t *testing.T) {
	guitest.Headless(t, "tests the command decoder with in-memory menus")
	for _, version := range []string{"2.12.7", "2.13.0", "2.13.1", ""} {
		t.Run("version-"+version, func(t *testing.T) {
			s := newMenuApp(t, muda.TargetOSMacOS)
			defer s.end()
			s.app.manager().context.TauriCrateVersion = version
			modern := version == "2.13.0" || version == "2.13.1"
			for _, test := range []struct{ options, errPart string }{
				{`{"item":"SectionHeader"}`, ""},
				{`{"item":"Invalid"}`, "unknown variant"},
				{`false`, "expected struct NewOptions"},
				{`[]`, "expected struct NewOptions with 8 elements"},
			} {
				answer, ok := s.invoke("menu|new", `{"kind":"Predefined","options":`+test.options+`,"handler":"__CHANNEL__:0"}`)
				if !ok {
					t.Fatal("menu command missing")
				}
				want := test.errPart
				if want == "" && !modern {
					want = "unknown variant"
				}
				if want == "" {
					if answer.IsErr {
						t.Fatalf("options %s: %s", test.options, answer.Err.Value)
					}
					continue
				}
				var message string
				if !answer.IsErr || json.Unmarshal(answer.Err.Value, &message) != nil || !strings.Contains(message, want) {
					t.Fatalf("options %s: expected %q, got %s", test.options, want, answer.Err.Value)
				}
				if want != "unknown variant" && !strings.HasSuffix(message, want) {
					t.Errorf("wrong struct name: %s", message)
				}
				if want == "unknown variant" && strings.Contains(message, "EmojiAndSymbols") != modern {
					t.Errorf("wrong allowed items: %s", message)
				}
			}
		})
	}
}

func TestPredefinedMenuByName(t *testing.T) {
	guitest.Headless(t, "the menu manager is a fake")
	s := newMenuApp(t, muda.TargetOSLinux)
	h := s.app.AppHandle()
	defer s.end()
	for _, name := range append(slices.Clone(presets13.names), "close", "toggleFullscreen", "selectAll") {
		q := need[*PredefinedMenuItem](t)(NewPredefinedMenuItem(h, name, nil))
		q.Close()
	}
	x := need[*PredefinedMenuItem](t)(NewPredefinedMenuItem(h, "CloseWindow", ref("Close file")))
	defer x.Close()
	if got := need[string](t)(x.Text()); got != "Close file" {
		t.Errorf("text %q", got)
	}
	if _, err := NewPredefinedMenuItem(h, "invalid", nil); err == nil {
		t.Fatal("unknown menu name accepted")
	}
}

func TestMenuItemHandlers(t *testing.T) {
	guitest.Headless(t, "the fake runtime and menu system only record calls")
	s := newMenuApp(t, muda.TargetOSMacOS)
	defer s.end()
	app := s.app.AppHandle()
	m := &app.manager().Menu
	var got []string
	var borrowed *MenuItem
	var kept *MenuItem
	item, err := NewMenuItemBuilderWithID("pick", "Choose").
		Handler(func(*MenuItem, MenuEvent) { t.Fatal("an earlier setter survived") }).
		Handler(func(i *MenuItem, e MenuEvent) {
			borrowed = i
			if i.ID() != e.ID || i.AppHandle() != app {
				t.Error("wrong menu item")
			}
			if err := i.SetText("Selected"); err != nil {
				t.Fatal(err)
			}
			kept = i.Clone()
			got = append(got, "item")
			// These listeners participate in the very same event. Neither
			// registration can run under the menu manager lock.
			app.OnMenuEvent(func(_ *AppHandle, e MenuEvent) { got = append(got, "app:"+e.ID) })
			app.GetWindow("main").OnMenuEvent(func(_ *Window, e MenuEvent) { got = append(got, "win:"+e.ID) })
		}).Build(app)
	if err != nil {
		t.Fatal(err)
	}
	owner := item.Clone()
	item.Close()
	m.dispatch(app, MenuEvent{ID: "pick"})
	if !slices.Equal(got, []string{"item", "app:pick", "win:pick"}) || borrowed == nil || kept == nil {
		t.Fatal(got)
	}
	if borrowed.Clone() != nil {
		t.Fatal("callback retained the borrowed handle")
	}
	if label, err := owner.Text(); err != nil || label != "Selected" {
		t.Fatal(label, err)
	}
	owner.Close()
	kept.Close()
	if len(m.itemListeners) != 0 {
		t.Fatal("retained the last reference")
	}
	got = nil
	m.dispatch(app, MenuEvent{ID: "pick"})
	if !slices.Equal(got, []string{"app:pick", "win:pick"}) {
		t.Fatal(got)
	}
}

func TestMenuItemHandlerReplacement(t *testing.T) {
	guitest.Headless(t, "fake menus and event delivery, no application is shown")
	s := newMenuApp(t, muda.TargetOSMacOS)
	defer s.end()
	app := s.app.AppHandle()
	m := &app.manager().Menu
	old, err := NewCheckMenuItemBuilderWithID("pick", "Old").Handler(func(*CheckMenuItem, MenuEvent) { t.Fatal("called the old item") }).Build(app)
	if err != nil {
		t.Fatal(err)
	}
	clicked := 0
	next, err := NewIconMenuItemBuilderWithID("pick", "New").NativeIcon(NativeIconAdd).
		Handler(func(i *IconMenuItem, e MenuEvent) {
			if text, err := i.Text(); text != "New" || err != nil || i.ID() != e.ID {
				t.Fatalf("wrong item: %s %v", text, err)
			}
			clicked++
		}).Build(app)
	if err != nil {
		t.Fatal(err)
	}
	stale := m.itemListeners["pick"]
	old.Close()
	m.dispatch(app, MenuEvent{ID: "pick"})
	next.Close()
	// Simulate a handler copied for dispatch just before the final Close.
	stale.call(MenuEvent{ID: "pick"})
	if clicked != 1 || len(m.itemListeners) != 0 {
		t.Fatal(clicked, len(m.itemListeners))
	}
}

func TestMenuItemHandlerDuringClose(t *testing.T) {
	guitest.Headless(t, "the event loop and items use in-memory fakes")
	s := newMenuApp(t, muda.TargetOSMacOS)
	defer s.end()
	app := s.app.AppHandle()
	m := &app.manager().Menu
	entered, ok, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	item, err := NewCheckMenuItemBuilder("Visible").Checked(false).Handler(func(i *CheckMenuItem, e MenuEvent) {
		close(entered)
		<-ok
		if err := i.SetChecked(true); err != nil {
			t.Error(err)
		}
		if v, err := i.IsChecked(); !v || err != nil {
			t.Error(v, err)
		}
	}).Build(app)
	if err != nil {
		t.Fatal(err)
	}
	id := item.ID()
	go func() { defer close(done); m.dispatch(app, MenuEvent{ID: id}) }()
	select {
	case <-entered:
	case <-done:
		t.Fatal("automatic ID missed the callback")
	}
	item.Close()
	close(ok)
	<-done
	if len(m.itemListeners) != 0 {
		t.Fatal("retained the callback after dispatch")
	}
}

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

var everywhere = flag.Bool("everywhere", false, "interrupt each operation twice at every pair of calls, not at some")

func ptr[T any](v T) *T { return &v }

func newTray(t testing.TB, f *fakeAppKit, menu muda.ContextMenu, icon *trayicon.Icon) *trayicon.TrayIcon {
	t.Helper()
	attrs := trayicon.DefaultTrayIconAttributes()
	attrs.Menu, attrs.Icon = menu, icon
	tray, err := trayicon.NewTrayIconWithID(f.b, trayicon.NewTrayIconId("t"), attrs)
	must(t, err)
	return tray
}

func newIcon(t testing.TB, b trayicon.IconBackend, width, height uint32) *trayicon.Icon {
	t.Helper()
	icon, err := trayicon.IconFromRGBA(b, make([]byte, width*height*4), width, height)
	if err != nil {
		t.Fatal(err)
	}
	return &icon
}

func logged(t testing.TB, want string, fn func()) {
	t.Helper()
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		switch a.Key {
		case slog.TimeKey:
			return slog.Attr{}
		case "stack":
			return slog.String(a.Key, "...")
		}
		return a
	}})))
	defer slog.SetDefault(old)
	fn()
	equal(t, "log", strings.TrimSpace(out.String()), want)
}

func TestThreads(t *testing.T) {
	f := newFake(t)
	f.offMainThread = true
	tray, err := trayicon.NewTrayIcon(f.b, trayicon.DefaultTrayIconAttributes())
	if tray != nil || !errors.Is(err, trayicon.ErrNotMainThread) {
		t.Errorf("tray icon %v, error %v", tray, err)
	}
	f.expect()
}

// otherIcon is a trayicon.PlatformIcon of another backend.
type otherIcon struct {
	trayicon.PlatformIcon
	closed *int
}

func (i otherIcon) Close() { *i.closed++ }

// TestCannotBeCreated: nothing is left of a tray icon that cannot be created or shown, and it can be shown
// later.
func TestCannotBeCreated(t *testing.T) {
	f := newFake(t)
	menu := f.menu("m")
	icon := newIcon(t, f.b, 2, 2)
	other := trayicon.NewIcon(otherIcon{closed: new(int)}, nil)
	closed := newIcon(t, f.b, 2, 2)
	closed.Close()
	closedMenu := f.menu("closed")
	closedMenu.Close()

	for _, c := range []struct {
		name string
		flag *bool
		icon *trayicon.Icon
		menu muda.ContextMenu
		want string
	}{
		{"no item", &f.noItem, icon, menu, errNoButton.Error()},
		{"no button", &f.noButton, icon, menu, errNoButton.Error()},
		{"no button for no icon", &f.noButton, nil, menu, errNoButton.Error()},
		{"bad image", &f.badImages, icon, menu, errBadImage.Error()},
		{"empty image", nil, newIcon(t, f.b, 0, 0), menu, "png: invalid format: invalid image size: 0x0"},
		{"other backend", nil, &other, menu, errOtherIcon.Error()},
		{"closed icon", nil, closed, menu, trayicon.ErrClosed.Error()},
		{"closed menu", nil, icon, closedMenu, muda.ErrClosed.Error()},
	} {
		if c.flag == nil {
			c.flag = new(bool)
		}
		*c.flag = true
		attrs := trayicon.TrayIconAttributes{Menu: c.menu, Icon: c.icon}
		if tray, err := trayicon.NewTrayIcon(f.b, attrs); tray != nil || err == nil || err.Error() != c.want {
			t.Errorf("%s: tray icon %v, error %v", c.name, tray, err)
		}
		*c.flag = false
		equal(t, c.name+": owners of the menu", *menu.owners, 1)
	}

	tray := newTray(t, f, menu, icon)
	must(t, tray.SetVisible(false))
	f.badImages = true
	if err := tray.SetVisible(true); !errors.Is(err, errBadImage) {
		t.Errorf("error %v", err)
	}
	equal(t, "status item", statusItem(t, tray), 0)
	f.badImages = false
	must(t, tray.SetVisible(true))

	// A refused icon changes nothing, now or when the tray icon is shown again.
	f.take()
	f.badImages = true
	if err := tray.SetIconWithAsTemplate(newIcon(t, f.b, 3, 3), true); !errors.Is(err, errBadImage) {
		t.Errorf("error %v", err)
	}
	f.badImages = false
	if err := tray.SetIcon(closed); !errors.Is(err, trayicon.ErrClosed) {
		t.Errorf("error %v", err)
	}
	if log := f.take(); slices.ContainsFunc(log, func(call string) bool { return strings.Contains(call, "set") }) {
		t.Errorf("calls %q", log)
	}
	must(t, tray.SetVisible(false))
	f.take()
	must(t, tray.SetVisible(true))
	if log := strings.Join(f.take(), "\n"); !strings.Contains(log, "initWithData: 2x2") || !strings.Contains(log, "setTemplate: false") {
		t.Errorf("shown again: %s", log)
	}
	icon.Close()
	menu.Close()
	tray.Close()
	if statusItem(t, tray) != 0 {
		t.Error("a closed tray icon has a status item")
	}
}

// TestNoButtonLater: upstream panics in every one of these.
func TestNoButtonLater(t *testing.T) {
	f := newFake(t)
	menu := f.menu("m")
	f.objects[menu.native].number = 1
	tray := newTray(t, f, menu, nil)
	target := f.target()
	handle(t, func(trayicon.TrayIconEvent) {})
	f.noButton = true
	if err := tray.SetIcon(nil); !errors.Is(err, errNoButton) {
		t.Errorf("error %v", err)
	}
	must(t, tray.SetIconAsTemplate(true))
	must(t, tray.SetTitle(ptr("x")))
	must(t, tray.SetTooltip(ptr("x")))
	must(t, tray.ShowMenu())
	if _, ok, err := tray.Rect(); ok || err != nil {
		t.Error("a place without a button")
	}
	f.mouse(target, "mouseUp:", 0)
	f.mouse(target, "mouseDown:", 0)
	f.noButton = false
	menu.Close()
	tray.Close()
}

// TestEventsThatCannotBeSent: upstream panics.
func TestEventsThatCannotBeSent(t *testing.T) {
	f := newFake(t)
	tray := newTray(t, f, nil, nil)
	target := f.target()
	events := 0
	handle(t, func(trayicon.TrayIconEvent) { events++ })
	*f.world.NoWindow = true
	if _, ok, err := tray.Rect(); ok || err != nil {
		t.Error("a place without a window")
	}
	f.take()
	logged(t, `level=ERROR msg="trayicon: a mouse event without a window" event=Click`, func() { f.mouse(target, "mouseDown:", 0) })
	f.expect("event window", "item1 button", "button1 highlight: true")
	*f.world.NoWindow = false
	*f.world.Scale = 0
	if _, ok, err := tray.Rect(); ok || err != nil {
		t.Error("a place without a scale factor")
	}
	logged(t, `level=ERROR msg="trayicon: a mouse event without a position" event=Move error="invalid scale factor 0"`,
		func() { f.mouse(target, "mouseMoved:", 0) })
	equal(t, "events", events, 0)
	*f.world.Scale = 1
	f.mouse(target, "mouseMoved:", 0)
	equal(t, "events", events, 1)
	tray.Close()
}

// TestPanicInHandler: it does not unwind through Objective-C, and the view is not held for good.
func TestPanicInHandler(t *testing.T) {
	f := newFake(t)
	tray := newTray(t, f, nil, nil)
	target := f.target()
	handle(t, func(trayicon.TrayIconEvent) { panic("no") })
	logged(t, `level=ERROR msg="trayicon: panic in a callback" callback=mouseEntered: panic=no stack=...`,
		func() { f.mouse(target, "mouseEntered:", 0) })
	tray.Close()
	f.take()
	// The view has gone, or was never one of this package.
	f.pool(func() {
		f.b.nativeMouse(target, "mouseDown:", 0)
		f.b.nativeUpdateTrackingAreas(target)
	})
	f.b.nativeDealloc(target)
	f.expect()
}

// TestBusyMenu: upstream panics when the menu is open somewhere else or being changed. Here SetMenu, creating
// and showing return the error, and the tray icon keeps what it has.
func TestBusyMenu(t *testing.T) {
	f := newFake(t)
	menu, busy, closed := f.menu("m"), f.menu("busy"), f.menu("closed")
	closed.Close()
	tray := newTray(t, f, menu, nil)
	works := func(name string) {
		t.Helper()
		f.take()
		must(t, tray.ShowMenu())
		f.expect("item1 button", "item1 setMenu: "+name, "button1 performClick: nil", "item1 setMenu: nil")
	}
	for name, err := range map[string]error{"busy": muda.ErrBusy, "other": errors.New("not from here")} {
		*busy.err = err
		f.take()
		if got := tray.SetMenu(busy); !errors.Is(got, err) {
			t.Errorf("%s: SetMenu = %v", name, got)
		}
		f.expect()
		equal(t, name+": owners of the menu", *menu.owners, 2)
		equal(t, name+": owners of the other menu", *busy.owners, 1)
		works("m")

		attrs := trayicon.TrayIconAttributes{Menu: busy}
		f.take()
		if other, got := trayicon.NewTrayIcon(f.b, attrs); other != nil || !errors.Is(got, err) {
			t.Errorf("%s: NewTrayIcon = %v, %v", name, other, got)
		}
		f.expect() // no status item was there for a moment
		equal(t, name+": owners of the other menu", *busy.owners, 1)
	}
	if err := tray.SetMenu(closed); !errors.Is(err, muda.ErrClosed) {
		t.Errorf("a closed menu: %v", err)
	}
	works("m")

	// A hidden tray icon takes it, as upstream, and cannot be shown before the menu is free.
	*busy.err = muda.ErrBusy
	must(t, tray.SetVisible(false))
	must(t, tray.SetMenu(busy))
	equal(t, "owners of the menu", *menu.owners, 1)
	f.take()
	if err := tray.SetVisible(true); !errors.Is(err, muda.ErrBusy) {
		t.Errorf("SetVisible = %v", err)
	}
	f.expect()
	equal(t, "status item", statusItem(t, tray), 0)
	*busy.err = nil
	must(t, tray.SetVisible(true))
	f.take()
	must(t, tray.ShowMenu())
	f.expect("item2 button", "item2 setMenu: busy", "button2 performClick: nil", "item2 setMenu: nil")

	must(t, tray.SetMenu(nil)) // this one takes the menu away
	equal(t, "owners of the other menu", *busy.owners, 1)
	f.take()
	must(t, tray.ShowMenu())
	f.expect()
	menu.Close()
	busy.Close()
	tray.Close()
}

// TestStrings: the caller can use the variables again. Nil and an empty string stay different.
func TestStrings(t *testing.T) {
	f := newFake(t)
	shown := func(tray *trayicon.TrayIcon) (out []string) {
		t.Helper()
		must(t, tray.SetVisible(false))
		f.take()
		must(t, tray.SetVisible(true))
		for _, call := range f.take() {
			if _, text, ok := strings.Cut(call, " setTitle: "); ok {
				out = append(out, "title "+text)
			}
			if _, text, ok := strings.Cut(call, " setToolTip: "); ok {
				out = append(out, "tooltip "+text)
			}
		}
		slices.Sort(out)
		return out
	}
	title, tooltip := "a", "b"
	tray, err := trayicon.NewTrayIcon(f.b, trayicon.TrayIconAttributes{Title: &title, Tooltip: &tooltip})
	must(t, err)
	title, tooltip = "changed", "changed"
	equal(t, "created", fmt.Sprint(shown(tray)), `[title "a" tooltip "b"]`)
	title, tooltip = "c", "d"
	must(t, tray.SetTitle(&title))
	must(t, tray.SetTooltip(&tooltip))
	title, tooltip = "changed", "changed"
	equal(t, "set", fmt.Sprint(shown(tray)), `[title "c" tooltip "d"]`)
	must(t, tray.SetTitle(ptr("")))
	must(t, tray.SetTooltip(ptr("")))
	equal(t, "empty", fmt.Sprint(shown(tray)), `[title "" tooltip ""]`)
	must(t, tray.SetTooltip(nil))
	equal(t, "nil", fmt.Sprint(shown(tray)), `[title "" tooltip nil]`)
	tray.Close()
}

// TestStatusItem: what NSStatusItem returns is an owner. It outlives the tray icon.
func TestStatusItem(t *testing.T) {
	f := newFake(t)
	tray := newTray(t, f, nil, nil)
	first, err := NSStatusItem(tray)
	must(t, err)
	second, err := NSStatusItem(tray)
	must(t, err)
	item := id(first.Pointer())
	equal(t, "same item", second.Pointer(), first.Pointer())
	must(t, tray.SetVisible(false))
	if none, err := NSStatusItem(tray); none != nil || err != nil {
		t.Errorf("hidden: %v, %v", none, err)
	}
	tray.Close()
	if none, err := NSStatusItem(tray); none != nil || !errors.Is(err, trayicon.ErrClosed) {
		t.Errorf("closed: %v, %v", none, err)
	}
	first.Close()
	first.Close() // once
	equal(t, "pointer after Close", first.Pointer(), 0)
	equal(t, "references", f.objects[item].refs, 1)
	f.elsewhere(second.Close)
	equal(t, "references", f.objects[item].refs, 1)
	f.runQueue()
	if f.objects[item] != nil {
		t.Error("the status item is still there")
	}
	(*StatusItem)(nil).Close()

	other := &foreignBackend{f.b}
	foreign, err := trayicon.NewTrayIcon(other, trayicon.TrayIconAttributes{})
	must(t, err)
	if item, err := NSStatusItem(foreign); item != nil || !errors.Is(err, errOtherTray) {
		t.Errorf("another backend: %v, %v", item, err)
	}
	foreign.Close()
}

// foreignBackend makes tray icons that are not a *TrayIcon.
type foreignBackend struct{ trayicon.PlatformBackend }

func (b *foreignBackend) NewTrayIcon(id trayicon.TrayIconId, attrs trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	tray, err := b.PlatformBackend.NewTrayIcon(id, attrs)
	return struct{ trayicon.PlatformTrayIcon }{tray}, err
}

// TestCloseElsewhere: the last Close on another thread leaves everything to the main thread.
func TestCloseElsewhere(t *testing.T) {
	f := newFake(t)
	menu, icon := f.menu("m"), newIcon(t, f.b, 2, 2)
	tray := newTray(t, f, menu, icon)
	menu.Close()
	icon.Close()
	clone := tray.Clone()
	f.take()
	f.elsewhere(tray.Close)
	equal(t, "queue", len(f.queue), 0) // not the last one
	f.elsewhere(func() {
		if err := clone.SetTitle(ptr("x")); !errors.Is(err, trayicon.ErrNotMainThread) {
			t.Errorf("SetTitle = %v", err)
		}
		if item, err := NSStatusItem(clone); item != nil || !errors.Is(err, trayicon.ErrNotMainThread) {
			t.Errorf("NSStatusItem = %v, %v", item, err)
		}
		clone.Close()
		clone.Close()
	})
	f.expect() // nothing was called
	equal(t, "queue", len(f.queue), 1)
	equal(t, "owners of the menu", *menu.owners, 1)
	f.runQueue()
	equal(t, "owners of the menu", *menu.owners, 0)
}

// TestTemplateWithoutButton: the flag counts when the tray icon is shown again.
func TestTemplateWithoutButton(t *testing.T) {
	f := newFake(t)
	tray := newTray(t, f, nil, newIcon(t, f.b, 2, 2))
	f.noButton = true
	must(t, tray.SetIconAsTemplate(true))
	f.noButton = false
	must(t, tray.SetVisible(false))
	f.take()
	must(t, tray.SetVisible(true))
	if log := strings.Join(f.take(), "\n"); !strings.Contains(log, "setTemplate: true") {
		t.Errorf("shown again: %s", log)
	}
	tray.Close()
}

// TestMenuOfStatusItem: the status item owns its menu while that is open, so closing everything else inside
// does not free it.
func TestMenuOfStatusItem(t *testing.T) {
	f := newFake(t)
	menu := f.menu("m")
	tray := newTray(t, f, menu, nil)
	menu.Close()
	f.open = func() {
		equal(t, "references while it is open", f.objects[menu.native].refs, 4) // package muda, the view, popUp, the status item
		tray.Close()
	}
	must(t, tray.ShowMenu())
	if f.objects[menu.native] != nil {
		t.Error("the menu is still there")
	}
}

// TestOwners: the tray icon has its own icon and menu, and its caller can close theirs.
func TestOwners(t *testing.T) {
	f := newFake(t)
	menu, second := f.menu("m"), f.menu("n")
	icon := newIcon(t, f.b, 2, 2)
	tray := newTray(t, f, menu, icon)
	menu.Close()
	icon.Close()
	equal(t, "references to the NSMenu", f.objects[menu.native].refs, 2)
	must(t, tray.SetVisible(false))
	equal(t, "references to the NSMenu", f.objects[menu.native].refs, 1)
	must(t, tray.SetVisible(true))
	must(t, tray.ShowMenu())
	must(t, tray.SetMenu(second))
	if f.objects[menu.native] != nil {
		t.Error("the first menu is still there")
	}
	second.Close()
	must(t, tray.ShowMenu())
	// Nobody looks at an icon while the tray icon is hidden, so this one can count.
	closed := 0
	must(t, tray.SetVisible(false))
	for range 2 {
		counting := trayicon.NewIcon(otherIcon{closed: &closed}, nil)
		must(t, tray.SetIcon(&counting))
		counting.Close()
	}
	equal(t, "icons closed", closed, 1)
	must(t, tray.SetIcon(nil))
	equal(t, "icons closed", closed, 2)
	must(t, tray.SetVisible(true))
	clone := tray.Clone()
	tray.Close()
	must(t, clone.SetTitle(ptr("still there")))
	must(t, clone.SetTempDirPath(ptr("/nowhere")))
	clone.Close()
}

func TestIcon(t *testing.T) {
	b := newBackend(nil)
	if _, err := b.IconFromRGBA(make([]byte, 5), 1, 1); err == nil {
		t.Error("no error for five bytes")
	}
	icon, bad := b.IconFromRGBA([]byte{1, 2, 3, 255}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	equal(t, "Debug", icon.String(), "PlatformIcon(RgbaIcon { rgba: [1, 2, 3, 255], width: 1, height: 1 })")
	icon.Close()
	_, err := (&PlatformIcon{rgba: trayicon.RgbaIcon{Width: 0, Height: 5}}).toPNG()
	var pngError trayicon.PngEncodingError
	if !errors.As(err, &pngError) {
		t.Errorf("error %v", err)
	}
}

// TestInterruptedAnywhere changes the tray icon during every call to AppKit of each operation, and also
// twice during the same operation: some of these pairs, or all of them with -everywhere. Nothing is used
// after it is freed, and nothing is left over.
func TestInterruptedAnywhere(t *testing.T) {
	type scene struct {
		f    *fakeAppKit
		tray *trayicon.TrayIcon
		menu *fakeMenu
		icon *trayicon.Icon
	}
	type action struct {
		name string
		do   func(z *scene) error
	}
	mouse := func(name sel) action {
		return action{string(name), func(z *scene) error {
			for target := range z.f.b.targets {
				z.f.mouse(target, name, middleButton)
				break
			}
			return nil
		}}
	}
	changes := []action{
		{"Close", func(z *scene) error { z.tray.Close(); return nil }},
		{"hide", func(z *scene) error { return z.tray.SetVisible(false) }},
		{"show", func(z *scene) error { return z.tray.SetVisible(true) }},
		{"hide and show", func(z *scene) error { return errors.Join(z.tray.SetVisible(false), z.tray.SetVisible(true)) }},
		{"no menu", func(z *scene) error { return z.tray.SetMenu(nil) }},
		{"SetMenu", func(z *scene) error { return z.tray.SetMenu(z.menu) }},
		{"SetIcon", func(z *scene) error { return z.tray.SetIcon(z.icon) }},
		{"SetIconAsTemplate", func(z *scene) error { return z.tray.SetIconAsTemplate(true) }},
		{"SetTitle", func(z *scene) error { return z.tray.SetTitle(ptr("x")) }},
		{"SetTooltip", func(z *scene) error { return z.tray.SetTooltip(ptr("x")) }},
		{"ShowMenu", func(z *scene) error { return z.tray.ShowMenu() }},
	}
	operations := changes
	for _, name := range mouseMethods {
		operations = append(operations, mouse(sel(name)))
	}
	operations = append(operations, action{"updateTrackingAreas", func(z *scene) error {
		for target := range z.f.b.targets {
			z.f.pool(func() { z.f.b.nativeUpdateTrackingAreas(target) })
			break
		}
		return nil
	}})
	handle(t, func(trayicon.TrayIconEvent) {})

	total := 0
	interrupt := func(t *testing.T, op action, first int, one *action, second int, two *action) (calls int) {
		total++
		f := newFake(t)
		menu := f.menu("m")
		f.objects[menu.native].number = 1
		icon := newIcon(t, f.b, 2, 2)
		z := &scene{f, newTray(t, f, menu, icon), menu, icon}
		f.pool(func() { f.b.nativeUpdateTrackingAreas(f.target()) })
		f.during = func(string) {
			var a *action
			if calls++; calls == first {
				a = one
			} else if calls == second {
				a = two
			}
			if a != nil {
				if err := a.do(z); err != nil && !errors.Is(err, trayicon.ErrBusy) && !errors.Is(err, trayicon.ErrClosed) {
					t.Errorf("%s: %v", a.name, err)
				}
			}
		}
		if err := op.do(z); err != nil && !errors.Is(err, trayicon.ErrClosed) {
			t.Errorf("%s: %v", op.name, err)
		}
		f.during = nil
		// It works afterwards, and what is there is what it knows.
		if item := statusItem(t, z.tray); item != 0 {
			equal(t, "targets", len(f.b.targets), 1)
			equal(t, "views", len(f.objects[f.objects[id(item)].button].views), 1)
			equal(t, "open menu", f.objects[id(item)].menu, 0)
			equal(t, "tracking areas", len(f.objects[f.target()].areas) <= 1, true)
			must(t, z.tray.SetTitle(ptr("y")))
			f.mouse(f.target(), "mouseDown:", 0)
		} else {
			equal(t, "targets", len(f.b.targets), 0)
		}
		z.tray.Close()
		menu.Close()
		icon.Close()
		return calls
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			calls := interrupt(t, op, 0, nil, 0, nil)
			for first := 1; first <= calls; first++ {
				for i := range changes {
					n := 0
					t.Run(fmt.Sprintf("%d %s", first, changes[i].name), func(t *testing.T) {
						n = interrupt(t, op, first, &changes[i], 0, nil)
					})
					for second := first + 1; second <= n; second++ {
						for j := range changes {
							if !*everywhere && (first*3+i*5+second+j*7)%31 != 0 {
								continue
							}
							t.Run(fmt.Sprintf("%d %s %d %s", first, changes[i].name, second, changes[j].name), func(t *testing.T) {
								interrupt(t, op, first, &changes[i], second, &changes[j])
							})
						}
					}
					if t.Failed() {
						t.FailNow()
					}
				}
			}
		})
	}
	t.Logf("%d cases", total)
}

func TestNativeTrayImage(t *testing.T) {
	f := newFake(t)
	attrs := trayicon.DefaultTrayIconAttributes()
	attrs.Version = trayicon.Version027
	attrs.AutosaveName = ptr("org.example.status")
	attrs.NativeIcon = ptr(muda.NativeIconFromKind(muda.NativeIconAdd))
	tray, err := trayicon.NewTrayIcon(f.b, attrs)
	must(t, err)
	defer tray.Close()
	check := func(want ...string) {
		t.Helper()
		trace := strings.Join(f.take(), "\n")
		for _, s := range want {
			if !strings.Contains(trace, s) {
				t.Errorf("missing %q in %s", s, trace)
			}
		}
		if strings.Contains(trace, "named image setSize:") || strings.Contains(trace, "named image setTemplate:") {
			t.Error("changed a shared system icon")
		}
	}
	checkTemplate := func(want bool) {
		t.Helper()
		if v, err := tray.IconIsTemplate(); err != nil || v != want {
			t.Fatalf("template = %t, %v, want %t", v, err, want)
		}
	}
	checkTemplate(false)
	check("setAutosaveName:", "org.example.status", "imageNamed:", "NSImageNameAddTemplate", "named image copy", "setSize: {44 22}")
	must(t, tray.SetIconAsTemplate(true))
	f.expect()
	checkTemplate(true)
	missing := muda.NativeIconFromName("missing")
	if err := tray.SetNativeIcon(&missing); err == nil || err.Error() != "no AppKit image named missing" {
		t.Errorf("missing image: %v", err)
	}
	checkTemplate(false)
	must(t, tray.SetVisible(false))
	must(t, tray.SetVisible(true))
	check("setAutosaveName:", "NSImageNameAddTemplate")
	small := newIcon(t, f.b, 10, 5)
	defer small.Close()
	must(t, tray.SetIconWithAsTemplate(small, true))
	checkTemplate(true)
	check("setSize: {10 5}", "setTemplate: true")
	large := newIcon(t, f.b, 60, 30)
	defer large.Close()
	must(t, tray.SetIcon(large))
	checkTemplate(false)
	check("setSize: {44 22}", "setTemplate: false")
	must(t, tray.SetVisible(false))
	must(t, tray.SetVisible(true))
	check("setSize: {44 22}", "setTemplate: false")
	must(t, tray.SetNativeIcon(nil))
	check("setImage: nil")
}

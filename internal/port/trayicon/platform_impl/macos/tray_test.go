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
	equal(t, "status item", NSStatusItem(tray), 0)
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
	if NSStatusItem(tray) != 0 {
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
	if _, ok := tray.Rect(); ok {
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
	if _, ok := tray.Rect(); ok {
		t.Error("a place without a window")
	}
	f.take()
	logged(t, `level=ERROR msg="trayicon: a mouse event without a window" event=Click`, func() { f.mouse(target, "mouseDown:", 0) })
	f.expect("event window", "item1 button", "button1 highlight: true")
	*f.world.NoWindow = false
	*f.world.Scale = 0
	if _, ok := tray.Rect(); ok {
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
		f.b.nativeMouseEvent(target, "mouseDown:", 0)
		f.b.nativeUpdateTrackingAreas(target)
	})
	f.b.nativeDealloc(target)
	f.expect()
}

// TestMenuWithoutNSMenu: a menu that is just being changed, where upstream panics, or one of another
// backend.
func TestMenuWithoutNSMenu(t *testing.T) {
	f := newFake(t)
	menu, closed := f.menu("m"), f.menu("closed")
	closed.Close()
	tray := newTray(t, f, menu, nil)
	nsMenu := f.b.nsMenu
	f.b.nsMenu = func(muda.ContextMenu) uintptr { return 0 }
	logged(t, `level=ERROR msg="trayicon: the menu of a tray icon has no NSMenu, or is being changed"`, func() { must(t, tray.SetMenu(menu)) })
	f.b.nsMenu = nsMenu
	f.take()
	must(t, tray.ShowMenu())
	f.expect()
	must(t, tray.SetMenu(menu))
	must(t, tray.ShowMenu())
	f.expect("item1 button", "item1 setMenu: m", "button1 performClick: nil", "item1 setMenu: nil")
	equal(t, "owners", *menu.owners, 2)
	must(t, tray.SetMenu(closed)) // as nil
	equal(t, "owners", *menu.owners, 1)
	must(t, tray.ShowMenu())
	f.expect()
	menu.Close()
	tray.Close()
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
		if item := NSStatusItem(z.tray); item != 0 {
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

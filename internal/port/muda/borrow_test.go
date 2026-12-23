// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

// borrowable is a menuLike with its borrows.
type borrowable interface {
	menuLike
	WithPlatform(func(PlatformContainer)) error
	WithPlatformMut(func(PlatformContainer)) error
}

// TestChangesWhileBorrowed: upstream panics with a BorrowError or a BorrowMutError in these places.
func TestChangesWhileBorrowed(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, like menuLike) {
		m := like.(borrowable)
		a, c := newNormal(b, "a"), newNormal(b, "c")
		defer a.Close()
		defer c.Close()
		must(t, m.Append(a))
		b.take()
		nothing := func(PlatformContainer) { t.Error("called") }
		busy := func(what string, err error) {
			t.Helper()
			if !errors.Is(err, ErrBusy) {
				t.Errorf("%s = %v, want ErrBusy", what, err)
			}
		}
		refused := func() {
			t.Helper()
			busy("Append", m.Append(c))
			busy("Insert", m.Insert(c, 0))
			busy("Remove", m.Remove(a))
			if err := m.Remove(c); !errors.Is(err, ErrNotAChildOfThisMenu) { // no borrow upstream
				t.Errorf("Remove of another item = %v", err)
			}
			busy("WithPlatformMut", m.WithPlatformMut(nothing))
			removed, err := m.RemoveAt(0)
			busy("RemoveAt", err)
			if removed != nil {
				t.Error("RemoveAt removed something")
			}
			if removed, err := m.RemoveAt(1); removed != nil || err != nil { // there is none
				t.Errorf("RemoveAt(1) = %v, %v", removed, err)
			}
			b.expect()
			equal(t, "items", ids(m.Items()), "a")
		}
		must(t, m.WithPlatform(func(p PlatformContainer) {
			refused()
			must(t, m.WithPlatform(func(again PlatformContainer) { equal(t, "native menu", again, p) }))
			refused()                 // the inner borrow has not ended the outer one
			must(t, a.SetText("new")) // the item itself is not borrowed
			b.expect(`item` + native(a).name[len("item"):] + ` text "new" -`)
		}))
		must(t, m.WithPlatformMut(func(PlatformContainer) {
			busy("WithPlatform", m.WithPlatform(nothing))
			refused()
		}))
		b.during = func(string) {
			b.during = nil
			busy("WithPlatform in Attach", m.WithPlatform(nothing))
			busy("WithPlatformMut in Attach", m.WithPlatformMut(nothing))
		}
		must(t, m.Append(c))
		func() {
			defer func() { _ = recover() }()
			_ = m.WithPlatform(func(PlatformContainer) { panic("in the callback") })
		}()
		must(t, m.Remove(c)) // every borrow has ended
		must(t, m.WithPlatformMut(func(PlatformContainer) {}))
	})
}

// setter is one of the setters of an item.
type setter struct {
	name string
	call func() error
}

// settersOf returns every setter of item, each with values that the item does not have.
func settersOf(t *testing.T, b *fakeBackend, item IsMenuItem) (out []setter) {
	add := func(name string, call func() error) { out = append(out, setter{name, call}) }
	icon, native := b.icon(), NativeIconFromKind(NativeIconAdd)
	t.Cleanup(icon.Close)
	add("SetText", func() error { return item.(interface{ SetText(string) error }).SetText("other") })
	if i, ok := item.(interface {
		SetStyledText([]StyledTextPart) error
		SetEnabled(bool) error
	}); ok {
		add("SetStyledText", func() error { return i.SetStyledText([]StyledTextPart{{Text: "styled"}}) })
		add("SetEnabled", func() error { return i.SetEnabled(false) })
	}
	if i, ok := item.(interface {
		SetAccelerator(*Accelerator) error
		SetKeyAccelerator(*KeyAccelerator) error
	}); ok {
		add("SetAccelerator", func() error { return i.SetAccelerator(acc(kt.ModifiersControl, kt.CodeKeyB)) })
		add("SetKeyAccelerator", func() error {
			return i.SetKeyAccelerator(ptr(NewKeyAccelerator(kt.ModifiersShift, kt.KeyCharacter{Value: "+"})))
		})
	}
	if i, ok := item.(interface{ SetChecked(bool) error }); ok {
		add("SetChecked", func() error { return i.SetChecked(true) })
	}
	if i, ok := item.(withIcon); ok {
		add("SetIcon", func() error { return i.SetIcon(&icon) })
		add("SetNativeIcon", func() error { return i.SetNativeIcon(&native) })
	}
	return out
}

// stateOf is everything that a new native copy of item gets.
func stateOf(item IsMenuItem) string {
	kind := item.Kind()
	defer kind.Close()
	args := kind.PlatformAttachArgs()
	defer args.Close()
	return fmt.Sprintf("%q %v %v %t %t %s %s", args.Text, args.StyledText, args.StyledText == nil, args.Enabled, args.Checked,
		accString(args.Accelerator), iconString(args.Icon))
}

func everyItem(b *fakeBackend) map[string]IsMenuItem {
	return map[string]IsMenuItem{
		"MenuItem":           NewMenuItem(b, "t", true, nil),
		"CheckMenuItem":      NewCheckMenuItem(b, "t", true, false, nil),
		"IconMenuItem":       NewIconMenuItem(b, "t", true, nil, nil),
		"PredefinedMenuItem": NewCopy(b, TargetOSWindows, 0, nil),
		"Submenu":            made(NewSubmenu(b, "t", true)),
	}
}

// TestSettersWhileBorrowed: upstream panics in all of these places. A setter that is refused has changed
// nothing, and one that is not has changed everything.
func TestSettersWhileBorrowed(t *testing.T) {
	count := map[string]int{"MenuItem": 5, "CheckMenuItem": 6, "IconMenuItem": 7, "PredefinedMenuItem": 1, "Submenu": 5}
	for name := range count {
		t.Run(name, func(t *testing.T) {
			b := newFakeBackend(t)
			items := everyItem(b)
			item := items[name]
			defer func() {
				for _, item := range items {
					item.(interface{ Close() }).Close()
				}
			}()
			setters := settersOf(t, b, item)
			equal(t, "setters", len(setters), count[name])
			menu, outer := made(NewMenu(b)), made(NewSubmenu(b, "outer", true))
			defer menu.Close()
			defer outer.Close()

			refused := func(where string) {
				t.Helper()
				b.during = nil
				before := stateOf(item)
				b.take()
				for _, s := range setters {
					if err := s.call(); !errors.Is(err, ErrBusy) {
						t.Errorf("%s %s = %v", s.name, where, err)
					}
				}
				for _, line := range strings.Split(b.take(), "; ") {
					if line != "" && !strings.HasPrefix(line, "icon") {
						t.Errorf("%s: native call %s", where, line)
					}
				}
				equal(t, "state "+where, stateOf(item), before)
			}
			inside := func(where string, op func() error) {
				t.Helper()
				ran := false
				b.during = func(string) { ran = true; refused(where) }
				must(t, op())
				b.during = nil
				equal(t, "native call "+where, ran, true)
			}
			for _, s := range setters {
				before := stateOf(item)
				inside("in "+s.name, s.call)
				if stateOf(item) == before {
					t.Errorf("%s changes nothing", s.name)
				}
			}
			inside("while it is added", func() error { return outer.Append(item) })
			inside("while a submenu with it is added", func() error { return menu.Append(outer) })
			inside("while a submenu with it is removed", func() error { return menu.Remove(outer) })
			inside("while it is removed", func() error { return outer.Remove(item) })
			kind := item.Kind()
			ref := kind.Platform()
			must(t, ref.WithMut(func(PlatformMenuItem) {
				refused("inside of WithMut")
				if err := ref.WithMut(func(PlatformMenuItem) { t.Error("called") }); !errors.Is(err, ErrBusy) {
					t.Errorf("WithMut = %v", err)
				}
			}))
			ref.Close()
			kind.Close()
			if err := ref.WithMut(func(PlatformMenuItem) { t.Error("called") }); !errors.Is(err, ErrClosed) {
				t.Errorf("WithMut of a closed owner = %v", err)
			}
			for _, s := range setters {
				must(t, s.call()) // every borrow has ended
			}
			item.(interface{ Close() }).Close()
			for _, s := range setters {
				if err := s.call(); !errors.Is(err, ErrClosed) {
					t.Errorf("%s of a closed item = %v", s.name, err)
				}
			}
			b.take()
		})
	}
}

// TestBusyTree: an item that is borrowed, or that has something borrowed in it, is neither added nor
// removed, and nothing else is borrowed afterwards.
func TestBusyTree(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		inner, outer := made(NewSubmenu(b, "inner", true)), made(NewSubmenu(b, "outer", true))
		first, leaf := newNormal(b, "first"), newNormal(b, "leaf")
		for _, c := range []interface{ Close() }{inner, outer, first, leaf} {
			defer c.Close()
		}
		must(t, inner.AppendItems([]IsMenuItem{leaf, leaf}))
		must(t, outer.AppendItems([]IsMenuItem{first, inner}))
		must(t, m.AppendItems([]IsMenuItem{first, outer, outer}))
		kind := leaf.Kind()
		ref := kind.Platform()
		b.take()
		must(t, ref.WithMut(func(PlatformMenuItem) {
			_, err := m.RemoveAt(1)
			for i, err := range []error{m.Append(outer), m.Prepend(inner), m.Append(leaf), m.Remove(outer), err} {
				if !errors.Is(err, ErrBusy) {
					t.Errorf("%d: %v", i, err)
				}
			}
			b.expect()
			must(t, first.SetText("free"))
			must(t, inner.SetEnabled(false))
			must(t, outer.SetEnabled(false))
			must(t, m.Append(first))
			b.take()
		}))
		ref.Close()
		kind.Close()
		equal(t, "items", ids(m.Items()), "first "+outer.ID().Value+" "+outer.ID().Value+" first")
		must(t, m.Remove(outer))
		must(t, m.Append(outer))
	})
}

// TestConcurrentSetters: a call from a wrong goroutine is refused or done in full. It is no data race.
func TestConcurrentSetters(t *testing.T) {
	b := newFakeBackend(t)
	item := NewCheckMenuItem(b, "", true, false, nil)
	defer item.Close()
	var inside, both, wrong atomic.Int32
	b.during = func(string) {
		if inside.Add(1) > 1 {
			both.Add(1)
		}
		inside.Add(-1)
	}
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 200 {
				if err := item.SetChecked((g+i)%2 == 0); err != nil && !errors.Is(err, ErrBusy) {
					wrong.Add(1)
				}
			}
		})
	}
	wg.Wait()
	equal(t, "calls at the same time", both.Load(), 0)
	equal(t, "other errors", wrong.Load(), 0)
	b.during = nil
}

// TestActivationWhileBorrowed: upstream panics. The state then is what the native item shows.
func TestActivationWhileBorrowed(t *testing.T) {
	resetEvents(t)
	b := newFakeBackend(t)
	item := NewCheckMenuItem(b, "", true, false, nil)
	defer item.Close()
	kind := item.Kind()
	defer kind.Close()
	snapshot := kind.Snapshot().(CheckMenuItemSnapshot)
	defer snapshot.Close()
	b.during = func(string) {
		b.during = nil
		snapshot.Activate.Invoke()
		equal(t, "checked", snapshot.IsChecked(), true)
	}
	must(t, item.SetChecked(true))
	b.expect("item1 checked true")
	equal(t, "checked", item.IsChecked(), true)
	snapshot.Activate.Invoke()
	b.expect("item1 checked false")
	equal(t, "checked", item.IsChecked(), false)
}

// TestSubmenuWhileItIsShown: upstream panics, because its setters borrow the native side too.
func TestSubmenuWhileItIsShown(t *testing.T) {
	b := newFakeBackend(t)
	menu, submenu := made(NewMenu(b)), made(NewSubmenu(b, "s", true))
	setters := settersOf(t, b, submenu)
	for _, with := range []func(func(PlatformContainer)) error{submenu.WithPlatform, submenu.WithPlatformMut} {
		must(t, with(func(PlatformContainer) {
			for _, s := range setters {
				equal(t, s.name, s.call(), ErrBusy)
			}
			equal(t, "Append to another menu", menu.Append(submenu), ErrBusy)
			equal(t, "text", submenu.Text(), "s")
		}))
	}
	must(t, menu.Append(submenu))
	b.take()
	must(t, submenu.WithPlatform(func(PlatformContainer) {
		submenu.Close()
		menu.Close()
		b.expect("menu1 destroy [submenu2]", "menu1 close")
	}))
	b.expect("submenu2 destroy []", "submenu2 close")
}

func TestNativeMenuCannotBeCreated(t *testing.T) {
	b := newFakeBackend(t)
	item := newNormal(b, "a")
	defer item.Close()
	icon := b.icon()
	defer icon.Close()
	b.take()
	b.newErr = errors.New("no menu")
	id, items := NewMenuId("id"), []IsMenuItem{item}
	for name, create := range map[string]func() (any, error){
		"NewMenu":                  func() (any, error) { m, err := NewMenu(b); return m == nil, err },
		"NewMenuWithID":            func() (any, error) { m, err := NewMenuWithID(b, id); return m == nil, err },
		"NewMenuWithItems":         func() (any, error) { m, err := NewMenuWithItems(b, items); return m == nil, err },
		"NewMenuWithIDAndItems":    func() (any, error) { m, err := NewMenuWithIDAndItems(b, id, items); return m == nil, err },
		"NewSubmenu":               func() (any, error) { m, err := NewSubmenu(b, "", true); return m == nil, err },
		"NewSubmenuWithID":         func() (any, error) { m, err := NewSubmenuWithID(b, id, "", true); return m == nil, err },
		"NewSubmenuWithItems":      func() (any, error) { m, err := NewSubmenuWithItems(b, "", true, items); return m == nil, err },
		"NewSubmenuWithIDAndItems": func() (any, error) { m, err := NewSubmenuWithIDAndItems(b, id, "", true, items); return m == nil, err },
		"SubmenuBuilder": func() (any, error) {
			m, err := NewSubmenuBuilder().Icon(icon).Item(item).Build(b)
			return m == nil, err
		},
	} {
		isNil, err := create()
		if isNil != true || err != b.newErr {
			t.Errorf("%s: nil %v, error %v", name, isNil, err)
		}
	}
	b.expect()
}

// withIcon is an *IconMenuItem or a *Submenu.
type withIcon interface {
	IsMenuItem
	SetIcon(*Icon) error
	SetNativeIcon(*NativeIconValue) error
	Close()
}

// attachedIcon is the icon that the next native item of m gets.
func attachedIcon(m IsMenuItem) string {
	kind := m.Kind()
	defer kind.Close()
	args := kind.PlatformAttachArgs()
	defer args.Close()
	return iconString(args.Icon)
}

// TestIconThePlatformRefuses: the item keeps the icon that it has, and can be added to other menus.
func TestIconThePlatformRefuses(t *testing.T) {
	b := newFakeBackend(t)
	add, remove := NativeIconFromKind(NativeIconAdd), NativeIconFromKind(NativeIconRemove)
	refused := errors.New("no icon")
	first, second := b.icon(), b.icon()
	for _, m := range []withIcon{NewIconMenuItem(b, "", true, nil, nil), made(NewSubmenu(b, "", true))} {
		b.iconErr = refused
		equal(t, "error", m.SetIcon(&first), refused)
		equal(t, "error", m.SetNativeIcon(&add), refused)
		equal(t, "icon", attachedIcon(m), "-")
		b.iconErr = nil
		must(t, m.SetIcon(&first))
		b.iconErr = refused
		equal(t, "error", m.SetIcon(&second), refused)
		equal(t, "error", m.SetIcon(nil), refused)
		equal(t, "icon", attachedIcon(m), "icon1")
		b.iconErr = nil
		must(t, m.SetNativeIcon(&add))
		b.iconErr = refused
		equal(t, "error", m.SetNativeIcon(&remove), refused)
		equal(t, "icon", attachedIcon(m), "list-add-symbolic")

		// While an icon is set, no other one can be, and the borrow ends also after an error.
		for _, err := range []error{refused, nil} {
			b.iconErr = err
			b.during = func(string) {
				b.during = nil
				equal(t, "nested SetIcon", m.SetIcon(&first), ErrBusy)
				equal(t, "nested SetNativeIcon", m.SetNativeIcon(nil), ErrBusy)
				equal(t, "icon meanwhile", attachedIcon(m), "icon2")
			}
			equal(t, "error", m.SetIcon(&second), err)
			equal(t, "icon", attachedIcon(m), map[bool]string{true: "icon2", false: "list-add-symbolic"}[err == nil])
		}
		m.Close()
		equal(t, "error of a closed item", m.SetIcon(&first), ErrClosed)
		equal(t, "error of a closed item", m.SetNativeIcon(&add), ErrClosed)
	}
	b.iconErr = refused
	if submenu, err := NewSubmenuBuilder().Icon(first).Build(b); submenu != nil || err != refused {
		t.Errorf("Build = %v, %v", submenu, err)
	}
	b.take()
	first.Close()
	second.Close()
	b.expect("icon1 close", "icon2 close") // nobody else has them any more
}

func TestRemoveAtOnClosed(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		if removed, err := m.RemoveAt(0); removed != nil || err != nil {
			t.Errorf("without items: %v, %v", removed, err)
		}
		m.Close()
		if removed, err := m.RemoveAt(0); removed != nil || err != ErrClosed {
			t.Errorf("closed: %v, %v", removed, err)
		}
	})
}

// TestIconSizeDoesNotWrap: upstream accepts the first size in a release build, with no pixels at all.
func TestIconSizeDoesNotWrap(t *testing.T) {
	for _, c := range []struct {
		bytes         int
		width, height uint32
		expected      uint64
	}{
		{0, 65536, 65536, 1 << 32},
		{4 * 65536, 65536, 65537, 65536 * 65537},
		{4, 1<<32 - 1, 1<<32 - 1, (1<<32 - 1) * (1<<32 - 1)},
	} {
		_, err := NewRgbaIconFromRGBA(make([]byte, c.bytes), c.width, c.height)
		want := BadIconDimensionsVsPixelCount{Width: c.width, Height: c.height, WidthXHeight: c.expected, PixelCount: uint64(c.bytes / 4)}
		if err != want {
			t.Errorf("%dx%d: %v, want %v", c.width, c.height, err, want)
		}
	}
	if _, err := NewRgbaIconFromRGBA(nil, 0, 5); err != nil {
		t.Errorf("0x5: %v", err) // Windows refuses it later, with an error of its own
	}
}

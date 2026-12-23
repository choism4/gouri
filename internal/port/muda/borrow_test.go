// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"errors"
	"testing"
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
			if _, ok := m.RemoveAt(0); ok {
				t.Error("RemoveAt removed something")
			}
			b.expect()
			equal(t, "items", ids(m.Items()), "a")
		}
		must(t, m.WithPlatform(func(p PlatformContainer) {
			refused()
			must(t, m.WithPlatform(func(again PlatformContainer) { equal(t, "native menu", again, p) }))
			refused() // the inner borrow has not ended the outer one
			a.SetText("new")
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

// TestSubmenuWhileItIsShown: upstream panics, because its setters borrow the native side too. Those with an
// error return it, and the others work.
func TestSubmenuWhileItIsShown(t *testing.T) {
	b := newFakeBackend(t)
	menu, submenu := made(NewMenu(b)), made(NewSubmenu(b, "s", true))
	must(t, submenu.WithPlatform(func(PlatformContainer) {
		submenu.SetText("t")
		submenu.SetEnabled(false)
		submenu.SetStyledText([]StyledTextPart{{Text: "t"}})
		b.take()
		icon, add := b.icon(), NativeIconFromKind(NativeIconAdd)
		equal(t, "SetIcon", submenu.SetIcon(&icon), ErrBusy)
		equal(t, "SetNativeIcon", submenu.SetNativeIcon(&add), ErrBusy)
		icon.Close()
		b.expect("icon3 close")
		equal(t, "icon", attachedIcon(submenu), "-")
		equal(t, "text", submenu.Text(), "t")
		must(t, menu.Append(submenu)) // changes menu, not submenu
		must(t, menu.Remove(submenu))
		submenu.Close()
		b.take()
	}))
	b.expect("submenu2 destroy []", "submenu2 close")
	menu.Close()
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

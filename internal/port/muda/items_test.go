// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

type ktCharacter = kt.KeyCharacter

// menuLike is what Menu and Submenu have in common.
type menuLike interface {
	ContextMenu
	Append(IsMenuItem) error
	AppendItems([]IsMenuItem) error
	Prepend(IsMenuItem) error
	PrependItems([]IsMenuItem) error
	Insert(IsMenuItem, int) error
	InsertItems([]IsMenuItem, int) error
	Remove(IsMenuItem) error
	RemoveAt(int) (MenuItemKind, bool)
}

func forMenus(t *testing.T, test func(t *testing.T, b *fakeBackend, m menuLike)) {
	t.Run("Menu", func(t *testing.T) {
		b := newFakeBackend(t)
		m := made(NewMenu(b))
		test(t, b, m)
		m.Close()
	})
	t.Run("Submenu", func(t *testing.T) {
		b := newFakeBackend(t)
		m := made(NewSubmenu(b, "", true))
		test(t, b, m)
		m.Close()
	})
}

func TestInsertionOrder(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		var items []IsMenuItem
		for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			items = append(items, newNormal(b, id))
		}
		b.take()
		err := errors.Join(
			m.AppendItems(items[:2]),     // a b
			m.PrependItems(items[2:4]),   // c d a b
			m.InsertItems(items[4:6], 1), // c e f d a b
			m.Insert(items[6], 6),        // c e f d a b g
			m.Prepend(items[0]),          // a c e f d a b g
			m.Append(items[1]),           // … b
		)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "items", ids(m.Items()), "a c e f d a b g b")
		name := "menu1"
		if _, ok := m.AsSubmenu(); ok {
			name = "submenu1"
		}
		b.expect(name+" attach item2 end", name+" attach item3 end",
			name+" attach item4 0", name+" attach item5 1",
			name+" attach item6 1", name+" attach item7 2",
			name+" attach item8 6", name+" attach item2 0", name+" attach item3 end")

		changed()
		if err := m.Remove(items[0]); err != nil {
			t.Fatal(err)
		}
		b.expect(name+" remove 5 item2", name+" remove 0 item2")
		equal(t, "change event of Remove", changed(), true)
		if err := m.Remove(items[0]); !errors.Is(err, ErrNotAChildOfThisMenu) {
			t.Errorf("Remove = %v", err)
		}
		equal(t, "change event of a failed Remove", changed(), false)
		for _, position := range []int{-1, 7} {
			if _, ok := m.RemoveAt(position); ok {
				t.Errorf("RemoveAt(%d) removed something", position)
			}
			// As upstream, which borrows the state mutably before it looks.
			equal(t, "change event", changed(), true)
		}
		removed, ok := m.RemoveAt(6)
		equal(t, "removed", removed.ID().Value+fmt.Sprint(ok), "btrue")
		removed.Close()
		equal(t, "items", ids(m.Items()), "c e f d b g")
		for _, item := range items {
			item.(*MenuItem).Close()
		}
	})
}

func TestInvalidPosition(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		item := newNormal(b, "a")
		defer item.Close()
		b.take()
		changed()
		for _, err := range []error{m.Insert(item, 1), m.Insert(item, -1), m.InsertItems([]IsMenuItem{item}, 99)} {
			if !errors.Is(err, ErrInvalidPosition) {
				t.Errorf("err = %v", err)
			}
		}
		b.expect()
		equal(t, "change event", changed(), false)
		equal(t, "items", ids(m.Items()), "")
	})
}

func TestAttachError(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		item := newNormal(b, "a")
		b.attachErr = errors.New("attach")
		if err := m.AppendItems([]IsMenuItem{item, item}); err != b.attachErr {
			t.Errorf("err = %v", err)
		}
		equal(t, "items", ids(m.Items()), "")
		b.take()
		item.Close() // the menu kept nothing
		b.expect("item2 close")
	})
	b := newFakeBackend(t)
	b.attachErr = errors.New("attach")
	item := newNormal(b, "a")
	defer item.Close()
	if menu, err := NewMenuWithItems(b, []IsMenuItem{item}); menu != nil || err != b.attachErr {
		t.Errorf("NewMenuWithItems = %v, %v", menu, err)
	}
	if menu, err := NewSubmenuWithIDAndItems(b, NewMenuId("s"), "", true, []IsMenuItem{item}); menu != nil || err != b.attachErr {
		t.Errorf("NewSubmenuWithIDAndItems = %v, %v", menu, err)
	}
}

// Upstream panics here, because the native menu is borrowed.
func TestChangeFromInsideAttach(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		item := newNormal(b, "a")
		defer item.Close()
		calls := 0
		b.during = func(string) {
			calls++
			if err := m.Append(item); !errors.Is(err, ErrBusy) {
				t.Errorf("Append = %v", err)
			}
			// The item is not in the list yet, or not any more.
			if err := m.Remove(item); !errors.Is(err, ErrNotAChildOfThisMenu) {
				t.Errorf("Remove = %v", err)
			}
			if _, ok := m.RemoveAt(0); ok {
				t.Error("RemoveAt removed something")
			}
		}
		if err := m.Append(item); err != nil {
			t.Error(err)
		}
		if err := m.Remove(item); err != nil {
			t.Error(err)
		}
		b.during = nil
		equal(t, "native calls", calls, 2)
	})
}

func TestCycles(t *testing.T) {
	b := newFakeBackend(t)
	outer, middle, inner := made(NewSubmenu(b, "o", true)), made(NewSubmenu(b, "m", true)), made(NewSubmenu(b, "i", true))
	defer outer.Close()
	defer middle.Close()
	defer inner.Close()
	if err := errors.Join(outer.Append(middle), middle.Append(inner)); err != nil {
		t.Fatal(err)
	}
	b.take()
	for _, m := range []*Submenu{outer, middle, inner} {
		// The cycle is found first, also where the position is wrong.
		if err := inner.Insert(m, 7); !errors.Is(err, ErrWouldCreateCycle) {
			t.Errorf("err = %v", err)
		}
	}
	b.expect()
	if err := outer.Append(inner); err != nil {
		t.Error(err)
	}
}

// nested runs steps, each from inside the native call that the one before it makes.
func (b *fakeBackend) nested(steps ...func()) {
	b.during = func(string) {
		if len(steps) > 0 {
			step := steps[0]
			steps = steps[1:]
			step()
		}
	}
	first := steps[0]
	steps = steps[1:]
	first()
	b.during = nil
	equal(b.t.(*testing.T), "steps left", len(steps), 0)
}

// A backend may change the tree from inside Attach. The edge being made is in no list of children yet,
// but it counts. The last owners go at the end of each test, so a cycle also leaves native items open.
func TestCyclesFromInsideAttach(t *testing.T) {
	run := func(name string, test func(t *testing.T, b *fakeBackend, s1, s2, s3 *Submenu)) {
		t.Run(name, func(t *testing.T) {
			b := newFakeBackend(t)
			s1, s2, s3 := made(NewSubmenu(b, "", true)), made(NewSubmenu(b, "", true)), made(NewSubmenu(b, "", true))
			test(t, b, s1, s2, s3)
			b.take()
			s1.Close()
			s2.Close()
			s3.Close()
			equal(t, "native items left", len(b.open), 0)
		})
	}
	want := func(t *testing.T, what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s = %v, want %v", what, err, want)
		}
	}

	run("two", func(t *testing.T, b *fakeBackend, s1, s2, _ *Submenu) {
		b.nested(
			func() { want(t, "1 to 2", s1.Append(s2), nil) },
			func() {
				want(t, "2 to 1", s2.Append(s1), ErrWouldCreateCycle)
				want(t, "2 to 1 at a wrong position", s2.Insert(s1, 7), ErrWouldCreateCycle)
				// The refused change of the busy parent does not end the first one.
				want(t, "1 to 2 again", s1.Append(s2), ErrBusy)
				want(t, "2 to 1 after that", s2.Append(s1), ErrWouldCreateCycle)
			})
		b.expect("submenu1 attach submenu2 end")
		want(t, "2 to 1 afterwards", s2.Append(s1), ErrWouldCreateCycle)
		b.expect()
	})
	run("three", func(t *testing.T, b *fakeBackend, s1, s2, s3 *Submenu) {
		b.nested(
			func() { want(t, "1 to 2", s1.Append(s2), nil) },
			func() { want(t, "2 to 3", s2.Append(s3), nil) },
			func() {
				want(t, "3 to 1", s3.Append(s1), ErrWouldCreateCycle)
				want(t, "3 to 2", s3.Append(s2), ErrWouldCreateCycle)
			})
		b.expect("submenu1 attach submenu2 end", "submenu2 attach submenu3 end")
	})
	run("three, the last edge made before", func(t *testing.T, b *fakeBackend, s1, s2, s3 *Submenu) {
		want(t, "2 to 3", s2.Append(s3), nil)
		b.nested(
			func() { want(t, "1 to 2", s1.Append(s2), nil) },
			func() { want(t, "3 to 1", s3.Append(s1), ErrWouldCreateCycle) })
		b.expect("submenu2 attach submenu3 end", "submenu1 attach submenu2 end")
	})
	run("three, the first edge made before", func(t *testing.T, b *fakeBackend, s1, s2, s3 *Submenu) {
		want(t, "1 to 2", s1.Append(s2), nil)
		b.nested(
			func() { want(t, "2 to 3", s2.Append(s3), nil) },
			func() { want(t, "3 to 1", s3.Append(s1), ErrWouldCreateCycle) })
		b.expect("submenu1 attach submenu2 end", "submenu2 attach submenu3 end")
	})
	run("no cycle", func(t *testing.T, b *fakeBackend, s1, s2, s3 *Submenu) {
		leaf, menu := newNormal(b, "leaf"), made(NewMenu(b))
		defer leaf.Close()
		defer menu.Close()
		b.nested(
			func() { want(t, "1 to 2", s1.Append(s2), nil) },
			func() {
				want(t, "leaf to the child", s2.Append(leaf), nil)
				want(t, "leaf to an unrelated submenu", s3.Append(leaf), nil)
				want(t, "the busy parent to an unrelated submenu", s3.Append(s1), nil)
				want(t, "the busy parent to a menu", menu.Append(s1), nil)
				want(t, "the child to a menu", menu.Append(s2), nil)
			})
		b.expect("submenu1 attach submenu2 end", "submenu2 attach item4 end", "submenu3 attach item4 end",
			"submenu3 attach submenu1 end", "menu5 attach submenu1 end", "menu5 attach submenu2 end")
		equal(t, "children", strings.Join([]string{ids(s1.Items()), ids(s2.Items()), ids(s3.Items())}, ", "), s2.ID().Value+", leaf, leaf "+s1.ID().Value)
	})
	run("failed attach", func(t *testing.T, b *fakeBackend, s1, s2, _ *Submenu) {
		b.attachErr = errors.New("no")
		b.nested(
			func() { want(t, "1 to 2", s1.Append(s2), b.attachErr) },
			func() { want(t, "2 to 1", s2.Append(s1), ErrWouldCreateCycle) })
		b.attachErr = nil
		want(t, "2 to 1 afterwards", s2.Append(s1), nil)
	})
}

// What is noted for the time of an attach is gone after it. A child left behind would double the search
// for cycles at every level.
func TestAttachLeavesNoBorrow(t *testing.T) {
	forMenus(t, func(t *testing.T, b *fakeBackend, m menuLike) {
		borrow := func() (out platformBorrow) {
			look := func(c children) { out = *c.borrow }
			switch m := m.(type) {
			case *Menu:
				m.withChildren(look)
			case *Submenu:
				m.withChildren(look)
			}
			return out
		}
		child := made(NewSubmenu(b, "", true))
		defer child.Close()
		for _, want := range []error{errors.New("no"), nil} {
			b.attachErr = want
			b.during = func(string) {
				if now := borrow(); !now.mut || now.pending == nil {
					t.Errorf("during an attach: %+v", now)
				}
			}
			equal(t, "Append", m.Append(child), want)
			b.during = nil
			if after := borrow(); after.mut || after.pending != nil {
				t.Errorf("after an attach that returned %v: %+v", want, after)
			}
		}
	})
}

func TestMenuIdentifiersAndCasts(t *testing.T) {
	b := newFakeBackend(t)
	menu, submenu := made(NewMenuWithID(b, NewMenuId("m"))), made(NewSubmenuWithID(b, NewMenuId("s"), "", true))
	defer menu.Close()
	equal(t, "menu id", menu.ID().Value, "m")
	if got, err := ContextMenuAsMenuUnchecked(menu); got != menu || err != nil {
		t.Errorf("AsMenuUnchecked = %v, %v", got, err)
	}
	if _, err := ContextMenuAsMenuUnchecked(submenu); err == nil || err.Error() != "Not a Menu" {
		t.Errorf("err = %v", err)
	}
	// As upstream: as_submenu_unchecked looks for a menu.
	if got, err := ContextMenuAsSubmenuUnchecked(menu); got != menu || err != nil {
		t.Errorf("AsSubmenuUnchecked = %v, %v", got, err)
	}
	if _, err := ContextMenuAsSubmenuUnchecked(submenu); err == nil || err.Error() != "Not a Submenu" {
		t.Errorf("err = %v", err)
	}

	id := NewMenuId("id")
	items := []IsMenuItem{
		NewMenuItemWithID(b, id, "", true, nil),
		NewCheckMenuItemWithID(b, id, "", true, true, nil),
		NewIconMenuItemWithID(b, id, "", true, nil, nil),
		made(NewSubmenuWithID(b, id, "", true)),
		NewSeparator(b, TargetOSMacOS, 0),
		submenu,
	}
	for i, item := range items {
		kind := item.Kind()
		casts := []func(MenuItemKind) (string, error){
			func(k MenuItemKind) (string, error) { v, err := AsMenuItemUnchecked(k); return v.ID().Value, err },
			func(k MenuItemKind) (string, error) { v, err := AsCheckMenuItemUnchecked(k); return v.ID().Value, err },
			func(k MenuItemKind) (string, error) { v, err := AsIconMenuItemUnchecked(k); return v.ID().Value, err },
			func(k MenuItemKind) (string, error) { v, err := AsSubmenuUnchecked(k); return v.ID().Value, err },
			func(k MenuItemKind) (string, error) {
				v, err := AsPredefinedMenuItemUnchecked(k)
				return v.ID().Value, err
			},
		}
		wrong := []string{"Not a MenuItem", "Not a CheckMenuItem", "Not an IconMenuItem", "Not a Submenu", "Not a PredefinedMenuItem"}
		for j, cast := range casts {
			got, err := cast(kind)
			if j == min(i, 5) || i == 5 && j == 3 {
				if err != nil || got != kind.ID().Value {
					t.Errorf("cast %d of item %d = %q, %v", j, i, got, err)
				}
			} else if err == nil || err.Error() != wrong[j] {
				t.Errorf("cast %d of item %d: err = %v", j, i, err)
			}
		}
		if i < 4 {
			equal(t, "id", kind.ID(), id)
		}
		equal(t, "IntoID of the kind", kind.IntoID(), item.ID())
		before := item.ID()
		equal(t, "IntoID", item.IntoID(), before)
	}
}

func acc(mods kt.Modifiers, code kt.Code) *Accelerator { return ptr(NewAccelerator(mods, code)) }

// textItem is what the three ordinary item types have in common.
type textItem interface {
	IsMenuItem
	Text() string
	SetText(string)
	SetStyledText([]StyledTextPart)
	IsEnabled() bool
	SetEnabled(bool)
	SetAccelerator(*Accelerator) error
	SetKeyAccelerator(*KeyAccelerator) error
	Close()
}

func TestSetters(t *testing.T) {
	ctrlA := acc(kt.ModifiersControl, kt.CodeKeyA)
	for name, create := range map[string]func(b *fakeBackend) textItem{
		"MenuItem":      func(b *fakeBackend) textItem { return NewMenuItem(b, "t", true, ctrlA) },
		"CheckMenuItem": func(b *fakeBackend) textItem { return NewCheckMenuItem(b, "t", true, false, ctrlA) },
		"IconMenuItem":  func(b *fakeBackend) textItem { return NewIconMenuItemWithNativeIcon(b, "t", true, nil, ctrlA) },
	} {
		t.Run(name, func(t *testing.T) {
			b := newFakeBackend(t)
			item := create(b)
			defer item.Close()
			args := func() PlatformAttachArgs {
				kind := item.Kind()
				defer kind.Close()
				return kind.PlatformAttachArgs()
			}
			equal(t, "attach accelerator", accString(args().Accelerator), "8+KeyA")
			item.SetText("&New")
			b.expect(`item1 text "&New" 8+KeyA`)
			equal(t, "text", item.Text(), "&New")
			parts := []StyledTextPart{{Text: "A"}, {Text: " (b)", Style: TextStyleSecondary}}
			item.SetStyledText(parts)
			parts[0].Text = "changed"
			b.expect(`item1 styled "A (b)" [{A 0} { (b) 1}] 8+KeyA`)
			equal(t, "text", item.Text(), "A (b)")
			equalSlices(t, "styled text", args().StyledText, []StyledTextPart{{Text: "A"}, {Text: " (b)", Style: TextStyleSecondary}})
			item.SetStyledText(nil)
			if got := args().StyledText; got == nil || len(got) != 0 {
				t.Errorf("empty styled text = %#v", got)
			}
			item.SetText("t")
			if got := args().StyledText; got != nil {
				t.Errorf("no styled text = %#v", got)
			}
			b.take()

			item.SetEnabled(false)
			b.expect("item1 enabled false")
			equal(t, "enabled", item.IsEnabled(), false)
			equal(t, "attach enabled", args().Enabled, false)
			item.SetEnabled(true)
			b.expect("item1 enabled true")
			equal(t, "enabled", item.IsEnabled(), true)
			equal(t, "attach enabled", args().Enabled, true)

			b.accelErr = errors.New("accelerator")
			if err := item.SetKeyAccelerator(ptr(NewKeyAccelerator(kt.ModifiersShift, kt.KeyCharacter{Value: "+"}))); err != b.accelErr {
				t.Errorf("err = %v", err)
			}
			b.expect(`item1 accelerator "t" 512+logical +`)
			equal(t, "refused accelerator", accString(args().Accelerator), "512+logical +")
			b.accelErr = nil
			if err := item.SetAccelerator(nil); err != nil {
				t.Error(err)
			}
			b.expect(`item1 accelerator "t" -`)
			equal(t, "removed accelerator", accString(args().Accelerator), "-")

			fake := native(item)
			fake.text, fake.enabled = ptr("native"), ptr(false)
			equal(t, "native text", item.Text(), "native")
			equal(t, "native enabled", item.IsEnabled(), false)
		})
	}
}

func TestCheckedAndIcons(t *testing.T) {
	b := newFakeBackend(t)
	check := NewCheckMenuItem(b, "", true, false, nil)
	defer check.Close()
	equal(t, "checked", check.IsChecked(), false)
	check.SetChecked(true)
	b.expect("item1 checked true")
	equal(t, "checked", check.IsChecked(), true)
	native(check).checked = ptr(false)
	equal(t, "native checked", check.IsChecked(), false)

	add, home := NativeIconFromKind(NativeIconAdd), NativeIconFromKind(NativeIconHome)
	icon := b.icon()
	defer icon.Close()
	item := NewIconMenuItemWithIDAndNativeIcon(b, NewMenuId("i"), "", true, &add, nil)
	defer item.Close()
	submenu := made(NewSubmenu(b, "", true))
	defer submenu.Close()
	for _, m := range []interface {
		IsMenuItem
		SetIcon(*Icon) error
		SetNativeIcon(*NativeIconValue) error
	}{item, submenu} {
		attached := func() string {
			kind := m.Kind()
			defer kind.Close()
			args := kind.PlatformAttachArgs()
			defer args.Close()
			return iconString(args.Icon)
		}
		first := "-"
		if m == IsMenuItem(item) {
			first = "list-add-symbolic"
		}
		equal(t, "attach icon", attached(), first)
		name := native(m).name
		must(t, m.SetIcon(&icon))
		equal(t, "attach icon", attached(), "icon2")
		must(t, m.SetNativeIcon(&home))
		equal(t, "attach icon", attached(), "user-home-symbolic")
		must(t, m.SetNativeIcon(nil))
		equal(t, "attach icon", attached(), "-")
		b.expect(name+" icon icon2", name+" icon user-home-symbolic", name+" icon -")
	}
	// A submenu has no accelerator to hand on.
	submenu.SetText("a")
	submenu.SetStyledText([]StyledTextPart{{Text: "b"}})
	submenu.SetEnabled(false)
	b.expect(`submenu4 text "a" -`, `submenu4 styled "b" [{b 0}] -`, "submenu4 enabled false")
	equal(t, "text", submenu.Text(), "b")
	equal(t, "enabled", submenu.IsEnabled(), false)
	native(submenu).text, native(submenu).enabled = ptr("native"), ptr(true)
	equal(t, "native text", submenu.Text()+fmt.Sprint(submenu.IsEnabled()), "nativetrue")
}

func TestBuilders(t *testing.T) {
	b := newFakeBackend(t)
	native := NativeIconFromKind(NativeIconAdd)
	id := NewMenuId("id")
	parts := []StyledTextPart{{Text: "S"}}
	logical := ptr(NewKeyAccelerator(kt.ModifiersAlt, kt.KeyCharacter{Value: "x"}))
	describe := func(item IsMenuItem) string {
		kind := item.Kind()
		defer kind.Close()
		args := kind.PlatformAttachArgs()
		defer args.Close()
		return fmt.Sprintf("%q %t %t %s %s %v", args.Text, args.Enabled, args.Checked,
			accString(args.Accelerator), iconString(args.Icon), args.StyledText)
	}
	submenu := func(b2 *SubmenuBuilder) *Submenu {
		out, err := b2.Build(b)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	child := newNormal(b, "child")
	defer child.Close()
	parsed := func(builder *MenuItemBuilder, err error) *MenuItemBuilder {
		if err != nil {
			t.Fatal(err)
		}
		return builder
	}
	for _, test := range []struct {
		item interface {
			IsMenuItem
			Close()
		}
		want string
	}{
		{NewMenuItemBuilder().Build(b), `"" true false - - []`},
		{NewCheckMenuItemBuilder().Build(b), `"" true false - - []`},
		{NewIconMenuItemBuilder().Build(b), `"" true false - - []`},
		{submenu(NewSubmenuBuilder()), `"" true false - - []`},
		{NewMenuItemBuilder().ID(id).Text("a").Enabled(false).KeyAccelerator(logical).Accelerator(acc(0, kt.CodeF1)).Build(b), `"a" false false 0+F1 - []`},
		{NewMenuItemBuilder().ID(id).Accelerator(acc(0, kt.CodeF1)).KeyAccelerator(logical).Build(b), `"" true false 1+logical x - []`},
		{NewMenuItemBuilder().ID(id).KeyAccelerator(logical).KeyAccelerator(nil).Build(b), `"" true false - - []`},
		{parsed(NewMenuItemBuilder().ID(id).AcceleratorString(TargetOSLinux, "CmdOrCtrl+A")).Build(b), `"" true false 8+KeyA - []`},
		{parsed(NewMenuItemBuilder().ID(id).KeyAcceleratorString(TargetOSLinux, "CmdOrCtrl+a")).Build(b), `"" true false 8+logical a - []`},
		{NewCheckMenuItemBuilder().ID(id).Checked(true).Text("no").StyledText(parts).Build(b), `"S" true true - - [{S 0}]`},
		{NewIconMenuItemBuilder().ID(id).NativeIcon(&native).Accelerator(acc(0, kt.CodeF1)).StyledText(parts).Build(b), `"S" true false 0+F1 list-add-symbolic [{S 0}]`},
		{submenu(NewSubmenuBuilder().ID(id).Text("a").Enabled(false).NativeIcon(native).Items([]IsMenuItem{child, child})), `"a" false false - list-add-symbolic []`},
	} {
		equal(t, "built", describe(test.item), test.want)
		if test.item.ID() != id && describe(test.item) != `"" true false - - []` {
			t.Errorf("id = %v", test.item.ID())
		}
		test.item.Close()
	}

	// Every setter of every builder, and Clone.
	all := `"S" false false 1+logical x - [{S 0}]`
	for _, item := range []interface {
		IsMenuItem
		Close()
	}{
		NewMenuItemBuilder().ID(id).Text("a").Enabled(false).KeyAccelerator(logical).StyledText(parts).Clone().Build(b),
		NewCheckMenuItemBuilder().ID(id).Text("a").Enabled(false).Accelerator(acc(0, kt.CodeF1)).KeyAccelerator(logical).StyledText(parts).Clone().Build(b),
		NewIconMenuItemBuilder().ID(id).Text("a").Enabled(false).KeyAccelerator(logical).StyledText(parts).Clone().Build(b),
	} {
		equal(t, "built", describe(item), all)
		equal(t, "id", item.ID(), id)
		item.Close()
	}
	sub := submenu(NewSubmenuBuilder().ID(id).Text("a").StyledText(parts))
	equal(t, "built", describe(sub), `"S" true false - - [{S 0}]`)
	equal(t, "id", sub.ID(), id)
	sub.Close()
	for _, bad := range []func() error{
		func() error { _, err := NewMenuItemBuilder().AcceleratorString(TargetOSLinux, "?"); return err },
		func() error { _, err := NewMenuItemBuilder().KeyAcceleratorString(TargetOSLinux, ""); return err },
		func() error { _, err := NewCheckMenuItemBuilder().AcceleratorString(TargetOSLinux, "?"); return err },
		func() error { _, err := NewCheckMenuItemBuilder().KeyAcceleratorString(TargetOSLinux, ""); return err },
	} {
		if err := bad(); err == nil {
			t.Error("a bad accelerator was accepted")
		}
	}

	// Some(empty) is not None, and a builder is as new after Build.
	builder := NewMenuItemBuilder().Text("a").Enabled(false).StyledText(nil)
	item := builder.Build(b)
	kind := item.Kind()
	if args := kind.PlatformAttachArgs(); args.StyledText == nil || args.Text != "" {
		t.Errorf("args = %+v", args)
	}
	kind.Close()
	item.Close()
	item = builder.Build(b)
	equal(t, "second build", describe(item), `"" true false - - []`)
	item.Close()

	// A refused accelerator does not stop the build.
	b.accelErr = errors.New("no")
	item = NewMenuItemBuilder().Accelerator(acc(0, kt.CodeF1)).Build(b)
	equal(t, "refused", describe(item), `"" true false 0+F1 - []`)
	item.Close()
	equal(t, "Debug", NewSubmenuBuilder().Text("a\u200b\"").String(), `SubmenuBuilder { text: "a\u{200b}\"", enabled: true }`)
}

// predefinedRows is written from src/items/predefined.rs. Labels are for macOS, Windows and Linux,
// where "" means the same as macOS. on has w for Windows, 3 and 4 for the GTK versions; macOS has all.
// The accelerators are for macOS and for the others.
var predefinedRows = []struct {
	name, mac, windows, linux string
	on                        string
	accMac, accElse           string
}{
	{"separator", "", "", "", "w34-", "-", "-"},
	{"section_header", "", "", "", "", "-", "-"},
	{"copy", "&Copy", "", "", "w3", "Cmd+C", "Ctrl+C"},
	{"cut", "Cu&t", "", "", "w3", "Cmd+X", "Ctrl+X"},
	{"paste", "&Paste", "", "", "w3", "Cmd+V", "Ctrl+V"},
	{"paste_and_match_style", "Paste and Match Style", "", "", "", "Cmd+Alt+Shift+V", "-"},
	{"delete", "&Delete", "", "", "", "-", "-"},
	{"select_all", "Select &All", "", "", "w3", "Cmd+A", "Ctrl+A"},
	{"undo", "Undo", "", "", "w", "Cmd+Z", "Ctrl+Z"},
	{"redo", "Redo", "", "", "w", "Cmd+Shift+Z", "Ctrl+Y"},
	{"minimize", "&Minimize", "", "", "w4", "Cmd+M", "Ctrl+M"},
	{"maximize", "Zoom", "Ma&ximize", "Ma&ximize", "w4", "-", "-"},
	{"actual_size", "Actual Size", "", "", "", "Cmd+0", "-"},
	{"zoom_in", "Zoom In", "", "", "", "Cmd+Shift+=", "-"},
	{"zoom_out", "Zoom Out", "", "", "", "Cmd+-", "-"},
	{"fullscreen", "Toggle Full Screen", "", "", "4", "Cmd+Ctrl+F", "-"},
	{"hide", "Hide My && App", "&Hide", "&Hide", "w4", "Cmd+H", "Ctrl+H"},
	{"hide_others", "Hide Others", "", "", "", "Cmd+Alt+H", "Ctrl+Alt+H"},
	{"show_all", "Show All", "", "", "", "-", "-"},
	{"close_window", "C&lose Window", "Close", "C&lose Window", "w4", "Cmd+W", "Alt+F4"},
	{"quit", "Quit My && App", "&Exit", "&Quit", "w4", "Cmd+Q", "-"},
	{"about", "About My && App", "&About", "&About", "w34", "-", "-"},
	{"services", "Services", "", "", "", "-", "-"},
	{"bring_all_to_front", "Bring All to Front", "", "", "", "-", "-"},
	{"start_speaking", "Start Speaking", "", "", "", "-", "-"},
	{"stop_speaking", "Stop Speaking", "", "", "", "-", "-"},
	{"start_dictation", "Start Dictation…", "", "", "", "-", "-"},
	{"emoji_and_symbols", "Emoji & Symbols", "", "", "", "Cmd+Ctrl+Space", "-"},
}

func predefinedConstructors() []func(PlatformBackend, TargetOS, int, *string) *PredefinedMenuItem {
	return []func(PlatformBackend, TargetOS, int, *string) *PredefinedMenuItem{
		func(b PlatformBackend, os TargetOS, gtk int, _ *string) *PredefinedMenuItem {
			return NewSeparator(b, os, gtk)
		},
		func(b PlatformBackend, os TargetOS, gtk int, _ *string) *PredefinedMenuItem {
			return NewSectionHeader(b, os, gtk, "")
		},
		NewCopy, NewCut, NewPaste, NewPasteAndMatchStyle, NewDelete, NewSelectAll, NewUndo, NewRedo,
		NewMinimize, NewMaximize, NewActualSize, NewZoomIn, NewZoomOut, NewFullscreen, NewHide,
		NewHideOthers, NewShowAll, NewCloseWindow, NewQuit,
		func(b PlatformBackend, os TargetOS, gtk int, text *string) *PredefinedMenuItem {
			return NewAbout(b, os, gtk, text, nil)
		},
		NewServices, NewBringAllToFront, NewStartSpeaking, NewStopSpeaking, NewStartDictation,
		NewEmojiAndSymbols,
	}
}

func TestPredefinedOnEverySystem(t *testing.T) {
	constructors := predefinedConstructors()
	equal(t, "constructors", len(constructors), len(predefinedRows))
	for i, row := range predefinedRows {
		for _, system := range []struct {
			key   string
			os    TargetOS
			gtk   int
			label string
			acc   string
		}{
			{"m", TargetOSMacOS, 0, row.mac, row.accMac},
			{"w", TargetOSWindows, 0, row.windows, row.accElse},
			{"3", TargetOSLinux, 3, row.linux, row.accElse},
			{"4", TargetOSLinux, 4, row.linux, row.accElse},
			{"-", TargetOSLinux, 0, row.linux, row.accElse},
		} {
			b := newFakeBackend(t)
			b.appName = " My & App "
			label := system.label
			if label == "" {
				label = row.mac
			}
			what := row.name + " on " + system.key
			item := constructors[i](b, system.os, system.gtk, nil)
			equal(t, "kind of "+what, item.ItemType().Kind, PredefinedKind(i))
			kind := item.Kind()
			args := kind.PlatformAttachArgs()
			equal(t, "label of "+what, args.Text, label)
			enabled := system.key == "m" && row.name != "section_header" || slices.Contains([]byte(row.on), system.key[0])
			equal(t, "enabled of "+what, args.Enabled, enabled)
			want := "-"
			if system.acc != "-" {
				a, err := ParseAcceleratorFor(system.acc, system.os)
				if err != nil {
					t.Fatal(err)
				}
				want = accString(&MenuAccelerator{Physical: &a})
			}
			equal(t, "accelerator of "+what, accString(args.Accelerator), want)
			item.SetText("x")
			b.expect(fmt.Sprintf("item1 text %q %s", "x", want))
			equal(t, "text", item.Text(), "x")
			kind.Close()
			item.Close()
		}
	}
	b := newFakeBackend(t)
	item := NewZoom(b, TargetOSMacOS, 0, ptr("own label"))
	equal(t, "zoom", item.ItemType().Kind, PredefinedMaximize)
	equal(t, "label", item.Text(), "own label")
	item.Close()
	equal(t, "no name", PredefinedMenuItemType{Kind: PredefinedQuit}.DefaultText(TargetOSMacOS, ptr("  ")), "Quit")
	equal(t, "unsupported header", PredefinedMenuItemType{Kind: PredefinedSectionHeader}.IsSupported(TargetOSMacOS, 0), true)
}

func TestAboutMetadata(t *testing.T) {
	if _, ok := (AboutMetadata{ShortVersion: ptr("b")}).FullVersion(); ok {
		t.Error("full version without a version")
	}
	version, _ := AboutMetadata{Version: ptr("1")}.FullVersion()
	equal(t, "full version", version, "1")
	version, _ = AboutMetadata{Version: ptr("1"), ShortVersion: ptr("u")}.FullVersion()
	equal(t, "full version", version, "1 (u)")

	authors, name := []string{"A"}, "n"
	builder := NewAboutMetadataBuilder().Name(&name).Version(ptr("v")).ShortVersion(ptr("s")).Authors(authors).
		Comments(ptr("c")).Copyright(ptr("r")).License(ptr("l")).Website(ptr("w")).WebsiteLabel(ptr("wl")).Credits(ptr("d"))
	authors[0], name = "B", "m"
	meta := builder.Clone().Build().Clone()
	got := []string{*meta.Name, *meta.Version, *meta.ShortVersion, meta.Authors[0], *meta.Comments, *meta.Copyright,
		*meta.License, *meta.Website, *meta.WebsiteLabel, *meta.Credits}
	equalSlices(t, "metadata", got, []string{"n", "v", "s", "A", "c", "r", "l", "w", "wl", "d"})
	if a := builder.Authors([]string{}).Clone().Build().Clone().Authors; a == nil {
		t.Error("empty authors became none")
	}
	if a := builder.Authors(nil).Build().Authors; a != nil {
		t.Error("no authors became empty")
	}
}

func TestEventHandler(t *testing.T) {
	resetEvents(t)
	var got []string
	SetMenuEventHandler(func(e MenuEvent) {
		if e.ID().Value == "1" {
			SendMenuEvent(MenuEvent{Id: NewMenuId("from the handler")})
		}
		got = append(got, e.ID().Value)
	})
	SetMenuEventHandler(nil)
	SendMenuEvent(MenuEvent{Id: NewMenuId("1")})
	equalSlices(t, "handled", got, []string{"from the handler", "1"})
	equal(t, "waiting", MenuEventReceiver().Len(), 0)

	// The first event without a handler decides, too.
	resetEvents(t)
	SendMenuEvent(MenuEvent{Id: NewMenuId("2")})
	SetMenuEventHandler(func(MenuEvent) { t.Error("handler set too late was called") })
	SendMenuEvent(MenuEvent{Id: NewMenuId("3")})
	<-MenuEventReceiver().Ready()
	equalSlices(t, "received", receivedIDs(), []string{"2", "3"})
}

// Run with -race.
func TestEventReceiversWakeUp(t *testing.T) {
	r := newEventReceiver()
	const receivers, events = 4, 1000
	out := make(chan int, receivers)
	for range receivers {
		go func() {
			n := 0
			for r.Recv().Id.Value != "" {
				n++
			}
			out <- n
		}()
	}
	for range events {
		r.send(MenuEvent{Id: NewMenuId("e")})
	}
	for range receivers {
		r.send(MenuEvent{})
	}
	total := 0
	for range receivers {
		total += <-out
	}
	equal(t, "received", total, events)
}

func TestMenuIdAndCounter(t *testing.T) {
	a, b := NewMenuId("a"), NewMenuId("b")
	if !a.Equal(NewMenuId("a")) || a.Equal(b) || a.Compare(b) >= 0 || b.Compare(b) != 0 || DefaultMenuId().String() != "" {
		t.Error("MenuId")
	}
	equal(t, "NewCounter", NewCounter().Next(), 1)
	c := NewCounterWithStart(1<<32 - 1)
	c.Next()
	equal(t, "wrapped", c.Next(), 0)
}

func TestConstructorsWithItems(t *testing.T) {
	b := newFakeBackend(t)
	item := newNormal(b, "a")
	defer item.Close()
	menu, err := NewMenuWithIDAndItems(b, NewMenuId("m"), []IsMenuItem{item})
	if err != nil {
		t.Fatal(err)
	}
	defer menu.Close()
	submenu, err := NewSubmenuWithItems(b, "text", false, []IsMenuItem{item, item})
	if err != nil {
		t.Fatal(err)
	}
	defer submenu.Close()
	equal(t, "menu", menu.ID().Value+" "+ids(menu.Items()), "m a")
	equal(t, "submenu", fmt.Sprint(submenu.Text(), submenu.IsEnabled(), " ", ids(submenu.Items())), "textfalse a a")
}

// As println!("{:?}") of Rust 1.98.1 prints them.
func TestRustDebugString(t *testing.T) {
	for in, want := range map[string]string{
		"\x00\t\r\n\\\"'a":    `"\0\t\r\n\\\"'a"`,
		"\u0301a\u0301":       `"\u{301}a\u{301}"`,
		"a\u200b\ue000\x7fé😀": `"a\u{200b}\u{e000}\u{7f}é😀"`,
	} {
		equal(t, "debug", rustDebugString(in), want)
	}
}

// test_equality and test_key_accelerator_equality.
func TestAcceleratorEquality(t *testing.T) {
	physical := func(s string) Accelerator {
		a, err := ParseAcceleratorFor(s, TargetOSMacOS)
		equal(t, s, err, nil)
		return a
	}
	logical := func(s string) KeyAccelerator {
		a, err := ParseKeyAcceleratorFor(s, TargetOSMacOS)
		equal(t, s, err, nil)
		return a
	}
	equal(t, "equal", physical("Shift+KeyR"), NewAccelerator(kt.ModifiersShift, kt.CodeKeyR))
	if physical("Shift+KeyR") == physical("Alt+KeyR") || physical("Alt+KeyR") == physical("KeyR") {
		t.Error("different accelerators are equal")
	}
	r := NewKeyAccelerator(kt.ModifiersShift, kt.KeyCharacter{Value: "r"})
	equal(t, "Shift+R", logical("Shift+R").Equal(r) && logical("Shift+R").ID() == r.ID(), true)
	equal(t, "Shift+KeyR", logical("Shift+KeyR").Equal(r) && logical("Shift+KeyR").ID() == r.ID(), true)
	equal(t, "Alt+r", logical("Alt+r").Equal(r) || logical("Alt+r").ID() == r.ID(), false)
}

func TestAcceleratorMatches(t *testing.T) {
	a := NewAccelerator(kt.ModifiersControl|kt.ModifiersShift, kt.CodeKeyA)
	equal(t, "matches", a.Matches(kt.ModifiersControl|kt.ModifiersShift, kt.CodeKeyA), true)
	equal(t, "matches with a lock key", a.Matches(kt.ModifiersControl|kt.ModifiersShift|kt.ModifiersCapsLock, kt.CodeKeyA), true)
	equal(t, "matches less", a.Matches(kt.ModifiersControl, kt.CodeKeyA), false)
	equal(t, "matches another key", a.Matches(kt.ModifiersControl|kt.ModifiersShift, kt.CodeKeyB), false)
	k := NewKeyAccelerator(kt.ModifiersAlt, kt.KeyCharacter{Value: "a"})
	equal(t, "key matches", k.Matches(kt.ModifiersAlt, kt.KeyCharacter{Value: "a"}), true)
	equal(t, "key matches another key", k.Matches(kt.ModifiersAlt, kt.KeyCharacter{Value: "b"}), false)
	equal(t, "equal", k.Equal(NewKeyAccelerator(kt.ModifiersAlt, kt.KeyCharacter{Value: "a"})), true)
	equal(t, "not equal", k.Equal(NewKeyAccelerator(0, kt.KeyCharacter{Value: "a"})), false)
}

// Go lets a caller pass a pointer to a key, which Rust has no counterpart for. It is copied.
func TestKeyAcceleratorOwnsItsKey(t *testing.T) {
	b := newFakeBackend(t)
	character, named := kt.KeyCharacter{Value: "A"}, kt.KeyNamed{Value: kt.NamedKeyEnter}
	for name, test := range map[string]struct {
		pointer, value, changed kt.Key
		change                  func()
	}{
		"character": {&character, character, kt.KeyCharacter{Value: "B"}, func() { character.Value = "B" }},
		"named":     {&named, named, kt.KeyNamed{Value: kt.NamedKeyTab}, func() { named.Value = kt.NamedKeyTab }},
	} {
		t.Run(name, func(t *testing.T) {
			const mods = kt.ModifiersControl
			a, want := NewKeyAccelerator(mods, test.pointer), NewKeyAccelerator(mods, test.value)
			item := NewMenuItemBuilder().KeyAccelerator(&a).Build(b)
			defer item.Close()
			kind := item.Kind()
			defer kind.Close()
			args := kind.PlatformAttachArgs()
			defer args.Close()
			equal(t, "matches the pointer", a.Matches(mods, test.pointer), true)
			equal(t, "the value form matches the pointer", want.Matches(mods, test.pointer), true)

			test.change()
			for what, got := range map[string]KeyAccelerator{"accelerator": a, "projected shortcut": *args.Accelerator.Logical} {
				equal(t, what+" id", got.ID(), want.ID())
				equal(t, what+" key", got.Key(), test.value)
				equal(t, what+" equals itself", got.Equal(got), true)
				equal(t, what+" equals the value form", got.Equal(want) && want.Equal(got), true)
				equal(t, what+" matches its key", got.Matches(mods, test.value), true)
				equal(t, what+" matches the changed key", got.Matches(mods, test.pointer) || got.Matches(mods, test.changed), false)
			}
		})
	}
	equal(t, "id as in the crate", NewKeyAccelerator(kt.ModifiersControl, &kt.KeyCharacter{Value: "A"}).ID(), 1515560601)
}

// A nil pointer is no key, like a plain nil.
func TestKeyAcceleratorWithoutKey(t *testing.T) {
	none := NewKeyAccelerator(0, nil)
	for name, key := range map[string]kt.Key{"nil": nil, "character": (*kt.KeyCharacter)(nil), "named": (*kt.KeyNamed)(nil)} {
		t.Run(name, func(t *testing.T) {
			a := NewKeyAccelerator(0, key)
			equal(t, "key", a.Key(), nil)
			equal(t, "id", a.ID(), none.ID())
			equal(t, "equal", a.Equal(none) && none.Equal(a), true)
			equal(t, "matches", a.Matches(0, key) && none.Matches(0, key), true)
			enter := NewKeyAccelerator(0, kt.KeyNamed{Value: kt.NamedKeyEnter})
			equal(t, "equals or matches a key", a.Equal(enter) || enter.Equal(a) || enter.Matches(0, key) || a.Matches(0, enter.Key()), false)
		})
	}
}

func TestIconFromRGBACopies(t *testing.T) {
	b := newFakeBackend(t)
	rgba := []byte{1, 2, 3, 4}
	backend := iconBackendFunc(func(got []byte, w, h uint32) (PlatformIcon, BadIcon) {
		got[0] = 9
		return b.add("icon", MenuItemAction{}), nil
	})
	icon, err := IconFromRGBA(backend, rgba, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	pixels, _ := icon.RGBA()
	equal(t, "pixels", fmt.Sprint(rgba, pixels.RGBA), "[1 2 3 4] [1 2 3 4]")
	equal(t, "Debug", icon.String(), "icon1")
	icon.Close()
	failing := iconBackendFunc(func([]byte, uint32, uint32) (PlatformIcon, BadIcon) {
		return nil, BadIconOsError{Err: NewWindowsOsError(8, "m")}
	})
	if icon, err := IconFromRGBA(failing, rgba, 1, 1); err == nil || icon.Inner() != nil {
		t.Errorf("IconFromRGBA = %v, %v", icon, err)
	}
	if _, err := IconFromRGBA(failing, rgba, 2, 1); err == nil || err.Error() == "" {
		t.Error("wrong size accepted")
	}
	equal(t, "NewIcon(nil)", NewIcon(nil, nil).Inner(), nil)
	// Without pixels, as from a Windows resource, a snapshot has nothing to show.
	bare := NewIcon(b.add("icon", MenuItemAction{}), nil)
	item := NewIconMenuItem(b, "", true, &bare, nil)
	view := snapshotFromIcon(item).(IconMenuItemSnapshot)
	if view.Icon() != nil {
		t.Error("snapshot of an icon without pixels")
	}
	home := NativeIconFromKind(NativeIconHome)
	item.SetNativeIcon(&home)
	if got := view.Icon(); got == nil || got.Kind != SnapshotIconKindNative || got.Native != home {
		t.Errorf("native icon = %+v", got)
	}
	view.Close()
	item.Close()
	bare.Close()
}

type iconBackendFunc func([]byte, uint32, uint32) (PlatformIcon, BadIcon)

func (f iconBackendFunc) IconFromRGBA(rgba []byte, w, h uint32) (PlatformIcon, BadIcon) {
	return f(rgba, w, h)
}

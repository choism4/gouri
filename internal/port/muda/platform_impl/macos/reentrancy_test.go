// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

// scene is two menus with the submenus S and U, of which U is in S too, and items in all of them.
type scene struct {
	f          *fakeAppKit
	m, n       *muda.Menu
	s, u, v    *muda.Submenu
	a, b, c, x *muda.MenuItem
	about      *muda.PredefinedMenuItem
	services   *muda.PredefinedMenuItem
	closed     map[string]bool
}

func newScene(t testing.TB) *scene {
	f := newFake(t)
	z := &scene{f: f, m: newMenu(f), n: newMenu(f), s: submenu(f, "S"), u: submenu(f, "U"), v: submenu(f, "V"),
		a: item(f, "a"), b: item(f, "b"), c: item(f, "c"), x: item(f, "x"),
		about: muda.NewAbout(f, testOS, 0, ptr("About"), nil), services: muda.NewServices(f, testOS, 0, ptr("Services")),
		closed: map[string]bool{}}
	for _, i := range []muda.IsMenuItem{z.a, z.b} {
		must(t, z.u.Append(i))
	}
	for _, i := range []muda.IsMenuItem{z.a, z.b, z.u, z.about, z.a} {
		must(t, z.s.Append(i))
	}
	z.s.SetStyledText([]muda.StyledTextPart{{Text: "S", Style: muda.TextStyleSecondary}}) // one more call at the end
	must(t, z.v.Append(z.services))
	must(t, z.v.Append(z.c))
	must(t, z.n.Append(z.s))
	must(t, z.n.Append(z.u))
	return z
}

func (z *scene) close() {
	for _, c := range []interface{ Close() }{z.m, z.n, z.s, z.u, z.v, z.a, z.b, z.c, z.x, z.about, z.services} {
		c.Close()
	}
}

// lists is what show would return if the native menus are those of the lists.
func lists(items []muda.MenuItemKind) string {
	var out []string
	for _, i := range items {
		var text string
		if s, ok := muda.AsSubmenu(i); ok {
			text = s.Text() + " [" + lists(s.Items()) + "]"
		} else {
			switch i := i.(type) {
			case muda.MenuItemKindNormal:
				text = i.Item.Text()
			case muda.MenuItemKindPredefined:
				if text = i.Item.Text(); text == "Services" {
					text += " []"
				}
			}
		}
		out = append(out, text)
		i.Close()
	}
	return strings.Join(out, " ")
}

// freeOrphans frees what a submenu leaves behind when one of its children cannot be created, and only that:
// instances for a menu that was never complete. See TestQuirkFailedChildLeaks. Whatever else is left over
// at the end is an error.
func (z *scene) freeOrphans() (freed int) {
	var walk func(kinds []muda.MenuItemKind)
	walk = func(kinds []muda.MenuItemKind) {
		for _, kind := range kinds {
			withItem(kind, func(p *PlatformMenuItem, children []muda.MenuItemKind) {
				for _, parent := range slices.Collect(maps.Keys(p.nsMenuItems)) {
					if !z.f.numbered[parent] {
						freed += len(p.nsMenuItems[parent])
						p.removeInstancesForParent(parent, children)
					}
				}
			})
			walk(kind.Items())
			kind.Close()
		}
	}
	z.f.pool(func() {
		for _, item := range []muda.IsMenuItem{z.a, z.b, z.c, z.x, z.about, z.services, z.s, z.u, z.v} {
			if item != muda.IsMenuItem(z.u) || !z.closed["U"] {
				walk([]muda.MenuItemKind{item.Kind()})
			}
		}
	})
	return freed
}

// check compares the lists, the native menus and the instances that the platform items know.
func (z *scene) check() (wrong []string) {
	f := z.f
	inMenus, submenus := map[id]bool{}, map[id]bool{}
	var walk func(menu id)
	walk = func(menu id) {
		for _, item := range f.get(menu, "walk").items {
			inMenus[item] = true
			if submenu := f.objects[item].submenu; submenu != 0 && f.objects[item].title != "Services" {
				submenus[submenu] = true
				walk(submenu)
			}
		}
	}
	for name, menu := range map[string]muda.ContextMenu{"m": z.m, "n": z.n, "S": z.s, "U": z.u, "V": z.v} {
		if z.closed[name] {
			continue
		}
		native := id(NSMenu(menu))
		walk(native)
		if got, want := f.show(native), lists(menu.Items()); got != want {
			wrong = append(wrong, fmt.Sprintf("%s shows %s, its list is %s", name, got, want))
		}
	}
	if len(z.closed) > 0 {
		return wrong // what is in a submenu that only another menu owns cannot be reached from here
	}
	for _, item := range f.items {
		if item.busy || len(item.missed) > 0 {
			wrong = append(wrong, "an item is still busy")
		}
		for _, instance := range byParent(item.nsMenuItems) {
			if !inMenus[instance] {
				wrong = append(wrong, f.nameOf(instance)+" is in no menu")
			}
			delete(inMenus, instance)
		}
		for _, instance := range byParent(item.nsMenus) {
			if !submenus[instance.menu] {
				wrong = append(wrong, f.nameOf(instance.menu)+" is in no menu")
			}
			delete(submenus, instance.menu)
		}
	}
	if len(inMenus)+len(submenus) > 0 {
		wrong = append(wrong, fmt.Sprintf("%d items and %d submenus that nobody knows", len(inMenus), len(submenus)))
	}
	return wrong
}

var everywhere = flag.Bool("everywhere", false, "interrupt each operation twice at every pair of calls, not at some")

type action struct {
	name string
	do   func(z *scene) error
}

func removeFirst(menu container) error {
	if removed, ok := menu.RemoveAt(0); ok {
		removed.Close()
	}
	return nil
}

func setAccelerator(name string) func(z *scene) error {
	return func(z *scene) error {
		code, _ := accelerator([]any{0.0, "code", name})
		return z.x.SetAccelerator(code)
	}
}

var (
	operations = []action{
		{"m.Append(S)", func(z *scene) error { return z.m.Append(z.s) }},
		{"S.Append(x)", func(z *scene) error { return z.s.Append(z.x) }},
		{"S.Append(a)", func(z *scene) error { return z.s.Append(z.a) }}, // for the third time
		{"S.Insert(x, 1)", func(z *scene) error { return z.s.Insert(z.x, 1) }},
		{"S.Append(V)", func(z *scene) error { return z.s.Append(z.v) }},
		{"U.Append(V)", func(z *scene) error { return z.u.Append(z.v) }},
		{"S.Remove(a)", func(z *scene) error { return z.s.Remove(z.a) }},
		{"S.Remove(U)", func(z *scene) error { return z.s.Remove(z.u) }},
		{"n.Remove(S)", func(z *scene) error { return z.n.Remove(z.s) }},
	}
	interruptions = []action{
		{"S.Remove(a)", func(z *scene) error { return z.s.Remove(z.a) }},
		{"S.Remove(b)", func(z *scene) error { return z.s.Remove(z.b) }},
		{"S.Remove(U)", func(z *scene) error { return z.s.Remove(z.u) }},
		{"S.RemoveAt(0)", func(z *scene) error { return removeFirst(z.s) }},
		{"U.RemoveAt(0)", func(z *scene) error { return removeFirst(z.u) }},
		{"V.RemoveAt(0)", func(z *scene) error { return removeFirst(z.v) }},
		{"U.Append(x)", func(z *scene) error { return z.u.Append(z.x) }},
		{"V.Append(x)", func(z *scene) error { return z.v.Append(z.x) }},
		{"S.Append(x)", func(z *scene) error { return z.s.Append(z.x) }},
		{"m.Append(U)", func(z *scene) error { return z.m.Append(z.u) }},
		{"n.Append(V)", func(z *scene) error { return z.n.Append(z.v) }},
		{"n.RemoveAt(0)", func(z *scene) error { return removeFirst(z.n) }},
		{"n.Close()", func(z *scene) error { z.n.Close(); z.closed["n"] = true; return nil }},
		{"m.Close()", func(z *scene) error { z.m.Close(); z.closed["m"] = true; return nil }},
		{"U.Close()", func(z *scene) error { z.u.Close(); z.closed["U"] = true; return nil }},
		{"x has no key", setAccelerator("AltLeft")},
		{"x has a key", setAccelerator("KeyX")},
	}
)

// interrupt runs op, and during its first-th call into AppKit one interruption, and during the second-th
// another one, which can be inside the first. It returns how many calls there were.
func interrupt(t *testing.T, op action, first int, one *action, second int, two *action) (calls int) {
	z := newScene(t)
	var notes []string
	run := func(a *action) {
		if a == nil {
			return
		}
		notes = append(notes, fmt.Sprintf("%s: %v", a.name, a.do(z)))
	}
	z.f.during = func(call string) {
		switch calls++; calls {
		case first:
			notes = append(notes, "at "+call)
			run(one)
		case second:
			notes = append(notes, "at "+call)
			run(two)
		}
	}
	err := op.do(z)
	z.f.during = nil
	noKey := strings.Contains(strings.Join(notes, " ")+fmt.Sprint(err), "Couldn't recognize")
	if err != nil && !noKey && !errors.Is(err, muda.ErrBusy) && !errors.Is(err, muda.ErrNotAChildOfThisMenu) {
		t.Errorf("%s: %v", op.name, err)
	}
	if freed := z.freeOrphans(); freed > 0 && !noKey {
		t.Errorf("%s: %d instances for menus that do not exist", op.name, freed)
	}
	wrong := z.check()
	// Everything still works on the instances there are.
	z.f.pool(func() {
		for _, item := range []*muda.MenuItem{z.a, z.b, z.c, z.x} {
			item.SetEnabled(true)
		}
	})
	z.close()
	if len(wrong) > 0 {
		t.Errorf("%s, %s: %v\n%s", op.name, strings.Join(notes, ", "), err, strings.Join(wrong, "\n"))
	}
	return calls
}

// TestInterruptedAnywhere changes the menus during every call of each operation that can run other code,
// and also twice during the same operation: at one of eleven pairs of calls, or at all of them with
// -everywhere.
func TestInterruptedAnywhere(t *testing.T) {
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			calls := interrupt(t, op, 0, nil, 0, nil)
			total, stride := 0, 11
			if *everywhere {
				stride = 1
			}
			for first := 1; first <= calls; first++ {
				for i := range interruptions {
					n := 0
					t.Run(fmt.Sprintf("%d %s", first, interruptions[i].name), func(t *testing.T) {
						n = interrupt(t, op, first, &interruptions[i], 0, nil)
					})
					total++
					for second := first + 1 + (first*3+i)%stride; second <= n; second += stride {
						// One of the others each time, so that all of them get everywhere in the end.
						j := (first*7 + i*5 + second) % len(interruptions)
						t.Run(fmt.Sprintf("%d %s %d %s", first, interruptions[i].name, second, interruptions[j].name), func(t *testing.T) {
							interrupt(t, op, first, &interruptions[i], second, &interruptions[j])
						})
						total++
					}
					if t.Failed() {
						t.FailNow()
					}
				}
			}
			t.Logf("%d calls, %d interruptions", calls, total)
		})
	}
}

// TestNestedRemovalsWhileCreating: the second removal comes while the first two are applied to the new
// instance.
func TestNestedRemovalsWhileCreating(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(f), submenu(f, "S")
	a, b, c, d := item(f, "a"), item(f, "b"), item(f, "c"), item(f, "d")
	for _, i := range []*muda.MenuItem{a, b, c, d} {
		must(t, s.Append(i))
	}
	stage := 0
	f.during = func(call string) {
		switch {
		case stage == 0 && strings.HasPrefix(call, "menu3 addItem:"):
			stage = 1
			must(t, s.Remove(a))
			must(t, s.Remove(c))
			stage = 2
		case stage == 2 && strings.HasPrefix(call, "menu3 removeItemAtIndex:"):
			stage = 3
			must(t, s.Remove(d))
		}
	}
	must(t, m.Append(s))
	equal(t, "stage", stage, 3)
	equal(t, "menu", f.show(native(m)), "S [b]")
	equal(t, "context menu", f.show(native(s)), "b")
	f.during = nil
	f.take()
	a.SetEnabled(false)
	c.SetEnabled(false)
	d.SetEnabled(false)
	f.expect()
	for _, i := range []interface{ Close() }{m, s, a, b, c, d} {
		i.Close()
	}
}

// TestFailedCopyTakesTheOthersBack: the item is in one menu already when the instance for the next one
// cannot be created.
func TestFailedCopyTakesTheOthersBack(t *testing.T) {
	f := newFake(t)
	m, s, a, x := newMenu(f), submenu(f, "S"), item(f, "a"), item(f, "x")
	must(t, s.Append(a))
	must(t, m.Append(s))
	f.during = func(call string) {
		if strings.HasPrefix(call, "menu3 insertItem:atIndex:") {
			f.during = nil
			bad, _ := accelerator([]any{0.0, "code", "AltLeft"})
			if x.SetAccelerator(bad) == nil {
				t.Error("AltLeft is a key of a menu")
			}
		}
	}
	if err := s.Insert(x, 0); err == nil {
		t.Error("no error")
	}
	if f.during != nil {
		t.Error("the call never came")
	}
	equal(t, "menu", f.show(native(m)), "S [a]")
	equal(t, "context menu", f.show(native(s)), "a")
	equal(t, "list", lists(s.Items()), "a")
	last := f.take()
	if !slices.Contains(last, "menu3 removeItemAtIndex: 0") {
		t.Errorf("calls %q", last)
	}
	good, _ := accelerator([]any{0.0, "code", "KeyX"})
	must(t, x.SetAccelerator(good))
	must(t, s.Insert(x, 0))
	equal(t, "menu", f.show(native(m)), "S [x a]")
	for _, i := range []interface{ Close() }{m, s, a, x} {
		i.Close()
	}
}

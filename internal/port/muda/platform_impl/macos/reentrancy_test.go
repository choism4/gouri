// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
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
		native := native(menu)
		walk(native)
		if got, want := f.show(native), lists(menu.Items()); got != want {
			wrong = append(wrong, fmt.Sprintf("%s shows %s, its list is %s", name, got, want))
		}
	}
	if len(z.closed) > 0 {
		return wrong // what is in a submenu that only another menu owns cannot be reached from here
	}
	for _, item := range f.items {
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
	removed, err := menu.RemoveAt(0)
	if removed != nil {
		removed.Close()
	}
	return err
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

// TestRemovalsWhileCreating: upstream panics, because the submenu is borrowed until its instance is filed.
func TestRemovalsWhileCreating(t *testing.T) {
	f := newFake(t)
	m, s := newMenu(f), submenu(f, "S")
	a, b := item(f, "a"), item(f, "b")
	must(t, s.Append(a))
	must(t, s.Append(b))
	calls := 0
	f.during = func(call string) {
		if strings.HasPrefix(call, "menu3 ") {
			calls++
			if removed, err := s.RemoveAt(0); removed != nil || !errors.Is(err, muda.ErrBusy) {
				t.Errorf("RemoveAt during %s = %v, %v", call, removed, err)
			}
			if err := s.Remove(b); !errors.Is(err, muda.ErrBusy) {
				t.Errorf("Remove during %s = %v", call, err)
			}
		}
	}
	must(t, m.Append(s))
	f.during = nil
	if calls < 4 {
		t.Errorf("only %d calls", calls)
	}
	equal(t, "menu", f.show(native(m)), "S [a b]")
	must(t, s.Remove(a))
	equal(t, "menu", f.show(native(m)), "S [b]")
	equal(t, "context menu", f.show(native(s)), "b")
	for _, i := range []interface{ Close() }{m, s, a, b} {
		i.Close()
	}
}

// TestFailedCopyTakesTheOthersBack: the item is in one menu already when the instance for the next one
// cannot be created.
func TestFailedCopyTakesTheOthersBack(t *testing.T) {
	f := newFake(t)
	icon := made(muda.IconFromRGBA(f.b, []byte{1, 2, 3, 4}, 1, 1))
	defer icon.Close()
	m, s, a, x := newMenu(f), submenu(f, "S"), item(f, "a"), muda.NewIconMenuItem(f, "x", true, &icon, nil)
	must(t, s.Append(a))
	must(t, m.Append(s))
	f.during = func(call string) {
		if strings.HasPrefix(call, "menu3 insertItem:atIndex:") {
			f.during, f.badImages = nil, true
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
	f.badImages = false
	must(t, s.Insert(x, 0))
	equal(t, "menu", f.show(native(m)), "S [x a]")
	for _, i := range []interface{ Close() }{m, s, a, x} {
		i.Close()
	}
}

// copies returns what every native instance of an item shows.
func copies(f *fakeAppKit, item muda.IsMenuItem) (out []string) {
	kind := item.Kind()
	defer kind.Close()
	withItem(kind, func(p *PlatformMenuItem, _ []muda.MenuItemKind) {
		for _, instance := range byParent(p.nsMenuItems) {
			o := f.get(instance, "copy")
			text := fmt.Sprintf("%q enabled %t state %d key %q %d", o.title, o.enabled, o.state, o.key, o.mask)
			if o.attributed != 0 {
				text += " styled " + f.objects[o.attributed].text
			}
			if o.image != 0 {
				text += fmt.Sprintf(" image %s %v", f.objects[o.image].text+f.objects[o.image].class, f.objects[o.image].size)
			}
			if o.submenu != 0 {
				text += fmt.Sprintf(" menu %q", f.objects[o.submenu].title)
			}
			out = append(out, text)
		}
	})
	return out
}

// itemSetters are all setters of item. Those of the two sets set different values.
func itemSetters(item muda.IsMenuItem, set int, icon *muda.Icon) (out []func() error) {
	text, enabled, native := []string{"one", "two"}[set], set == 1, []muda.NativeIcon{muda.NativeIconAdd, muda.NativeIconRemove}[set]
	if i, ok := item.(interface{ SetText(string) error }); ok {
		out = append(out, func() error { return i.SetText(text) })
	}
	if i, ok := item.(interface {
		SetStyledText([]muda.StyledTextPart) error
		SetEnabled(bool) error
	}); ok {
		out = append(out,
			func() error {
				return i.SetStyledText([]muda.StyledTextPart{{Text: text, Style: muda.TextStyleSecondary}})
			},
			func() error { return i.SetEnabled(enabled) })
	}
	if i, ok := item.(interface {
		SetAccelerator(*muda.Accelerator) error
		SetKeyAccelerator(*muda.KeyAccelerator) error
	}); ok {
		code, _ := accelerator([]any{0.0, "code", []string{"KeyA", "KeyB"}[set]})
		_, key := accelerator([]any{0.0, "key", []string{"x", "y"}[set]})
		out = append(out, func() error { return i.SetAccelerator(code) }, func() error { return i.SetKeyAccelerator(key) })
	}
	if i, ok := item.(interface{ SetChecked(bool) error }); ok {
		out = append(out, func() error { return i.SetChecked(enabled) })
	}
	if i, ok := item.(interface {
		SetIcon(*muda.Icon) error
		SetNativeIcon(*muda.NativeIconValue) error
	}); ok {
		value := muda.NativeIconFromKind(native)
		out = append(out, func() error { return i.SetIcon(icon) }, func() error { return i.SetNativeIcon(&value) })
	}
	return out
}

// TestCopiesNeverDiffer calls every setter, and what adds and removes copies, during every native step of
// each of them. Afterwards all copies show the same, a new copy too, and a call that was refused has changed
// nothing.
func TestCopiesNeverDiffer(t *testing.T) {
	slogDiscard(t)
	kinds := map[string]func(f *fakeAppKit) muda.IsMenuItem{
		"normal":     func(f *fakeAppKit) muda.IsMenuItem { return item(f, "i") },
		"check":      func(f *fakeAppKit) muda.IsMenuItem { return muda.NewCheckMenuItem(f, "i", true, false, nil) },
		"icon":       func(f *fakeAppKit) muda.IsMenuItem { return muda.NewIconMenuItem(f, "i", true, nil, nil) },
		"predefined": func(f *fakeAppKit) muda.IsMenuItem { return muda.NewCopy(f, testOS, 0, nil) },
		"submenu":    func(f *fakeAppKit) muda.IsMenuItem { return submenu(f, "i") },
	}
	for name, create := range kinds {
		t.Run(name, func(t *testing.T) {
			// run does operation op, and nested during its at-th native step.
			run := func(op, at, nested int) (steps, operations int, shows string, nestedErr error) {
				f := newFake(t)
				i := create(f)
				icons := []muda.Icon{made(muda.IconFromRGBA(f.b, make([]byte, 4), 1, 1)), made(muda.IconFromRGBA(f.b, make([]byte, 8), 2, 1))}
				a, b, c, outer, leaf := newMenu(f), newMenu(f), newMenu(f), submenu(f, "outer"), item(f, "leaf")
				if s, ok := i.(*muda.Submenu); ok {
					must(t, s.Append(leaf))
				}
				must(t, outer.Append(i))
				must(t, a.Append(i))
				must(t, a.Append(outer))
				must(t, b.Append(i))
				all := func(set int) []func() error {
					list := itemSetters(i, set, &icons[set])
					list = append(list,
						func() error { return c.Append(i) },
						func() error { return c.Append(outer) },
						func() error { return a.Remove(i) },
						func() error { return a.Remove(outer) },
						func() error { return removeFirst(b) },
						func() error { b.Close(); return nil },
						func() error { return outer.SetText([]string{"other", "another"}[set]) })
					if name == "check" {
						list = append(list, func() error {
							kind := i.Kind()
							defer kind.Close()
							snapshot := kind.Snapshot()
							defer snapshot.Close()
							snapshot.(muda.CheckMenuItemSnapshot).Activate.Invoke()
							return nil
						}, func() error {
							var first id
							kind := i.Kind()
							withItem(kind, func(p *PlatformMenuItem, _ []muda.MenuItemKind) { p.first(func(o id) { first = o }) })
							kind.Close()
							if first != 0 && f.objects[first].enabled {
								f.click(first)
							}
							return nil
						})
					}
					return list
				}
				first, second := all(0), all(1)
				f.during = func(string) {
					if steps++; steps == at {
						nestedErr = second[nested]()
					}
				}
				if err := first[op](); err != nil && !errors.Is(err, muda.ErrBusy) {
					// The nested one may have taken away what this one removes.
					if !errors.Is(err, muda.ErrNotAChildOfThisMenu) {
						t.Errorf("operation %d with %d at %d: %v", op, nested, at, err)
					}
				}
				f.during = nil
				last := newMenu(f)
				must(t, last.Append(i))
				shown := copies(f, i)
				for _, copy := range shown {
					if copy != shown[len(shown)-1] {
						t.Errorf("operation %d with %d at step %d (%v): the copies show\n  %s", op, nested, at, nestedErr, strings.Join(shown, "\n  "))
						break
					}
				}
				for _, o := range []interface{ Close() }{a, b, c, last, outer, leaf, i.(interface{ Close() }), &icons[0], &icons[1]} {
					o.Close()
				}
				return steps, len(first), shown[len(shown)-1], nestedErr
			}
			_, operations, _, _ := run(0, 0, 0)
			total, busy := 0, 0
			for op := range operations {
				steps, _, alone, _ := run(op, 0, 0)
				for at := 1; at <= steps; at++ {
					for nested := range operations {
						_, _, shows, err := run(op, at, nested)
						total++
						if errors.Is(err, muda.ErrBusy) {
							busy++
							equal(t, fmt.Sprintf("operation %d with a refused %d at step %d", op, nested, at), shows, alone)
						}
					}
				}
				if t.Failed() {
					return
				}
			}
			t.Logf("%d nested calls, %d refused", total, busy)
		})
	}
}

// slogDiscard is for clicks that are refused, which are logged.
func slogDiscard(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	t.Cleanup(func() { slog.SetDefault(old) })
}

// TestClickWhileBorrowed: a check item is clicked while something changes it. Upstream panics.
func TestClickWhileBorrowed(t *testing.T) {
	f := newFake(t)
	m, c := newMenu(f), muda.NewCheckMenuItemWithID(f, muda.NewMenuId("c"), "c", true, false, nil)
	must(t, m.Append(c))
	receivedIDs()
	clicks := 0
	f.during = func(call string) {
		if strings.HasSuffix(call, `setTitle: "x"`) {
			f.during = nil
			clicks++
			logged(t, `level=ERROR msg="muda: a check item was clicked while it was being changed" error="`+muda.ErrBusy.Error()+`"`,
				func() { f.click(f.get(native(m), "menu").items[0]) })
		}
	}
	must(t, c.SetText("x"))
	equal(t, "clicks", clicks, 1)
	equal(t, "checked", c.IsChecked(), false)
	equal(t, "events", len(receivedIDs()), 0)
	f.click(f.get(native(m), "menu").items[0])
	equal(t, "checked", c.IsChecked(), true)
	equal(t, "events", len(receivedIDs()), 1)
	c.Close()
	m.Close()
}

// TestPanicDuringSetter: a panic comes out of every native step of every setter, of an item with several
// native copies. Nothing is held for good, no borrow stays, and the next call works. Left out are the calls
// that make a string or an image before, because no code of the application runs in those.
func TestPanicDuringSetter(t *testing.T) {
	slogDiscard(t)
	for name, create := range map[string]func(f *fakeAppKit) muda.IsMenuItem{
		"normal":  func(f *fakeAppKit) muda.IsMenuItem { return item(f, "i") },
		"check":   func(f *fakeAppKit) muda.IsMenuItem { return muda.NewCheckMenuItem(f, "i", true, false, nil) },
		"icon":    func(f *fakeAppKit) muda.IsMenuItem { return muda.NewIconMenuItem(f, "i", true, nil, nil) },
		"submenu": func(f *fakeAppKit) muda.IsMenuItem { return submenu(f, "i") },
	} {
		t.Run(name, func(t *testing.T) {
			run := func(op, at int) (steps, operations int) {
				f := newFake(t) // which counts at the end of the test
				i := create(f)
				icon := made(muda.IconFromRGBA(f.b, make([]byte, 4), 1, 1))
				a, b := newMenu(f), newMenu(f)
				must(t, a.Append(i))
				must(t, b.Append(i))
				setters := itemSetters(i, 0, &icon)
				f.during = func(call string) {
					if !strings.HasPrefix(call, "item") && !strings.HasPrefix(call, "menu") {
						return
					}
					if steps++; steps == at {
						panic(call)
					}
				}
				func() {
					defer func() {
						if r := recover(); (r != nil) != (at > 0) {
							t.Errorf("setter %d, step %d: recovered %v", op, at, r)
						}
					}()
					must(t, setters[op]())
				}()
				f.during = nil
				for _, set := range itemSetters(i, 1, &icon) {
					must(t, set())
				}
				if shown := copies(f, i); len(shown) != 2 || shown[0] != shown[1] {
					t.Errorf("setter %d, step %d: the copies show %q", op, at, shown)
				}
				for _, o := range []interface{ Close() }{a, b, i.(interface{ Close() }), &icon} {
					o.Close()
				}
				return steps, len(setters)
			}
			_, operations := run(0, 0)
			for op := range operations {
				steps, _ := run(op, 0)
				for at := 1; at <= steps; at++ {
					run(op, at)
				}
			}
		})
	}
}

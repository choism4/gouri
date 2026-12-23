// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/dpi"
	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
	"slices"
	"testing"
)

type widget struct {
	text                     string
	active, enabled, visible int32
	icon                     bool
	cb                       func(uintptr)
	key                      uint32
	destroyed, widget, boxed bool
	signal                   string
	child                    uintptr
	order                    []uintptr
}
type fixture struct {
	*Backend
	widgets               map[uintptr]*widget
	groups, events, edits int
}

func fake(t *testing.T) *fixture {
	f := &fixture{Backend: new(Backend), widgets: map[uintptr]*widget{1: {}, 2: {}}}
	b := f.Backend
	m := f.widgets
	n := uintptr(2)
	newWidget := func() uintptr { n++; m[n] = new(widget); return n }
	b.menu = func() uintptr { p := newWidget(); m[p].widget = true; return p }
	b.bar = b.menu
	b.group = newWidget
	b.sink = func(p uintptr) uintptr { return p }
	b.unref = func(p uintptr) {
		if m[p] == nil || (m[p].widget && !m[p].destroyed) || m[p].cb != nil || m[p].key != 0 {
			t.Fatal("invalid release", p)
		}
		delete(m, p)
	}
	b.show = func(p uintptr) { m[p].visible = 1 }
	b.showAll = b.show
	b.hide = func(p uintptr) { m[p].visible = 0 }
	b.visible = func(p uintptr) int32 { return m[p].visible }
	b.enable = func(p uintptr, v int32) { m[p].enabled = v }
	b.enabled = func(p uintptr) int32 { return m[p].enabled }
	b.check = func(p uintptr, v int32) {
		w := m[p]
		if w.active != v {
			w.active = v
			if w.cb != nil {
				w.cb(p)
			}
		}
	}
	b.checked = func(p uintptr) int32 { return m[p].active }
	b.getLabel = func(p uintptr) string { return m[p].text }
	b.label = func(p uintptr, s string) {
		if !m[p].boxed {
			m[p].text = s
		}
	}
	b.create = func(r *instance, s string, _, _, custom bool) uintptr {
		p := b.menu()
		m[p].text = s
		if custom {
			m[p].boxed = true
			r.box = p
			r.label = p + 10000
		}
		return p
	}
	b.insert = func(p, i uintptr, pos int32) { m[p].order = slices.Insert(m[p].order, int(pos), i) }
	b.submenu = func(p, c uintptr) { m[p].child = c }
	b.destroy = func(p uintptr) {
		if m[p].destroyed {
			t.Fatal("double destroy")
		}
		m[p].destroyed = true
	}
	b.pixbuf = func(_ muda.RgbaIcon, scaled bool) (uintptr, error) {
		if !scaled {
			t.Fatal("unscaled")
		}
		return newWidget(), nil
	}
	b.image = func(r *instance, i *muda.IconType, _ uintptr) { m[r.ptr].icon = i != nil }
	b.mount = func(uintptr, uintptr, uintptr) error { return nil }
	b.connect = func(p uintptr, sig string, cb func(uintptr)) uintptr { m[p].signal = sig; m[p].cb = cb; return p }
	b.disconnect = func(p, id uintptr) {
		if p != id || m[p].cb == nil {
			t.Fatal("bad disconnect")
		}
		m[p].cb = nil
	}
	b.addGroup = func(uintptr, uintptr) { f.groups++ }
	b.removeGroup = func(uintptr, uintptr) { f.groups-- }
	b.keyName = func(name string) uint32 {
		if name == "" {
			return 0
		}
		return uint32(name[0])
	}
	b.addKey = func(p uintptr, _ string, g uintptr, k, mods, flags uint32) {
		if m[g] == nil || m[p].key != 0 || mods != 4 || flags != 1 {
			t.Fatal("accelerator", mods)
		}
		m[p].key = k
	}
	b.removeKey = func(p, g uintptr, k, _ uint32) int32 {
		if m[g] == nil || m[p].key != k {
			t.Fatal("stale key")
		}
		m[p].key = 0
		return 1
	}
	b.labelKey = func(uintptr, uint32, uint32) {}
	b.send = func(muda.MenuEvent) { f.events++ }
	b.predefined = func(muda.PredefinedMenuItemType) { f.edits++ }
	t.Cleanup(func() {
		if f.groups != 0 || len(m) != 2 || m[1].cb != nil || m[2].cb != nil {
			t.Errorf("leak: groups=%d objects=%d", f.groups, len(m)-2)
		}
	})
	return f
}
func require(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestOccurrences(t *testing.T) {
	f := fake(t)
	b := f.Backend
	m, e := muda.NewMenu(b)
	require(t, e)
	sub, e := muda.NewSubmenu(b, "&Sub", true)
	require(t, e)
	defer sub.Close()
	a := muda.NewAccelerator(kt.ModifiersControl, kt.CodeKeyA)
	c := muda.NewCheckMenuItem(b, "check", true, false, &a)
	defer c.Close()
	icon := muda.NewIconMenuItem(b, "image", true, nil, nil)
	defer icon.Close()
	require(t, sub.Append(c))
	require(t, sub.Append(icon))
	require(t, m.Append(sub))
	require(t, m.Append(sub))
	for _, w := range []uintptr{1, 2} {
		require(t, InitForWindow(m, w, 0))
		if Menubar(m, w) == 0 || !Visible(m, w) {
			t.Fatal("bar")
		}
	}
	if !errors.Is(InitForWindow(m, 1, 0), muda.ErrAlreadyInitialized) {
		t.Fatal("duplicate")
	}
	require(t, SetVisible(m, 1, false))
	if Visible(m, 1) {
		t.Fatal("hidden")
	}
	ctx, e := Context(m)
	require(t, e)
	if p, _ := Context(m); p != ctx {
		t.Fatal("lost popup")
	}
	require(t, c.SetStyledText([]muda.StyledTextPart{{Text: "&Styled"}}))
	if c.Text() != "&Styled" || !c.IsEnabled() {
		t.Fatal("styled label or initial sensitivity", c.Text())
	}
	require(t, c.SetText("A_&B"))
	require(t, c.SetEnabled(false))
	if c.Text() != "A_&B" || c.IsEnabled() {
		t.Fatal("label or sensitivity", c.Text())
	}
	require(t, c.SetChecked(true))
	if f.events != 0 {
		t.Fatal("programmatic click")
	}
	img, err := muda.IconFromRGBA(b, []byte{1, 2, 3, 4}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	require(t, icon.SetIcon(&img))
	img.Close()
	var click uintptr
	checks, icons := 0, 0
	for p, v := range f.widgets {
		if v.text == "A___B" {
			checks++
			if v.signal != "toggled" || v.active != 1 || v.enabled != 0 || v.key != 'a' {
				t.Fatal("stale occurrence")
			}
			click = p
		}
		if v.icon {
			icons++
		}
	}
	if checks != 6 || icons != 6 {
		t.Fatal(checks, icons)
	}
	b.check(click, 0)
	if f.events != 1 || c.IsChecked() {
		t.Fatal(f.events)
	}
	for _, w := range f.widgets {
		if w.active != 0 {
			t.Fatal("toggle not synchronized")
		}
	}
	b.popup = func(uintptr, uintptr, dpi.Position) bool {
		if _, err := m.RemoveAt(0); !errors.Is(err, muda.ErrBusy) {
			t.Fatal("popup mutation", err)
		}
		require(t, c.SetEnabled(true))
		return true
	}
	ok, e := ShowContext(m, 1, nil)
	require(t, e)
	if !ok {
		t.Fatal("popup")
	}
	v, e := m.RemoveAt(0)
	require(t, e)
	v.Close()
	f.widgets[1].cb(1)
	if f.groups != 1 || Menubar(m, 1) != 0 {
		t.Fatal("lost group")
	}
	require(t, c.SetAccelerator(nil))
	require(t, icon.SetIcon(nil))
	count := 0
	for _, w := range f.widgets {
		if w.text == "A___B" {
			count++
		}
		if w.key != 0 || w.icon {
			t.Fatal("stale")
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
	m.Close()
	if c.IsChecked() {
		t.Fatal("toggle state lost after last occurrence")
	}
	if f.widgets[2].cb != nil || f.groups != 0 {
		t.Fatal("last menu left bar attached")
	}
}
func TestPredefined(t *testing.T) {
	f := fake(t)
	m, e := muda.NewMenu(f.Backend)
	require(t, e)
	defer m.Close()
	require(t, InitForWindow(m, 1, 0))
	defer RemoveForWindow(m, 1)
	p := muda.NewCopy(f.Backend, muda.TargetOSLinux, 3, nil)
	defer p.Close()
	q := muda.NewUndo(f.Backend, muda.TargetOSLinux, 3, nil)
	defer q.Close()
	require(t, m.Append(p))
	require(t, m.Append(q))
	for k, w := range f.widgets {
		if k > 2 && w.cb != nil {
			w.cb(k)
		}
	}
	if f.edits != 1 || f.events != 0 {
		t.Fatal(f.edits)
	}
}

func TestLateAcceleratorAndBoxLabels(t *testing.T) {
	f := fake(t)
	b := f.Backend
	m, e := muda.NewMenu(b)
	require(t, e)
	popup, e := Context(m)
	require(t, e)
	require(t, InitForWindow(m, 1, 0))
	sub, e := muda.NewSubmenu(b, "&Sub", true)
	require(t, e)
	defer sub.Close()
	a := muda.NewAccelerator(kt.ModifiersControl, kt.CodeKeyA)
	icon := muda.NewIconMenuItem(b, "image", true, nil, &a)
	defer icon.Close()
	require(t, m.Append(icon))
	require(t, m.Insert(sub, 0))
	require(t, sub.SetText("changed"))
	require(t, icon.SetText("changed"))
	for _, p := range []uintptr{popup, Menubar(m, 1)} {
		rows := f.widgets[p].order
		if len(rows) != 2 || f.widgets[rows[0]].child == 0 || f.widgets[rows[0]].text != "_Sub" || f.widgets[rows[1]].text != "image" || f.widgets[rows[1]].key != 'a' {
			t.Fatal(rows)
		}
	}
	clone := m.Clone()
	m.Close()
	if f.groups != 1 {
		t.Fatal("premature drop")
	}
	clone.Close()
	if f.groups != 0 {
		t.Fatal("bar retained")
	}
	a = muda.NewAccelerator(kt.ModifiersAlt|kt.ModifiersSuper, kt.CodeKeyZ)
	b.keyName = func(name string) uint32 {
		if name != "z" {
			t.Fatal(name)
		}
		return 'z'
	}
	k, e := b.accelerator(&muda.MenuAccelerator{Physical: &a})
	require(t, e)
	if k.mods != 8|1<<26 {
		t.Fatal(k)
	}
}

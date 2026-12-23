package windowvibrancy

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// views is an Objective-C runtime with views that count their references. Views and
// associations own what they refer to by the rules of AppKit. A message to an object that is gone, a release too much
// and a call away from the main thread are errors.
type views struct {
	fakeMacGlass
	t       *testing.T
	objects map[uintptr]*view
	next    uintptr
	calls   []string
	// onRemove runs while a view is taken out of its superview, as code of the application can.
	onRemove func(uintptr)
	// content is the content view of every glass, or 0.
	content uintptr
}

type view struct {
	kind         string
	refs         int
	tag          int64
	superview    uintptr
	subviews     []uintptr
	associations map[string]association
	settings     map[string]any
}

type association struct {
	value  uintptr
	policy uintptr
}

func newViews(t *testing.T) *views {
	return &views{fakeMacGlass: fakeMacGlass{mainThread: true, ver: 2685}, t: t, objects: map[uintptr]*view{}}
}

func (s *views) add(kind string, tag int64) uintptr {
	s.next += 0x10
	s.objects[s.next] = &view{kind: kind, refs: 1, tag: tag, associations: map[string]association{}, settings: map[string]any{}}
	return s.next
}

func (s *views) on(id uintptr, call string) *view {
	s.t.Helper()
	s.calls = append(s.calls, call)
	if !s.mainThread {
		s.t.Errorf("%s away from the main thread", call)
	}
	v := s.objects[id]
	if v == nil || v.refs <= 0 {
		s.t.Fatalf("%s: object %#x is gone", call, id)
	}
	return v
}

func (s *views) set(id uintptr, name string, value any) { s.on(id, name).settings[name] = value }

func (s *views) Retain(id uintptr) { s.on(id, "Retain").refs++ }
func (s *views) Release(id uintptr) {
	v := s.on(id, "Release")
	if v.refs--; v.refs > 0 {
		return
	}
	for _, sub := range v.subviews {
		s.objects[sub].superview = 0
		s.Release(sub)
	}
	for _, a := range v.associations {
		if a.policy == ObjCAssociationRetain && a.value != 0 {
			s.Release(a.value)
		}
	}
}

func (s *views) InitBox(bounds NSRect) uintptr {
	box := s.add("box", -1)
	s.set(box, "InitBox", bounds)
	return box
}
func (s *views) SetBoxType(box uintptr, v uint64)         { s.set(box, "SetBoxType", v) }
func (s *views) SetTransparent(box uintptr, v bool)       { s.set(box, "SetTransparent", v) }
func (s *views) SetBorderWidth(box uintptr, v float64)    { s.set(box, "SetBorderWidth", v) }
func (s *views) SetFillColor(box, v uintptr)              { s.set(box, "SetFillColor", v) }
func (s *views) SetWantsLayer(id uintptr, v bool)         { s.set(id, "SetWantsLayer", v) }
func (s *views) SetAutoresizingMask(id uintptr, v uint64) { s.set(id, "SetAutoresizingMask", v) }

func (s *views) InitGlassEffectView(_ NSRect, tag int64) uintptr {
	if s.glassPtr == 1 {
		return 0
	}
	return s.add("glass", tag)
}
func (s *views) GlassContentView(uintptr) uintptr { return s.content }

func (s *views) AddSubview(parent, child uintptr) {
	s.insert(parent, child, len(s.on(parent, "AddSubview").subviews))
}
func (s *views) AddSubviewPositionedRelativeTo(parent, child uintptr, mode int64, to uintptr) {
	at := 0
	if to != 0 {
		at = slices.Index(s.on(parent, "AddSubview").subviews, to)
	} else if mode == NSWindowOrderingAbove {
		at = len(s.on(parent, "AddSubview").subviews)
	}
	if to != 0 && mode == NSWindowOrderingAbove {
		at++
	}
	s.insert(parent, child, at)
}
func (s *views) insert(parent, child uintptr, at int) {
	c, p := s.on(child, "added"), s.on(parent, "addSubview")
	c.refs++
	c.superview = parent
	p.subviews = slices.Insert(p.subviews, at, child)
}
func (s *views) RemoveFromSuperview(id uintptr) {
	v := s.on(id, "RemoveFromSuperview "+s.objects[id].kind)
	if v.superview == 0 {
		return
	}
	parent := s.objects[v.superview]
	parent.subviews = slices.DeleteFunc(parent.subviews, func(sub uintptr) bool { return sub == id })
	v.superview = 0
	s.Release(id)
	if s.onRemove != nil {
		s.onRemove(id)
	}
	s.on(id, "after RemoveFromSuperview") // AppKit goes on with the view
}
func (s *views) ViewWithTag(parent uintptr, tag int64) uintptr {
	for _, sub := range s.on(parent, "ViewWithTag").subviews {
		if s.objects[sub].tag == tag {
			return sub
		}
	}
	return 0
}
func (s *views) SetAssociatedObject(id uintptr, key string, value, policy uintptr) {
	v := s.on(id, "SetAssociatedObject")
	old := v.associations[key]
	if value != 0 && policy == ObjCAssociationRetain {
		s.Retain(value)
	}
	v.associations[key] = association{value, policy}
	if old.value != 0 && old.policy == ObjCAssociationRetain {
		s.Release(old.value)
	}
}
func (s *views) GetAssociatedObject(id uintptr, key string) uintptr {
	return s.on(id, "GetAssociatedObject").associations[key].value
}

// tree is what the container shows, from the back to the front.
func (s *views) tree(container uintptr) (kinds []string) {
	for _, sub := range s.objects[container].subviews {
		kinds = append(kinds, s.objects[sub].kind)
	}
	return kinds
}

// leftOver lists the living objects of a kind.
func (s *views) leftOver(kind string) (ids []uintptr) {
	for id, v := range s.objects {
		if v.kind == kind && v.refs > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func opaque() LiquidGlassOptions {
	o := DefaultLiquidGlassOptions()
	yes := true
	o.Opaque = &yes
	return o
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: %v, not %v", what, got, want)
	}
}

func TestBackgroundBox(t *testing.T) {
	s := newViews(t)
	box := createBackgroundBox(s, NSRect{Width: 100, Height: 80})
	check(t, "references", s.objects[box].refs, 1)
	check(t, "settings", s.objects[box].settings, map[string]any{
		"InitBox": NSRect{Width: 100, Height: 80}, "SetBoxType": 4, "SetTransparent": false, "SetBorderWidth": 0,
		"SetFillColor": 0x66, "SetWantsLayer": true, "SetAutoresizingMask": 18,
	})
	check(t, "calls", s.calls, []string{"InitBox", "SetBoxType", "SetTransparent", "SetBorderWidth", "SetFillColor", "SetWantsLayer", "SetAutoresizingMask"})
}

func TestBackgroundOwners(t *testing.T) {
	s := newViews(t)
	container := s.add("container", -1)
	page := s.add("page", -1)
	s.AddSubview(container, page)
	s.Release(page)
	apply := func() {
		t.Helper()
		if err := ApplyLiquidGlassMacOS(s, container, opaque()); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(want bool) {
		t.Helper()
		if ok, err := ClearLiquidGlassMacOS(s, container); ok != want || err != nil {
			t.Fatal(ok, err)
		}
	}

	apply()
	box := s.objects[container].associations[BackgroundViewKey]
	check(t, "association", box, association{s.leftOver("box")[0], 0x301})
	check(t, "tree", s.tree(container), "[box glass page]")
	check(t, "references of the box", s.objects[box.value].refs, 2) // superview and association
	check(t, "references of the glass", s.objects[s.leftOver("glass")[0]].refs, 1)

	remove(true)
	check(t, "tree after clear", s.tree(container), "[page]")
	check(t, "association after clear", s.objects[container].associations[BackgroundViewKey].value, 0)
	check(t, "boxes and glasses after clear", append(s.leftOver("box"), s.leftOver("glass")...), "[]")
	remove(false) // a second clear finds nothing

	// Upstream quirk: the second apply forgets the first box, and a clear takes only the last pair.
	apply()
	first := s.leftOver("box")[0]
	apply()
	check(t, "tree after two", s.tree(container), "[box glass box glass page]")
	check(t, "references of the forgotten box", s.objects[first].refs, 1)
	remove(true)
	check(t, "boxes after two and a clear", s.leftOver("box"), []uintptr{first})
	check(t, "tree after two and a clear", s.tree(container), "[box glass page]")

	// The window closes with the effect on it: the container is the last owner of all of it.
	apply()
	s.Release(container)
	for id, v := range s.objects {
		if v.refs != 0 {
			t.Errorf("%s %#x has %d references after the window closed", v.kind, id, v.refs)
		}
	}
}

// Code of the application that runs while the views are removed can clear the effect itself.
func TestBackgroundClearedInsideClear(t *testing.T) {
	for _, kind := range []string{"glass", "box"} {
		s := newViews(t)
		container := s.add("container", -1)
		if err := ApplyLiquidGlassMacOS(s, container, opaque()); err != nil {
			t.Fatal(err)
		}
		s.onRemove = func(id uintptr) {
			if s.objects[id].kind == kind {
				s.onRemove = nil
				if bg := getAssociatedBackgroundView(s, container); bg != 0 {
					s.RemoveFromSuperview(bg)
					clearAssociatedBackground(s, container)
					s.Release(bg)
				}
			}
		}
		if ok, err := ClearLiquidGlassMacOS(s, container); !ok || err != nil {
			t.Error(ok, err)
		}
		check(t, "left over", append(s.leftOver("box"), s.leftOver("glass")...), "[]")
	}
}

// Code of the application that runs while the content moves can replace the content view of the glass.
func TestGlassContentReplacedDuringMove(t *testing.T) {
	s := newViews(t)
	container, page := s.add("container", -1), s.add("page", -1)
	s.AddSubview(container, page)
	s.content = s.add("content", -1)
	s.onRemove = func(id uintptr) {
		if id == page {
			s.onRemove = nil
			s.Release(s.content)
		}
	}
	o := opaque()
	o.ContentView = page
	if err := ApplyLiquidGlassMacOS(s, container, o); err != nil {
		t.Fatal(err)
	}
	check(t, "content views left", s.leftOver("content"), "[]")
	check(t, "references of the page", s.objects[page].refs, 1) // of the test
}

func TestNoGlassLeavesNoBackground(t *testing.T) {
	s := newViews(t)
	container := s.add("container", -1)
	s.glassPtr = 1
	if err := ApplyLiquidGlassMacOS(s, container, opaque()); err == nil {
		t.Error("no error")
	}
	check(t, "left over", s.leftOver("box"), "[]")
	check(t, "association", s.objects[container].associations[BackgroundViewKey].value, 0)
}

func TestLiquidGlassAwayFromTheMainThread(t *testing.T) {
	s := newViews(t)
	container := s.add("container", -1)
	s.mainThread = false
	_, cleared := ClearLiquidGlassMacOS(s, container)
	for _, err := range []error{ApplyLiquidGlassMacOS(s, container, opaque()), cleared} {
		var e *Error
		if !errors.As(err, &e) || e.Kind != ErrNotMainThread {
			t.Errorf("%v", err)
		}
	}
	check(t, "calls", s.calls, "[]")
}

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// fakeAppKit is the part of AppKit that the package uses, with reference counts. Its log has the same
// lines as the one of testdata/upstream. It fails the test for a call on a freed object, a call outside an
// autorelease pool, a selector it does not know, and for an object that is left over at the end.
type fakeAppKit struct {
	t       testing.TB
	b       *Backend
	objects map[id]*object
	shared  map[string]id
	next    id
	numbers map[string]int
	pools   [][]id
	log     []string
	world   world

	offMainThread bool
	queue         []func() // of dispatchMain
	noButton      bool     // status items have no button
	noItem        bool     // the status bar gives no item
	badImages     bool     // no image can be made

	// during runs inside each call, before it returns.
	during func(call string)
	// open runs while a menu is open.
	open func()
}

// world is what the fake answers.
type world struct {
	Button   *[4]float64 `json:"button"`
	Window   *[4]float64 `json:"window"`
	Mouse    *[2]float64 `json:"mouse"`
	Scale    *float64    `json:"scale"`
	Height   *int        `json:"height"`
	NoWindow *bool       `json:"no_window"`
}

type object struct {
	name, class string
	refs        int // below zero for what is never freed
	// These are owned: of a status item (its menu only while that is open), of a button, and of a view.
	button, menu, image id
	views, areas        []id
	// These are not.
	window id
	number int
}

func newFake(t testing.TB) *fakeAppKit {
	f := &fakeAppKit{t: t, objects: map[id]*object{}, shared: map[string]id{}, numbers: map[string]int{}}
	f.b = newBackend(f)
	f.b.nsMenu = func(menu muda.ContextMenu) (uintptr, error) {
		m := menu.(*fakeMenu)
		if m.closed {
			return 0, muda.ErrClosed
		}
		if m.err != nil && *m.err != nil {
			return 0, *m.err
		}
		return uintptr(m.native), nil
	}
	must(t, json.Unmarshal([]byte(`{"button": [0, 0, 30, 22], "window": [900, 1000, 30, 24], "scale": 2,
		"mouse": [910, 1010], "height": 1024, "no_window": false}`), &f.world))
	t.Cleanup(func() {
		var left []string
		for _, o := range f.objects {
			if o.refs >= 0 {
				left = append(left, fmt.Sprintf("%s with %d references", o.name, o.refs))
			}
		}
		if slices.Sort(left); len(left)+len(f.b.targets)+len(f.pools) > 0 {
			t.Errorf("left over: %v, %d targets, %d pools", left, len(f.b.targets), len(f.pools))
		}
	})
	return f
}

func (f *fakeAppKit) make(class, name string, refs int) (id, *object) {
	f.next += 16
	f.objects[f.next] = &object{class: class, name: name, refs: refs}
	return f.next, f.objects[f.next]
}

func (f *fakeAppKit) numbered(kind string) string {
	f.numbers[kind]++
	return kind + strconv.Itoa(f.numbers[kind])
}

// sharedID returns the object of that name, which is never freed.
func (f *fakeAppKit) sharedID(name string) id {
	if f.shared[name] == 0 {
		f.shared[name], _ = f.make("shared", name, -1)
	}
	return f.shared[name]
}

func (f *fakeAppKit) isMainThread() bool { return !f.offMainThread }

func (f *fakeAppKit) dispatchMain(fn func()) { f.queue = append(f.queue, fn) }

// runQueue is the event loop of the main thread.
func (f *fakeAppKit) runQueue() {
	f.offMainThread = false
	for len(f.queue) > 0 {
		fn := f.queue[0]
		f.queue = f.queue[1:]
		fn()
	}
}

// elsewhere calls fn on another thread.
func (f *fakeAppKit) elsewhere(fn func()) {
	f.offMainThread = true
	defer func() { f.offMainThread = false }()
	fn()
}

// statusItem returns the status item of tray, 0 if it is hidden or closed, and keeps no owner.
func statusItem(t testing.TB, tray *trayicon.TrayIcon) id {
	t.Helper()
	item, err := NSStatusItem(tray)
	if err != nil && !errors.Is(err, trayicon.ErrClosed) {
		t.Errorf("NSStatusItem: %v", err)
	}
	defer item.Close()
	return id(item.Pointer())
}

func (f *fakeAppKit) pool(fn func()) {
	f.pools = append(f.pools, nil)
	defer func() {
		last := f.pools[len(f.pools)-1]
		f.pools = f.pools[:len(f.pools)-1]
		for _, o := range last {
			f.release(o)
		}
	}()
	fn()
}

func (f *fakeAppKit) autorelease(o id) id {
	f.pools[len(f.pools)-1] = append(f.pools[len(f.pools)-1], o)
	return o
}

func (f *fakeAppKit) constant(symbol string) id { return f.sharedID(symbol) }
func (f *fakeAppKit) class(name string) id      { return f.sharedID(name) }

func (f *fakeAppKit) get(o id, call string) *object {
	f.t.Helper()
	object := f.objects[o]
	if object == nil {
		f.t.Fatalf("%s on a freed or unknown object %d", call, o)
	}
	return object
}

func (f *fakeAppKit) retain(o id) {
	if o == 0 {
		return
	}
	if object := f.get(o, "retain"); object.refs >= 0 {
		object.refs++
	}
}

func (f *fakeAppKit) release(o id) {
	if o == 0 {
		return
	}
	object := f.get(o, "release")
	if object.refs < 0 {
		return
	}
	if object.refs--; object.refs > 0 {
		return
	}
	if object.class == classTrayTarget {
		f.b.nativeDealloc(o)
	}
	if object.class == classTrayTarget || object.class == "NSStatusItem" {
		f.log = append(f.log, object.name+" dealloc")
	}
	delete(f.objects, o)
	for _, owned := range slices.Concat(object.views, object.areas, []id{object.image, object.menu, object.button}) {
		f.release(owned)
	}
}

func (f *fakeAppKit) describe(arg any) string {
	float := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	switch arg := arg.(type) {
	case id:
		if arg == 0 {
			return "nil"
		}
		return f.get(arg, "argument").name
	case string:
		out, _ := json.Marshal(arg)
		return string(out)
	case []byte:
		img, err := png.Decode(bytes.NewReader(arg))
		if err != nil {
			f.t.Fatalf("not a PNG: %v", err)
		}
		pixels, ok := img.(*image.NRGBA)
		if !ok {
			f.t.Fatalf("the PNG is a %T", img)
		}
		hash := fnv.New64a()
		hash.Write(pixels.Pix)
		return fmt.Sprintf("%dx%d %x", img.Bounds().Dx(), img.Bounds().Dy(), hash.Sum64())
	case float64:
		return float(arg)
	case nsSize:
		return "{" + float(arg.width) + " " + float(arg.height) + "}"
	case nsRect:
		return "{" + float(arg.origin.x) + " " + float(arg.origin.y) + " " + float(arg.size.width) + " " + float(arg.size.height) + "}"
	case bool, int, uint64:
		return fmt.Sprint(arg)
	}
	f.t.Fatalf("argument of type %T", arg)
	return ""
}

func (f *fakeAppKit) record(call string) {
	f.log = append(f.log, call)
	if f.during != nil {
		f.during(call)
	}
}

// expect compares the calls since the last expect or take.
func (f *fakeAppKit) expect(want ...string) {
	f.t.Helper()
	if got := f.take(); !slices.Equal(got, want) {
		f.t.Errorf("native calls:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func (f *fakeAppKit) take() []string {
	log := f.log
	f.log = nil
	return log
}

// call does what AppKit does. The result is an id, or one of the types of the other send methods.
func (f *fakeAppKit) call(to id, s sel, args []any) any {
	f.t.Helper()
	if to == 0 {
		f.t.Fatalf("%s is sent to nil", s) // allowed, but nothing here needs it
	}
	o := f.get(to, string(s))
	if len(f.pools) == 0 {
		f.t.Errorf("%s %s outside a pool", o.name, s)
	}
	arg := func() id { return args[0].(id) }

	// Without a line in the log, or with one that says more.
	switch s {
	case "alloc":
		kind := map[string]string{"NSImage": "image", "NSTrackingArea": "area", classTrayTarget: "view"}[o.name]
		made, _ := f.make(o.name, f.numbered(kind), 1)
		return made
	case "count":
		return len(o.views)
	case "objectAtIndex:":
		return o.views[args[0].(int)]
	case "statusItemWithLength:":
		if f.noItem {
			return f.sharedID("item without a button")
		}
		button, buttonObject := f.make("NSStatusBarButton", f.numbered("button"), 1)
		buttonObject.window, _ = f.make("NSWindow", f.numbered("window"), -1)
		item, itemObject := f.make("NSStatusItem", f.numbered("item"), 1)
		itemObject.button = button
		f.record("bar statusItemWithLength: " + f.describe(args[0]) + " -> " + itemObject.name)
		return f.autorelease(item)
	}

	call := o.name + " " + string(s)
	for _, a := range args {
		call += " " + f.describe(a)
	}
	f.record(call)

	rect := func(v [4]float64) nsRect { return nsRect{nsPoint{v[0], v[1]}, nsSize{v[2], v[3]}} }
	switch s {
	case "systemStatusBar":
		return f.sharedID("bar")
	case "imageNamed:":
		if v, ok := args[0].(string); ok && v == "missing" {
			return id(0)
		}
		return f.sharedID("named image")
	case "size":
		return nsSize{width: 60, height: 30}
	case "copy":
		v, _ := f.make("NSImage", f.numbered("copy"), 1)
		return v
	case "setAutosaveName:", "removeStatusItem:", "initWithFrame:", "setFrame:", "setWantsLayer:", "setToolTip:", "setTitle:",
		"setImagePosition:", "highlight:", "setSize:", "setTemplate:", "initWithRect:options:owner:userInfo:":
		return to
	case "button":
		if f.noButton || o.class != "NSStatusItem" {
			return id(0)
		}
		return o.button
	case "setMenu:":
		f.retain(arg())
		old := o.menu
		o.menu = arg()
		f.release(old)
		return id(0)
	case "performClick:":
		if f.open != nil {
			f.open()
		}
		return id(0)
	case "initWithData:":
		if f.badImages {
			f.release(to)
			return id(0)
		}
		return to
	case "image":
		return o.image
	case "setImage:":
		f.retain(arg())
		old := o.image
		o.image = arg()
		f.release(old)
		return id(0)
	case "addSubview:":
		f.retain(arg())
		o.views = append(o.views, arg())
		return id(0)
	case "removeFromSuperview":
		for _, button := range f.objects {
			if i := slices.Index(button.views, to); i >= 0 && button.class == "NSStatusBarButton" {
				button.views = slices.Delete(button.views, i, i+1)
				f.release(to)
				break
			}
		}
		return id(0)
	case "trackingAreas":
		array, object := f.make("NSArray", "array", 1)
		object.views = slices.Clone(o.areas)
		for _, area := range o.areas {
			f.retain(area)
		}
		return f.autorelease(array)
	case "addTrackingArea:":
		f.retain(arg())
		o.areas = append(o.areas, arg())
		return id(0)
	case "removeTrackingArea:":
		i := slices.Index(o.areas, arg())
		o.areas = slices.Delete(o.areas, i, i+1)
		f.release(arg())
		return id(0)
	case "frame":
		if o.class == "NSWindow" {
			return rect(*f.world.Window)
		}
		return rect(*f.world.Button)
	case "window":
		if *f.world.NoWindow {
			return id(0)
		}
		return o.window
	case "backingScaleFactor":
		return *f.world.Scale
	case "mouseLocation":
		return nsPoint{f.world.Mouse[0], f.world.Mouse[1]}
	case "numberOfItems", "buttonNumber":
		return o.number
	}
	f.t.Fatalf("%s: unknown selector", call)
	return nil
}

func (f *fakeAppKit) send(to id, s sel, args ...any) id        { return f.call(to, s, args).(id) }
func (f *fakeAppKit) sendInt(to id, s sel, args ...any) int    { return f.call(to, s, args).(int) }
func (f *fakeAppKit) sendFloat(to id, s sel, a ...any) float64 { return f.call(to, s, a).(float64) }
func (f *fakeAppKit) sendPoint(to id, s sel, a ...any) nsPoint { return f.call(to, s, a).(nsPoint) }
func (f *fakeAppKit) sendSize(to id, s sel, a ...any) nsSize   { return f.call(to, s, a).(nsSize) }
func (f *fakeAppKit) sendRect(to id, s sel, a ...any) nsRect   { return f.call(to, s, a).(nsRect) }

func (f *fakeAppKit) superUpdateTrackingAreas(view id) {
	f.record(f.get(view, "updateTrackingAreas").name + " super updateTrackingAreas")
}

func (f *fakeAppKit) mainDisplayPixelsHigh() int {
	f.record("CGMainDisplayID")
	f.record("CGDisplayPixelsHigh 7")
	return *f.world.Height
}

// target returns the view of the last status item that has one.
func (f *fakeAppKit) target() id {
	return slices.Max(slices.Collect(maps.Keys(f.b.targets)))
}

// mouse sends an event to the view. Unlike NSWindow it does not hold the view.
func (f *fakeAppKit) mouse(target id, name sel, button int) {
	event, object := f.make("NSEvent", "event", 1)
	object.number = button
	object.window, _ = f.make("NSWindow", f.numbered("window"), -1)
	f.pool(func() { f.b.nativeMouse(target, name, event) })
	f.release(event)
}

// fakeMenu is a muda.ContextMenu.
type fakeMenu struct {
	f      *fakeAppKit
	native id
	owners *int
	err    *error // of NSMenu, for all owners
	closed bool
}

func (f *fakeAppKit) menu(name string) *fakeMenu {
	native, _ := f.make("NSMenu", name, 1)
	owners := 1
	return &fakeMenu{f: f, native: native, owners: &owners, err: new(error)}
}

func (m *fakeMenu) AsMenu() (*muda.Menu, bool)                      { return nil, false }
func (m *fakeMenu) AsSubmenu() (*muda.Submenu, bool)                { return nil, false }
func (m *fakeMenu) SnapshotHandle() muda.MenuSnapshotHandle         { return muda.MenuSnapshotHandle{} }
func (m *fakeMenu) Items() []muda.MenuItemKind                      { return nil }
func (m *fakeMenu) WithPlatform(func(muda.PlatformContainer)) error { return nil }

func (m *fakeMenu) CloneContextMenu() muda.ContextMenu {
	if m.closed {
		return nil
	}
	*m.owners++
	return &fakeMenu{f: m.f, native: m.native, owners: m.owners, err: m.err}
}

func (m *fakeMenu) Close() {
	if m.closed {
		m.f.t.Error("a menu was closed twice")
		return
	}
	m.closed = true
	if *m.owners--; *m.owners == 0 {
		m.f.release(m.native)
	}
}

func equal[T comparable](t testing.TB, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The handler can be set once per process, so there is one for all tests.
var onEvent func(trayicon.TrayIconEvent)

func init() {
	trayicon.SetTrayIconEventHandler(func(e trayicon.TrayIconEvent) {
		if onEvent != nil {
			onEvent(e)
		}
	})
}

func handle(t testing.TB, fn func(trayicon.TrayIconEvent)) {
	onEvent = fn
	t.Cleanup(func() { onEvent = nil })
}

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

// fakeAppKit is the part of AppKit that the package uses, with reference counts. It fails the test for a
// call on a freed object, a call outside an autorelease pool, a selector or argument it does not know,
// and for an object that is left over at the end.
type fakeAppKit struct {
	t       testing.TB
	b       *Backend
	objects map[id]*object
	names   map[string]id // classes, constants and shared objects
	next    id
	// numbered are the numbers of the menus that were ever complete.
	numbered map[uint32]bool
	numbers  map[string]int
	pools    [][]id
	log      []string
	queue    []func()

	offMainThread bool
	macOS13       bool // no section headers
	badImages     bool // no image can be made
	leaks         int  // objects that are left over because upstream leaks them

	// during runs inside each call that changes something, when its effect is there.
	during func(call string)
	// tracking runs while a context menu is open, and tells whether an item was selected.
	tracking func() bool
	items    []*PlatformMenuItem
	mouse    nsPoint
	screen   id
}

type object struct {
	name, class string
	refs        int // below zero for what is never freed
	held        int // the retains of such an object that were not released yet

	text                         string // of strings, attributed strings, and what an image is made of
	title, key                   string
	mask                         uint64
	action                       sel
	target                       id
	enabled, separator, template bool
	state                        int
	autoenables                  bool
	size                         nsSize
	secondary                    []nsRange // of an attributed string
	// These are owned.
	image, attributed, submenu id
	items                      []id
	// These are not.
	delegate id

	slots  map[string]id // of the application, owned
	window id
	pairs  []string
}

func newFake(t testing.TB) *fakeAppKit {
	f := &fakeAppKit{t: t, objects: map[id]*object{}, names: map[string]id{}, numbers: map[string]int{}, numbered: map[uint32]bool{}}
	f.b = newBackend(f)
	f.shared("app").slots = map[string]id{}
	f.objects[f.names["app"]].class = "NSApplication"
	t.Cleanup(func() {
		f.drain()
		f.pool(func() {
			for _, slot := range slices.Sorted(maps.Keys(f.objects[f.names["app"]].slots)) {
				f.set(&f.objects[f.names["app"]].slots, slot, 0)
			}
		})
		var left []string
		for _, o := range f.objects {
			if o.held > 0 && f.leaks == 0 {
				t.Errorf("%s is still held %d times", o.name, o.held)
			}
			if o.refs >= 0 {
				left = append(left, fmt.Sprintf("%s with %d references", o.name, o.refs))
			}
		}
		if len(left) != f.leaks {
			slices.Sort(left)
			t.Errorf("left over: %v, want %d", left, f.leaks)
		}
		if f.leaks == 0 && len(f.b.owners)+len(f.b.menuIDs) != 0 {
			t.Errorf("left over: %d owners, %d menu ids", len(f.b.owners), len(f.b.menuIDs))
		}
		for _, item := range f.items {
			if f.leaks == 0 && item.nsMenuItems != nil {
				t.Errorf("the platform item of %q was not closed", item.click.ID.Value)
			}
		}
		if len(f.pools) != 0 {
			t.Error("an autorelease pool is left over")
		}
	})
	return f
}

// fakeAppKit is a muda.PlatformBackend that knows which items it made.
func (f *fakeAppKit) NewMenu() (muda.PlatformMenu, error) { return f.b.NewMenu() }
func (f *fakeAppKit) AppName() (string, bool)             { return f.b.AppName() }
func (f *fakeAppKit) DispatchOnMainThread(fn func())      { f.b.DispatchOnMainThread(fn) }
func (f *fakeAppKit) NewMenuItem(a muda.MenuItemAction) muda.PlatformMenuItem {
	return f.record(f.b.NewMenuItem(a))
}
func (f *fakeAppKit) NewSubmenu(a muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	item, err := f.b.NewSubmenu(a)
	if err != nil {
		return nil, err
	}
	return f.record(item), nil
}

func (f *fakeAppKit) record(item muda.PlatformMenuItem) muda.PlatformMenuItem {
	f.items = append(f.items, item.(*PlatformMenuItem))
	return item
}

func (f *fakeAppKit) make(class, short string, refs int) (id, *object) {
	f.next += 16
	f.numbers[short]++
	o := &object{class: class, name: fmt.Sprintf("%s%d", short, f.numbers[short]), refs: refs, enabled: true}
	f.objects[f.next] = o
	return f.next, o
}

// shared returns the object of that name, which is never freed.
func (f *fakeAppKit) shared(name string) *object {
	return f.objects[f.sharedID(name)]
}

func (f *fakeAppKit) sharedID(name string) id {
	if o, ok := f.names[name]; ok {
		return o
	}
	o, object := f.make("shared", name, -1)
	object.name = name
	f.names[name] = o
	return o
}

func (f *fakeAppKit) isMainThread() bool     { return !f.offMainThread }
func (f *fakeAppKit) dispatchMain(fn func()) { f.queue = append(f.queue, fn) }

// drain is a turn of the main thread.
func (f *fakeAppKit) drain() {
	for len(f.queue) > 0 {
		fn := f.queue[0]
		f.queue = f.queue[1:]
		f.pool(fn)
	}
}

func (f *fakeAppKit) pool(fn func()) {
	f.pools = append(f.pools, nil)
	defer func() {
		last := f.pools[len(f.pools)-1]
		for _, o := range last {
			f.release(o)
		}
		f.pools = f.pools[:len(f.pools)-1]
	}()
	fn()
}

func (f *fakeAppKit) autorelease(o id) id {
	f.pools[len(f.pools)-1] = append(f.pools[len(f.pools)-1], o)
	return o
}

func (f *fakeAppKit) class(name string) id      { return f.sharedID("class " + name) }
func (f *fakeAppKit) constant(symbol string) id { return f.sharedID(symbol) }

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
	} else {
		object.held++
	}
}

func (f *fakeAppKit) release(o id) {
	if o == 0 {
		return
	}
	object := f.get(o, "release")
	if object.refs < 0 {
		if object.held--; object.held < 0 {
			f.t.Errorf("%s is released once too often", object.name)
		}
		return
	}
	if object.refs--; object.refs > 0 {
		return
	}
	switch object.class {
	case classMenuItem:
		f.b.nativeMenuItemDealloc(o)
	case classMenuDelegate:
		f.b.nativeMenuDelegateDealloc(o)
	}
	if object.class != "NSString" && object.class != "NSMutableDictionary" {
		f.log = append(f.log, object.name+" dealloc")
	}
	delete(f.objects, o)
	for _, other := range f.objects {
		if other.delegate == o {
			other.delegate = 0
		}
	}
	for _, owned := range append(object.items, object.image, object.attributed, object.submenu) {
		f.release(owned)
	}
}

// replace is a setter of an owned reference.
func (f *fakeAppKit) replace(slot *id, value id) {
	f.retain(value)
	old := *slot
	*slot = value
	f.release(old)
}

func (f *fakeAppKit) set(slots *map[string]id, name string, value id) {
	slot := (*slots)[name]
	f.replace(&slot, value)
	if slot == 0 {
		delete(*slots, name)
	} else {
		(*slots)[name] = slot
	}
}

func (f *fakeAppKit) string(s string) id {
	o, object := f.make("NSString", "string", 1)
	object.text = s
	return f.autorelease(o)
}

func (f *fakeAppKit) goString(o id) (string, bool) {
	if o == 0 {
		return "", false
	}
	return f.get(o, "goString").text, true
}

func (f *fakeAppKit) nameOf(o id) string {
	if o == 0 {
		return "nil"
	}
	return f.get(o, "argument").name
}

func (f *fakeAppKit) describe(arg any) string {
	switch arg := arg.(type) {
	case id:
		return f.nameOf(arg)
	case sel:
		if arg == "" {
			return "no action"
		}
		return string(arg)
	case string:
		return fmt.Sprintf("%q", arg)
	case []byte:
		img, err := png.Decode(bytes.NewReader(arg))
		if err != nil {
			f.t.Errorf("not a PNG: %v", err)
			return "?"
		}
		return fmt.Sprintf("%dx%d png", img.Bounds().Dx(), img.Bounds().Dy())
	case bool, int, uint64, float64, nsPoint, nsSize, nsRange:
		return fmt.Sprint(arg)
	}
	f.t.Fatalf("argument of type %T", arg)
	return ""
}

// expect compares the calls since the last expect or take. Reading a property is a call too.
func (f *fakeAppKit) expect(want ...string) {
	f.t.Helper()
	got := f.take()
	if !slices.Equal(got, want) {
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
	arg := func(i int) id {
		switch a := args[i].(type) {
		case id:
			return a
		case string:
			return f.string(a)
		}
		f.t.Fatalf("%s: argument %d is a %T", s, i, args[i])
		return 0
	}

	// Without an entry in the log.
	switch s {
	case "alloc":
		class := strings.TrimPrefix(o.name, "class ")
		short := map[string]string{
			"NSMenu": "menu", "NSMenuItem": "item", classMenuItem: "item", classMenuDelegate: "delegate",
			"NSImage": "image", "NSMutableAttributedString": "attributed", "NSAttributedString": "attributed",
		}[class]
		if short == "" {
			f.t.Fatalf("alloc of %s", class)
		}
		made, object := f.make(class, short, 1)
		object.autoenables = true
		return made
	case "sharedApplication":
		if o.name != "class NSApplication" {
			f.t.Fatalf("%s %s", o.name, s)
		}
		return f.names["app"]
	case "respondsToSelector:":
		return !f.macOS13 && args[0] == sel("sectionHeaderWithTitle:")
	case "isKindOfClass:":
		return "class "+o.class == f.get(args[0].(id), "class").name
	case "retainCount":
		return o.refs
	case "class":
		return f.class(o.class)
	}

	call := o.name + " " + string(s)
	if strings.HasPrefix(o.name, "class ") {
		call = strings.TrimPrefix(o.name, "class ") + " " + string(s)
	}
	for _, a := range args {
		call += " " + f.describe(a)
	}
	f.log = append(f.log, call)
	changed := func() any {
		if f.during != nil {
			f.during(call)
		}
		return id(0)
	}

	switch s {
	// Creation.
	case "init":
		return to
	case "initWithTitle:action:keyEquivalent:":
		o.title, o.action, o.key = args[0].(string), args[1].(sel), args[2].(string)
		o.mask = 1 << 20
		return to
	case "initWithString:":
		o.text = args[0].(string)
		return to
	case "initWithData:":
		img, err := png.Decode(bytes.NewReader(args[0].([]byte)))
		if err != nil || f.badImages {
			f.release(to)
			return id(0)
		}
		o.text = fmt.Sprint(img.Bounds().Max)
		return to
	case "separatorItem", "sectionHeaderWithTitle:":
		made, object := f.make("NSMenuItem", "item", 1)
		object.mask = 1 << 20
		if object.separator = s == "separatorItem"; !object.separator {
			object.title = args[0].(string)
		}
		return f.autorelease(made)
	case "dictionary":
		made, _ := f.make("NSMutableDictionary", "options", 1)
		return f.autorelease(made)
	case "imageNamed:":
		name := ""
		if symbol, ok := args[0].(id); ok {
			name = "NS" + strings.TrimPrefix(f.nameOf(symbol), "NSImageName")
		} else if name = args[0].(string); !strings.HasPrefix(name, "NS") {
			return id(0)
		}
		return f.sharedID(name + " image")
	case "menuFontOfSize:":
		return f.sharedID("menu font")
	case "secondaryLabelColor":
		return f.sharedID("secondary color")
	case "currentApplication":
		if o.name != "class NSRunningApplication" {
			f.t.Fatalf("%s %s", o.name, s)
		}
		return f.sharedID("running application")

	// Getters.
	case "title":
		return f.string(o.title)
	case "keyEquivalent":
		return f.string(o.key)
	case "localizedName":
		if o.text == "" {
			return id(0)
		}
		return f.string(o.text)
	case "keyEquivalentModifierMask":
		return int(o.mask)
	case "target":
		return o.target
	case "isEnabled":
		return f.isEnabled(to)
	case "isSeparatorItem":
		return o.separator
	case "autoenablesItems":
		return o.autoenables
	case "state":
		return o.state
	case "image":
		return o.image
	case "isTemplate":
		return o.template
	case "copy":
		img, obj := f.make("NSImage", "image", 1)
		obj.size, obj.template = o.size, o.template
		return img
	case "attributedTitle":
		return o.attributed
	case "submenu":
		return o.submenu
	case "delegate":
		return o.delegate
	case "numberOfItems":
		return len(o.items)
	case "itemAtIndex:":
		if i := args[0].(int); i < 0 || i >= len(o.items) {
			f.t.Fatalf("%s raises an exception", call)
		}
		return o.items[args[0].(int)]
	case "indexOfItem:":
		return slices.Index(o.items, args[0].(id))
	case "size":
		return o.size
	case "mainMenu", "windowsMenu", "helpMenu", "servicesMenu":
		return o.slots[string(s)]

	// Setters.
	case "setTitle:":
		o.title = args[0].(string)
		return changed()
	case "setKeyEquivalent:":
		o.key = args[0].(string)
		return changed()
	case "setKeyEquivalentModifierMask:":
		o.mask = args[0].(uint64)
		return changed()
	case "setTarget:":
		o.target = args[0].(id)
		return changed()
	case "setEnabled:":
		o.enabled = args[0].(bool)
		return changed()
	case "setState:":
		o.state = args[0].(int)
		return changed()
	case "setAutoenablesItems:":
		o.autoenables = args[0].(bool)
		return changed()
	case "setTemplate:":
		o.template = args[0].(bool)
		return changed()
	case "setSize:":
		o.size = args[0].(nsSize)
		return changed()
	case "setDelegate:":
		o.delegate = args[0].(id)
		f.numbered[f.b.menuIDs[o.delegate]] = true
		return changed()
	case "setImage:":
		f.replace(&o.image, args[0].(id))
		return changed()
	case "setAttributedTitle:":
		if f.replace(&o.attributed, args[0].(id)); o.attributed != 0 {
			o.title = f.objects[o.attributed].text
		}
		return changed()
	case "setSubmenu:":
		f.replace(&o.submenu, args[0].(id))
		o.action, o.target = "submenuAction:", args[0].(id)
		return changed()
	case "setMainMenu:", "setWindowsMenu:", "setHelpMenu:", "setServicesMenu:":
		name := string(s[3:4]) + string(s[4:len(s)-1])
		f.set(&o.slots, strings.ToLower(name[:1])+name[1:], args[0].(id))
		return changed()
	case "addItem:", "insertItem:atIndex:":
		item, position := args[0].(id), len(o.items)
		if len(args) > 1 {
			position = args[1].(int)
		}
		for _, other := range f.objects {
			if slices.Contains(other.items, item) {
				f.t.Fatalf("%s raises an exception: it is in %s", call, other.name)
			}
		}
		f.retain(item)
		o.items = slices.Insert(o.items, position, item)
		return changed()
	case "removeItemAtIndex:":
		item := o.items[args[0].(int)]
		o.items = slices.Delete(o.items, args[0].(int), args[0].(int)+1)
		f.release(item)
		return changed()
	case "cancelTrackingWithoutAnimation":
		return changed()
	case "addAttribute:value:range:":
		if r := args[2].(nsRange); r.location+r.length > utf16Len(o.text) {
			f.t.Fatalf("%s raises an exception", call)
		} else if f.nameOf(args[0].(id)) == "NSForegroundColorAttributeName" {
			if last := len(o.secondary) - 1; last >= 0 && o.secondary[last].location+o.secondary[last].length == r.location {
				o.secondary[last].length += r.length
			} else {
				o.secondary = append(o.secondary, r)
			}
		}
		return changed()
	case "setObject:forKey:":
		value, key := arg(0), arg(1)
		name, _ := f.goString(key)
		if name == "" {
			name = f.nameOf(key)
		}
		object := f.get(value, "value")
		text := object.text
		if object.class == "NSImage" {
			text += fmt.Sprint(object.size)
		}
		o.pairs = append(o.pairs, name+"="+text)
		f.retain(value)
		o.items = append(o.items, value)
		return changed()
	case "orderFrontStandardAboutPanel:":
		return changed()
	case "orderFrontStandardAboutPanelWithOptions:":
		f.log = append(f.log, f.get(args[0].(id), "options").pairs...)
		return changed()

	// Context menus.
	case "window":
		return o.window
	case "backingScaleFactor":
		return o.size.width
	case "frame", "visibleFrame":
		return nsRect{nsPoint{10, 20}, o.size}
	case "screen":
		return f.screen
	case "mouseLocation":
		return f.mouse
	case "convertPoint:toView:":
		return nsPoint{args[0].(nsPoint).x + 1, args[0].(nsPoint).y + 1}
	case "convertPoint:fromView:":
		return nsPoint{args[0].(nsPoint).x - 1, args[0].(nsPoint).y - 1}
	case "convertPointToScreen:":
		return nsPoint{args[0].(nsPoint).x + 100, args[0].(nsPoint).y + 100}
	case "convertPointFromScreen:":
		return nsPoint{args[0].(nsPoint).x - 100, args[0].(nsPoint).y - 100}
	case "popUpMenuPositioningItem:atLocation:inView:":
		return f.tracking != nil && f.tracking()
	}
	f.t.Fatalf("unknown selector: %s", call)
	return nil
}

// isEnabled tells false too if an item further up is disabled.
func (f *fakeAppKit) isEnabled(item id) bool {
	if !f.objects[item].enabled {
		return false
	}
	for menu, o := range f.objects {
		if !slices.Contains(o.items, item) {
			continue
		}
		for parent, o := range f.objects {
			if o.submenu == menu {
				return f.isEnabled(parent)
			}
		}
	}
	return true
}

func result[T any](f *fakeAppKit, to id, s sel, args []any) (out T) {
	f.t.Helper()
	out, ok := f.call(to, s, args).(T)
	if !ok {
		f.t.Fatalf("%s does not return a %T", s, out)
	}
	return out
}

func (f *fakeAppKit) send(to id, s sel, args ...any) id       { return result[id](f, to, s, args) }
func (f *fakeAppKit) sendBool(to id, s sel, args ...any) bool { return result[bool](f, to, s, args) }
func (f *fakeAppKit) sendInt(to id, s sel, args ...any) int   { return result[int](f, to, s, args) }
func (f *fakeAppKit) sendFloat(to id, s sel, args ...any) float64 {
	return result[float64](f, to, s, args)
}
func (f *fakeAppKit) sendPoint(to id, s sel, args ...any) nsPoint {
	return result[nsPoint](f, to, s, args)
}
func (f *fakeAppKit) sendSize(to id, s sel, args ...any) nsSize {
	return result[nsSize](f, to, s, args)
}
func (f *fakeAppKit) sendRect(to id, s sel, args ...any) nsRect {
	return result[nsRect](f, to, s, args)
}

// click is what AppKit does with a click on an NSMenuItem.
func (f *fakeAppKit) click(item id) {
	f.pool(func() {
		o := f.get(item, "click")
		if o.class != classMenuItem || o.target != item {
			f.t.Errorf("%s does not answer clicks", o.name)
			return
		}
		f.retain(item)
		defer f.release(item)
		switch o.action {
		case selCustomAction:
			f.b.nativeCustomAction(item)
		case selCustomShowAboutPanel:
			f.b.nativeCustomShowAboutPanel(item)
		default:
			f.t.Errorf("%s has the action %q", o.name, o.action)
		}
	})
}

// find returns the object with that name.
func (f *fakeAppKit) find(name string) id {
	f.t.Helper()
	for o, object := range f.objects {
		if object.name == name {
			return o
		}
	}
	f.t.Fatalf("no object %s", name)
	return 0
}

// show returns the items of an NSMenu, as "title [title title]".
func (f *fakeAppKit) show(menu id) string {
	var out []string
	for _, item := range f.get(menu, "show").items {
		o := f.objects[item]
		text := o.title
		if o.separator {
			text = "---"
		}
		if o.submenu != 0 {
			text += " [" + f.show(o.submenu) + "]"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func jsonString(s string) string {
	var out strings.Builder
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// logged checks that the messages that fn logs are these, with their attributes but for the stack.
func logged(t testing.TB, want string, fn func()) {
	t.Helper()
	var out strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		switch {
		case a.Key == slog.TimeKey:
			return slog.Attr{}
		case a.Key == "stack" && strings.Contains(a.Value.String(), "goroutine"):
			return slog.String(a.Key, "...")
		}
		return a
	}})))
	defer slog.SetDefault(old)
	fn()
	equal(t, "log", strings.TrimSpace(out.String()), want)
}

// made is for constructors that cannot fail here.
func made[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func newMenu(b muda.PlatformBackend) *muda.Menu { return made(muda.NewMenu(b)) }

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
var (
	events  []string
	onEvent func(id string)
)

func init() {
	muda.SetMenuEventHandler(func(e muda.MenuEvent) {
		if events = append(events, e.ID().Value); onEvent != nil {
			onEvent(e.ID().Value)
		}
	})
}

// receivedIDs returns the events that were sent since the last call.
func receivedIDs() []string {
	out := events
	events = nil
	return out
}

// itemsOf returns the native items of item, the oldest first.
func (b *Backend) itemsOf(t testing.TB, item muda.IsMenuItem) []id {
	kind := item.Kind()
	defer kind.Close()
	ref := kind.Platform()
	defer ref.Close()
	p, ok := ref.Item().(*PlatformMenuItem)
	if !ok {
		t.Fatal("not of this backend")
	}
	return byParent(p.nsMenuItems)
}

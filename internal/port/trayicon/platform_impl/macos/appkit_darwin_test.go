//go:build darwin && !ios

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/muda"
	mudamacos "github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/trayicon"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// The tests in this file use AppKit itself. Those without guitest.Require make no NSApplication and no
// status item, show nothing, and work without a window server.

// mainThread takes what has to run on the main thread. The tests are on others.
var mainThread = make(chan func())

func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case fn := <-mainThread:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

// mainTB stops the function on the main thread instead of the goroutine, which is not that of the test.
type mainTB struct{ testing.TB }

type stopped struct{}

func (t mainTB) FailNow() { t.Fail(); panic(stopped{}) }
func (t mainTB) Fatal(args ...any) {
	t.Helper()
	t.Error(args...)
	panic(stopped{})
}
func (t mainTB) Fatalf(format string, args ...any) {
	t.Helper()
	t.Errorf(format, args...)
	panic(stopped{})
}

func onMainThread(t *testing.T, fn func(t testing.TB, b *Backend)) {
	t.Helper()
	b, err := New()
	must(t, err)
	done := make(chan any)
	mainThread <- func() {
		defer func() { done <- recover() }()
		fn(mainTB{t}, b)
	}
	if r := <-done; r != nil {
		if _, ok := r.(stopped); !ok {
			t.Fatalf("panic: %v", r)
		}
		t.FailNow()
	}
	equal(t, "views left", len(b.targets), 0)
}

// view returns a view without a status item, which is nil to everything it asks it for.
func view(b *Backend, menu id) (view id) {
	view = b.newTrayTarget("t", menu, 0, true, true, nsRect{nsPoint{1, 2}, nsSize{30, 22}})
	return view
}

func TestClass(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		again, err := New()
		must(t, err)
		equal(t, "backend", again, b)
		b.kit.pool(func() {
			o := view(b, 0)
			equal(t, "frame", b.kit.sendRect(o, "frame"), nsRect{nsPoint{1, 2}, nsSize{30, 22}})
			for range 2 {
				b.kit.send(o, "updateTrackingAreas")
				areas := b.kit.send(o, "trackingAreas")
				equal(t, "tracking areas", b.kit.sendInt(areas, "count"), 1)
				area := b.kit.send(areas, "objectAtIndex:", 0)
				equal(t, "options", b.kit.sendInt(area, "options"), 0x283)
				equal(t, "owner", b.kit.send(area, "owner"), o)
			}
			// A nil event has no window.
			for name, kind := range map[sel]string{"mouseDown:": "Click", "mouseUp:": "Click", "rightMouseDown:": "Click",
				"rightMouseUp:": "Click", "mouseEntered:": "Enter", "mouseExited:": "Leave", "mouseMoved:": "Move"} {
				logged(t, `level=ERROR msg="trayicon: a mouse event without a window" event=`+kind, func() { b.kit.send(o, name, id(0)) })
			}
			for _, name := range []sel{"otherMouseDown:", "otherMouseUp:"} {
				logged(t, "", func() { b.kit.send(o, name, id(0)) })
			}
			b.kit.release(o)
		})
	})
}

// TestDealloc: the view gives its menu back, and dealloc reaches NSView, where an associated object goes.
func TestDealloc(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		associate, err := purego.Dlsym(purego.RTLD_DEFAULT, "objc_setAssociatedObject")
		must(t, err)
		b.kit.pool(func() {
			weak := b.kit.send(b.kit.class("NSPointerArray"), "weakObjectsPointerArray")
			alive := func() (n int) {
				b.kit.pool(func() { n = b.kit.sendInt(b.kit.send(weak, "allObjects"), "count") })
				return n
			}
			b.kit.pool(func() {
				menu := b.kit.send(b.kit.send(b.kit.class("NSMenu"), "alloc"), "init")
				companion := b.kit.send(b.kit.send(b.kit.class("NSObject"), "alloc"), "init")
				b.kit.send(weak, "addPointer:", menu)
				b.kit.send(weak, "addPointer:", companion)
				o := view(b, menu)
				b.kit.release(menu)
				const retain = 1
				purego.SyscallN(associate, uintptr(o), uintptr(weak), uintptr(companion), retain)
				b.kit.release(companion)
				equal(t, "alive", alive(), 2)
				b.kit.release(o)
			})
			equal(t, "alive", alive(), 0)
		})
	})
}

// TestArguments: what the fake cannot tell, how each type of argument and result gets to AppKit.
func TestArguments(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		b.kit.pool(func() {
			for in, want := range map[string]string{"": "", "a\x00b": "a\x00b", "Größe 🎉": "Größe 🎉", "\xff": "\uFFFD"} {
				data := b.kit.send(b.kit.send(b.kit.class("NSString"), "stringWithString:", in), "dataUsingEncoding:", uint64(4))
				equal(t, fmt.Sprintf("%q", in), string(objc.GoBytes(pureobjc.ID(data))), want)
			}
			data, err := (&PlatformIcon{rgba: trayicon.RgbaIcon{RGBA: make([]byte, 24), Width: 3, Height: 2}}).toPNG()
			must(t, err)
			image := b.kit.send(b.kit.send(b.kit.class("NSImage"), "alloc"), "initWithData:", data)
			b.kit.send(image, "setSize:", nsSize{4.5, 18})
			equal(t, "size", b.kit.sendRect(image, "alignmentRect").size, nsSize{4.5, 18})
			b.kit.send(image, "setTemplate:", true)
			equal(t, "template", pureobjc.Send[bool](pureobjc.ID(image), objc.Sel("isTemplate")), true)
			b.kit.release(image)
			value := b.kit.class("NSValue")
			rect := nsRect{nsPoint{1.5, -2}, nsSize{3, 4}}
			equal(t, "rectangle", b.kit.sendRect(b.kit.send(value, "valueWithRect:", rect), "rectValue"), rect)
			point := id(pureobjc.ID(value).Send(objc.Sel("valueWithPoint:"), objc.NSMakePoint(1.5, -2)))
			equal(t, "point", b.kit.sendPoint(point, "pointValue"), rect.origin)
			equal(t, "float", b.kit.sendFloat(b.kit.send(b.kit.class("NSNumber"), "numberWithDouble:", -1.25), "doubleValue"), -1.25)
			for _, name := range []string{"NSStatusBar", "NSEvent", "NSTrackingArea", classTrayTarget} {
				if b.kit.class(name) == 0 {
					t.Errorf("no class %s", name)
				}
			}
		})
	})
}

// liveScripts have a menu bar. "send" gives an event to the window of the button, so that AppKit finds the
// view: the numbers are the types left down and up, right down and up.
func liveScripts() (out [][]step) {
	menu := []step{{"new_menu", "m"}, {"add_item", "m"}, {"new_menu", "empty"}}
	add := func(steps ...step) { out = append(out, append(slices.Clone(menu), steps...)) }
	add(step{"tray", "t", attributes(nil)}, step{"icon", "t", []int{20, 10}}, step{"template", "t", true}, step{"title", "t", nil},
		step{"tooltip", "t", nil}, step{"icon", "t", nil}, step{"title", "t", "Größe 🎉"}, step{"icon_as", "t", []int{16, 16}, true},
		step{"visible", "t", false}, step{"rect", "t"}, step{"title", "t", "again"}, step{"visible", "t", true}, step{"rect", "t"},
		step{"tray", "u", attributes(map[string]any{"title": nil, "template": false})}, step{"close", "t"}, step{"rect", "u"})
	add(step{"tray", "t", attributes(nil)}, step{"send", "t", 1}, step{"send", "t", 2}, step{"send", "t", 3}, step{"send", "t", 4},
		step{"left", "t", false}, step{"send", "t", 1}, step{"send", "t", 2}, step{"menu", "t", "empty"}, step{"send", "t", 3},
		step{"send", "t", 4}, step{"menu", "t", nil}, step{"show", "t"}, step{"send", "t", 3})
	for _, method := range mouseMethods {
		add(step{"tray", "t", attributes(nil)}, step{"mouse", "t", method, 0}, step{"mouse", "t", "mouseUp:", 0})
	}
	for _, s := range []step{{"close", "t"}, {"visible", "t", false}, {"menu", "t", nil}, {"title", "t", "x"}, {"tray", "u", attributes(nil)}} {
		for _, when := range []string{"on_event", "on_open"} {
			add(step{"tray", "t", attributes(nil)}, step{when, []step{s}}, step{"send", "t", 1}, step{"send", "t", 2}, step{"rect", "t"})
		}
		add(step{"tray", "t", attributes(nil)}, step{"on_open", []step{s}}, step{"show", "t"}, step{"rect", "t"})
	}
	for i := range uint64(12) {
		script := randomScript(rand.New(rand.NewPCG(*seed+i, 26)), 30)
		out = append(out, slices.DeleteFunc(script, func(s step) bool { return s[0] == "world" || s[0] == "track" }))
	}
	return out
}

// live is the part of the Rust program that has a menu bar.
type live struct {
	*scriptRunner
	kit     realAppKit
	menus   map[string]*muda.Submenu
	items   map[string][]*muda.MenuItem
	log     []string
	pending bool
}

func newLive(t testing.TB, b *Backend) *live {
	l := &live{scriptRunner: newScriptRunner(t, b), menus: map[string]*muda.Submenu{}, items: map[string][]*muda.MenuItem{}}
	menus, err := mudamacos.New()
	must(t, err)
	l.scriptRunner.log = func(line string) { l.log = append(l.log, line) }
	l.nameOf = func(id) any { return true }
	l.special = func(s step) (any, bool) {
		name := s.str(1)
		switch s.str(0) {
		case "new_menu":
			m, err := muda.NewSubmenu(menus, name, true)
			must(t, err)
			l.menus[name], l.scriptRunner.menus[name] = m, m
		case "add_item":
			item := muda.NewMenuItem(menus, "x", true, nil)
			must(t, l.menus[name].Append(item))
			l.items[name] = append(l.items[name], item)
		case "remove_item":
			if n := len(l.items[name]); n > 0 {
				must(t, l.menus[name].Remove(l.items[name][n-1]))
				l.items[name][n-1].Close()
				l.items[name] = l.items[name][:n-1]
			}
		case "mouse", "send":
			tray := l.trays[name]
			if tray == nil {
				return "closed", true
			}
			item := statusItem(l.t, tray)
			if item == 0 {
				return "hidden", true
			}
			view := l.view(item)
			l.kit.pool(func() {
				if s.str(0) == "send" {
					l.kit.send(l.kit.send(view, "window"), "sendEvent:", l.event(view, uint64(s[2].(float64))))
					return
				}
				const otherMouseDown = 25
				event := l.event(view, otherMouseDown)
				l.kit.retain(view) // as in NSWindow
				l.kit.send(view, sel(s.str(2)), event)
				l.kit.release(view)
			})
		default:
			return nil, false
		}
		return nil, true
	}
	return l
}

func className(o id) string {
	return objc.GoString(pureobjc.ID(o).Send(objc.Sel("className")))
}

func (l *live) view(item id) (view id) {
	l.kit.pool(func() {
		views := l.kit.send(l.kit.send(item, "button"), "subviews")
		for i := range l.kit.sendInt(views, "count") {
			if v := l.kit.send(views, "objectAtIndex:", i); className(v) == classTrayTarget {
				view = v
				return
			}
		}
		l.t.Fatal("the button has no view")
	})
	return view
}

func (l *live) event(view id, kind uint64) id {
	window := l.kit.send(view, "window")
	size := l.kit.sendRect(window, "frame").size
	return id(pureobjc.ID(l.kit.class("NSEvent")).Send(
		objc.Sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		kind, objc.NSMakePoint(size.width/2, size.height/2), uint64(0), 0.0, l.kit.sendInt(window, "windowNumber"),
		pureobjc.ID(0), 0, 1, float32(1)))
}

// look runs the steps of on_open and closes the menu, if one is open, and comes again.
func (l *live) look() {
	time.AfterFunc(400*time.Millisecond, func() {
		objc.DispatchMainAsync(func() {
			if !l.pending {
				return
			}
			l.kit.pool(func() {
				mode := l.kit.send(l.kit.send(l.kit.class("NSRunLoop"), "currentRunLoop"), "currentMode")
				if mode != 0 && objc.GoString(pureobjc.ID(mode)) == "NSEventTrackingRunLoopMode" {
					l.log = append(l.log, "a menu is open")
					l.opened()
				}
				for _, m := range l.menus {
					if nsMenu, err := mudamacos.NSMenu(m); err == nil {
						l.kit.send(id(nsMenu), "cancelTracking")
					}
				}
			})
			l.look()
		})
	})
}

// read is what macOS has of every tray icon.
func (l *live) read() any {
	soon := l.kit.send(l.kit.class("NSDate"), "dateWithTimeIntervalSinceNow:", 0.15)
	l.kit.send(l.kit.send(l.kit.class("NSRunLoop"), "currentRunLoop"), "runUntilDate:", soon)
	out := []any{}
	text := func(o id) any {
		if o == 0 {
			return nil
		}
		return objc.GoString(pureobjc.ID(o))
	}
	is := func(o id, s sel) bool { return pureobjc.Send[bool](pureobjc.ID(o), objc.Sel(string(s))) }
	for _, name := range slices.Sorted(maps.Keys(l.trays)) {
		tray := l.trays[name]
		item := statusItem(l.t, tray)
		if item == 0 {
			out = append(out, []any{name, "hidden"})
			continue
		}
		button := l.kit.send(item, "button")
		var image any
		if o := l.kit.send(button, "image"); o != 0 {
			size := objc.SendSize(pureobjc.ID(o), objc.Sel("size"))
			image = []any{(&fakeAppKit{t: l.t}).describe(nsSize{size.Width, size.Height}), is(o, "isTemplate")}
		}
		view := l.view(item)
		areas := l.kit.send(view, "trackingAreas")
		options := []int{}
		for i := range l.kit.sendInt(areas, "count") {
			options = append(options, l.kit.sendInt(l.kit.send(areas, "objectAtIndex:", i), "options"))
		}
		window := l.kit.send(button, "window")
		size := l.kit.sendRect(window, "frame").size
		hit := "nil"
		if o := pureobjc.ID(l.kit.send(window, "contentView")).Send(objc.Sel("hitTest:"), objc.NSMakePoint(size.width/2, size.height/2)); o != 0 {
			hit = className(id(o))
		}
		var rect any
		if r, ok, err := tray.Rect(); ok && err == nil {
			rect = r
		}
		frame := l.kit.sendRect(button, "frame")
		out = append(out, []any{name, map[string]any{
			"title": text(l.kit.send(button, "title")), "tooltip": text(l.kit.send(button, "toolTip")), "image": image,
			"position": l.kit.sendInt(button, "imagePosition"), "length": l.kit.sendFloat(item, "length"),
			"menu": l.kit.send(item, "menu") != 0, "highlighted": is(button, "isHighlighted"), "layer": is(view, "wantsLayer"),
			"covers": l.kit.sendRect(view, "frame").size == frame.size, "width": frame.size.width, "options": options,
			"hit": hit, "rect": rect,
		}})
	}
	return out
}

func (l *live) runScript(script []step, want []outcome) {
	n := 0
	do := func(s step) {
		var out, read any
		l.kit.pool(func() { out = l.run(s) })
		l.kit.pool(func() { read = l.read() })
		log := l.log
		if l.log = nil; log == nil {
			log = []string{}
		}
		if got, want := normal(l.t, outcome{[]any{out, read}, log}), normal(l.t, want[n]); got != want {
			l.t.Errorf("step %d, %v:\n  %s\nupstream:\n  %s", n, s, lines(got), lines(want))
		}
		n++
	}
	for _, s := range script {
		do(s)
	}
	for _, name := range slices.Sorted(maps.Keys(l.trays)) {
		do(step{"close", name})
	}
	equal(l.t, "steps", len(want), n)
	for name, m := range l.menus {
		for _, item := range l.items[name] {
			item.Close()
		}
		m.Close()
	}
}

// TestLiveScriptsMatchUpstream compares what macOS shows with what it shows for the published crate.
func TestLiveScriptsMatchUpstream(t *testing.T) {
	guitest.Require(t)
	if *reference == "" {
		t.Skip("needs -reference")
	}
	data, err := json.Marshal(liveScripts())
	must(t, err)
	var scripts [][]step
	must(t, json.Unmarshal(data, &scripts))
	var want [][]outcome
	ask(t, "live", scripts, &want)
	onMainThread(t, func(t testing.TB, b *Backend) {
		b.kit.pool(func() {
			app := b.kit.send(b.kit.class("NSApplication"), "sharedApplication")
			const accessory = 1
			b.kit.send(app, "setActivationPolicy:", accessory)
			b.kit.send(app, "finishLaunching")
		})
		for i, script := range scripts {
			l := newLive(t, b)
			l.pending = true
			l.look()
			l.runScript(script, want[i])
			l.pending = false
			if t.Failed() {
				t.Fatalf("script %d", i)
			}
			// The numbers in the logs are worth a look: clicks that get to the view, and menus that open.
			if text := normal(t, want[i]); i < 3 {
				t.Logf("script %d: %s", i, text)
			}
		}
	})
}

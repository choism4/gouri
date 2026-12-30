//go:build darwin && !ios

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// The tests in this file use AppKit itself. Those without guitest.Require make no NSApplication, show
// nothing, and work without a window server.

var (
	reference = flag.String("reference", "", "the program built from testdata/upstream, to compare random scripts with")
	seed      = flag.Uint64("seed", 1000, "seed of the first random script")
	scripts   = flag.Int("scripts", 100, "how many random scripts")
)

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
	equal(t, "owners left", len(b.owners), 0)
	equal(t, "delegates left", len(b.menuIDs), 0)
}

// realProbe is probe for realAppKit.
type realProbe struct {
	kit  realAppKit
	seen id // an NSPointerArray of weak references
}

func newRealProbe(b *Backend) *realProbe {
	p := &realProbe{}
	b.kit.pool(func() {
		p.seen = b.kit.send(b.kit.class("NSPointerArray"), "weakObjectsPointerArray")
		b.kit.retain(p.seen)
	})
	return p
}

func (p *realProbe) see(o id) {
	if !p.kit.sendBool(p.kit.send(p.seen, "allObjects"), "containsObject:", o) {
		p.kit.send(p.seen, "addPointer:", o)
	}
}

func (p *realProbe) alive() (n int) {
	p.kit.pool(func() { n = p.kit.sendInt(p.kit.send(p.seen, "allObjects"), "count") })
	return n
}

func (p *realProbe) className(o id) string {
	name, _ := p.kit.goString(p.kit.send(o, "className"))
	return name
}

func (p *realProbe) selName(o id) string {
	action := pureobjc.Send[pureobjc.SEL](pureobjc.ID(o), objc.Sel("action"))
	if action == 0 {
		return "-"
	}
	address, err := purego.Dlsym(purego.RTLD_DEFAULT, "NSStringFromSelector")
	if err != nil {
		panic(err)
	}
	name, _, _ := purego.SyscallN(address, uintptr(action))
	text, _ := p.kit.goString(id(name))
	return text
}

func (p *realProbe) imageName(o id) string {
	if name, ok := p.kit.goString(p.kit.send(o, "name")); ok {
		return jsonString(name)
	}
	return "null"
}

func (p *realProbe) styled(o id) string {
	text, _ := p.kit.goString(p.kit.send(o, "string"))
	out := jsonString(text)
	attribute := func(name string, i uintptr) (id, objc.NSRange) {
		r := new(objc.NSRange)
		value := pureobjc.ID(o).Send(objc.Sel("attribute:atIndex:effectiveRange:"), objc.NSString(name), i, unsafe.Pointer(r))
		return id(value), *r
	}
	for i := uintptr(0); i < uintptr(p.kit.sendInt(o, "length")); {
		color, r := attribute("NSColor", i)
		if color != 0 {
			same := p.kit.sendBool(color, "isEqual:", p.kit.send(p.kit.class("NSColor"), "secondaryLabelColor"))
			out += fmt.Sprintf("/%d+%d:%t", r.Location, r.Length, same)
		}
		if font, _ := attribute("NSFont", i); font == 0 {
			out += "/no font"
		}
		i = r.Location + r.Length
	}
	return out
}

// popup is World::popup of the Rust program.
func (p *realProbe) popup(w *world, name string, position any) any {
	const titled, buffered = uint64(1), uint64(2)
	window := id(pureobjc.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithContentRect:styleMask:backing:defer:"), objc.NSMakeRect(200, 200, 400, 300), titled, buffered, false))
	p.kit.send(window, "setReleasedWhenClosed:", false)
	p.kit.send(window, "orderFrontRegardless")
	view := p.kit.send(window, "contentView")
	menu := w.menu(name)
	nsMenu := native(menu)
	shown, asked := "", 0
	var look func()
	look = func() {
		time.Sleep(200 * time.Millisecond)
		objc.DispatchMainAsync(func() {
			p.kit.pool(func() {
				now := p.menuWindows()
				if asked++; asked == 25 || now != "" && now == shown {
					p.kit.send(nsMenu, "cancelTracking")
				} else {
					go look()
				}
				shown = now
			})
		})
	}
	go look()
	selected, err := ShowContextMenuForNSView(menu, uintptr(view), parsePosition(position))
	must(w.t, err)
	p.kit.send(window, "close")
	p.kit.release(window)
	if shown == "" {
		w.t.Error("no menu came on the screen")
	}
	return fmt.Sprintf("selected=%t at%s", selected, shown)
}

// menuWindows is the position and size of the menus of this process that are on the screen.
func (p *realProbe) menuWindows() (out string) {
	graphics, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	var list func(option, window uint32) id
	purego.RegisterLibFunc(&list, graphics, "CGWindowListCopyWindowInfo")
	const onScreenOnly, popUpMenuLevel = 1, 101
	windows := list(onScreenOnly, 0)
	defer p.kit.release(windows)
	for i := range p.kit.sendInt(windows, "count") {
		window := p.kit.send(windows, "objectAtIndex:", i)
		number := func(key string) int { return p.kit.sendInt(p.kit.send(window, "objectForKey:", key), "integerValue") }
		if number("kCGWindowOwnerPID") != os.Getpid() || number("kCGWindowLayer") != popUpMenuLevel {
			continue
		}
		bounds := p.kit.send(window, "objectForKey:", "kCGWindowBounds")
		for _, key := range []string{"X", "Y", "Width", "Height"} {
			out += fmt.Sprintf(" %v", p.kit.sendFloat(p.kit.send(bounds, "objectForKey:", key), "doubleValue"))
		}
		out += ";"
	}
	return out
}

// aboutPanel is World::about_panel of the Rust program.
func (p *realProbe) aboutPanel() (out []any) {
	process, _ := p.kit.goString(p.kit.send(p.kit.send(p.kit.class("NSProcessInfo"), "processInfo"), "processName"))
	add := func(what string, text id) {
		s, _ := p.kit.goString(text)
		out = append(out, what+" "+strings.ReplaceAll(s, process, "(process)"))
	}
	is := func(view id, class string) bool { return p.kit.sendBool(view, "isKindOfClass:", p.kit.class(class)) }
	var walk func(view id)
	walk = func(view id) {
		switch {
		case is(view, "NSTextField"):
			add("field", p.kit.send(view, "stringValue"))
		case is(view, "NSTextView"):
			add("text", p.kit.send(view, "string"))
		case is(view, "NSImageView"):
			if image := p.kit.send(view, "image"); image != 0 {
				size := p.kit.sendSize(image, "size")
				out = append(out, fmt.Sprintf("image %v %v", size.width, size.height))
			}
		}
		views := p.kit.send(view, "subviews")
		for i := range p.kit.sendInt(views, "count") {
			walk(p.kit.send(views, "objectAtIndex:", i))
		}
	}
	windows := p.kit.send(p.kit.send(p.kit.class("NSApplication"), "sharedApplication"), "windows")
	for i := range p.kit.sendInt(windows, "count") {
		window := p.kit.send(windows, "objectAtIndex:", i)
		if !p.kit.sendBool(window, "isVisible") {
			continue
		}
		out = append(out, "window "+p.className(window))
		walk(p.kit.send(window, "contentView"))
		p.kit.send(window, "close")
	}
	return out
}

func parsePosition(v any) dpi.Position {
	p, ok := v.([]any)
	if !ok {
		return nil
	}
	x, y := p[1].(float64), p[2].(float64)
	if p[0] == "physical" {
		return dpi.PhysicalPosition{X: int32(x), Y: int32(y)}
	}
	return dpi.LogicalPosition{X: x, Y: y}
}

func runOnAppKit(t *testing.T, script []step, want []outcome, live, withRefs bool) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		p := newRealProbe(b)
		defer b.kit.release(p.seen)
		w := newWorld(t, b, p)
		w.live, w.withRefs = live, withRefs
		runScript(t, w, script, want)
		if t.Failed() {
			return
		}
		// What such a script leaks has nothing to do with the next one.
		for item := range w.orphans {
			delete(b.owners, item)
		}
	})
}

// TestScriptsMatchUpstreamOnAppKit is TestScriptsMatchUpstream with AppKit. The reference counts are left
// out, because the recording is from another version of macOS.
func TestScriptsMatchUpstreamOnAppKit(t *testing.T) {
	var scripts [][]step
	var want [][]outcome
	readJSON(t, "testdata/scripts.json", &scripts)
	readJSON(t, "testdata/upstream_scripts.json", &want)
	for i, script := range scripts {
		t.Run(fmt.Sprint(i), func(t *testing.T) { runOnAppKit(t, script, want[i], false, false) })
	}
}

// ask runs the Rust program.
func ask(t *testing.T, mode string, input, output any) {
	t.Helper()
	data, err := json.Marshal(input)
	must(t, err)
	cmd := exec.Command(*reference, mode)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(data), &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", mode, err, stderr.String())
	}
	must(t, json.Unmarshal(out, output))
}

func compareWithReference(t *testing.T, mode string, scripts [][]step) {
	// The Go side gets what a file would have in it.
	data, err := json.Marshal(scripts)
	must(t, err)
	scripts = nil
	must(t, json.Unmarshal(data, &scripts))
	var want [][]outcome
	ask(t, mode, scripts, &want)
	steps, failed := 0, 0
	for i, script := range scripts {
		if !t.Run(fmt.Sprint(i), func(t *testing.T) {
			runOnAppKit(t, script, want[i], mode == "live", true)
			if mode != "live" {
				runOnFake(t, script, want[i]) // to know that the fake is like AppKit
			}
		}) {
			if failed++; failed == 5 {
				t.Fatal("and so on")
			}
		}
		steps += len(script)
	}
	t.Logf("%d scripts, %d steps", len(scripts), steps)
}

func randomScripts(live bool) (out [][]step) {
	for i := range uint64(*scripts) {
		out = append(out, randomScript(rand.New(rand.NewPCG(*seed+i, 20)), 60, live))
	}
	return out
}

// TestRandomScriptsMatchUpstream compares both sides on the same machine, with reference counts.
func TestRandomScriptsMatchUpstream(t *testing.T) {
	if *reference == "" {
		t.Skip("needs -reference")
	}
	compareWithReference(t, "scripts", append(scriptInputs(), randomScripts(false)...))
}

// TestLiveScriptsMatchUpstream does the same with a menu bar, the menus of the application and context
// menus.
func TestLiveScriptsMatchUpstream(t *testing.T) {
	guitest.Require(t)
	if *reference == "" {
		t.Skip("needs -reference")
	}
	compareWithReference(t, "live", append(liveInputs(), randomScripts(true)...))
}

// TestConstantsExist reads every constant and class whose name is in this package.
func TestConstantsExist(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		names := []string{"NSFontAttributeName", "NSForegroundColorAttributeName", "NSAboutPanelOptionApplicationName",
			"NSAboutPanelOptionApplicationVersion", "NSAboutPanelOptionVersion", "NSAboutPanelOptionApplicationIcon",
			"NSAboutPanelOptionCredits"}
		for kind := range muda.NativeIconRaw {
			names = append(names, namedImg(kind))
		}
		for _, name := range names {
			if text, ok := b.kit.goString(b.kit.constant(name)); !ok || text == "" {
				t.Errorf("no constant %s", name)
			}
		}
		if b.kit.constant("NSNoSuchConstant") != 0 {
			t.Error("a constant that does not exist has a value")
		}
		for _, name := range strings.Fields("NSMenu NSMenuItem NSImage NSColor NSFont NSEvent NSApplication " +
			"NSRunningApplication NSMutableDictionary NSAttributedString NSMutableAttributedString " + classMenuItem + " " + classMenuDelegate) {
			if b.kit.class(name) == 0 {
				t.Errorf("no class %s", name)
			}
		}
	})
}

func TestStringsKeepTheirBytes(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		b.kit.pool(func() {
			for in, want := range map[string]string{"": "", "a\x00b": "a\x00b", "Größe 🎉": "Größe 🎉", "\xff": "\uFFFD"} {
				if got, ok := b.kit.goString(id(nsString(in))); got != want || !ok {
					t.Errorf("%q became %q, %t", in, got, ok)
				}
			}
			if _, ok := b.kit.goString(0); ok {
				t.Error("nil is a string")
			}
		})
	})
}

// TestDeallocReachesTheSuperclass: an associated object goes in dealloc of NSObject.
func TestDeallocReachesTheSuperclass(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		associate, err := purego.Dlsym(purego.RTLD_DEFAULT, "objc_setAssociatedObject")
		must(t, err)
		for _, class := range []string{classMenuItem, classMenuDelegate} {
			p := newRealProbe(b)
			b.kit.pool(func() {
				o := b.kit.send(b.kit.send(b.kit.class(class), "alloc"), "init")
				companion := b.kit.send(b.kit.send(b.kit.class("NSObject"), "alloc"), "init")
				p.see(companion)
				const retain = 1
				purego.SyscallN(associate, uintptr(o), uintptr(p.seen), uintptr(companion), retain)
				b.kit.release(companion)
				equal(t, class+": companions", p.alive(), 1)
				b.kit.release(o)
			})
			equal(t, class+": companions", p.alive(), 0)
			b.kit.release(p.seen)
		}
	})
}

func TestDelegateClass(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		// Not every version of macOS knows the protocol at run time. The class is there without it too.
		must(t, registerClasses(b, "WithoutProtocol", func(string) *pureobjc.Protocol { return nil }))
		protocol := pureobjc.GetProtocol("NSMenuDelegate")
		for suffix, want := range map[string]bool{"": true, "WithoutProtocol": false} {
			class := b.kit.class(classMenuDelegate + suffix)
			if class == 0 || b.kit.class(classMenuItem+suffix) == 0 {
				t.Errorf("no classes %q", suffix)
			} else if protocol != nil && pureobjc.Send[bool](pureobjc.ID(class), objc.Sel("conformsToProtocol:"), protocol) != want {
				t.Errorf("%q: the delegate is an NSMenuDelegate: want %t", suffix, want)
			}
		}
		first, err := New()
		must(t, err)
		equal(t, "backend", first, b)
	})
}

func TestIconMuda022OnAppKit(t *testing.T) {
	guitest.Require(t)
	onMainThread(t, func(t testing.TB, b *Backend) {
		b.kit.pool(func() { checkModernMenuImages(t, b) })
	})
}

func TestStructsAndDispatch(t *testing.T) {
	onMainThread(t, func(t testing.TB, b *Backend) {
		b.kit.pool(func() {
			value := b.kit.class("NSValue")
			equal(t, "point", b.kit.sendPoint(b.kit.send(value, "valueWithPoint:", nsPoint{1.5, -2}), "pointValue"), nsPoint{1.5, -2})
			equal(t, "size", b.kit.sendSize(b.kit.send(value, "valueWithSize:", nsSize{3, 4.5}), "sizeValue"), nsSize{3, 4.5})
			data, err := (&PlatformIcon{rgba: muda.RgbaIcon{RGBA: make([]byte, 24), Width: 3, Height: 2}}).toPNG()
			must(t, err)
			image := b.kit.send(b.kit.send(b.kit.class("NSImage"), "alloc"), "initWithData:", data)
			equal(t, "rectangle", b.kit.sendRect(image, "alignmentRect"), nsRect{nsPoint{0, 0}, nsSize{3, 2}})
			b.kit.release(image)
			equal(t, "float", b.kit.sendFloat(b.kit.send(b.kit.class("NSDate"), "dateWithTimeIntervalSince1970:", 1.25), "timeIntervalSince1970"), 1.25)

			ran := false
			b.kit.dispatchMain(func() { ran = b.kit.isMainThread() })
			equal(t, "ran at once", ran, false)
			for range 20 {
				if soon := b.kit.send(b.kit.class("NSDate"), "dateWithTimeIntervalSinceNow:", 0.05); !ran {
					b.kit.send(b.kit.send(b.kit.class("NSRunLoop"), "currentRunLoop"), "runUntilDate:", soon)
				}
			}
			equal(t, "ran on the main thread", ran, true)
		})
	})
}

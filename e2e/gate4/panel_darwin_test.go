//go:build gate4 && darwin

package gate4

import (
	"bytes"
	"fmt"
	"runtime"
	"time"

	"github.com/ebitengine/purego"
)

func tracePanel(pid int) func(string) bool {
	lib := func(name string) uintptr {
		h, e := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if e != nil {
			panic(e)
		}
		return h
	}
	cg, cf, ax := lib("CoreGraphics"), lib("CoreFoundation"), lib("ApplicationServices")
	var count func(uintptr) int
	var at func(uintptr, int) uintptr
	var name func(int32, *byte, uint32) int32
	purego.RegisterLibFunc(&count, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&at, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&name, purego.RTLD_DEFAULT, "proc_name")
	var tap func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	var get func(uintptr, uint32) int64
	var counter func(int32, uint32) uint32
	var run func()
	var current func() uintptr
	var source func(uintptr, uintptr, int) uintptr
	var add func(uintptr, uintptr, uintptr)
	var str func(uintptr, string, uint32) uintptr
	var release func(uintptr)
	var create func(int32) uintptr
	var system func() uintptr
	var copyAttr func(uintptr, uintptr, *uintptr) int32
	var getPid func(uintptr, *int32) int32
	var desc func(uintptr) uintptr
	var printString func(uintptr, *byte, int, uint32) bool
	purego.RegisterLibFunc(&tap, cg, "CGEventTapCreate")
	purego.RegisterLibFunc(&get, cg, "CGEventGetIntegerValueField")
	purego.RegisterLibFunc(&counter, cg, "CGEventSourceCounterForEventType")
	purego.RegisterLibFunc(&run, cf, "CFRunLoopRun")
	purego.RegisterLibFunc(&current, cf, "CFRunLoopGetCurrent")
	purego.RegisterLibFunc(&source, cf, "CFMachPortCreateRunLoopSource")
	purego.RegisterLibFunc(&add, cf, "CFRunLoopAddSource")
	purego.RegisterLibFunc(&str, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&release, cf, "CFRelease")
	purego.RegisterLibFunc(&create, ax, "AXUIElementCreateApplication")
	purego.RegisterLibFunc(&system, ax, "AXUIElementCreateSystemWide")
	purego.RegisterLibFunc(&copyAttr, ax, "AXUIElementCopyAttributeValue")
	purego.RegisterLibFunc(&getPid, ax, "AXUIElementGetPid")
	purego.RegisterLibFunc(&desc, cf, "CFCopyDescription")
	purego.RegisterLibFunc(&printString, cf, "CFStringGetCString")
	const utf8 = 0x08000100
	now := func() string { return time.Now().Format("15:04:05.000") }
	go func() {
		runtime.LockOSThread()
		callback := purego.NewCallback(func(proxy uintptr, kind uint32, event, ref uintptr) uintptr {
			if (kind == 10 || kind == 11) && get(event, 9) == 53 {
				var buf [256]byte
				name(int32(get(event, 40)), &buf[0], 256)
				fmt.Printf("probe destination=%s\n", bytes.TrimRight(buf[:], "\x00"))
				fmt.Printf("probe %s tap type=%d source=%d target=%d app=%d\n", now(), kind, get(event, 41), get(event, 40), pid)
			}
			return event
		})
		port := tap(2, 1, 1, 1<<10|1<<11, callback, 0)
		fmt.Printf("probe tap available=%v pid=%d\n", port != 0, pid)
		if port == 0 {
			return
		}
		add(current(), source(0, port, 0), str(0, "kCFRunLoopDefaultMode", utf8))
		run()
	}()
	var hit func(uintptr, float32, float32, *uintptr) int32
	var value func(uintptr, int32, *[2]float64) bool
	var enabled func(uintptr) bool
	purego.RegisterLibFunc(&hit, ax, "AXUIElementCopyElementAtPosition")
	purego.RegisterLibFunc(&value, ax, "AXValueGetValue")
	purego.RegisterLibFunc(&enabled, cf, "CFBooleanGetValue")
	return func(phase string) bool {
		var refs []uintptr
		defer func() {
			for _, r := range refs {
				if r != 0 {
					release(r)
				}
			}
		}()
		attr := func(el uintptr, key string) uintptr {
			if el == 0 {
				return 0
			}
			k := str(0, key, utf8)
			defer release(k)
			var out uintptr
			if copyAttr(el, k, &out) != 0 {
				return 0
			}
			refs = append(refs, out)
			return out
		}
		text := func(v uintptr) string {
			if v == 0 {
				return "-"
			}
			d := v

			var b [512]byte
			if !printString(d, &b[0], len(b), utf8) {
				return "?"
			}
			return string(bytes.TrimRight(b[:], "\x00"))
		}
		id := func(el uintptr) int32 {
			var p int32
			if el != 0 {
				getPid(el, &p)
			}
			return p
		}
		app, sys := create(int32(pid)), system()
		defer release(app)
		defer release(sys)
		start := now()
		w := attr(app, "AXFocusedWindow")
		children := attr(w, "AXChildren")
		var cancel, under uintptr
		var pos, size [2]float64
		if children != 0 {
			for i := 0; i < count(children); i++ {
				child := at(children, i)
				if text(attr(child, "AXIdentifier")) == "CancelButton" {
					cancel = child
					break
				}
			}
		}
		xy, wh := attr(cancel, "AXPosition"), attr(cancel, "AXSize")
		if xy != 0 && wh != 0 && value(xy, 1, &pos) && value(wh, 2, &size) {
			hit(sys, float32(pos[0]+size[0]/2), float32(pos[1]+size[1]/2), &under)
			if under != 0 {
				defer release(under)
			}
		}
		b := attr(under, "AXEnabled")
		focus := attr(app, "AXFocusedUIElement")
		ok := id(under) == int32(pid) && text(attr(under, "AXIdentifier")) == "CancelButton" && b != 0 && enabled(b)
		fmt.Printf("probe %s %s app=%d cancel=%d pos=%v size=%v hit=%s/%d focus=%s/%d ok=%v counters=%d/%d end=%s\n", start, phase, pid, id(cancel), pos, size, text(attr(under, "AXIdentifier")), id(under), text(attr(focus, "AXRole")), id(focus), ok, counter(0, 10), counter(0, 11), now())
		return ok
	}
}

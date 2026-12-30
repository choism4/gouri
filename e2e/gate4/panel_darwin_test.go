//go:build gate4 && darwin

package gate4

import (
	"bytes"
	"fmt"
	"runtime"
	"time"

	"github.com/ebitengine/purego"
)

func tracePanel(pid int) func(string) {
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
	return func(phase string) {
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
		button := attr(w, "AXCancelButton")
		focus := attr(sys, "AXFocusedUIElement")
		if phase != "sent" && w != 0 {
			var tree string
			var walk func(uintptr, int)
			walk = func(node uintptr, depth int) {
				if depth > 6 || len(tree) > 1900 {
					return
				}
				children := attr(node, "AXChildren")
				if children == 0 {
					return
				}
				for i := 0; i < count(children) && i < 24; i++ {
					c := at(children, i)
					role := text(attr(c, "AXRole"))
					tree += fmt.Sprintf(" %d:%s(%d)", depth, role, id(c))
					if role == "AXButton" {
						enabled := attr(c, "AXEnabled")
						status := "-"
						if enabled != 0 {
							v := desc(enabled)
							status = text(v)
							release(v)
						}
						tree += "[" + text(attr(c, "AXTitle")) + "|" + text(attr(c, "AXIdentifier")) + "|" + status + "]"
					}
					if role == "AXGroup" || role == "AXSplitGroup" || role == "AXUnknown" || role == "AXLayoutArea" || role == "AXSheet" || role == "AXWindow" {
						walk(c, depth+1)
					}
				}
			}
			walk(w, 0)
			fmt.Printf("probe %s %s tree:%s appFocus=%s\n", now(), phase, tree, text(attr(attr(app, "AXFocusedUIElement"), "AXRole")))
		}
		fmt.Printf("probe %s %s window=%s cancel=%d enabled=%s focus=%d role=%s counters=%d/%d end=%s\n", start, phase, text(attr(w, "AXSubrole")), id(button), text(attr(button, "AXRole")), id(focus), text(attr(focus, "AXRole")), counter(0, 10), counter(0, 11), now())
	}
}

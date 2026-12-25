// Command display is an experiment: can a hosted macOS runner get a display with a second scale?
// It makes a virtual HiDPI display of the size of the real one and lets the real one mirror it.
// It changes the displays of the machine, so it refuses to run anywhere but on a hosted runner.
package main

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"runtime"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type size struct{ W, H float64 }
type rect struct{ X, Y, W, H float64 }

var (
	mainID       func() uint32
	bounds       func(uint32) rect
	activeList   func(uint32, *uint32, *uint32) int32
	copyMode     func(uint32) uintptr
	copyAllModes func(uint32, uintptr) uintptr
	modeW, modeH func(uintptr) uint64
	modePW       func(uintptr) uint64
	begin        func(*uintptr) int32
	complete     func(uintptr, uint32) int32
	mirror       func(uintptr, uint32, uint32) int32
	origin       func(uintptr, uint32, int32, int32) int32
	setMode      func(uintptr, uint32, uintptr, uintptr) int32
	arrayCount   func(uintptr) int64
	arrayAt      func(uintptr, int64) uintptr
	queueCreate  func(string, uintptr) uintptr
	dictCreate   func(uintptr, *uintptr, *uintptr, int64, uintptr, uintptr) uintptr
)

func load() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	cf, _ := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	sys, _ := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	for name, f := range map[string]any{"CGMainDisplayID": &mainID, "CGDisplayBounds": &bounds, "CGGetActiveDisplayList": &activeList,
		"CGDisplayCopyDisplayMode": &copyMode, "CGDisplayCopyAllDisplayModes": &copyAllModes, "CGDisplayModeGetWidth": &modeW,
		"CGDisplayModeGetHeight": &modeH, "CGDisplayModeGetPixelWidth": &modePW, "CGBeginDisplayConfiguration": &begin,
		"CGCompleteDisplayConfiguration": &complete, "CGConfigureDisplayMirrorOfDisplay": &mirror, "CGConfigureDisplayOrigin": &origin, "CGConfigureDisplayWithDisplayMode": &setMode} {
		purego.RegisterLibFunc(f, cg, name)
	}
	purego.RegisterLibFunc(&arrayCount, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&arrayAt, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&dictCreate, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&queueCreate, sys, "dispatch_queue_create")
	_ = unsafe.Pointer(nil)
}

func show(when string) {
	ids := make([]uint32, 8)
	var n uint32
	activeList(8, &ids[0], &n)
	fmt.Printf("%s: main %d, %d active\n", when, mainID(), n)
	for _, id := range ids[:n] {
		m := copyMode(id)
		if m == 0 {
			fmt.Printf("   %d has no mode\n", id)
			continue
		}
		fmt.Printf("   %d bounds %v, mode %dx%d, %d pixels wide: scale %.2f\n", id, bounds(id), modeW(m), modeH(m), modePW(m), float64(modePW(m))/float64(modeW(m)))
	}
	file := os.TempDir() + "/shot.png"
	if out, err := exec.Command("/usr/sbin/screencapture", "-x", file).CombinedOutput(); err != nil {
		fmt.Printf("   screencapture: %v %s\n", err, out)
		return
	}
	if f, err := os.Open(file); err == nil {
		if c, err := png.DecodeConfig(f); err == nil {
			fmt.Printf("   a screenshot has %dx%d pixels\n", c.Width, c.Height)
		}
		f.Close()
	}
}

func configure(what string, f func(uintptr) int32) {
	var c uintptr
	if e := begin(&c); e != 0 {
		fmt.Printf("%s: begin says %d\n", what, e)
		return
	}
	e := f(c)
	fmt.Printf("%s: %d, complete %d\n", what, e, complete(c, 0)) // 0: only while this program lives
}

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		fmt.Println("REFUSED: this changes the displays; it only runs on a hosted runner")
		os.Exit(1)
	}
	runtime.LockOSThread()
	load()
	show("before")
	real := mainID()
	b := bounds(real)
	sel, class := objc.RegisterName, objc.GetClass
	alloc := func(c string) objc.ID { return objc.ID(class(c)).Send(sel("alloc")) }
	d := alloc("CGVirtualDisplayDescriptor").Send(sel("init"))
	d.Send(sel("setQueue:"), queueCreate("gouri.display", 0))
	d.Send(sel("setName:"), objc.ID(class("NSString")).Send(sel("stringWithUTF8String:"), "Second scale"))
	w, h := uint32(b.W), uint32(b.H)
	d.Send(sel("setMaxPixelsWide:"), 2*w)
	d.Send(sel("setMaxPixelsHigh:"), 2*h)
	d.Send(sel("setSizeInMillimeters:"), size{b.W / 4, b.H / 4})
	d.Send(sel("setProductID:"), uint32(0x1234))
	d.Send(sel("setVendorID:"), uint32(0x3456))
	d.Send(sel("setSerialNum:"), uint32(1))
	v := alloc("CGVirtualDisplay").Send(sel("initWithDescriptor:"), d)
	if v == 0 {
		fmt.Println("no virtual display")
		os.Exit(1)
	}
	modes := objc.ID(class("NSMutableArray")).Send(sel("array"))
	for _, k := range []uint32{2, 1} {
		modes.Send(sel("addObject:"), alloc("CGVirtualDisplayMode").Send(sel("initWithWidth:height:refreshRate:"), k*w, k*h, float64(60)))
	}
	s := alloc("CGVirtualDisplaySettings").Send(sel("init"))
	s.Send(sel("setHiDPI:"), uint32(1))
	s.Send(sel("setModes:"), modes)
	id := objc.Send[uint32](v, sel("displayID"))
	fmt.Printf("virtual display %d, settings taken: %v\n", id, objc.Send[bool](v, sel("applySettings:"), s))
	time.Sleep(2 * time.Second)
	show("with the virtual display")
	key, _ := purego.Dlsym(purego.RTLD_DEFAULT, "kCGDisplayShowDuplicateLowResolutionModes")
	yes, _ := purego.Dlsym(purego.RTLD_DEFAULT, "kCFBooleanTrue")
	k, t := *(*uintptr)(unsafe.Pointer(key)), *(*uintptr)(unsafe.Pointer(yes))
	find := func(id uint32, say bool) (hidpi uintptr) {
		all := copyAllModes(id, dictCreate(0, &k, &t, 1, 0, 0))
		if all == 0 {
			fmt.Println("   no list of modes for", id)
			return 0
		}
		for i := range arrayCount(all) {
			m := arrayAt(all, i)
			if say {
				fmt.Printf("   %d offers %dx%d with %d pixels across\n", id, modeW(m), modeH(m), modePW(m))
			}
			if modeW(m) == uint64(w) && modeH(m) == uint64(h) && modePW(m) == 2*uint64(w) {
				hidpi = m
			}
		}
		return hidpi
	}
	find(real, true)
	hidpi := find(id, true)
	if hidpi == 0 {
		fmt.Println("no mode with a scale of 2")
	}
	state := func() string {
		out := ""
		ids := make([]uint32, 8)
		var n uint32
		activeList(8, &ids[0], &n)
		for _, d := range ids[:n] {
			m := copyMode(d)
			if m == 0 {
				out += fmt.Sprintf(" [%d no mode]", d)
				continue
			}
			out += fmt.Sprintf(" [%d %dx%d scale %.0f at %v]", d, modeW(m), modeH(m), float64(modePW(m))/float64(modeW(m)), bounds(d))
		}
		return fmt.Sprintf("main %d%s", mainID(), out)
	}
	step := func(what string, option uint32, f func(c uintptr) int32) {
		var c uintptr
		if e := begin(&c); e != 0 {
			fmt.Println("  ", what, "begin", e)
			return
		}
		e := f(c)
		done := complete(c, option)
		last := ""
		fmt.Printf("   %s: %d, %d\n", what, e, done)
		for i := range 25 {
			if now := state(); now != last {
				fmt.Printf("      %4d ms %s\n", i*100, now)
				last = now
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	mirrorIt := func(c uintptr) int32 { return mirror(c, real, id) }
	modeIt := func(c uintptr) int32 { return setMode(c, id, hidpi, 0) }
	both := func(a, b func(uintptr) int32) func(uintptr) int32 {
		return func(c uintptr) int32 { return a(c)*10000 + b(c) }
	}
	end := func() {
		step("end", 0, func(c uintptr) int32 { return mirror(c, real, 0) + 10000*mirror(c, id, 0) })
	}
	for option := range uint32(2) {
		fmt.Println("== mode, mirror, mode again; option", option)
		step("mode", option, modeIt)
		step("mirror", option, mirrorIt)
		step("mode", option, modeIt)
		if m := find(id, true); m != 0 {
			step("mode from the new list", option, func(c uintptr) int32 { return setMode(c, id, m, 0) })
		}
		end()
		fmt.Println("== mirror and mode in one step; option", option)
		step("both", option, both(mirrorIt, modeIt))
		end()
		fmt.Println("== mode and mirror in one step; option", option)
		step("both", option, both(modeIt, mirrorIt))
		end()
	}
	fmt.Println("== the virtual one mirrors the real one, its mode set")
	step("mirror", 0, func(c uintptr) int32 { return mirror(c, id, real) })
	step("mode", 0, modeIt)
	end()
	fmt.Println("== beside each other, the virtual one is the main one")
	step("origin", 0, func(c uintptr) int32 {
		return modeIt(c) + 10000*origin(c, id, 0, 0) + 100000000*origin(c, real, int32(w), 0)
	})
	step("mirror from there", 0, mirrorIt)
	end()
	v.Send(sel("release"))
	time.Sleep(2 * time.Second)
	show("after")
}

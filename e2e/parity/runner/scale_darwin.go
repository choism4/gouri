//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Hosted macOS runners have one display at 1x. CGVirtualDisplay, a private class of CoreGraphics that apps for
// virtual displays use, adds one with a scale of 2 and the same size in points. While the real display mirrors it,
// the windows of the app are where they were, on a display with another scale.
//
// The display and the mirroring live no longer than this process, whatever happens to it.

type cgSize struct{ W, H float64 }
type cgRect struct{ X, Y, W, H float64 }

type displays struct {
	main             func() uint32
	bounds           func(id uint32) cgRect
	mode             func(id uint32) uintptr
	modes            func(id uint32, options uintptr) uintptr
	width, height    func(mode uintptr) uint64
	pixels           func(mode uintptr) uint64
	releaseMode      func(mode uintptr)
	begin            func(config *uintptr) int32
	complete         func(config uintptr, option uint32) int32
	mirror           func(config uintptr, id, master uint32) int32
	setMode          func(config uintptr, id uint32, mode, options uintptr) int32
	count            func(array uintptr) int
	item             func(array uintptr, i int) uintptr
	dictionary       func(allocator uintptr, keys, values *uintptr, n int, keyCalls, valueCalls uintptr) uintptr
	queue            func(label string, attributes uintptr) uintptr
	duplicates, True uintptr
}

func loadDisplays() (*displays, error) {
	d := &displays{}
	for path, names := range map[string]map[string]any{
		"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics": {
			"CGMainDisplayID": &d.main, "CGDisplayBounds": &d.bounds, "CGDisplayCopyDisplayMode": &d.mode, "CGDisplayCopyAllDisplayModes": &d.modes,
			"CGDisplayModeGetWidth": &d.width, "CGDisplayModeGetHeight": &d.height, "CGDisplayModeGetPixelWidth": &d.pixels,
			"CGDisplayModeRelease": &d.releaseMode, "CGBeginDisplayConfiguration": &d.begin, "CGCompleteDisplayConfiguration": &d.complete,
			"CGConfigureDisplayMirrorOfDisplay": &d.mirror, "CGConfigureDisplayWithDisplayMode": &d.setMode},
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation": {
			"CFArrayGetCount": &d.count, "CFArrayGetValueAtIndex": &d.item, "CFDictionaryCreate": &d.dictionary},
		"/usr/lib/libSystem.B.dylib": {"dispatch_queue_create": &d.queue},
	} {
		lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return nil, err
		}
		for name, f := range names {
			purego.RegisterLibFunc(f, lib, name)
		}
	}
	for name, value := range map[string]*uintptr{"kCGDisplayShowDuplicateLowResolutionModes": &d.duplicates, "kCFBooleanTrue": &d.True} {
		at, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
		if err != nil {
			return nil, err
		}
		*value = deref(at)
	}
	return d, nil
}

func (d *displays) configure(what string, change func(config uintptr) int32) error {
	const onlyThisProcess = 0
	var c uintptr
	if rc := d.begin(&c); rc != 0 {
		return fmt.Errorf("%s: CGBeginDisplayConfiguration returned %d", what, rc)
	}
	if rc := change(c); rc != 0 {
		return fmt.Errorf("%s: error %d", what, rc)
	}
	if rc := d.complete(c, onlyThisProcess); rc != 0 {
		return fmt.Errorf("%s: CGCompleteDisplayConfiguration returned %d", what, rc)
	}
	return nil
}

// scale is the scale of the main display, 0 if it has no mode at the moment.
func (d *displays) scale() float64 {
	m := d.mode(d.main())
	if m == 0 {
		return 0
	}
	defer d.releaseMode(m)
	return float64(d.pixels(m)) / float64(d.width(m))
}

// settles waits until the main display has the scale, and then for the apps to hear of it.
func (d *displays) settles(want float64) error {
	for range 50 {
		if d.scale() == want {
			time.Sleep(1500 * time.Millisecond)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the main display is at scale %v, want %v", d.scale(), want)
}

// changeScale raises the scale of the main display from 1 to 2 and returns how to put it back; that function
// checks that the old scale is really in effect.
func changeScale() (func() error, error) {
	if err := mayDrive(os.Getenv); err != nil {
		return nil, err // also when a test calls it by mistake on the Mac of a developer
	}
	d, err := loadDisplays()
	if err != nil {
		return nil, err
	}
	real, was := d.main(), d.scale()
	if was != 1 {
		return nil, constraint{fmt.Sprintf("the display is at scale %v already", was)}
	}
	size := d.bounds(real)
	virtual, object, err := d.add(size)
	if err != nil {
		return nil, err
	}
	restore := func() error {
		err := d.configure("stop mirroring", func(c uintptr) int32 { return d.mirror(c, real, 0) })
		object.Send(objc.RegisterName("release"))
		return errors.Join(err, d.settles(was))
	}
	if err := d.configure("mirror the virtual display", func(c uintptr) int32 { return d.mirror(c, real, virtual) }); err != nil {
		return restore, err
	}
	// Mirroring picks a mode that suits both, which has a scale of 1.
	mode, err := d.double(virtual, size)
	if err != nil {
		return restore, err
	}
	if err := d.configure("set the scale", func(c uintptr) int32 { return d.setMode(c, virtual, mode, 0) }); err != nil {
		return restore, err
	}
	return restore, d.settles(2)
}

// add makes a virtual display with the size of b in points and twice the pixels.
func (d *displays) add(b cgRect) (uint32, objc.ID, error) {
	sel := objc.RegisterName
	alloc := func(class string) objc.ID { return objc.ID(objc.GetClass(class)).Send(sel("alloc")) }
	descriptor := alloc("CGVirtualDisplayDescriptor").Send(sel("init"))
	if descriptor == 0 {
		return 0, 0, constraint{"this macOS has no CGVirtualDisplay; there is no second scale to move to"}
	}
	defer descriptor.Send(sel("release"))
	w, h := uint32(b.W), uint32(b.H)
	descriptor.Send(sel("setQueue:"), d.queue("parity.display", 0))
	descriptor.Send(sel("setName:"), objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), "Parity"))
	descriptor.Send(sel("setMaxPixelsWide:"), 2*w)
	descriptor.Send(sel("setMaxPixelsHigh:"), 2*h)
	descriptor.Send(sel("setSizeInMillimeters:"), cgSize{b.W / 4, b.H / 4})
	descriptor.Send(sel("setVendorID:"), uint32(0x3456))
	descriptor.Send(sel("setProductID:"), uint32(0x1234))
	descriptor.Send(sel("setSerialNum:"), uint32(1))
	display := alloc("CGVirtualDisplay").Send(sel("initWithDescriptor:"), descriptor)
	if display == 0 {
		return 0, 0, errors.New("the virtual display was not made")
	}
	mode := alloc("CGVirtualDisplayMode").Send(sel("initWithWidth:height:refreshRate:"), 2*w, 2*h, float64(60))
	defer mode.Send(sel("release"))
	settings := alloc("CGVirtualDisplaySettings").Send(sel("init"))
	defer settings.Send(sel("release"))
	settings.Send(sel("setHiDPI:"), uint32(1))
	settings.Send(sel("setModes:"), objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), mode))
	if !objc.Send[bool](display, sel("applySettings:"), settings) {
		display.Send(sel("release"))
		return 0, 0, errors.New("the virtual display refused its settings")
	}
	id := objc.Send[uint32](display, sel("displayID"))
	probeDisplay(d, id, b, display, settings)
	return id, display, nil
}

var probeList func(max uint32, ids *uint32, n *uint32) int32

func probeDisplay(d *displays, id uint32, b cgRect, display, settings objc.ID) {
	variant := os.Getenv("VARIANT")
	lib, _ := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	purego.RegisterLibFunc(&probeList, lib, "CGGetActiveDisplayList")
	list := func() {
		ids := make([]uint32, 8)
		var n uint32
		rc := probeList(8, &ids[0], &n)
		fmt.Println("   active", rc, ids[:n])
	}
	now := func(when string) {
		m := d.mode(id)
		if m == 0 {
			fmt.Println("  ", when, "no mode, bounds", d.bounds(id))
			return
		}
		fmt.Printf("   %s mode %dx%d with %d pixels, bounds %v\n", when, d.width(m), d.height(m), d.pixels(m), d.bounds(id))
	}
	offers := func(when string) {
		_, err := d.double(id, b)
		fmt.Println("  ", when, "offers:", err)
	}
	fmt.Println("== variant", variant, "id", id, "real", b)
	switch variant {
	case "list": // as the experiment that worked
		time.Sleep(2 * time.Second)
		list()
		now("after the list")
	case "mode":
		time.Sleep(2 * time.Second)
		now("first")
	case "shot":
		time.Sleep(2 * time.Second)
		out, err := exec.Command("/usr/sbin/screencapture", "-x", os.TempDir()+"/probe.png").CombinedOutput()
		fmt.Println("   screencapture", err, string(out))
	case "twice":
		time.Sleep(time.Second)
		fmt.Println("   again", objc.Send[bool](display, objc.RegisterName("applySettings:"), settings))
		time.Sleep(2 * time.Second)
	case "early":
	default:
		time.Sleep(2 * time.Second)
	}
	for i := range 4 {
		offers(fmt.Sprint("round ", i))
		now("then")
		list()
		time.Sleep(700 * time.Millisecond)
	}
}

func _() {
	var d *displays
	_ = d
}

func unusedAdd(d *displays, id uint32, b cgRect, display objc.ID) (uint32, objc.ID, error) {
	sel := objc.RegisterName
	err := errors.New("")
	display.Send(sel("release"))
	return 0, 0, fmt.Errorf("the virtual display did not come up within 7 s: %w", err)
}

// double finds the mode of the display with the size of the real one, b, and a scale of 2. The display itself begins
// with twice that size at a scale of 1. The mode stays valid as long as the process: its array is not released.
func (d *displays) double(id uint32, b cgRect) (uintptr, error) {
	all := d.modes(id, d.dictionary(0, &d.duplicates, &d.True, 1, 0, 0))
	if all == 0 {
		return 0, errors.New("the virtual display has no modes")
	}
	var offers []string
	for i := range d.count(all) {
		m := d.item(all, i)
		offers = append(offers, fmt.Sprintf("%dx%d with %d pixels across", d.width(m), d.height(m), d.pixels(m)))
		if d.pixels(m) == 2*d.width(m) && float64(d.width(m)) == b.W && float64(d.height(m)) == b.H {
			return m, nil
		}
	}
	return 0, fmt.Errorf("the virtual display offers no mode of %vx%v with a scale of 2, only %s", b.W, b.H, strings.Join(offers, ", "))
}

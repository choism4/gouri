//go:build darwin

package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Hosted macOS runners have one display at 1x. CGVirtualDisplay, a private class of CoreGraphics that apps for
// virtual displays use, adds one with a scale of 2 and the same size in points. It becomes the main display and the
// real one stands beside it. Mirroring would do without a second place, but macOS then takes a mode that suits both
// displays, which has a scale of 1.
//
// The display lives no longer than this process, whatever happens to it.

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
	cancel           func(config uintptr) int32
	origin           func(config uintptr, id uint32, x, y int32) int32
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
			"CGCancelDisplayConfiguration": &d.cancel,
			"CGConfigureDisplayOrigin":     &d.origin, "CGConfigureDisplayWithDisplayMode": &d.setMode},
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
		d.cancel(c)
		return fmt.Errorf("%s: error %d", what, rc)
	}
	if rc := d.complete(c, onlyThisProcess); rc != 0 {
		return fmt.Errorf("%s: CGCompleteDisplayConfiguration returned %d", what, rc)
	}
	return nil
}

// scaleOf is the scale of display id, 0 if it has no mode at the moment.
func (d *displays) scaleOf(id uint32) float64 {
	m := d.mode(id)
	if m == 0 {
		return 0
	}
	defer d.releaseMode(m)
	return float64(d.pixels(m)) / float64(d.width(m))
}

// scale is the scale of the main display, 0 if it has no mode at the moment.
func (d *displays) scale() float64 { return d.scaleOf(d.main()) }

// settles waits until the display is the main one with this scale, and then for the apps to hear of it.
func (d *displays) settles(id uint32, want float64) error {
	for range 50 {
		if d.main() == id && d.scale() == want {
			time.Sleep(1500 * time.Millisecond)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the main display is %d at scale %v, want %d at %v", d.main(), d.scale(), id, want)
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
	// Without the display its windows go to the one that is left, as when somebody unplugs a monitor. A process without
	// a run loop never hears that a display is gone, so the real one becomes the main one again first, where this can see
	// it. One attempt is all there is, also if it is called again: the display must not be released twice.
	restore := sync.OnceValue(func() error {
		defer func() {
			object.Send(objc.RegisterName("release"))
			time.Sleep(time.Second) // the apps hear of it before the next step, and the next app starts without it
		}()
		if err := d.configure("make the real display the main one", func(c uintptr) int32 {
			return cmp.Or(d.origin(c, real, 0, 0), d.origin(c, virtual, int32(size.W), 0))
		}); err != nil {
			return err
		}
		return d.settles(real, was)
	})
	mode, err := d.double(virtual, size)
	if err != nil {
		return restore, err
	}
	if err := d.configure("make the virtual display the main one", func(c uintptr) int32 {
		return cmp.Or(d.setMode(c, virtual, mode, 0), d.origin(c, virtual, 0, 0), d.origin(c, real, int32(size.W), 0))
	}); err != nil {
		return restore, err
	}
	return restore, d.settles(virtual, 2)
}

// addSecondDisplay keeps the real display as main at (0,0) with scale 1 and
// places a virtual HiDPI display beside it at (W,0) with scale 2 so a window
// can move between two active displays with different scale factors.
func addSecondDisplay() (displayRect, displayRect, func() error, error) {
	if err := mayDrive(os.Getenv); err != nil {
		return displayRect{}, displayRect{}, nil, err
	}
	d, err := loadDisplays()
	if err != nil {
		return displayRect{}, displayRect{}, nil, err
	}
	real, was := d.main(), d.scale()
	if was != 1 {
		return displayRect{}, displayRect{}, nil, constraint{fmt.Sprintf("the main display is at scale %v, want 1", was)}
	}
	size := d.bounds(real)
	virtual, object, err := d.add(size)
	if err != nil {
		return displayRect{}, displayRect{}, nil, err
	}
	restore := sync.OnceValue(func() error {
		object.Send(objc.RegisterName("release"))
		time.Sleep(time.Second)
		return nil
	})
	mode, err := d.double(virtual, size)
	if err != nil {
		return displayRect{}, displayRect{}, restore, err
	}
	if err := d.configure("place the virtual 2x display beside the real 1x display", func(c uintptr) int32 {
		return cmp.Or(d.setMode(c, virtual, mode, 0), d.origin(c, real, 0, 0), d.origin(c, virtual, int32(size.W), 0))
	}); err != nil {
		return displayRect{}, displayRect{}, restore, err
	}
	for range 50 {
		vb := d.bounds(virtual)
		if d.main() == real && d.scaleOf(real) == 1 && d.scaleOf(virtual) == 2 && vb.X == size.W {
			time.Sleep(1500 * time.Millisecond)
			rb := d.bounds(real)
			return displayRect{rb.X, rb.Y, rb.W, rb.H}, displayRect{vb.X, vb.Y, vb.W, vb.H}, restore, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return displayRect{}, displayRect{}, restore, fmt.Errorf("second display did not settle: main=%d scale=%v virtScale=%v virtBounds=%+v", d.main(), d.scaleOf(real), d.scaleOf(virtual), d.bounds(virtual))
}

// toMainDisplay has the app put its window on the main display, which changeScale has put in the place of the other. In
// the recordings the window is there already, because it keeps its position, and the call changes nothing.
func (r *run) toMainDisplay() error {
	return r.windowCall("main", "setPosition", map[string]any{"logicalPosition": startPosition()})()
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
	// macOS offers the size of the real display with a scale of 2 only if the list has that size too.
	modes := objc.ID(objc.GetClass("NSMutableArray")).Send(sel("array"))
	for _, k := range []uint32{2, 1} {
		mode := alloc("CGVirtualDisplayMode").Send(sel("initWithWidth:height:refreshRate:"), k*w, k*h, float64(60))
		modes.Send(sel("addObject:"), mode)
		mode.Send(sel("release"))
	}
	settings := alloc("CGVirtualDisplaySettings").Send(sel("init"))
	defer settings.Send(sel("release"))
	settings.Send(sel("setHiDPI:"), uint32(1))
	settings.Send(sel("setModes:"), modes)
	if !objc.Send[bool](display, sel("applySettings:"), settings) {
		display.Send(sel("release"))
		return 0, 0, errors.New("the virtual display refused its settings")
	}
	id := objc.Send[uint32](display, sel("displayID"))
	// CoreGraphics keeps the first list of modes that a process asks for. One that comes too early lacks those with a
	// scale of 2 for good.
	time.Sleep(2 * time.Second)
	var err error
	for range 50 {
		if _, err = d.double(id, b); err == nil {
			return id, display, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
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

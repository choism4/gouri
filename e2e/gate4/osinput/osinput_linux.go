//go:build linux

package osinput

import (
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const primaryMod = Ctrl

var (
	loadOnce sync.Once
	loadErr  error

	xOpenDisplay           func(name *byte) uintptr
	xCloseDisplay          func(dpy uintptr) int32
	xDefaultScreen         func(dpy uintptr) int32
	xKeysymToKeycode       func(dpy uintptr, sym uint64) uint8
	xFlush                 func(dpy uintptr) int32
	xSync                  func(dpy uintptr, discard int32) int32
	xDisplayKeycodes       func(dpy uintptr, min, max *int32) int32
	xGetKeyboardMapping    func(dpy uintptr, first uint8, count int32, perCode *int32) *uint64
	xChangeKeyboardMapping func(dpy uintptr, first int32, perCode int32, syms *uint64, n int32) int32
	xFree                  func(p unsafe.Pointer) int32
	xtestFakeMotionEvent   func(dpy uintptr, screen int32, x, y int32, delay uint64) int32
	xtestFakeButtonEvent   func(dpy uintptr, button uint32, press int32, delay uint64) int32
	xtestFakeKeyEvent      func(dpy uintptr, keycode uint32, press int32, delay uint64) int32
	xtestQueryExtension    func(dpy uintptr, ev, err, major, minor *int32) int32
)

func load() error {
	loadOnce.Do(func() {
		x11, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("load libX11.so.6: %w", err)
			return
		}
		xtst, err := purego.Dlopen("libXtst.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("load libXtst.so.6 (install libxtst6): %w", err)
			return
		}
		purego.RegisterLibFunc(&xOpenDisplay, x11, "XOpenDisplay")
		purego.RegisterLibFunc(&xCloseDisplay, x11, "XCloseDisplay")
		purego.RegisterLibFunc(&xDefaultScreen, x11, "XDefaultScreen")
		purego.RegisterLibFunc(&xKeysymToKeycode, x11, "XKeysymToKeycode")
		purego.RegisterLibFunc(&xFlush, x11, "XFlush")
		purego.RegisterLibFunc(&xSync, x11, "XSync")
		purego.RegisterLibFunc(&xDisplayKeycodes, x11, "XDisplayKeycodes")
		purego.RegisterLibFunc(&xGetKeyboardMapping, x11, "XGetKeyboardMapping")
		purego.RegisterLibFunc(&xChangeKeyboardMapping, x11, "XChangeKeyboardMapping")
		purego.RegisterLibFunc(&xFree, x11, "XFree")
		purego.RegisterLibFunc(&xtestFakeMotionEvent, xtst, "XTestFakeMotionEvent")
		purego.RegisterLibFunc(&xtestFakeButtonEvent, xtst, "XTestFakeButtonEvent")
		purego.RegisterLibFunc(&xtestFakeKeyEvent, xtst, "XTestFakeKeyEvent")
		purego.RegisterLibFunc(&xtestQueryExtension, xtst, "XTestQueryExtension")
	})
	return loadErr
}

// Diagnose describes the X11 input environment.
func Diagnose() string {
	return fmt.Sprintf("linux: XTest on DISPLAY=%q", os.Getenv("DISPLAY"))
}

type x11Injector struct {
	dpy    uintptr
	screen int32
	spare  uint8 // keycode with no keysyms, remapped for Unicode typing
}

func newPlatform() (Injector, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, fmt.Errorf("%w: DISPLAY is not set (XTest needs an X server such as Xvfb)", ErrNotPermitted)
	}
	if err := load(); err != nil {
		return nil, err
	}
	dpy := xOpenDisplay(nil)
	if dpy == 0 {
		return nil, fmt.Errorf("XOpenDisplay(%q) failed", os.Getenv("DISPLAY"))
	}
	var ev, er, major, minor int32
	if xtestQueryExtension(dpy, &ev, &er, &major, &minor) == 0 {
		xCloseDisplay(dpy)
		return nil, fmt.Errorf("%w: X server lacks the XTEST extension", ErrNotPermitted)
	}
	x := &x11Injector{dpy: dpy, screen: xDefaultScreen(dpy)}
	x.spare = x.findSpareKeycode()
	return x, nil
}

func (x *x11Injector) findSpareKeycode() uint8 {
	var lo, hi int32
	xDisplayKeycodes(x.dpy, &lo, &hi)
	var per int32
	syms := xGetKeyboardMapping(x.dpy, uint8(lo), hi-lo+1, &per)
	if syms == nil || per <= 0 {
		return 0
	}
	defer xFree(unsafe.Pointer(syms))
	table := unsafe.Slice(syms, int((hi-lo+1)*per))
	for code := hi; code >= lo; code-- {
		empty := true
		for j := int32(0); j < per; j++ {
			if table[(code-lo)*per+j] != 0 {
				empty = false
				break
			}
		}
		if empty {
			return uint8(code)
		}
	}
	return 0
}

func (x *x11Injector) flush() { xSync(x.dpy, 0) }

func (x *x11Injector) Move(px, py float64) error {
	xtestFakeMotionEvent(x.dpy, x.screen, int32(px+0.5), int32(py+0.5), 0)
	x.flush()
	return nil
}

func xbutton(b Button) uint32 {
	if b == Right {
		return 3
	}
	return 1
}

func (x *x11Injector) Down(b Button, px, py float64) error {
	if err := x.Move(px, py); err != nil {
		return err
	}
	xtestFakeButtonEvent(x.dpy, xbutton(b), 1, 0)
	x.flush()
	return nil
}

func (x *x11Injector) Up(b Button, px, py float64) error {
	if err := x.Move(px, py); err != nil {
		return err
	}
	xtestFakeButtonEvent(x.dpy, xbutton(b), 0, 0)
	x.flush()
	return nil
}

func (x *x11Injector) Drag(_ Button, px, py float64) error { return x.Move(px, py) }

func (x *x11Injector) Click(b Button, px, py float64, count int) error {
	if err := x.Move(px, py); err != nil {
		return err
	}
	time.Sleep(60 * time.Millisecond)
	for i := 0; i < count; i++ {
		xtestFakeButtonEvent(x.dpy, xbutton(b), 1, 0)
		x.flush()
		time.Sleep(30 * time.Millisecond)
		xtestFakeButtonEvent(x.dpy, xbutton(b), 0, 0)
		x.flush()
		time.Sleep(70 * time.Millisecond)
	}
	return nil
}

func (x *x11Injector) Scroll(px, py float64, dy int) error {
	if err := x.Move(px, py); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	btn := uint32(5)
	n := dy
	if dy < 0 {
		btn, n = 4, -dy
	}
	for i := 0; i < n; i++ {
		xtestFakeButtonEvent(x.dpy, btn, 1, 0)
		xtestFakeButtonEvent(x.dpy, btn, 0, 0)
		x.flush()
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

var x11NamedKeys = map[Key]uint64{
	KeyReturn: 0xff0d, KeyEscape: 0xff1b, KeyBackspace: 0xff08, KeyTab: 0xff09, KeySpace: 0x20,
	KeyLeft: 0xff51, KeyRight: 0xff53, KeyF11: 0xffc8, KeyF4: 0xffc1,
	KeyUp: 0xff52, KeyDown: 0xff54, KeyF12: 0xffc9, KeyF13: 0xffca, KeyNumpad7: 0xffb7,
}

var x11ModKeys = []struct {
	m   Mod
	sym uint64
}{{Ctrl, 0xffe3}, {Shift, 0xffe1}, {Alt, 0xffe9}, {Meta, 0xffeb}}

func (x *x11Injector) code(sym uint64) (uint32, error) {
	c := xKeysymToKeycode(x.dpy, sym)
	if c == 0 {
		return 0, fmt.Errorf("osinput: no keycode for keysym 0x%x", sym)
	}
	return uint32(c), nil
}

func (x *x11Injector) tapCode(code uint32, m Mod) error {
	var held []uint32
	for _, mk := range x11ModKeys {
		if m&mk.m != 0 {
			c, err := x.code(mk.sym)
			if err != nil {
				return err
			}
			xtestFakeKeyEvent(x.dpy, c, 1, 0)
			x.flush()
			held = append(held, c)
			time.Sleep(20 * time.Millisecond)
		}
	}
	xtestFakeKeyEvent(x.dpy, code, 1, 0)
	x.flush()
	time.Sleep(25 * time.Millisecond)
	xtestFakeKeyEvent(x.dpy, code, 0, 0)
	x.flush()
	time.Sleep(25 * time.Millisecond)
	for i := len(held) - 1; i >= 0; i-- {
		xtestFakeKeyEvent(x.dpy, held[i], 0, 0)
		x.flush()
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (x *x11Injector) Press(k Key, m Mod) error {
	sym, ok := x11NamedKeys[k]
	if !ok {
		return fmt.Errorf("osinput: unsupported key %q", k)
	}
	c, err := x.code(sym)
	if err != nil {
		return err
	}
	return x.tapCode(c, m)
}

func (x *x11Injector) Chord(ch rune, m Mod) error {
	c, err := x.code(uint64(ch))
	if err != nil {
		return err
	}
	return x.tapCode(c, m)
}

func (x *x11Injector) Type(text string) error {
	for _, r := range text {
		if k, ok := usLayout(r); ok {
			if c := xKeysymToKeycode(x.dpy, uint64(k.base)); c != 0 {
				var m Mod
				if k.shift {
					m = Shift
				}
				if err := x.tapCode(uint32(c), m); err != nil {
					return err
				}
				continue
			}
		}
		if err := x.unicode(r); err != nil {
			return err
		}
	}
	return nil
}

// unicode binds the spare keycode to the rune's Unicode keysym and taps it,
// the technique xdotool uses for characters absent from the keymap.
func (x *x11Injector) unicode(r rune) error {
	if x.spare == 0 {
		return fmt.Errorf("osinput: no spare keycode available to type %q", r)
	}
	sym := uint64(r)
	if r >= 0x100 {
		sym = 0x01000000 | uint64(r)
	}
	syms := []uint64{sym, sym}
	xChangeKeyboardMapping(x.dpy, int32(x.spare), 2, &syms[0], 1)
	x.flush()
	time.Sleep(30 * time.Millisecond)
	err := x.tapCode(uint32(x.spare), 0)
	zero := []uint64{0, 0}
	xChangeKeyboardMapping(x.dpy, int32(x.spare), 2, &zero[0], 1)
	x.flush()
	return err
}

func (x *x11Injector) Close() error {
	if x.dpy != 0 {
		xCloseDisplay(x.dpy)
		x.dpy = 0
	}
	return nil
}

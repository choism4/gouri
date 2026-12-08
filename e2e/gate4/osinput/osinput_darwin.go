//go:build darwin

package osinput

import (
	"fmt"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
)

const primaryMod = Meta

type cgPoint struct{ X, Y float64 }

// CGEventType values.
const (
	cgLeftMouseDown    = 1
	cgLeftMouseUp      = 2
	cgRightMouseDown   = 3
	cgRightMouseUp     = 4
	cgMouseMoved       = 5
	cgLeftMouseDragged = 6
	cgRightMouseDraged = 7

	cgHIDEventTap            = 0
	cgEventSourceStateHID    = 1
	cgMouseEventClickState   = 1
	cgScrollEventUnitPixel   = 0
	cgScrollEventUnitLine    = 1
	cgEventFlagMaskShift     = 0x00020000
	cgEventFlagMaskControl   = 0x00040000
	cgEventFlagMaskAlternate = 0x00080000
	cgEventFlagMaskCommand   = 0x00100000
	cgEventFlagMaskNumPad    = 0x00200000
	cgEventFlagMaskFn        = 0x00800000
)

var (
	loadOnce sync.Once
	loadErr  error

	cgEventSourceCreate            func(state int32) uintptr
	cgEventCreateMouseEvent        func(src uintptr, typ uint32, pt cgPoint, button uint32) uintptr
	cgEventCreateKeyboardEvent     func(src uintptr, key uint16, down bool) uintptr
	cgEventCreateScrollWheelEvent2 func(src uintptr, units uint32, count uint32, w1, w2, w3 int32) uintptr
	cgEventSetIntegerValueField    func(ev uintptr, field uint32, v int64)
	cgEventSetFlags                func(ev uintptr, flags uint64)
	cgEventKeyboardSetUnicode      func(ev uintptr, n uint64, s *uint16)
	cgEventPost                    func(tap uint32, ev uintptr)
	cgPreflightPostEventAccess     func() bool
	cgRequestPostEventAccess       func() bool
	axIsProcessTrusted             func() bool
	cfRelease                      func(ref uintptr)
)

func load() error {
	loadOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			loadErr = fmt.Errorf("load CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			loadErr = fmt.Errorf("load CoreFoundation: %w", err)
			return
		}
		as, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			loadErr = fmt.Errorf("load ApplicationServices: %w", err)
			return
		}
		purego.RegisterLibFunc(&cgEventSourceCreate, cg, "CGEventSourceCreate")
		purego.RegisterLibFunc(&cgEventCreateMouseEvent, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&cgEventCreateScrollWheelEvent2, cg, "CGEventCreateScrollWheelEvent2")
		purego.RegisterLibFunc(&cgEventSetIntegerValueField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&cgEventSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&cgEventKeyboardSetUnicode, cg, "CGEventKeyboardSetUnicodeString")
		purego.RegisterLibFunc(&cgEventPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&cgPreflightPostEventAccess, cg, "CGPreflightPostEventAccess")
		purego.RegisterLibFunc(&cgRequestPostEventAccess, cg, "CGRequestPostEventAccess")
		purego.RegisterLibFunc(&axIsProcessTrusted, as, "AXIsProcessTrusted")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	})
	return loadErr
}

// PermissionStatus reports the macOS consent state for posting events.
func PermissionStatus() (postEvent, accessibility bool, err error) {
	if err := load(); err != nil {
		return false, false, err
	}
	return cgPreflightPostEventAccess(), axIsProcessTrusted(), nil
}

// Diagnose describes the macOS input-posting consent state.
func Diagnose() string {
	post, ax, err := PermissionStatus()
	if err != nil {
		return "darwin: " + err.Error()
	}
	return fmt.Sprintf("darwin: CGPreflightPostEventAccess=%v AXIsProcessTrusted=%v", post, ax)
}

type darwinInjector struct {
	src  uintptr
	mods Mod
}

func newPlatform() (Injector, error) {
	if err := load(); err != nil {
		return nil, err
	}
	if !cgPreflightPostEventAccess() {
		// Triggers the consent prompt / TCC entry; returns the current answer.
		if !cgRequestPostEventAccess() && !axIsProcessTrusted() {
			return nil, fmt.Errorf("%w: CGPreflightPostEventAccess=false and AXIsProcessTrusted=false; grant Accessibility (or Input Monitoring/PostEvent) to the process running the harness", ErrNotPermitted)
		}
	}
	src := cgEventSourceCreate(cgEventSourceStateHID)
	if src == 0 {
		return nil, fmt.Errorf("CGEventSourceCreate returned NULL")
	}
	return &darwinInjector{src: src}, nil
}

func (d *darwinInjector) pt(x, y float64) cgPoint { return cgPoint{X: x, Y: y} }

func (d *darwinInjector) flags() uint64 {
	var f uint64
	if d.mods&Shift != 0 {
		f |= cgEventFlagMaskShift
	}
	if d.mods&Ctrl != 0 {
		f |= cgEventFlagMaskControl
	}
	if d.mods&Alt != 0 {
		f |= cgEventFlagMaskAlternate
	}
	if d.mods&Meta != 0 {
		f |= cgEventFlagMaskCommand
	}
	return f
}

func (d *darwinInjector) post(ev uintptr) error {
	if ev == 0 {
		return fmt.Errorf("CGEvent creation returned NULL")
	}
	return d.postWithFlags(ev, d.flags())
}

func (d *darwinInjector) postWithFlags(ev uintptr, flags uint64) error {
	cgEventSetFlags(ev, flags)
	cgEventPost(cgHIDEventTap, ev)
	cfRelease(ev)
	return nil
}

func (d *darwinInjector) mouse(typ uint32, x, y float64, b Button, clicks int) error {
	btn := uint32(0)
	if b == Right {
		btn = 1
	}
	ev := cgEventCreateMouseEvent(d.src, typ, d.pt(x, y), btn)
	if ev != 0 && clicks > 0 {
		cgEventSetIntegerValueField(ev, cgMouseEventClickState, int64(clicks))
	}
	return d.post(ev)
}

func (d *darwinInjector) Move(x, y float64) error { return d.mouse(cgMouseMoved, x, y, Left, 0) }

func (d *darwinInjector) Down(b Button, x, y float64) error {
	if b == Right {
		return d.mouse(cgRightMouseDown, x, y, b, 1)
	}
	return d.mouse(cgLeftMouseDown, x, y, b, 1)
}

func (d *darwinInjector) Up(b Button, x, y float64) error {
	if b == Right {
		return d.mouse(cgRightMouseUp, x, y, b, 1)
	}
	return d.mouse(cgLeftMouseUp, x, y, b, 1)
}

func (d *darwinInjector) Drag(b Button, x, y float64) error {
	if b == Right {
		return d.mouse(cgRightMouseDraged, x, y, b, 0)
	}
	return d.mouse(cgLeftMouseDragged, x, y, b, 0)
}

func (d *darwinInjector) Click(b Button, x, y float64, count int) error {
	if err := d.Move(x, y); err != nil {
		return err
	}
	time.Sleep(60 * time.Millisecond)
	down, up := uint32(cgLeftMouseDown), uint32(cgLeftMouseUp)
	if b == Right {
		down, up = cgRightMouseDown, cgRightMouseUp
	}
	for i := 1; i <= count; i++ {
		if err := d.mouse(down, x, y, b, i); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
		if err := d.mouse(up, x, y, b, i); err != nil {
			return err
		}
		time.Sleep(70 * time.Millisecond)
	}
	return nil
}

func (d *darwinInjector) Scroll(x, y float64, dy int) error {
	if err := d.Move(x, y); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	// Quartz wheel deltas are positive for "scroll up"; invert so dy>0 scrolls down.
	ev := cgEventCreateScrollWheelEvent2(d.src, cgScrollEventUnitLine, 1, int32(-dy), 0, 0)
	return d.post(ev)
}

// macOS virtual key codes (ANSI layout).
var macKeyCodes = map[rune]uint16{
	'a': 0, 's': 1, 'd': 2, 'f': 3, 'h': 4, 'g': 5, 'z': 6, 'x': 7, 'c': 8, 'v': 9,
	'b': 11, 'q': 12, 'w': 13, 'e': 14, 'r': 15, 'y': 16, 't': 17, '1': 18, '2': 19,
	'3': 20, '4': 21, '6': 22, '5': 23, '=': 24, '9': 25, '7': 26, '-': 27, '8': 28,
	'0': 29, ']': 30, 'o': 31, 'u': 32, '[': 33, 'i': 34, 'p': 35, 'l': 37, 'j': 38,
	'\'': 39, 'k': 40, ';': 41, '\\': 42, ',': 43, '/': 44, 'n': 45, 'm': 46, '.': 47,
	' ': 49, '`': 50,
}

var macNamedKeys = map[Key]uint16{
	KeyReturn: 36, KeyTab: 48, KeySpace: 49, KeyBackspace: 51, KeyEscape: 53,
	KeyLeft: 123, KeyRight: 124, KeyF11: 103, KeyF4: 118,
	KeyUp: 126, KeyDown: 125, KeyF12: 111, KeyF13: 105, KeyNumpad7: 89,
}

var macModKeys = []struct {
	m    Mod
	code uint16
}{{Meta, 55}, {Shift, 56}, {Alt, 58}, {Ctrl, 59}}

// keyExtraFlags are the flags a real keyboard puts on key events beyond the held
// modifiers: function keys carry Fn, arrow keys Fn and NumericPad, keypad keys
// NumericPad. Carbon hot keys on F-keys do not fire for key events without Fn.
func keyExtraFlags(code uint16) uint64 {
	switch code {
	case 122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111, 105, 107, 113, 106, 64, 79, 80, 90:
		return cgEventFlagMaskFn // F1-F20
	case 123, 124, 125, 126:
		return cgEventFlagMaskFn | cgEventFlagMaskNumPad // arrows
	case 65, 67, 69, 71, 75, 76, 78, 81, 82, 83, 84, 85, 86, 87, 88, 89, 91, 92:
		return cgEventFlagMaskNumPad // keypad
	}
	return 0
}

func (d *darwinInjector) key(code uint16, down bool) error {
	ev := cgEventCreateKeyboardEvent(d.src, code, down)
	if ev == 0 {
		return d.post(ev)
	}
	return d.postWithFlags(ev, d.flags()|keyExtraFlags(code))
}

func (d *darwinInjector) withMods(m Mod, fn func() error) error {
	for _, mk := range macModKeys {
		if m&mk.m != 0 {
			d.mods |= mk.m
			if err := d.key(mk.code, true); err != nil {
				return err
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	err := fn()
	for i := len(macModKeys) - 1; i >= 0; i-- {
		mk := macModKeys[i]
		if m&mk.m != 0 {
			d.mods &^= mk.m
			if uerr := d.key(mk.code, false); uerr != nil && err == nil {
				err = uerr
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return err
}

func (d *darwinInjector) tap(code uint16) error {
	if err := d.key(code, true); err != nil {
		return err
	}
	time.Sleep(25 * time.Millisecond)
	if err := d.key(code, false); err != nil {
		return err
	}
	time.Sleep(35 * time.Millisecond)
	return nil
}

func (d *darwinInjector) Press(k Key, m Mod) error {
	code, ok := macNamedKeys[k]
	if !ok {
		return fmt.Errorf("osinput: unsupported key %q", k)
	}
	return d.withMods(m, func() error { return d.tap(code) })
}

func (d *darwinInjector) Chord(ch rune, m Mod) error {
	code, ok := macKeyCodes[ch]
	if !ok {
		return fmt.Errorf("osinput: unsupported chord key %q", ch)
	}
	return d.withMods(m, func() error { return d.tap(code) })
}

func (d *darwinInjector) Type(text string) error {
	for _, r := range text {
		if k, ok := usLayout(r); ok {
			code := macKeyCodes[k.base]
			var m Mod
			if k.shift {
				m = Shift
			}
			if err := d.withMods(m, func() error { return d.tap(code) }); err != nil {
				return err
			}
			continue
		}
		if err := d.unicode(r); err != nil {
			return err
		}
	}
	return nil
}

// unicode types r through the keyboard event's Unicode string, which AppKit
// delivers via NSTextInputClient insertText: (the input-method commit path).
func (d *darwinInjector) unicode(r rune) error {
	units := utf16.Encode([]rune{r})
	for _, down := range []bool{true, false} {
		ev := cgEventCreateKeyboardEvent(d.src, 0, down)
		if ev == 0 {
			return fmt.Errorf("CGEventCreateKeyboardEvent returned NULL")
		}
		cgEventKeyboardSetUnicode(ev, uint64(len(units)), (*uint16)(unsafe.Pointer(&units[0])))
		if err := d.post(ev); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
	}
	return nil
}

func (d *darwinInjector) Close() error {
	if d.src != 0 {
		cfRelease(d.src)
		d.src = 0
	}
	return nil
}

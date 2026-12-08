//go:build windows

package osinput

import (
	"fmt"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
)

const primaryMod = Ctrl

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseeventfMove       = 0x0001
	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfWheel      = 0x0800
	mouseeventfVirtualDsk = 0x4000
	mouseeventfAbsolute   = 0x8000

	keyeventfKeyUp   = 0x0002
	keyeventfUnicode = 0x0004

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	wheelDelta = 120
)

// mouseInput mirrors MOUSEINPUT; keyInput mirrors KEYBDINPUT padded to the
// union size. input mirrors INPUT (40 bytes on 64-bit Windows).
type mouseInput struct {
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	extra     uintptr
}

type keyInput struct {
	vk, scan uint16
	flags    uint32
	time     uint32
	extra    uintptr
	_        [8]byte
}

type input struct {
	typ uint32
	_   uint32
	u   [32]byte
}

var (
	loadOnce sync.Once
	loadErr  error

	sendInput                     func(n uint32, inputs unsafe.Pointer, size int32) uint32
	getSystemMetrics              func(idx int32) int32
	setProcessDpiAwarenessContext func(ctx uintptr) int32
)

func load() error {
	loadOnce.Do(func() {
		h, err := syscall.LoadLibrary("user32.dll")
		if err != nil {
			loadErr = fmt.Errorf("load user32.dll: %w", err)
			return
		}
		purego.RegisterLibFunc(&sendInput, uintptr(h), "SendInput")
		purego.RegisterLibFunc(&getSystemMetrics, uintptr(h), "GetSystemMetrics")
		purego.RegisterLibFunc(&setProcessDpiAwarenessContext, uintptr(h), "SetProcessDpiAwarenessContext")
		// Per-monitor-v2 awareness: coordinates are physical pixels, matching
		// Tauri's inner_position contract.
		const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		setProcessDpiAwarenessContext(perMonitorAwareV2)
	})
	return loadErr
}

// Diagnose describes the Windows input environment.
func Diagnose() string {
	if err := load(); err != nil {
		return "windows: " + err.Error()
	}
	return fmt.Sprintf("windows: SendInput, virtual screen %dx%d at (%d,%d)",
		getSystemMetrics(smCXVirtualScreen), getSystemMetrics(smCYVirtualScreen),
		getSystemMetrics(smXVirtualScreen), getSystemMetrics(smYVirtualScreen))
}

type winInjector struct{}

func newPlatform() (Injector, error) {
	if err := load(); err != nil {
		return nil, err
	}
	return &winInjector{}, nil
}

func (w *winInjector) send(in []input) error {
	if len(in) == 0 {
		return nil
	}
	n := sendInput(uint32(len(in)), unsafe.Pointer(&in[0]), int32(unsafe.Sizeof(input{})))
	if int(n) != len(in) {
		return fmt.Errorf("%w: SendInput inserted %d of %d events (blocked by UIPI or no interactive desktop)", ErrNotPermitted, n, len(in))
	}
	return nil
}

func mouse(flags uint32, x, y float64, data int32) input {
	vx := float64(getSystemMetrics(smXVirtualScreen))
	vy := float64(getSystemMetrics(smYVirtualScreen))
	vw := float64(getSystemMetrics(smCXVirtualScreen))
	vh := float64(getSystemMetrics(smCYVirtualScreen))
	if vw <= 1 {
		vw = 2
	}
	if vh <= 1 {
		vh = 2
	}
	mi := mouseInput{
		dx:        int32((x - vx) * 65535 / (vw - 1)),
		dy:        int32((y - vy) * 65535 / (vh - 1)),
		mouseData: uint32(data),
		flags:     flags | mouseeventfAbsolute | mouseeventfVirtualDsk | mouseeventfMove,
	}
	in := input{typ: inputMouse}
	*(*mouseInput)(unsafe.Pointer(&in.u[0])) = mi
	return in
}

func key(vk, scan uint16, flags uint32) input {
	in := input{typ: inputKeyboard}
	*(*keyInput)(unsafe.Pointer(&in.u[0])) = keyInput{vk: vk, scan: scan, flags: flags}
	return in
}

func (w *winInjector) Move(x, y float64) error { return w.send([]input{mouse(0, x, y, 0)}) }

func (w *winInjector) Down(b Button, x, y float64) error {
	f := uint32(mouseeventfLeftDown)
	if b == Right {
		f = mouseeventfRightDown
	}
	return w.send([]input{mouse(f, x, y, 0)})
}

func (w *winInjector) Up(b Button, x, y float64) error {
	f := uint32(mouseeventfLeftUp)
	if b == Right {
		f = mouseeventfRightUp
	}
	return w.send([]input{mouse(f, x, y, 0)})
}

func (w *winInjector) Drag(_ Button, x, y float64) error { return w.Move(x, y) }

func (w *winInjector) Click(b Button, x, y float64, count int) error {
	if err := w.Move(x, y); err != nil {
		return err
	}
	time.Sleep(60 * time.Millisecond)
	for i := 0; i < count; i++ {
		if err := w.Down(b, x, y); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
		if err := w.Up(b, x, y); err != nil {
			return err
		}
		time.Sleep(70 * time.Millisecond)
	}
	return nil
}

func (w *winInjector) Scroll(x, y float64, dy int) error {
	if err := w.Move(x, y); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	// Positive wheel data scrolls up; invert so dy>0 scrolls content down.
	return w.send([]input{mouse(mouseeventfWheel, x, y, int32(-dy*wheelDelta))})
}

var winNamedKeys = map[Key]uint16{
	KeyReturn: 0x0D, KeyEscape: 0x1B, KeyBackspace: 0x08, KeyTab: 0x09, KeySpace: 0x20,
	KeyLeft: 0x25, KeyRight: 0x27, KeyF11: 0x7A, KeyF4: 0x73,
	KeyUp: 0x26, KeyDown: 0x28, KeyF12: 0x7B, KeyF13: 0x7C, KeyNumpad7: 0x67,
}

var winModKeys = []struct {
	m  Mod
	vk uint16
}{{Ctrl, 0x11}, {Shift, 0x10}, {Alt, 0x12}, {Meta, 0x5B}}

func charVK(r rune) (uint16, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return uint16(r - 'a' + 'A'), true
	case r >= '0' && r <= '9', r == ' ':
		return uint16(r), true
	}
	oem := map[rune]uint16{
		';': 0xBA, '=': 0xBB, ',': 0xBC, '-': 0xBD, '.': 0xBE, '/': 0xBF, '`': 0xC0,
		'[': 0xDB, '\\': 0xDC, ']': 0xDD, '\'': 0xDE,
	}
	vk, ok := oem[r]
	return vk, ok
}

func (w *winInjector) withMods(m Mod, keys []input) error {
	var seq []input
	for _, mk := range winModKeys {
		if m&mk.m != 0 {
			seq = append(seq, key(mk.vk, 0, 0))
		}
	}
	seq = append(seq, keys...)
	for i := len(winModKeys) - 1; i >= 0; i-- {
		if m&winModKeys[i].m != 0 {
			seq = append(seq, key(winModKeys[i].vk, 0, keyeventfKeyUp))
		}
	}
	for _, in := range seq {
		if err := w.send([]input{in}); err != nil {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil
}

func (w *winInjector) Press(k Key, m Mod) error {
	vk, ok := winNamedKeys[k]
	if !ok {
		return fmt.Errorf("osinput: unsupported key %q", k)
	}
	return w.withMods(m, []input{key(vk, 0, 0), key(vk, 0, keyeventfKeyUp)})
}

func (w *winInjector) Chord(ch rune, m Mod) error {
	vk, ok := charVK(ch)
	if !ok {
		return fmt.Errorf("osinput: unsupported chord key %q", ch)
	}
	return w.withMods(m, []input{key(vk, 0, 0), key(vk, 0, keyeventfKeyUp)})
}

func (w *winInjector) Type(text string) error {
	for _, r := range text {
		if k, ok := usLayout(r); ok {
			if vk, ok := charVK(k.base); ok {
				var m Mod
				if k.shift {
					m = Shift
				}
				if err := w.withMods(m, []input{key(vk, 0, 0), key(vk, 0, keyeventfKeyUp)}); err != nil {
					return err
				}
				continue
			}
		}
		// KEYEVENTF_UNICODE produces VK_PACKET/WM_CHAR, the path IMEs commit through.
		for _, u := range utf16.Encode([]rune{r}) {
			if err := w.withMods(0, []input{key(0, u, keyeventfUnicode), key(0, u, keyeventfUnicode|keyeventfKeyUp)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *winInjector) Close() error { return nil }

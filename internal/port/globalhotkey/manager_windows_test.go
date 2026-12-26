package globalhotkey

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

type keyboardInput struct { // INPUT with a KEYBDINPUT, on 64 bits
	typ, _    uint32
	key, scan uint16
	flags     uint32
	time      uint32
	extra     uintptr
	_         [8]byte
}

func send(t *testing.T, up bool, keys ...uint16) {
	t.Helper()
	in := make([]keyboardInput, len(keys))
	for i, k := range keys {
		in[i] = keyboardInput{typ: 1, key: k}
		if up {
			in[i].flags = 2
		}
	}
	if n, _, err := user32.NewProc("SendInput").Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0])); int(n) != len(in) { //nolint:gosec // is small
		t.Fatalf("SendInput: %d of %d, %v", n, len(in), err)
	}
}

func TestManager(t *testing.T) {
	guitest.Require(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	events := make(chan Event, 16)
	m, err := NewManager(func(e Event) { events <- e })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := NewHotKey(kt.ModifiersControl|kt.ModifiersAlt|kt.ModifiersShift, kt.CodeF9)
	if err := m.Register(h); err != nil {
		t.Fatal(err)
	}
	other, err := NewManager(func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Register(h); err == nil || err.Error() != "HotKey already registered: HotKey { mods: Modifiers(ALT | CONTROL | SHIFT), key: F9, id: 34144424 }" {
		t.Errorf("a second time: %v", err)
	}
	if err := m.Register(NewHotKey(0, kt.CodeFn)); err == nil || err.Error() != "Unable to register hotkey: Unknown VKCode for Fn" {
		t.Errorf("a key that Windows does not have: %v", err)
	}
	const control, alt, shift, f9 = 0x11, 0x12, 0x10, 0x78
	peek, dispatch := user32.NewProc("PeekMessageW"), user32.NewProc("DispatchMessageW")
	next := func() Event {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			var msg [48]byte
			for {
				if ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); ok == 0 {
					break
				}
				_, _, _ = dispatch.Call(uintptr(unsafe.Pointer(&msg)))
			}
			select {
			case e := <-events:
				return e
			default:
			}
		}
		t.Fatal("no event")
		return Event{}
	}
	send(t, false, control, alt, shift, f9)
	if e := next(); e != (Event{h.ID, true}) {
		t.Errorf("%v", e)
	}
	select {
	case e := <-events:
		t.Errorf("%v while the key is down", e)
	case <-time.After(150 * time.Millisecond):
	}
	send(t, true, f9, shift, alt, control)
	if e := next(); e != (Event{h.ID, false}) {
		t.Errorf("%v", e)
	}
	if err := m.UnregisterAll([]HotKey{h, h}); err == nil || err.Error() != "Failed to unregister hotkey: HotKey { mods: Modifiers(ALT | CONTROL | SHIFT), key: F9, id: 34144424 }" {
		t.Errorf("the second one is not registered any more: %v", err)
	}
	if err := other.Register(h); err != nil {
		t.Errorf("another program does not get the key: %v", err)
	}
}

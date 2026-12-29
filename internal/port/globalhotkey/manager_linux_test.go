//go:build !android

package globalhotkey

import (
	"os"
	"testing"
	"time"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/x11rb"
)

// xtest presses and releases keys as the keyboard does.
type xtest struct {
	t  *testing.T
	x  *x11
	op byte
}

func newXTest(t *testing.T) xtest {
	t.Helper()
	conn, err := x11rb.Dial()
	for i := 0; i < 50 && err != nil && os.Getenv("DISPLAY") != ""; i++ {
		// Xvfb starts anew after its last client, which may have been the test before.
		time.Sleep(20 * time.Millisecond)
		conn, err = x11rb.Dial()
	}
	if err != nil {
		if os.Getenv("DISPLAY") != "" {
			t.Fatal(err)
		}
		t.Skip("no X server")
	}
	t.Cleanup(func() { _ = conn.Close() })
	op, err := conn.Extension("XTEST")
	if err != nil {
		t.Skip("the X server has no XTEST")
	}
	return xtest{t, &x11{conn: conn}, op}
}

func (k xtest) key(down bool, keysym uint32) {
	k.t.Helper()
	code, err := k.x.keycode(keysym)
	if err != nil || code == 0 {
		k.t.Fatalf("no key for %#x: %v", keysym, err)
	}
	kind := byte(keyRelease)
	if down {
		kind = keyPress
	}
	const fakeInput = 2
	if err := k.x.conn.Check(k.op, fakeInput, kind, code, uint16(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0)); err != nil {
		k.t.Fatal(err)
	}
}

// press presses the keys in their order and releases them the other way around.
func (k xtest) press(keysyms ...uint32) {
	k.t.Helper()
	for _, s := range keysyms {
		k.key(true, s)
	}
	for i := range keysyms {
		k.key(false, keysyms[len(keysyms)-1-i])
	}
}

const (
	leftControl, leftAlt, capsLock, numLock = 0xffe3, 0xffe9, 0xffe5, 0xff7f
	f7, f8, letterK                         = 0xffc4, 0xffc5, 0x6b
)

func TestManager(t *testing.T) {
	k := newXTest(t)
	events := make(chan Event, 64)
	m, _ := NewManager(func(e Event) { events <- e })
	defer m.Close()
	plain, both := NewHotKey(0, kt.CodeF7), NewHotKey(kt.ModifiersControl|kt.ModifiersAlt, kt.CodeKeyK)
	end := NewHotKey(0, kt.CodeF8)
	for _, h := range []HotKey{plain, both, end} {
		if err := m.Register(h); err != nil {
			t.Fatal(err)
		}
	}
	if !m.Connected() {
		t.Error("not connected")
	}
	if err := m.Register(plain); err == nil || err.Error() != "HotKey already registered: HotKey { mods: Modifiers(0x0), key: F7, id: 166 }" {
		t.Errorf("a second time: %v", err)
	}
	other, _ := NewManager(func(Event) {})
	defer other.Close()
	if err := other.Register(both); err == nil {
		t.Error("another program gets the same key")
	}
	if err := m.Register(NewHotKey(0, kt.CodeFn)); err == nil || err.Error() != "Unable to register hotkey: Unknown scancode for key: Fn" {
		t.Errorf("a key that X11 does not have: %v", err)
	}
	if err := m.Unregister(NewHotKey(0, kt.CodeFn)); err == nil {
		t.Error("a key that X11 does not have was given back")
	}

	// got returns the events until f8, which nothing else presses.
	got := func() (ids []Event) {
		t.Helper()
		k.press(f8)
		for e := range events {
			if e.ID != end.ID {
				ids = append(ids, e)
			} else if !e.Pressed {
				return ids
			}
		}
		return nil
	}
	want := func(name string, h ...HotKey) {
		t.Helper()
		events := got()
		ok := len(events) == 2*len(h)
		for i := range h {
			ok = ok && events[2*i] == Event{h[i].ID, true} && events[2*i+1] == Event{h[i].ID, false}
		}
		if !ok {
			t.Errorf("%s: %v, want a press and a release of %v", name, events, h)
		}
	}
	k.press(f7)
	want("F7", plain)
	k.press(leftControl, leftAlt, letterK) // Control, Alt and F7 change the terminal.
	want("Control+Alt+K", both)
	k.press(leftControl, f7)
	want("Control+F7")
	for _, lock := range []uint32{capsLock, numLock} {
		k.press(lock)
		k.press(f7)
		k.press(lock)
		want("F7 with a lock", plain)
	}
	if err := m.UnregisterAll([]HotKey{plain, both}); err != nil {
		t.Error(err)
	}
	k.press(f7)
	want("F7 after it was given back")
	if err := other.Register(both); err != nil {
		t.Errorf("another program does not get the key: %v", err)
	}
}

// A handler that registers a hotkey does not wait for itself.
func TestRegisterInHandler(t *testing.T) {
	k := newXTest(t)
	done := make(chan error, 2)
	var m *Manager
	made := make(chan struct{})
	m, _ = NewManager(func(e Event) {
		if e.Pressed {
			<-made
			done <- m.Register(NewHotKey(kt.ModifiersShift, kt.CodeF8))
		}
	})
	defer m.Close()
	close(made)
	if err := m.Register(NewHotKey(0, kt.CodeF7)); err != nil {
		t.Fatal(err)
	}
	k.press(f7)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestWithoutXServer(t *testing.T) {
	t.Setenv("DISPLAY", "")
	m, err := NewManager(func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHotKey(0, kt.CodeF7)
	if err := m.Register(h); err != nil {
		t.Error(err)
	}
	if m.Connected() {
		t.Error("connected to nothing")
	}
	if err := m.UnregisterAll([]HotKey{h}); err != nil {
		t.Error(err)
	}
	m.Close()
}

func TestFunctionKeysBeforeGlobalHotkey08(t *testing.T) {
	for _, v := range []Version{V06, V07, V08} {
		x := x11{version: v}
		for key := kt.CodeF1; key <= kt.CodeF24; key++ {
			h := NewHotKey(kt.ModifiersAlt, key)
			_, mapped := x.keysym(h)
			want := key < kt.CodeF13 || v == V08
			if mapped != want {
				t.Errorf("version %d, %v mapped %t, want %t", v, key, mapped, want)
			}
		}
		if v != V08 {
			h := NewHotKey(kt.ModifiersAlt, kt.CodeF13)
			want := "Unable to register hotkey: Unknown scancode for key: F13"
			if v == V06 {
				want = "Unable to register accelerator (unknown scancode for this key: F13)."
			}
			if err := x.register(h); err == nil || err.Error() != want {
				t.Errorf("got %v, want %s", err, want)
			}
			if err := x.unregister(h); err == nil || err.Error() != failedToUnregister(h).Error() {
				t.Errorf("unexpected unregister result: %v", err)
			}
		}
	}
}

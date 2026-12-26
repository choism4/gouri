//go:build !android

package global_shortcut

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/x11rb"
	"github.com/choism4/gouri/pkg/plugin"
)

type countingHook struct{ registered, unregistered int }

func (h *countingHook) Register(uint32, Accelerator, func(ShortcutState)) error {
	h.registered++
	return nil
}
func (h *countingHook) Unregister(uint32) error { h.unregistered++; return nil }

func TestLinuxHookHasTheShortcuts(t *testing.T) {
	hook := &countingHook{}
	SetLinuxHook(hook)
	defer SetLinuxHook(nil)
	p := New()
	if err := p.RegisterShortcut("Ctrl+F7", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.UnregisterAll(); err != nil {
		t.Fatal(err)
	}
	if *hook != (countingHook{1, 1}) {
		t.Errorf("%+v", *hook)
	}
}

func TestLinuxWithoutXServer(t *testing.T) {
	t.Setenv("DISPLAY", "")
	b := &hookOrX11{}
	if err := b.Register(1, Accelerator{Raw: "F7"}, nil); err == nil || !strings.Contains(err.Error(), plugin.ErrCodeUnsupported) {
		t.Errorf("%v, want %s", err, plugin.ErrCodeUnsupported)
	}
}

// Before this backend no shortcut worked on Linux without a hook of the application.
func TestLinuxShortcutFiresOnRealKeyInput(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X server")
	}
	p, other := New(), New()
	states := make(chan ShortcutState, 8)
	// Its handler may register another one.
	if err := p.RegisterShortcut("Ctrl+Alt+Shift+K", func(e ShortcutEvent) {
		if e.State == StatePressed {
			if err := p.RegisterShortcut("Ctrl+F9", nil); err != nil {
				t.Error(err)
			}
		}
		states <- e.State
	}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := p.UnregisterAll(); err != nil {
			t.Error(err)
		}
	}()
	if err := other.RegisterShortcut("Ctrl+Alt+Shift+K", nil); err == nil || !strings.Contains(err.Error(), ErrShortcutAlreadyRegistered.Error()) {
		t.Errorf("a second time: %v", err)
	}
	pressKeys(t, 0xffe3, 0xffe9, 0xffe1, 0x6b) // Control, Alt, Shift, k
	for _, want := range []ShortcutState{StatePressed, StateReleased} {
		select {
		case got := <-states:
			if got != want {
				t.Errorf("%v, want %v", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the shortcut did not fire")
		}
	}
}

// pressKeys presses the keys in their order with XTEST and releases them the other way around.
func pressKeys(t *testing.T, keysyms ...uint32) {
	t.Helper()
	conn, err := x11rb.Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	op, err := conn.Extension("XTEST")
	if err != nil {
		t.Skip(err)
	}
	r, err := conn.Call(x11rb.GetKeyboardMapping, 0, conn.MinKeycode, conn.MaxKeycode-conn.MinKeycode+1, uint16(0))
	if err != nil {
		t.Fatal(err)
	}
	var codes []byte
	for _, s := range keysyms {
		for i := 32; i < len(r); i += 4 {
			if binary.LittleEndian.Uint32(r[i:]) == s {
				codes = append(codes, conn.MinKeycode+byte((i-32)/4/int(r[1])))
				break
			}
		}
	}
	if len(codes) != len(keysyms) {
		t.Fatal(errors.New("the keyboard has not all keys"))
	}
	key := func(kind, code byte) {
		if err := conn.Check(op, 2, kind, code, uint16(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0), uint32(0)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range codes {
		key(2, c)
	}
	for i := range codes {
		key(3, codes[len(codes)-1-i])
	}
}

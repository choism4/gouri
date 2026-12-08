//go:build windows

package global_shortcut

import (
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var procSendInput = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")

// keyboardInput mirrors INPUT{type=INPUT_KEYBOARD, ki=KEYBDINPUT} on 64-bit Windows
// (sizeof(INPUT) == 40: the union is sized by MOUSEINPUT).
type keyboardInput struct {
	typ     uint32
	_       uint32
	wVk     uint16
	wScan   uint16
	dwFlags uint32
	time    uint32
	extra   uintptr
	_       [8]byte
}

const (
	inputKeyboard  = 1
	keyEventFKeyUp = 0x0002
	vkShift        = 0x10
	vkControl      = 0x11
	vkMenu         = 0x12
)

func sendKeys(t *testing.T, vks []uint16, up bool) {
	t.Helper()
	in := make([]keyboardInput, len(vks))
	for i, vk := range vks {
		in[i] = keyboardInput{typ: inputKeyboard, wVk: vk}
		if up {
			in[i].dwFlags = keyEventFKeyUp
		}
	}
	n, _, err := procSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		t.Fatalf("SendInput injected %d of %d events: %v", n, len(in), err)
	}
}

// Regression: RegisterHotKey was called with hwnd=0 from whichever goroutine handled
// the IPC command. WM_HOTKEY then went to that OS thread's queue, which nothing
// pumps, and DispatchWMHotKey had no caller, so no global shortcut ever fired.
// This test presses the chord with real injected keyboard input.
func TestWindowsGlobalShortcutFiresOnRealKeyInput(t *testing.T) {
	if os.Getenv("GOURI_WINDOWS_E2E") != "1" {
		t.Skip("set GOURI_WINDOWS_E2E=1 on an interactive Windows desktop")
	}
	if unsafe.Sizeof(keyboardInput{}) != 40 && unsafe.Sizeof(uintptr(0)) == 8 {
		t.Fatalf("sizeof(INPUT) = %d, want 40", unsafe.Sizeof(keyboardInput{}))
	}
	accel, err := ParseAcceleratorForOS("Ctrl+Alt+Shift+F9", "windows")
	if err != nil {
		t.Fatal(err)
	}
	b := defaultBackend()
	states := make(chan ShortcutState, 8)
	const id = 0x5A17
	if err := b.Register(id, accel, func(s ShortcutState) { states <- s }); err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		if err := b.Unregister(id); err != nil {
			t.Errorf("Unregister: %v", err)
		}
	}()

	chord := []uint16{vkControl, vkMenu, vkShift, uint16(accel.WinVKCode)}
	sendKeys(t, chord, false)
	reversed := []uint16{uint16(accel.WinVKCode), vkShift, vkMenu, vkControl}
	defer sendKeys(t, reversed, true)

	select {
	case s := <-states:
		if s != StatePressed {
			t.Fatalf("first state = %q, want Pressed", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("global shortcut did not fire within 5s of the key chord")
	}
	// Hold, then release: the release must be reported (tauri-plugin-global-shortcut
	// delivers both Pressed and Released on Windows).
	time.Sleep(200 * time.Millisecond)
	sendKeys(t, reversed, true)
	select {
	case s := <-states:
		if s != StateReleased {
			t.Fatalf("second state = %q, want Released", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no Released state within 5s of key up")
	}

	// A second registration of the same chord must surface the OS error instead of
	// reporting success.
	if err := b.Register(id+1, accel, func(ShortcutState) {}); err == nil {
		_ = b.Unregister(id + 1)
		t.Fatal("registering an already registered chord succeeded")
	}
}

package windows

import "testing"

type enableFake struct {
	fakeUser32
	calls []struct {
		hwnd    HWND
		enabled bool
	}
}

func (f *enableFake) EnableWindow(hwnd HWND, enabled bool) bool {
	f.calls = append(f.calls, struct {
		hwnd    HWND
		enabled bool
	}{hwnd, enabled})
	return true
}

func TestWindowSetEnable(t *testing.T) {
	prev := sys
	f := &enableFake{}
	sys = f
	t.Cleanup(func() { sys = prev })

	w := newWindow(0x123, Hooks{})
	w.SetEnable(false)
	w.SetEnable(true)
	if len(f.calls) != 2 || f.calls[0].hwnd != 0x123 || f.calls[0].enabled || !f.calls[1].enabled {
		t.Fatalf("unexpected EnableWindow calls: %+v", f.calls)
	}

	w.OnNCDestroy()
	w.SetEnable(false)
	if len(f.calls) != 2 {
		t.Fatalf("destroyed window should not call EnableWindow: %+v", f.calls)
	}
}

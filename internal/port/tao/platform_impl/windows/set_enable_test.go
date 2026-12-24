package windows

import "testing"

type enableFake struct {
	fakeUser32
	calls []struct {
		hwnd    HWND
		enabled bool
	}
	onCall func()
}

func (f *enableFake) EnableWindow(hwnd HWND, enabled bool) bool {
	f.calls = append(f.calls, struct {
		hwnd    HWND
		enabled bool
	}{hwnd, enabled})
	if f.onCall != nil {
		f.onCall()
	}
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

	// Window must remain held during EnableWindow (OnNCDestroy defers release until SetEnable returns).
	releasedInside := false
	f.onCall = func() {
		w.OnDestroyMsg()
		w.OnNCDestroy()
		releasedInside = w.life.released
	}
	w.SetEnable(false)
	if releasedInside {
		t.Fatal("window released before EnableWindow returned")
	}
	if !w.life.released {
		t.Fatal("window should be released after SetEnable returns")
	}

	f.onCall = nil
	w.SetEnable(false)
	if len(f.calls) != 3 {
		t.Fatalf("destroyed window should not call EnableWindow: %+v", f.calls)
	}
}

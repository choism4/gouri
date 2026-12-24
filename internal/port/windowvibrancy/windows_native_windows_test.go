// SPDX-License-Identifier: Apache-2.0 OR MIT

package windowvibrancy

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

// TestNativeWithoutAWindow makes each call with a window that does not exist.
func TestNativeWithoutAWindow(t *testing.T) {
	sys := NativeWindows()
	if v := sys.OSVersion(); v.Major < 10 || v.Build < 10240 {
		t.Errorf("%+v", v)
	}
	if n := unsafe.Sizeof(windowCompositionAttribData{}); n != 24 {
		t.Errorf("WINDOWCOMPOSITIONATTRIBDATA has %d bytes", n)
	}
	if n := unsafe.Sizeof(osVersionInfo{}); n != 276 {
		t.Errorf("OSVERSIONINFOW has %d bytes", n)
	}
	const eHandle = 0x80070006
	if hr := sys.DwmSetWindowAttributeU32(0xBAD0, DwmWASystemBackdropType, DwmSBTNone); hr != eHandle {
		t.Errorf("%#x", hr)
	}
	sys.DwmEnableBlurBehindWindow(0xBAD0, false)
	sys.SetWindowCompositionAttribute(0xBAD0, WindowCompositionAttrib, AccentPolicy{})
}

// TestNativeBackdrop asks a hidden window for the backdrop that the effects give it.
func TestNativeBackdrop(t *testing.T) {
	guitest.Require(t)
	sys := NativeWindows()
	const popup = 0x80000000
	class := []uint16{'S', 'T', 'A', 'T', 'I', 'C', 0}
	hwnd, _, err := win32.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(&class[0])), 0, popup, 0, 0, 100, 100, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer win32.User32DLL.NewProc("DestroyWindow").Call(hwnd)
	dark := true
	if sys.OSVersion().Build < MinBuildBackdropType {
		err := ApplyMicaWindows(sys, hwnd, nil)
		var e *Error
		if sys.OSVersion().Build < MinBuildUndocumentedMica && (!errors.As(err, &e) || e.Kind != ErrUnsupportedPlatformVersion) {
			t.Errorf("mica: %v", err)
		}
		for _, call := range []func() error{
			func() error { return ApplyAcrylicWindows(sys, hwnd, &Color{1, 2, 3, 0}) }, func() error { return ClearAcrylicWindows(sys, hwnd) },
		} {
			if err := call(); err != nil {
				t.Error(err)
			}
		}
		return
	}
	for name, c := range map[string]struct {
		call func() error
		want uint32
	}{
		"mica":    {func() error { return ApplyMicaWindows(sys, hwnd, &dark) }, DwmSBTMainWindow},
		"acrylic": {func() error { return ApplyAcrylicWindows(sys, hwnd, nil) }, DwmSBTTransientWindow},
		"tabbed":  {func() error { return ApplyTabbedWindows(sys, hwnd, nil) }, DwmSBTTabbedWindow},
		"clear":   {func() error { return ClearMicaWindows(sys, hwnd) }, DwmSBTNone},
	} {
		if err := c.call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var got uint32
		hr, _, _ := win32.DwmapiDLL.NewProc("DwmGetWindowAttribute").Call(hwnd, uintptr(DwmWASystemBackdropType), uintptr(unsafe.Pointer(&got)), 4)
		if hr != 0 || got != c.want {
			t.Errorf("%s: %#x, backdrop %d, not %d", name, hr, got, c.want)
		}
	}
}

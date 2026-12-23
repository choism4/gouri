// Tests of the calls themselves: how the results of Windows are read.

package windows

import (
	"reflect"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"
)

// dirtyResult is what the functions replaced by withDirtyResult return.
var dirtyResult atomic.Uintptr

var dirtyFunction = syscall.NewCallback(func() uintptr { return dirtyResult.Load() })

// withDirtyResult lets proc call a function that does nothing and returns result.
func withDirtyResult(t *testing.T, proc *syscall.LazyProc, result uintptr, f func()) {
	t.Helper()
	if err := proc.Find(); err != nil {
		t.Skip(err)
	}
	// The address in the syscall.Proc that LazyProc has found.
	p := reflect.ValueOf(proc).Elem().FieldByName("proc")
	addr := (*uintptr)(unsafe.Pointer(p.Elem().FieldByName("addr").UnsafeAddr()))
	old := *addr
	dirtyResult.Store(result)
	*addr = dirtyFunction
	defer func() { *addr = old }()
	f()
}

// A BOOL has 32 bits and an ATOM 16. What a function leaves in the rest of the register
// says nothing.
func TestNativeResultWidths(t *testing.T) {
	var u user32
	var k keyboardUser32
	ok := func(_ any, ok bool) bool { return ok }
	noError := func(_ any, err error) bool { return err == nil }
	for _, tc := range []struct {
		name string
		proc *syscall.LazyProc
		call func() bool
		bits int
	}{
		{"AdjustWindowRectEx", procAdjustWindowRectEx, func() bool { return noError(u.AdjustWindowRectEx(RECT{}, 0, false, 0)) }, 32},
		{"AdjustWindowRectExForDPI", procAdjustWindowRectExForDpi, func() bool { return ok(u.AdjustWindowRectExForDPI(RECT{}, 0, false, 0, 96)) }, 32},
		{"ClientToScreen", procClientToScreen, func() bool { return ok(u.ClientToScreen(0, POINT{})) }, 32},
		{"ClipCursor", procClipCursor, func() bool { return u.ClipCursor(nil) }, 32},
		{"DeleteObject", procDeleteObject, func() bool { return u.DeleteObject(0) }, 32},
		{"DestroyWindow", procDestroyWindow, func() bool { return u.DestroyWindow(0) }, 32},
		{"EnableNonClientDpiScaling", procEnableNonClientDpiScaling, func() bool { r, _ := u.EnableNonClientDpiScaling(0); return r }, 32},
		{"EnumDisplaySettingsEx", procEnumDisplaySettingsExW, func() bool { return ok(u.EnumDisplaySettingsEx(nil, 0, 0)) }, 32},
		{"GetClientRect", procGetClientRect, func() bool { return ok(u.GetClientRect(0)) }, 32},
		{"GetClipCursor", procGetClipCursor, func() bool { return ok(u.GetClipCursor()) }, 32},
		{"GetCursorPos", procGetCursorPos, func() bool { return noError(u.GetCursorPos()) }, 32},
		{"GetHighContrastFlags", procSystemParametersInfoA, func() bool { return ok(u.GetHighContrastFlags()) }, 32},
		{"GetMessage", procGetMessageW, func() bool { return u.GetMessage(&MSG{}, 0, 0, 0) }, 32},
		{"GetMonitorInfo", procGetMonitorInfoW, func() bool { return ok(u.GetMonitorInfo(0)) }, 32},
		{"GetUpdateRect", procGetUpdateRect, func() bool { return u.GetUpdateRect(0) }, 32},
		{"GetWindowPlacement", procGetWindowPlacement, func() bool { return ok(u.GetWindowPlacement(0)) }, 32},
		{"GetWindowRect", procGetWindowRect, func() bool { return ok(u.GetWindowRect(0)) }, 32},
		{"InvalidateRect", procInvalidateRect, func() bool { return u.InvalidateRect(0, false) }, 32},
		{"IsIconic", procIsIconic, func() bool { return u.IsIconic(0) }, 32},
		{"IsProcessDPIAware", procIsProcessDPIAware, func() bool { return u.IsProcessDPIAware() }, 32},
		{"IsWindowVisible", procIsWindowVisible, func() bool { return u.IsWindowVisible(0) }, 32},
		{"PeekMessage", procPeekMessageW, func() bool { return u.PeekMessage(&MSG{}, 0, 0, 0, 0) }, 32},
		{"PostMessage", procPostMessageW, func() bool { return u.PostMessage(0, 0, 0, 0) }, 32},
		{"PostThreadMessage", procPostThreadMessageW, func() bool { return u.PostThreadMessage(0, 0, 0, 0) }, 32},
		{"RedrawWindow", procRedrawWindow, func() bool { return u.RedrawWindow(0, 0) }, 32},
		{"RegisterClassEx", procRegisterClassExW, func() bool { return u.RegisterClassEx(&WNDCLASSEXW{}, nil) }, 16},
		{"RegisterRawInputDevices", procRegisterRawInputDevices, func() bool { return u.RegisterRawInputDevices(make([]RAWINPUTDEVICE, 1)) }, 32},
		{"RegisterTouchWindow", procRegisterTouchWindow, func() bool { return u.RegisterTouchWindow(0, 0) }, 32},
		{"SetForegroundWindow", procSetForegroundWindow, func() bool { return u.SetForegroundWindow(0) }, 32},
		{"SetProcessDPIAware", procSetProcessDPIAware, func() bool { r, _ := u.SetProcessDPIAware(); return r }, 32},
		{"SetProcessDpiAwarenessContext", procSetProcessDpiAwarenessContext, func() bool { r, _ := u.SetProcessDpiAwarenessContext(0); return r }, 32},
		{"SetWindowDisplayAffinity", procSetWindowDisplayAffinity, func() bool { return u.SetWindowDisplayAffinity(0, 0) }, 32},
		{"SetWindowText", procSetWindowTextW, func() bool { return u.SetWindowText(0, nil) }, 32},
		{"UpdateWindow", procUpdateWindow, func() bool { return u.UpdateWindow(0) }, 32},
		{"GetKeyboardState", procGetKeyboardState, func() bool { return k.GetKeyboardState(&[256]byte{}) }, 32},
		{"ImmReleaseContext", procImmReleaseContext, func() bool { return k.ImmReleaseContext(0, 0) }, 32},
		{"PeekKeyMessage", procPeekMessageW, func() bool { return ok(k.PeekKeyMessage(0, 0, 0, 0)) }, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dirt := ^uintptr(0) << tc.bits
			for result, want := range map[uintptr]bool{0: false, dirt: false, 1: true, dirt | 1: true, 1 << (tc.bits - 1): true} {
				withDirtyResult(t, tc.proc, result, func() {
					if got := tc.call(); got != want {
						t.Errorf("%#x is read as %v", result, got)
					}
				})
			}
		})
	}
	// An NTSTATUS has 32 bits, too, and 0 is success.
	withDirtyResult(t, procRtlGetVersion, 0xDEAD_0000_0001, func() {
		if got := u.GetWindowsBuildVersion(); got != 0 {
			t.Errorf("version %d of a call that failed", got)
		}
	})
	if u.GetWindowsBuildVersion() == 0 {
		t.Error("no version")
	}
}

// HKEY_CURRENT_USER is widened with its sign, as in winreg.h.
func TestNativeCurrentUserKey(t *testing.T) {
	if got := uintptr(HKEY_CURRENT_USER); got != ^uintptr(0x7FFFFFFE) || uint32(got) != 0x80000001 {
		t.Errorf("HKEY_CURRENT_USER is %#x", got)
	}
	const ERROR_FILE_NOT_FOUND = 2
	name := encodeWide("Gouri has no such key")
	open := func(root uintptr) uintptr {
		r, _, _ := procRegGetValueW.Call(root, uintptr(unsafe.Pointer(&name[0])), 0, 0xFFFF, 0, 0, 0)
		return r
	}
	if got := open(uintptr(HKEY_CURRENT_USER)); got != ERROR_FILE_NOT_FOUND {
		t.Errorf("error %d for a key that is not there", got)
	}
	t.Logf("without the sign: error %d", open(uintptr(uint32(HKEY_CURRENT_USER))))
}

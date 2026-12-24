// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	syswin "github.com/choism4/gouri/internal/port/sys/win32"
)

// TestNativeWinSkipTaskbar exercises Window.SetSkipTaskbar against real
// ITaskbarList4 COM on a real Win32 window (windows-latest runner).
func TestNativeWinSkipTaskbar(t *testing.T) {
	guitest.Require(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized, err := syswin.CoInitializeSTA()
	if err != nil {
		t.Fatal(err)
	}
	if initialized {
		defer syswin.CoUninitialize()
	}
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const wsOverlappedWindow = 0x00CF0000
	h, _, e := user32DLL.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, wsOverlappedWindow, 0, 0, 120, 80, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(e)
	}
	w := newWindow(h, Hooks{})
	defer func() { user32DLL.NewProc("DestroyWindow").Call(h); w.OnNCDestroy() }()

	if err := w.SetSkipTaskbar(true); err != nil {
		t.Fatalf("SetSkipTaskbar(true): %v", err)
	}
	w.state.mu.Lock()
	skip := w.state.skipTaskbar
	w.state.mu.Unlock()
	if !skip {
		t.Fatal("skipTaskbar state not set true")
	}
	if err := w.SetSkipTaskbar(false); err != nil {
		t.Fatalf("SetSkipTaskbar(false): %v", err)
	}
	w.state.mu.Lock()
	skip = w.state.skipTaskbar
	w.state.mu.Unlock()
	if skip {
		t.Fatal("skipTaskbar state not cleared false")
	}
}

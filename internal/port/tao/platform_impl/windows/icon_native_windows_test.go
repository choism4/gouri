// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	"bytes"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	syswin "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tao"
)

// Run only on the Windows comparison runner. A stock class routes the two
// WM_SETICON calls through DefWindowProc independently of our own procedure.
func TestNativeWinIcons(t *testing.T) {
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
	h, _, e := user32DLL.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 100, 100, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(e)
	}
	w := newWindow(h, Hooks{})
	defer func() { user32DLL.NewProc("DestroyWindow").Call(h); w.OnNCDestroy() }()
	makeIcon := func(r byte) tao.Icon {
		i, bad := tao.IconFromRGBA(NativeIcons(), bytes.Repeat([]byte{r, 20, 30, 255}, 256), 16, 16)
		if bad != nil {
			t.Fatal(bad)
		}
		return i
	}
	small, big := makeIcon(1), makeIcon(2)
	defer small.Close()
	defer big.Close()
	s, b := small.Inner().(WinIcon), big.Inner().(WinIcon)
	if err := w.SetWindowIcon(&small); err != nil {
		t.Fatal(err)
	}
	if err := w.SetTaskbarIcon(&big); err != nil {
		t.Fatal(err)
	}
	small.Close()
	big.Close()
	get := func(slot uintptr) uintptr {
		v, _, _ := user32DLL.NewProc("SendMessageW").Call(h, 0x7f, slot, 0)
		return v
	}
	if s.AsRawHandle() == 0 || b.AsRawHandle() == 0 || get(0) != s.AsRawHandle() || get(1) != b.AsRawHandle() {
		t.Fatal("icon slots")
	}
	if err := w.SetWindowIcon(nil); err != nil || s.AsRawHandle() != 0 || get(1) != b.AsRawHandle() {
		t.Fatal("small removal disturbed big", err)
	}
	state, n := tao.ProgressStateNormal, uint64(25)
	if err := NativeTaskbar().SetProgressBar(w, tao.ProgressBarState{State: &state, Progress: &n}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetTaskbarIcon(nil); err != nil || b.AsRawHandle() != 0 {
		t.Fatal("big removal", err)
	}
}

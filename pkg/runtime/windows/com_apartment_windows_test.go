//go:build windows

package windows

import (
	"runtime"
	"testing"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// The thread of an app has no COM apartment left after Run. Otherwise Windows closes it when
// the thread ends, and calls the drop targets, which are Go, where Go cannot run anymore.
func TestCleanupClosesTheApartment(t *testing.T) {
	const coENotInitialized = 0x800401F0
	apartment := func() uint32 {
		out := new([2]int32)
		hr, _, _ := syswin32.Ole32DLL.NewProc("CoGetApartmentType").Call(uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&out[1])))
		return uint32(hr)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // for good: the thread ends here
		if hr := apartment(); hr != coENotInitialized {
			t.Errorf("apartment before the app: HRESULT %#08x", hr)
			return
		}
		a, err := NewApp()
		if err == nil {
			err = a.ensureMainThreadInit()
		}
		if err != nil {
			t.Errorf("init: %v", err)
			return
		}
		if hr := apartment(); hr != 0 {
			t.Errorf("no apartment while the app runs: HRESULT %#08x", hr)
		}
		a.cleanupOnExit()
		if hr := apartment(); hr != coENotInitialized {
			t.Errorf("the apartment is left after the app: HRESULT %#08x", hr)
		}
	}()
	<-done
}

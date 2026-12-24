//go:build windows

package windows

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// onEndingThread runs f on a thread that ends with it.
func onEndingThread(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // for good
		f()
	}()
	<-done
}

func apartmentType() (hr uint32, aptType, qualifier int32) {
	var out [2]int32
	r, _, _ := syswin32.Ole32DLL.NewProc("CoGetApartmentType").Call(uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&out[1])))
	return uint32(r), out[0], out[1]
}

// hasApartment reports whether this thread itself initialized a COM apartment.
// When another thread in the process is in the MTA, CoGetApartmentType returns
// S_OK with APTTYPE_MTA and APTTYPEQUALIFIER_IMPLICIT_MTA on a thread that never
// initialized COM itself.
func hasApartment() bool {
	const (
		coENotInitialized            = 0x800401F0
		aptTypeMTA                   = 1
		aptTypeQualifierImplicitMTA  = 1
		aptTypeQualifierNAOnImplicit = 4
	)
	hr, aptType, qualifier := apartmentType()
	if hr == coENotInitialized {
		return false
	}
	if hr == 0 && ((aptType == aptTypeMTA && qualifier == aptTypeQualifierImplicitMTA) || qualifier == aptTypeQualifierNAOnImplicit) {
		return false
	}
	return true
}

// withProcessMTA keeps one dedicated OS thread in the multithreaded apartment for the duration of f.
func withProcessMTA(t *testing.T, f func()) {
	t.Helper()
	const coinitMultithreaded = 0x0
	ready := make(chan uint32, 1)
	done := make(chan struct{})
	released := make(chan struct{})
	go func() {
		runtime.LockOSThread() // for good: guarantee a fresh thread and destroy it on exit
		hr, _, _ := syswin32.ProcCoInitializeEx.Call(0, coinitMultithreaded)
		code := uint32(hr)
		ready <- code
		<-done
		if code == 0 || code == 1 {
			syswin32.CoUninitialize()
		}
		close(released)
	}()
	if hr := <-ready; hr != 0 && hr != 1 {
		close(done)
		<-released
		t.Fatalf("CoInitializeEx(COINIT_MULTITHREADED) failed: HRESULT 0x%08x", hr)
	}
	defer func() {
		close(done)
		<-released
	}()
	f()
}

// An app leaves no COM apartment on its thread, however Run ends. Windows would close it when the thread
// ends, and call the drop targets, which are Go, where Go cannot run any more.
func TestAppClosesTheApartment(t *testing.T) {
	guitest.Require(t) // the window that wakes the event loop is a real one
	runAppClosesTheApartment(t)
}

func TestAppClosesTheApartmentWithProcessMTA(t *testing.T) {
	guitest.Require(t) // the window that wakes the event loop is a real one
	withProcessMTA(t, func() {
		onEndingThread(func() {
			hr, aptType, qualifier := apartmentType()
			if hr != 0 || aptType != 1 || qualifier != 1 {
				t.Errorf("fresh thread with process MTA: CoGetApartmentType = hr 0x%08x aptType %d qualifier %d; want 0, 1 (APTTYPE_MTA), 1 (APTTYPEQUALIFIER_IMPLICIT_MTA)", hr, aptType, qualifier)
			}
			if hasApartment() {
				t.Errorf("fresh thread with process MTA reported an apartment (hr 0x%08x aptType %d qualifier %d)", hr, aptType, qualifier)
			}
		})
		runAppClosesTheApartment(t)
	})
}

func runAppClosesTheApartment(t *testing.T) {
	t.Helper()
	planted := errors.New("planted")
	noPanic := func(t *testing.T, f func()) {
		defer func() {
			if p := recover(); p != nil {
				t.Error("panic:", p)
			}
		}()
		f()
	}
	for name, run := range map[string]func(*testing.T, *App){
		"quit": func(t *testing.T, a *App) {
			a.DispatchMainAsync(func() {
				if !hasApartment() {
					t.Error("no apartment while the app runs")
				}
				a.Quit()
			})
			if err := a.Run(); err != nil {
				t.Error(err)
			}
		},
		"no start": func(t *testing.T, a *App) {
			registerWindowClasses = func() error { return planted }
			defer func() { registerWindowClasses = registerWin32WindowClasses }()
			for range 2 {
				if err := a.Run(); err != planted {
					t.Error(err)
				}
				if hasApartment() {
					t.Error("an apartment is left after a start that failed")
				}
			}
			registerWindowClasses = registerWin32WindowClasses
			a.DispatchMainAsync(a.Quit)
			if err := a.Run(); err != nil {
				t.Error("after two starts that failed:", err)
			}
		},
		"panic": func(t *testing.T, a *App) {
			a.DispatchMainAsync(func() { panic(planted) })
			defer func() {
				if p := recover(); p != planted {
					t.Error("panic:", p)
				}
			}()
			_ = a.Run()
		},
	} {
		t.Run(name, func(t *testing.T) {
			onEndingThread(func() {
				noPanic(t, func() {
					a, err := NewApp()
					if err != nil {
						t.Error(err)
						return
					}
					if hasApartment() {
						t.Error("an apartment before the app")
					}
					run(t, a)
					if hasApartment() {
						t.Error("an apartment is left after the app")
					}
				})
			})
		})
	}
}

// OLE still has a drop target when the thread of its app ends. In a process of its own, because without
// the cleanup that is the end of the process.
func TestDropTargetAtTheEndOfTheThread(t *testing.T) {
	const child = "GOURI_TEST_DROP_TARGET_CHILD"
	if os.Getenv(child) == "" {
		if !guitest.Enabled() {
			t.Skip(guitest.SkipReason("this test"))
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestDropTargetAtTheEndOfTheThread$", "-test.count=1")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	guitest.Require(t) // not above: the two processes would wait for each other
	for range 10 {
		onEndingThread(func() {
			a, err := NewApp()
			if err == nil {
				err = a.ensureMainThreadInit()
			}
			if err != nil {
				t.Error(err)
				return
			}
			const messageOnly = ^uintptr(2)
			hwnd, _, _ := syswin32.ProcCreateWindowExW.Call(0, uintptr(unsafe.Pointer(syswin32.UTF16Ptr("STATIC"))), 0, 0, 0, 0, 0, 0, messageOnly, 0, 0, 0)
			target := newDropTarget(nil, hwnd)
			hr, _, _ := procRegisterDragDrop.Call(hwnd, target)
			syswin32.ComRelease(syswin32.PtrFromUintptr(target))
			if hwnd == 0 || hr != 0 {
				t.Errorf("window %#x, RegisterDragDrop %#x", hwnd, uint32(hr))
			}
			a.cleanupOnExit()
			dropMu.Lock()
			defer dropMu.Unlock()
			if len(dropTargets) != 0 {
				t.Errorf("OLE still has %d drop targets", len(dropTargets))
			}
		})
	}
}

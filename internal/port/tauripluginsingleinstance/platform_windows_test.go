//go:build windows

package tauripluginsingleinstance

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
)

type testMsg struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
}

var (
	procPeekMessageW       = user32.NewProc("PeekMessageW")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procIsWindow           = user32.NewProc("IsWindow")
	procGetCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

func currentThread() uintptr {
	id, _, _ := procGetCurrentThreadID.Call()
	return id
}

// The event target window lives on the thread that made it, so the callback runs there
// while that thread takes its messages, and letting go of the lock removes the window
// without ending the message loop.
func TestEventTargetWindowBelongsToItsThread(t *testing.T) {
	guitest.Require(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// pump gives the messages of this thread to their windows and reports a WM_QUIT.
	pump := func() (quit bool) {
		var m testMsg
		for {
			found, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
			if found == 0 {
				return quit
			}
			quit = quit || m.message == 0x0012
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}

	id := fmt.Sprintf("gouri-test-%d", os.Getpid())
	className, windowName := encodeWide(id+"-sic"), encodeWide(id+"-siw")
	var calledOn uintptr
	var gotArgs []string
	var gotCwd string
	hwnd := createEventTargetWindow(className, windowName, &winUserData{callback: func(_ *tauri.AppHandle, args []string, cwd string) {
		calledOn, gotArgs, gotCwd = currentThread(), args, cwd
	}})
	if hwnd == 0 {
		t.Fatal("no window")
	}
	lock := &windowsInstanceLock{hwnd: hwnd}
	owner, _, _ := procGetWindowThreadProcID.Call(hwnd, 0)
	if owner != currentThread() {
		t.Errorf("the window belongs to thread %d, it was made on %d", owner, currentThread())
	}

	args := []string{`C:\app.exe`, "a|b", "", "한글"}
	type answer struct {
		ok  bool
		err error
	}
	sent := make(chan answer, 1)
	go func() {
		found, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(&className[0])), uintptr(unsafe.Pointer(&windowName[0])))
		if found != hwnd {
			sent <- answer{err: fmt.Errorf("FindWindowW gave %#x, want %#x", found, hwnd)}
			return
		}
		ok, err := forwardArguments(found, `C:\work`, args, false)
		sent <- answer{ok, err}
	}()
	for deadline := time.Now().Add(15 * time.Second); ; {
		pump()
		select {
		case a := <-sent:
			if !a.ok {
				t.Fatalf("the arguments were not taken: %v", a.err)
			}
		default:
			if time.Now().After(deadline) {
				t.Fatal("no answer")
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		break
	}
	if calledOn != currentThread() || !slices.Equal(gotArgs, args) || gotCwd != `C:\work` {
		t.Errorf("callback on thread %d (want %d) with %q in %q", calledOn, currentThread(), gotArgs, gotCwd)
	}

	lock.Close()
	if there, _, _ := procIsWindow.Call(hwnd); there != 0 {
		t.Error("the window outlives the lock")
	}
	if pump() {
		t.Error("letting go of the lock ended the message loop")
	}
	winDataMu.Lock()
	defer winDataMu.Unlock()
	if len(winDataMap) != 0 {
		t.Errorf("%d user data left", len(winDataMap))
	}
}

func TestDecodeCopyData(t *testing.T) {
	for _, c := range []struct {
		kind uintptr
		raw  string
		cwd  string
		args []string
		ok   bool
	}{
		{wmCopyDataSingleInstanceDataNUL, "C:\\w\x00app\x00a|b\x00", `C:\w`, []string{"app", "a|b", ""}, true},
		{wmCopyDataSingleInstanceData, "C:\\w|app|a\x00rest", `C:\w`, []string{"app", "a"}, true},
		{7, "C:\\w", "", nil, false},
	} {
		args, cwd, ok := decodeCopyData(c.kind, []byte(c.raw))
		if ok != c.ok || cwd != c.cwd || !slices.Equal(args, c.args) {
			t.Errorf("%d %q: %q %q %v", c.kind, c.raw, args, cwd, ok)
		}
	}
}

func TestCopyDataByPluginVersion(t *testing.T) {
	args := []string{"app", "한 글", "part|two", ""}
	for _, tc := range []struct {
		version string
		kind    uintptr
		payload string
		want    []string
	}{
		{"2.5.3", 1542, "C:\\work|app|한 글|part|two|\x00", []string{"app", "한 글", "part", "two", ""}},
		{"2.5.4", 1543, "C:\\work\x00app\x00한 글\x00part|two\x00", args},
	} {
		kind, data := copyDataPayload(`C:\work`, args, before(tc.version, 5, 4))
		if kind != tc.kind || string(data) != tc.payload {
			t.Errorf("%s: %d %q", tc.version, kind, data)
		}
		got, dir, ok := decodeCopyData(kind, data)
		if !ok || dir != `C:\work` || !slices.Equal(tc.want, got) {
			t.Errorf("%s: %q %q %v", tc.version, got, dir, ok)
		}
	}
}

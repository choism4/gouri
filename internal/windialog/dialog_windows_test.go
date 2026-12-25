//go:build windows

package windialog

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

// Go keeps the main thread of the process when a goroutine that is locked to it ends. The goroutine that runs the
// tests holds it here, so no dialog gets it, as in a program whose event loop holds it.
func init() { runtime.LockOSThread() }

//go:uintptrescapes
func dialogTestCall(dll, name string, args ...uintptr) uintptr {
	r, _, _ := syscall.NewLazyDLL(dll).NewProc(name).Call(args...)
	return r
}

// The thread of a dialog must end with it: on one that went back to Go, the windows that a dialog leaves behind
// wait for messages that nobody takes, and the owner window waits for them. This needs no window.
func TestDialogThreadEnds(t *testing.T) {
	const synchronize, timeout = 0x00100000, 10000
	for name, run := range map[string]func(func()){
		"message": onDialogThread,
		"file": func(show func()) {
			if err := withDialogApartment(func() error { show(); return nil }); err != nil {
				t.Error(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var thread uintptr
			run(func() {
				thread = dialogTestCall("kernel32.dll", "OpenThread", synchronize, 0, dialogTestCall("kernel32.dll", "GetCurrentThreadId"))
			})
			if thread == 0 {
				t.Fatal("OpenThread failed")
			}
			defer syscall.CloseHandle(syscall.Handle(thread))
			if r := dialogTestCall("kernel32.dll", "WaitForSingleObject", thread, timeout); r != 0 {
				t.Errorf("the thread of a dialog lives on: WaitForSingleObject = %#x", r)
			}
		})
	}
}

// Dialogs come one after another over the same window, and the window answers messages behind and after each.
func TestDialogsAfterEachOther(t *testing.T) {
	guitest.Require(t)
	const wmClose, wmCommand, idCancel, overlappedVisible = 0x0010, 0x0111, 2, 0x10CF0000

	made, closed := make(chan uintptr), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(closed)
		class, _ := syscall.UTF16PtrFromString("STATIC")
		title, _ := syscall.UTF16PtrFromString("owner of the dialogs")
		hwnd := dialogTestCall("user32.dll", "CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
			overlappedVisible, 100, 100, 500, 400, 0, 0, 0, 0)
		made <- hwnd
		var msg [8]uintptr // larger than MSG
		for dialogTestCall("user32.dll", "IsWindow", hwnd) != 0 {
			if int32(dialogTestCall("user32.dll", "GetMessageW", uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)) <= 0 {
				return
			}
			dialogTestCall("user32.dll", "TranslateMessage", uintptr(unsafe.Pointer(&msg[0])))
			dialogTestCall("user32.dll", "DispatchMessageW", uintptr(unsafe.Pointer(&msg[0])))
		}
	}()
	owner := <-made
	if owner == 0 {
		t.Fatal("no owner window")
	}
	t.Cleanup(func() {
		dialogTestCall("user32.dll", "PostMessageW", owner, wmClose, 0, 0)
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Error("the owner window does not close")
		}
	})
	ownerAnswers := func() bool {
		var result uintptr
		return dialogTestCall("user32.dll", "SendMessageTimeoutW", owner, 0, 0, 0, 0, 5000, uintptr(unsafe.Pointer(&result))) != 0
	}

	dir := t.TempDir()
	open := func(title string) (bool, error) {
		_, ok, err := OpenFileDialog(owner, OpenDialogOptions{Title: title, DefaultPath: dir})
		return ok, err
	}
	folder := func(title string) (bool, error) {
		_, ok, err := OpenFileDialog(owner, OpenDialogOptions{Title: title, DefaultPath: dir, Directory: true})
		return ok, err
	}
	save := func(title string) (bool, error) {
		_, ok, err := SaveFileDialog(owner, SaveDialogOptions{Title: title, DefaultPath: dir})
		return ok, err
	}
	ask := func(title string) (bool, error) {
		return AskDialog(owner, AskDialogOptions{Title: title, Message: "text"})
	}
	type outcome struct {
		ok  bool
		err error
	}
	for i, tc := range []struct {
		name string
		show func(title string) (bool, error)
	}{{"open", open}, {"open", open}, {"folder", folder}, {"save", save}, {"ask", ask}, {"save", save}, {"ask", ask}} {
		title := fmt.Sprintf("gouri runtime dialog test %d %d", os.Getpid(), i)
		answer := make(chan outcome, 1)
		go func() {
			ok, err := tc.show(title)
			answer <- outcome{ok, err}
		}()
		name, _ := syscall.UTF16PtrFromString(title)
		var dialog uintptr
		for end := time.Now().Add(15 * time.Second); dialog == 0; time.Sleep(20 * time.Millisecond) {
			found := dialogTestCall("user32.dll", "FindWindowW", 0, uintptr(unsafe.Pointer(name)))
			if found != 0 && dialogTestCall("user32.dll", "IsWindowVisible", found) != 0 {
				dialog = found
			} else if time.Now().After(end) {
				t.Fatalf("dialog %d (%s) never appeared", i, tc.name)
			}
		}
		if !ownerAnswers() {
			t.Fatalf("the owner hangs behind dialog %d (%s)", i, tc.name)
		}
		dialogTestCall("user32.dll", "PostMessageW", dialog, wmCommand, idCancel, 0)
		select {
		case got := <-answer:
			if got.ok || got.err != nil {
				t.Errorf("cancelled dialog %d (%s) = %v, %v; want false", i, tc.name, got.ok, got.err)
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("dialog %d (%s) never answered", i, tc.name)
		}
		if !ownerAnswers() {
			t.Fatalf("the owner hangs after dialog %d (%s)", i, tc.name)
		}
	}
}

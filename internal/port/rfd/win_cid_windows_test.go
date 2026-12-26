// SPDX-License-Identifier: MIT

package rfd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

var (
	testKernel32 = syscall.NewLazyDLL("kernel32.dll")
	testUser32   = syscall.NewLazyDLL("user32.dll")
)

// Go keeps the main thread of the process when a goroutine that is locked to it ends. The goroutine that runs the
// tests holds it here, so no dialog gets it, as in a program whose event loop holds it.
func init() { runtime.LockOSThread() }

//go:uintptrescapes
func testCall(dll *syscall.LazyDLL, name string, args ...uintptr) uintptr {
	r, _, _ := dll.NewProc(name).Call(args...)
	return r
}

// A thread that had a dialog must be gone when the next dialog comes: it does not empty the message queue that it
// still has, and the owner window waits for it. This needs no window.
func TestDialogThreadEnds(t *testing.T) {
	const synchronize = 0x00100000
	thread := onThread(func() uintptr {
		return testCall(testKernel32, "OpenThread", synchronize, 0, testCall(testKernel32, "GetCurrentThreadId"))
	})()
	if thread == 0 {
		t.Fatal("OpenThread failed")
	}
	defer testCall(testKernel32, "CloseHandle", thread)
	if r := testCall(testKernel32, "WaitForSingleObject", thread, 10000); r != 0 {
		t.Errorf("the thread of a dialog lives on: WaitForSingleObject = %#x", r)
	}
}

func TestFromUTF16(t *testing.T) {
	for text, want := range map[string][]uint16{"": {0}, "a\U0001F600b": {'a', 0xD83D, 0xDE00, 'b', 0}, "\uFFFD": {0xFFFD, 0}} {
		if got, ok := fromUTF16(&want[0]); !ok || got != text {
			t.Errorf("%q, %v, want %q", got, ok, text)
		}
	}
	for _, name := range [][]uint16{{'a', 0xD83D, 0}, {0xDE00, 'b', 0}} {
		if got, ok := fromUTF16(&name[0]); ok {
			t.Errorf("%x is %q", name, got)
		}
	}
}

// ownerWindow shows a window on a thread that pumps messages until the test ends.
func ownerWindow(t *testing.T) uintptr {
	t.Helper()
	made, done := make(chan uintptr), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		const overlappedVisible = 0x10CF0000
		class, title := strToVecU16("STATIC"), strToVecU16("owner of the dialogs")
		hwnd := testCall(testUser32, "CreateWindowExW", 0, uintptr(unsafe.Pointer(&class[0])),
			uintptr(unsafe.Pointer(&title[0])), overlappedVisible, 100, 100, 500, 400, 0, 0, 0, 0)
		made <- hwnd
		var msg [8]uintptr // larger than MSG
		for testCall(testUser32, "IsWindow", hwnd) != 0 {
			if int32(testCall(testUser32, "GetMessageW", uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)) <= 0 {
				return
			}
			testCall(testUser32, "TranslateMessage", uintptr(unsafe.Pointer(&msg[0])))
			testCall(testUser32, "DispatchMessageW", uintptr(unsafe.Pointer(&msg[0])))
		}
	}()
	hwnd := <-made
	if hwnd == 0 {
		t.Fatal("no owner window")
	}
	t.Cleanup(func() {
		testCall(testUser32, "PostMessageW", hwnd, 0x0010 /* WM_CLOSE */, 0, 0)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the owner window does not close")
		}
	})
	return hwnd
}

// answersMessages is whether the thread of a window takes messages.
func answersMessages(hwnd uintptr) bool {
	var result uintptr
	return testCall(testUser32, "SendMessageTimeoutW", hwnd, 0, 0, 0, 0, 5000, uintptr(unsafe.Pointer(&result))) != 0
}

// testDialogs shows dialogs one after another over the same window and presses a button in each.
func testDialogs(t *testing.T, press func(dialog uintptr, id int32)) {
	owner := ownerWindow(t)
	for i, tc := range []struct {
		buttons MessageButtons
		press   int32
		want    string
	}{
		{MessageButtons{Kind: Ok}, idOk, "Ok"},
		{MessageButtons{Kind: OkCancel}, idOk, "Ok"},
		{MessageButtons{Kind: OkCancel}, idCancel, "Cancel"},
		{MessageButtons{Kind: YesNo}, idYes, "Yes"},
		{MessageButtons{Kind: YesNo}, idNo, "No"},
		{MessageButtons{Kind: YesNoCancel}, idCancel, "Cancel"},
	} {
		title := fmt.Sprintf("gouri rfd test %d %d", os.Getpid(), i)
		answer := make(chan MessageDialogResult, 1)
		go func() {
			answer <- NewAsyncMessageDialog().SetTitle(title).SetDescription("text").SetButtons(tc.buttons).
				SetParent(RawWindowHandle{HWND: owner}).Show()()
		}()
		name := strToVecU16(title)
		var dialog uintptr
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			dialog = testCall(testUser32, "FindWindowW", 0, uintptr(unsafe.Pointer(&name[0])))
			if dialog != 0 && testCall(testUser32, "IsWindowVisible", dialog) != 0 {
				break
			}
		}
		if dialog == 0 {
			t.Fatalf("dialog %d never appeared", i)
		}
		if !answersMessages(owner) {
			t.Fatalf("the owner hangs behind dialog %d", i)
		}
		press(dialog, tc.press)
		select {
		case got := <-answer:
			if got.String() != tc.want {
				t.Errorf("dialog %d answers %s, want %s", i, got, tc.want)
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("dialog %d never answered, still open: %t", i, testCall(testUser32, "IsWindow", dialog) != 0)
		}
		if !answersMessages(owner) {
			t.Fatalf("the owner hangs after dialog %d", i)
		}
	}
}

func TestDialogsAfterEachOther(t *testing.T) {
	guitest.Require(t)
	if procTaskDialogIndirect.Find() == nil {
		t.Fatal("a test has no manifest, so it should have no version 6 of comctl32.dll")
	}
	testDialogs(t, func(dialog uintptr, id int32) {
		button := testCall(testUser32, "GetDlgItem", dialog, uintptr(id))
		if button == 0 && id == idOk {
			// An OK button that stands alone has the number of Cancel, so that Escape presses it too.
			// MessageBoxW answers IDOK all the same.
			id = idCancel
			button = testCall(testUser32, "GetDlgItem", dialog, uintptr(id))
		}
		if button == 0 {
			t.Fatalf("no button %d", id)
		}
		testCall(testUser32, "PostMessageW", dialog, 0x0111 /* WM_COMMAND */, uintptr(id), button)
	})
}

// TestTaskDialogsAfterEachOther is the same with version 6 of comctl32.dll. The manifest that `gouri build` puts
// into a program asks for it; here a process does before it loads the DLL.
func TestTaskDialogsAfterEachOther(t *testing.T) {
	const child = "GOURI_RFD_TASK_DIALOG_TEST"
	if os.Getenv(child) == "" {
		if !guitest.Enabled() { // the desktop is for the child to lock
			t.Skip("skipping GUI test: " + guitest.SkipReason("this test"))
		}
		run := exec.Command(os.Args[0], "-test.run=^TestTaskDialogsAfterEachOther$", "-test.v")
		run.Env = append(os.Environ(), child+"=1")
		if out, err := run.CombinedOutput(); err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		return
	}
	guitest.Require(t)
	runtime.LockOSThread()
	manifest := filepath.Join(t.TempDir(), "v6.manifest")
	if err := os.WriteFile(manifest, []byte(`<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><dependency><dependentAssembly>`+
		`<assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>`+
		`</dependentAssembly></dependency></assembly>`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := strToVecU16(manifest)
	context := struct {
		size, flags                                uint32
		source                                     *uint16
		architecture, language                     uint16
		directory, resource, application, instance uintptr
	}{source: &source[0]}
	context.size = uint32(unsafe.Sizeof(context))
	handle := testCall(testKernel32, "CreateActCtxW", uintptr(unsafe.Pointer(&context)))
	var cookie uintptr
	if handle == ^uintptr(0) || testCall(testKernel32, "ActivateActCtx", handle, uintptr(unsafe.Pointer(&cookie))) == 0 {
		t.Fatal("no activation context")
	}
	if err := procTaskDialogIndirect.Find(); err != nil {
		t.Fatal(err)
	}
	testDialogs(t, func(dialog uintptr, id int32) {
		// A message box has a static control with the number 0xffff for its text, a task dialog has not.
		if testCall(testUser32, "GetDlgItem", dialog, 0xffff) != 0 {
			t.Error("this is a message box")
		}
		testCall(testUser32, "PostMessageW", dialog, 0x0400+102 /* TDM_CLICK_BUTTON */, uintptr(id), 0)
	})
}

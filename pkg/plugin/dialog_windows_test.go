//go:build windows

package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

// These tests drive the real comdlg32 / Common Item Dialog windows on the runner
// desktop: the dialog is located by its unique title and dismissed with WM_COMMAND.

var (
	dlgTestUser32       = syscall.NewLazyDLL("user32.dll")
	dlgTestFindWindowW  = dlgTestUser32.NewProc("FindWindowW")
	dlgTestPostMessageW = dlgTestUser32.NewProc("PostMessageW")
	dlgTestIsVisible    = dlgTestUser32.NewProc("IsWindowVisible")
)

const (
	dlgTestWMCommand = 0x0111
	dlgTestIDOK      = 1
	dlgTestIDCancel  = 2
)

type dialogOutcome struct {
	paths []string
	ok    bool
	err   error
}

func uniqueDialogTitle(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("gouri dialog test %s %d", t.Name(), time.Now().UnixNano())
}

// findDialogWindow waits until the dialog is shown. Before that it exists but is still
// being filled, and ignores commands.
func findDialogWindow(t *testing.T, title string) uintptr {
	t.Helper()
	ptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		hwnd, _, _ := dlgTestFindWindowW.Call(0, uintptr(unsafe.Pointer(ptr)))
		if hwnd != 0 {
			if visible, _, _ := dlgTestIsVisible.Call(hwnd); visible != 0 {
				return hwnd
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("dialog window %q never appeared", title)
	return 0
}

// pressDialogButton posts the command once and waits for the dialog to return.
func pressDialogButton(t *testing.T, hwnd uintptr, id uintptr, done <-chan dialogOutcome) dialogOutcome {
	t.Helper()
	if ok, _, err := dlgTestPostMessageW.Call(hwnd, dlgTestWMCommand, id, 0); ok == 0 {
		t.Fatalf("PostMessage(WM_COMMAND %d): %v", id, err)
	}
	select {
	case out := <-done:
		return out
	case <-time.After(15 * time.Second):
		t.Fatalf("dialog did not close after WM_COMMAND %d", id)
		return dialogOutcome{}
	}
}

// samePath compares by file identity: the runner's temp dir is reported in 8.3
// short form (RUNNER~1) by os.TempDir but in long form by the shell dialogs.
func samePath(t *testing.T, a, b string) bool {
	t.Helper()
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA != nil || errB != nil {
		t.Logf("stat %q: %v; stat %q: %v", a, errA, b, errB)
		return false
	}
	return os.SameFile(ia, ib)
}

func runOpenDialog(opts OpenDialogOptions) <-chan dialogOutcome {
	done := make(chan dialogOutcome, 1)
	go func() {
		paths, ok, err := newDefaultDialogBackend().Open(context.Background(), opts)
		done <- dialogOutcome{paths: paths, ok: ok, err: err}
	}()
	return done
}

func TestWindowsDialogDirectoryPickerReturnsFolder(t *testing.T) {
	guitest.Require(t)
	dir := t.TempDir()
	title := uniqueDialogTitle(t)
	done := runOpenDialog(OpenDialogOptions{Title: title, DefaultPath: dir, Directory: true})
	hwnd := findDialogWindow(t, title)
	t.Cleanup(func() { dlgTestPostMessageW.Call(hwnd, dlgTestWMCommand, dlgTestIDCancel, 0) })
	out := pressDialogButton(t, hwnd, dlgTestIDOK, done)
	if out.err != nil {
		t.Fatalf("Open(directory) error: %v", out.err)
	}
	if !out.ok || len(out.paths) != 1 {
		t.Fatalf("Open(directory) = %v, %v; want one folder", out.paths, out.ok)
	}
	if !samePath(t, out.paths[0], dir) {
		t.Fatalf("Open(directory) = %q, want %q", out.paths[0], dir)
	}
}

func TestWindowsDialogDirectoryPickerCancel(t *testing.T) {
	guitest.Require(t)
	title := uniqueDialogTitle(t)
	done := runOpenDialog(OpenDialogOptions{Title: title, DefaultPath: t.TempDir(), Directory: true})
	hwnd := findDialogWindow(t, title)
	t.Cleanup(func() { dlgTestPostMessageW.Call(hwnd, dlgTestWMCommand, dlgTestIDCancel, 0) })
	out := pressDialogButton(t, hwnd, dlgTestIDCancel, done)
	if out.err != nil || out.ok || len(out.paths) != 0 {
		t.Fatalf("cancelled folder dialog = (%v, %v, %v); want (nil, false, nil)", out.paths, out.ok, out.err)
	}
}

func TestWindowsDialogOpenFileReturnsPreselectedFile(t *testing.T) {
	guitest.Require(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "picked.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	title := uniqueDialogTitle(t)
	done := runOpenDialog(OpenDialogOptions{Title: title, DefaultPath: file})
	hwnd := findDialogWindow(t, title)
	t.Cleanup(func() { dlgTestPostMessageW.Call(hwnd, dlgTestWMCommand, dlgTestIDCancel, 0) })
	out := pressDialogButton(t, hwnd, dlgTestIDOK, done)
	if out.err != nil || !out.ok || len(out.paths) != 1 || !samePath(t, out.paths[0], file) {
		t.Fatalf("Open(file) = (%v, %v, %v); want [%s]", out.paths, out.ok, out.err, file)
	}
}

// Every button of a message answers with its own label: a person can say no. One dialog after another does, too.
func TestWindowsDialogMessageAnswersWithTheButton(t *testing.T) {
	guitest.Require(t)
	const idYes, idNo = 6, 7
	for _, tc := range []struct {
		buttons string
		press   uintptr
		want    string
	}{
		{`"OkCancel"`, dlgTestIDCancel, "Cancel"},
		{`"OkCancel"`, dlgTestIDOK, "Ok"},
		{`"YesNo"`, idNo, "No"},
		{`"YesNoCancel"`, idYes, "Yes"},
		{`{"OkCancelCustom":["Save","Discard"]}`, dlgTestIDCancel, "Discard"},
	} {
		title := uniqueDialogTitle(t)
		done := make(chan dialogOutcome, 1)
		go func() {
			label, err := newDefaultDialogBackend().(ButtonsDialogBackend).MessageWithButtons(context.Background(),
				MessageDialogOptions{Title: title, Message: "text", Buttons: json.RawMessage(tc.buttons)})
			done <- dialogOutcome{paths: []string{label}, err: err}
		}()
		out := pressDialogButton(t, findDialogWindow(t, title), tc.press, done)
		if out.err != nil || out.paths[0] != tc.want {
			t.Errorf("%s: button %d answers %q, %v; want %q", tc.buttons, tc.press, out.paths[0], out.err, tc.want)
		}
	}
}

func TestWindowsDialogAskCancel(t *testing.T) {
	guitest.Require(t)
	title := uniqueDialogTitle(t)
	done := make(chan dialogOutcome, 1)
	go func() {
		yes, err := newDefaultDialogBackend().(AlertDialogBackend).Ask(context.Background(), AskDialogOptions{Title: title, Message: "text"})
		done <- dialogOutcome{ok: yes, err: err}
	}()
	if out := pressDialogButton(t, findDialogWindow(t, title), dlgTestIDCancel, done); out.ok || out.err != nil {
		t.Errorf("cancelled ask = %v, %v; want false", out.ok, out.err)
	}
}

//go:build windows

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/muda"
)

// needDesktop skips tests that show windows, except where a runner allows them.
func needDesktop(t *testing.T) {
	t.Helper()
	if os.Getenv("GOURI_GUI_TESTS") != "1" {
		t.Skip("GOURI_GUI_TESTS=1 is not set")
	}
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	setUpTestWindows(io.Discard)
}

func TestNativeStructSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the numbers are for 64 bits")
	}
	equal(t, "INPUT", unsafe.Sizeof(input{}), 40)
	equal(t, "SHSTOCKICONINFO", unsafe.Sizeof(shStockIconInfo{}), 544)
	equal(t, "TASKDIALOGCONFIG", len(taskDialogConfig(1, 2, 3)), 160)
}

// What the ownership of this package rests on: the bar is still there in WM_NCDESTROY and dies
// afterwards. The menu of a submenu in it loses its number too, although the popup menu has a row with
// it, but a menu inside that one stays alive until the row is gone.
func TestNativeWindowDestroysItsMenus(t *testing.T) {
	needDesktop(t)
	b := NewBackend(System, func(fn func()) { fn() })
	item := newItem(b, "item")
	nested := newSub(b, "nested", item)
	sub := newSub(b, "sub", nested)
	menu := newMenuOf(b, sub)
	w := createTestWindow("destroyed")
	must(t, InitForHwnd(menu, w))
	m, _ := native(menu)
	_, n := native(sub)
	_, inner := native(nested)

	var inMessage HMENU
	testWindows.message = func(_ HWND, msg uint32, _ uintptr) {
		if msg == WM_NCDESTROY {
			inMessage = System.GetMenu(w)
		}
	}
	defer func() { testWindows.message = nil }()
	bar, inSub := m.hmenu.handle, n.hmenu.handle
	win32Call(tDestroyWindow, w)
	isMenu := func(menu HMENU) bool { return win32Call(tIsMenu, menu) != 0 }
	equal(t, "GetMenu in WM_NCDESTROY", inMessage, bar)
	equal(t, "bar is a menu", isMenu(bar), false)
	equal(t, "menu of the submenu is a menu", isMenu(inSub), false)
	equal(t, "both are known to be gone", m.hmenu.alive() || n.hmenu.alive(), false)
	equal(t, "popup is a menu", isMenu(Hpopupmenu(menu)), true)
	equal(t, "popup of the submenu is a menu", isMenu(Hpopupmenu(sub)), true)

	equal(t, "menu of the nested submenu is a menu", isMenu(inner.hmenu.handle), true)
	equal(t, "it is known to be alive", inner.hmenu.alive(), true)
	must(t, menu.Remove(sub))
	equal(t, "without the row it is a menu", isMenu(inner.hmenu.handle), false)
	equal(t, "without the row it is known to be alive", inner.hmenu.alive(), false)

	// Attached again, the dead submenu is a row that opens nothing.
	other := newMenuOf(b, sub)
	info, text, ok := menuRow(Hpopupmenu(other), 0)
	if !ok || info.HSubMenu != 0 || text != "sub" {
		t.Errorf("row of the dead submenu: %+v %q", info, text)
	}
	closeEach(other, menu, sub, nested, item)
	checkNothingLeft(t, System)
}

// A menu that someone else makes does not have the tag, whatever its number.
func TestNativeMenuOfSomeoneElse(t *testing.T) {
	c := made(newContainer(System, System.CreatePopupMenu))
	equal(t, "alive", c.alive(), true)
	other := System.CreatePopupMenu()
	stale := &container{sys: System, handle: other, tag: c.tag}
	equal(t, "alive with the number of another menu", stale.alive(), false)
	System.DestroyMenu(other)
	System.DestroyMenu(c.handle)
	equal(t, "alive after DestroyMenu", c.alive(), false)
	c.destroy()
}

// Everything is closed from inside the messages that Windows sends during the calls.
func TestNativeCloseInsideMessages(t *testing.T) {
	needDesktop(t)
	b := NewBackend(System, func(fn func()) { fn() })
	for name, act := range map[string]func(menu *muda.Menu, sub *muda.Submenu, item *muda.MenuItem, w HWND){
		"close": func(menu *muda.Menu, sub *muda.Submenu, item *muda.MenuItem, _ HWND) { closeEach(menu, sub, item) },
		"destroy": func(_ *muda.Menu, _ *muda.Submenu, _ *muda.MenuItem, w HWND) {
			win32Call(tDestroyWindow, w)
		},
	} {
		for operation, do := range map[string]func(menu *muda.Menu, item *muda.MenuItem, w HWND){
			"init":   func(menu *muda.Menu, _ *muda.MenuItem, w HWND) { _ = InitForHwnd(menu, w) },
			"append": func(menu *muda.Menu, item *muda.MenuItem, w HWND) { _ = menu.Append(item) },
			"text":   func(_ *muda.Menu, item *muda.MenuItem, _ HWND) { _ = item.SetText("new") },
			"hide":   func(menu *muda.Menu, _ *muda.MenuItem, w HWND) { _ = HideForHwnd(menu, w) },
			"theme": func(menu *muda.Menu, _ *muda.MenuItem, w HWND) {
				_ = SetThemeForHwnd(menu, w, muda.MenuThemeDark)
				pump(0)
			},
			"remove": func(menu *muda.Menu, _ *muda.MenuItem, w HWND) { _ = RemoveForHwnd(menu, w) },
		} {
			for n := 1; n < 40; n++ {
				item := newItem(b, "item")
				sub := newSub(b, "sub", item)
				menu := newMenuOf(b, sub, item)
				w := createTestWindow(operation)
				System.ShowWindow(w, 5)
				if operation != "init" {
					must(t, InitForHwndWithTheme(menu, w, muda.MenuThemeLight))
				}
				messages := 0
				testWindows.message = func(HWND, uint32, uintptr) {
					if messages++; messages == n {
						act(menu, sub, item, w)
					}
				}
				do(menu, item, w)
				testWindows.message = nil
				if win32Call(tIsWindow, w) != 0 {
					win32Call(tDestroyWindow, w)
				}
				closeEach(menu, sub, item)
				checkNothingLeft(t, System)
				if t.Failed() {
					t.Fatalf("%s, %s in message %d", operation, name, n)
				}
				if messages < n {
					t.Logf("%s, %s: inside %d messages", operation, name, messages)
					break
				}
			}
		}
	}
	events()
}

// GDI and USER objects go back to where they were.
func TestNativeLeaks(t *testing.T) {
	needDesktop(t)
	b := NewBackend(System, func(fn func()) { fn() })
	cycle := func() {
		icon, err := b.IconFromPath("testdata/icon.ico", nil)
		if err != nil {
			t.Fatal(err)
		}
		item := newItem(b, "item")
		setKey(t, item, "Ctrl+KeyA")
		picture := muda.NewIconMenuItem(b, "picture", true, &icon, nil)
		sub := newSub(b, "sub", item, picture)
		menu := newMenuOf(b, sub, picture)
		w := createTestWindow("leaks")
		must(t, InitForHwndWithTheme(menu, w, muda.MenuThemeDark))
		System.ShowWindow(w, 5)
		must(t, picture.SetNativeIcon(ptr(muda.NativeIconFromKind(muda.NativeIconInfo))))
		win32Call(tDestroyWindow, w)
		closeEach(menu, sub, picture, item, icon)
		pump(0)
	}
	count := func() [2]int {
		const currentProcess = ^uintptr(0)
		return [2]int{int(win32Call(tGetGuiResources, currentProcess, 0)), int(win32Call(tGetGuiResources, currentProcess, 1))}
	}
	for range 20 {
		cycle()
	}
	before := count()
	const cycles = 200
	for range cycles {
		cycle()
	}
	after := count()
	t.Logf("GDI and USER objects before %v, after %v", before, after)
	if after[0]-before[0] > cycles/10 || after[1]-before[1] > cycles/10 {
		t.Errorf("GDI and USER objects before %v, after %v", before, after)
	}
}

// A panic in the handler must not leave the window procedure.
func TestNativePanicInAMessage(t *testing.T) {
	needDesktop(t)
	w := createTestWindow("panic")
	defer win32Call(tDestroyWindow, w)
	// A nil pointer would not do: Windows reports it on the stack of the goroutine, and if there is too
	// little room below, Go ends the process before anything can recover.
	fn := menuSubclassProc.Fn
	defer func() { menuSubclassProc.Fn = fn }()
	menuSubclassProc.Fn = func(sys Sys, hwnd HWND, msg uint32, wparam, lparam, id, data uintptr) uintptr {
		if msg == menuUpdateTheme {
			panic("test")
		}
		return fn(sys, hwnd, msg, wparam, lparam, id, data)
	}
	System.SetWindowSubclass(w, &menuSubclassProc, menuSubclassID, 0)
	defer System.RemoveWindowSubclass(w, &menuSubclassProc, menuSubclassID)
	reached := false
	testWindows.message = func(_ HWND, msg uint32, _ uintptr) { reached = reached || msg == menuUpdateTheme }
	defer func() { testWindows.message = nil }()
	System.SendMessageW(w, menuUpdateTheme, 0, 0)
	equal(t, "the message went on", reached, true)
}

// The other dialog of About needs version 6 of comctl32.dll, which a program asks for in its manifest.
// Here the process asks for it before it loads the DLL.
func TestNativeTaskDialog(t *testing.T) {
	const child = "MUDA_TASK_DIALOG_TEST"
	if os.Getenv(child) == "" {
		needDesktop(t)
		run := exec.Command(os.Args[0], "-test.run=^TestNativeTaskDialog$", "-test.v")
		run.Env = append(os.Environ(), child+"=1")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Errorf("%v\n%s", err, out)
		}
		return
	}
	needDesktop(t)
	manifest := filepath.Join(t.TempDir(), "v6.manifest")
	must(t, os.WriteFile(manifest, []byte(`<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><dependency><dependentAssembly>`+
		`<assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>`+
		`</dependentAssembly></dependency></assembly>`), 0o600))
	source := encodeWide(manifest)
	context := struct {
		size, flags  uint32
		source       *uint16
		architecture uint16
		language     uint16
		directory    uintptr
		resource     uintptr
		application  uintptr
		module       uintptr
	}{source: &source[0]}
	context.size = uint32(unsafe.Sizeof(context))
	handle := win32Call(kernel32.NewProc("CreateActCtxW"), uintptr(unsafe.Pointer(&context)))
	var cookie uintptr
	if handle == ^uintptr(0) || win32Call(kernel32.NewProc("ActivateActCtx"), handle, uintptr(unsafe.Pointer(&cookie))) == 0 {
		t.Fatal("no activation context")
	}
	if err := procTaskDialogIndirect.Find(); err != nil {
		t.Fatal(err)
	}

	b := NewBackend(System, func(fn func()) { fn() })
	about := muda.NewAbout(b, muda.TargetOSWindows, 0, nil, &muda.AboutMetadata{Name: ptr("task dialog")})
	menu := newMenuOf(b, about)
	defer closeEach(menu, about)
	w := createTestWindow("parent")
	defer win32Call(tDestroyWindow, w)
	System.ShowWindow(w, 5)
	AttachMenuSubclassForHwnd(menu, w)
	info, _, _ := menuRow(Hpopupmenu(menu), 0)
	System.SendMessageW(w, WM_COMMAND, uintptr(info.WID), 0)
	title := encodeWide("About task dialog")
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); pump(20 * time.Millisecond) {
		dialog := win32Call(tFindWindowW, 0, uintptr(unsafe.Pointer(&title[0])))
		if dialog == 0 || win32Call(tIsWindowVisible, dialog) == 0 {
			continue
		}
		equal(t, "owner of the dialog", win32Call(tGetWindow, dialog, 4), w)
		// A message box has a static control with the number 0xffff for its text, a task dialog has not.
		equal(t, "control of a message box", win32Call(tGetDlgItem, dialog, 0xffff), 0)
		System.PostMessageW(dialog, WM_CLOSE, 0, 0)
		for win32Call(tIsWindow, dialog) != 0 {
			pump(10 * time.Millisecond)
		}
		return
	}
	t.Error("no dialog")
}

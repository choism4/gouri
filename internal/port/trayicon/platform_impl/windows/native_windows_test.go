//go:build windows

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// These run on real windows, with the taskbar of the test.

func newNativeBench(t *testing.T) (*scenarioRunner, *strings.Builder) {
	guitest.Require(t)
	runtime.LockOSThread()
	out := &strings.Builder{}
	r := newNativeRunner(out)
	r.noShell = true
	r.reset()
	t.Cleanup(func() {
		r.reset()
		nativeRunner.destroyShell()
		win32Call("DestroyWindow", nativeRunner.helper)
		runtime.UnlockOSThread()
	})
	return r, out
}

func runLines(r *scenarioRunner, lines ...string) {
	for _, line := range lines {
		r.run(scenarioWords(line))
	}
}

// Closing in the message of a click that would show the menu. What upstream does then is undefined.
func TestNativeCloseInsideAClick(t *testing.T) {
	r, out := newNativeBench(t)
	for _, click := range []string{"leftup", "rightup"} {
		runLines(r, "icon i rgba:16x16:1", "menu m open", "tray a id=a icon=i menu=m", "drop i", "drop m", "on click drop a")
		out.Reset()
		runLines(r, "mouse a "+click, "look i")
		if log := out.String(); strings.Contains(log, "menu with") || !strings.HasSuffix(log, "  result 0\n  destroyed\n") {
			t.Errorf("%s: %s", click, log)
		}
	}
}

// firstThread is that of the program, which a goroutine does not end.
var firstThread = System.GetCurrentThreadId()

// onEndingThread runs f on a thread that ends after it.
func onEndingThread(f func()) {
	go func() {
		runtime.LockOSThread()
		if System.GetCurrentThreadId() != firstThread {
			f()
			return // without UnlockOSThread
		}
		other := make(chan struct{}) // so that the next goroutine is not on this thread
		onEndingThread(func() { close(other); f() })
		<-other
		runtime.UnlockOSThread()
	}()
}

// A window ends with its thread. Close does the rest on the thread of the caller then, and nothing is left.
func TestNativeCloseAfterTheThreadEnded(t *testing.T) {
	r, out := newNativeBench(t)
	runLines(r, "icon i rgba:16x16:1")
	icon := r.icons["i"]
	trays := make(chan *TrayIcon)
	threads := make(chan uintptr, 1)
	onEndingThread(func() {
		tray, err := newTrayIcon(System, trayicon.NewTrayIconId("gone"), trayicon.TrayIconAttributes{Icon: &icon})
		if err != nil {
			t.Error(err)
		}
		const synchronize = 0x100000
		threads <- win32Call("OpenThread", synchronize, 0, uintptr(System.GetCurrentThreadId()))
		trays <- tray
	})
	var tray *TrayIcon
	for tray == nil { // the taskbar is of this thread
		select {
		case tray = <-trays:
		default:
			nativeRunner.pump(5)
		}
	}
	thread := <-threads
	defer win32Call("CloseHandle", thread)
	for end := time.Now().Add(10 * time.Second); win32Call("WaitForSingleObject", thread, 0) != 0; nativeRunner.pump(5) {
		if time.Now().After(end) {
			t.Fatal("the thread did not end")
		}
	}
	if win32Call("IsWindow", tray.hwnd) != 0 {
		t.Fatal("the window did not end with its thread")
	}
	if tray.userData.gone.Load() {
		t.Error("Windows sent WM_DESTROY; the comment at lost says it does not")
	}
	out.Reset()
	tray.Close()
	if log := out.String(); strings.Count(log, "shell delete") != 1 {
		t.Error(log)
	}
	if n := len(given.values); n != 0 {
		t.Errorf("%d numbers are still given", n)
	}
}

// An ordinary panic does not leave the window procedure, and the icon goes on.
func TestNativePanicInAMessage(t *testing.T) {
	r, out := newNativeBench(t)
	runLines(r, "tray a id=a", "on click nonsense")
	out.Reset()
	runLines(r, "mouse a leftdown", "mouse a leftdown")
	if n := strings.Count(out.String(), "a: click left down"); n != 2 {
		t.Errorf("%d clicks: %s", n, out)
	}
}

// The class exists after the first icon, and the icon of a program file or DLL can be loaded.
func TestNativeIconFromResource(t *testing.T) {
	guitest.Require(t)
	text := encodeWide("shell32.dll")
	withShell := system{fromModule{menus.System, win32Call("GetModuleHandleW", ptr(text))}}
	if withShell.GetInstanceHandle() == 0 {
		t.Fatal("no shell32.dll")
	}
	icon, err := newIcon(iconFromResource(withShell, 1, &[2]uint32{32, 32}))
	if err != nil {
		t.Fatal(err)
	}
	handle, _ := rawHandle(&icon)
	lines := new(nativeDesktop).look(handle)
	if !strings.HasPrefix(lines[0], "32x32x32 ") {
		t.Errorf("icon %v", lines)
	}
	icon.Close()
	if lines := new(nativeDesktop).look(handle); lines[0] != "destroyed" {
		t.Errorf("after Close: %v", lines)
	}
}

type fromModule struct {
	menus.Sys
	module HINSTANCE
}

func (m fromModule) GetInstanceHandle() HINSTANCE { return m.module }

// A round of everything leaves the number of GDI and USER objects as it was.
func TestNativeLeaks(t *testing.T) {
	r, _ := newNativeBench(t)
	round := func() {
		runLines(r, "icon i rgba:16x16:1", "icon j rgba:1x3:1", "icon f path:icon.ico", "menu m open quit", "submenu s deep",
			"tray a id=a icon=i menu=m tooltip=tip", "seticon a j", "setmenu a s", "setmenu a none", "seticon a f", "seticon a none",
			"mouse a move", "mouse a move", "wait 20", "setmenu a m", "seticon a i")
		r.reset()
	}
	count := func(kind uintptr) uintptr { return win32Call("GetGuiResources", ^uintptr(0), kind) }
	for range 3 {
		round()
	}
	gdi, user := count(0), count(1)
	for range 50 {
		round()
	}
	if g, u := count(0), count(1); g > gdi+2 || u > user+2 {
		t.Errorf("GDI objects %d, then %d; USER objects %d, then %d", gdi, g, user, u)
	}
	if n := len(given.values); n != 0 {
		t.Errorf("%d numbers are still given", n)
	}
}

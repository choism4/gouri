//go:build windows

package menu

import (
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

// Real injected keyboard input for menu accelerators: the shortcut must fire both
// when the Win32 window holds focus (TranslateAcceleratorW in the message loop) and
// when WebView2 holds it (the controller's AcceleratorKeyPressed event), as muda
// and wry do.

var (
	accelTestUser32             = syscall.NewLazyDLL("user32.dll")
	procAccelSendInput          = accelTestUser32.NewProc("SendInput")
	procAccelSetForeground      = accelTestUser32.NewProc("SetForegroundWindow")
	procAccelSetFocus           = accelTestUser32.NewProc("SetFocus")
	procAccelGetForeground      = accelTestUser32.NewProc("GetForegroundWindow")
	procAccelGetFocus           = accelTestUser32.NewProc("GetFocus")
	procAccelGetWindowThreadPID = accelTestUser32.NewProc("GetWindowThreadProcessId")
	procAccelAttachThreadInput  = accelTestUser32.NewProc("AttachThreadInput")
	procAccelEnumChildWindows   = accelTestUser32.NewProc("EnumChildWindows")
	procAccelGetClassNameW      = accelTestUser32.NewProc("GetClassNameW")
	procAccelSetCursorPos       = accelTestUser32.NewProc("SetCursorPos")
	procAccelClientToScreen     = accelTestUser32.NewProc("ClientToScreen")
	procAccelGetClientRect      = accelTestUser32.NewProc("GetClientRect")
	procAccelGetGUIThreadInfo   = accelTestUser32.NewProc("GetGUIThreadInfo")
)

type accelKeyboardInput struct {
	typ     uint32
	_       uint32
	wVk     uint16
	wScan   uint16
	dwFlags uint32
	time    uint32
	extra   uintptr
	_       [8]byte
}

const (
	accelVKShift   = 0x10
	accelVKControl = 0x11
)

func pressChord(t *testing.T, vks ...uint16) {
	t.Helper()
	in := make([]accelKeyboardInput, 0, 2*len(vks))
	for _, vk := range vks {
		in = append(in, accelKeyboardInput{typ: 1, wVk: vk})
	}
	for i := len(vks) - 1; i >= 0; i-- {
		in = append(in, accelKeyboardInput{typ: 1, wVk: vks[i], dwFlags: 0x0002})
	}
	n, _, err := procAccelSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		t.Fatalf("SendInput injected %d of %d events: %v", n, len(in), err)
	}
}

// bringToForeground makes hwnd the foreground window so injected keys reach its
// thread. SetForegroundWindow is refused to a process that did not receive the
// last input event; a synthetic Alt press lifts that lock (documented in the
// SetForegroundWindow remarks).
func bringToForeground(t *testing.T, hwnd uintptr) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		procAccelSetForeground.Call(hwnd)
		if fg, _, _ := procAccelGetForeground.Call(); fg == hwnd {
			return
		}
		// Only while another window is foreground: an Alt tap in our own window
		// would enter menu-bar mode and swallow the chord under test.
		pressChord(t, 0x12) // VK_MENU
		time.Sleep(100 * time.Millisecond)
	}
	fg, _, _ := procAccelGetForeground.Call()
	t.Fatalf("window %#x never became the foreground window (foreground is %#x)", hwnd, fg)
}

func setupAcceleratorMenu(t *testing.T, label string) (*winrt.Window, <-chan string) {
	t.Helper()
	_, win := startRuntimeWindowFull(t, label)
	if err := win.LoadHTML("<!doctype html><html><body><input id=t autofocus></body></html>", ""); err != nil {
		t.Fatalf("LoadHTML: %v", err)
	}
	item := NewMenuItem(MenuItemOptions{ID: "custom-k", Text: "Custom", Accelerator: "CmdOrCtrl+Shift+K"})
	m := New(MenuOptions{Items: []Item{NewSubmenu(SubmenuOptions{Text: "Tools", Items: []Item{item}})}})
	fired := make(chan string, 4)
	m.OnEvent(func(ev Event) { fired <- ev.ID })
	if err := m.SetAsWindowMenu(label); err != nil {
		t.Fatalf("SetAsWindowMenu: %v", err)
	}
	if n := winrt.WindowAcceleratorCount(win.HWND()); n != 1 {
		t.Fatalf("accelerators on window = %d, want 1", n)
	}
	return win, fired
}

func expectFired(t *testing.T, fired <-chan string, want string) {
	t.Helper()
	select {
	case id := <-fired:
		if id != want {
			t.Fatalf("menu event %q, want %q", id, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("accelerator for %q never fired", want)
	}
}

func TestWindowsMenuAcceleratorFiresWithWindowFocus(t *testing.T) {
	guitest.Require(t)
	guitest.LockDesktop(t)
	win, fired := setupAcceleratorMenu(t, "accel-native")
	hwnd := win.HWND()
	bringToForeground(t, hwnd)
	if err := winrt.RunOnWindowThread(hwnd, func() { procAccelSetFocus.Call(hwnd) }); err != nil {
		t.Fatal(err)
	}
	pressChord(t, accelVKControl, accelVKShift, 'K')
	expectFired(t, fired, "custom-k")
}

// findWebViewInputChild returns the WebView2 render widget hosted under hwnd.
func findWebViewInputChild(t *testing.T, hwnd uintptr) uintptr {
	t.Helper()
	var found uintptr
	cb := syscall.NewCallback(func(child, _ uintptr) uintptr {
		buf := make([]uint16, 128)
		n, _, _ := procAccelGetClassNameW.Call(child, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if syscall.UTF16ToString(buf[:n]) == "Chrome_RenderWidgetHostHWND" {
			found = child
			return 0
		}
		return 1
	})
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		procAccelEnumChildWindows.Call(hwnd, cb, 0)
		if found != 0 {
			return found
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("WebView2 render widget window never appeared")
	return 0
}

type accelMouseInput struct {
	typ       uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	dwFlags   uint32
	time      uint32
	extra     uintptr
}

type accelGUIThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       [4]int32
}

// clickClientCenter clicks the middle of hwnd's client area with real mouse input,
// which is how a user gives the WebView2 content keyboard focus.
func clickClientCenter(t *testing.T, hwnd uintptr) {
	t.Helper()
	var rc [4]int32
	procAccelGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	pt := [2]int32{rc[2] / 2, rc[3] / 2}
	procAccelClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	if r, _, err := procAccelSetCursorPos.Call(uintptr(pt[0]), uintptr(pt[1])); r == 0 {
		t.Fatalf("SetCursorPos(%d,%d): %v", pt[0], pt[1], err)
	}
	in := []accelMouseInput{{dwFlags: 0x0002}, {dwFlags: 0x0004}} // LEFTDOWN, LEFTUP
	n, _, err := procAccelSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		t.Fatalf("SendInput injected %d of %d mouse events: %v", n, len(in), err)
	}
}

func accelClassName(h uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := procAccelGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// threadFocus reports the focus window of the thread that owns hwnd.
func threadFocus(hwnd uintptr) uintptr {
	tid, _, _ := procAccelGetWindowThreadPID.Call(hwnd, 0)
	info := accelGUIThreadInfo{cbSize: uint32(unsafe.Sizeof(accelGUIThreadInfo{}))}
	procAccelGetGUIThreadInfo.Call(tid, uintptr(unsafe.Pointer(&info)))
	return info.hwndFocus
}

func TestWindowsMenuAcceleratorFiresWithWebViewFocus(t *testing.T) {
	guitest.Require(t)
	guitest.LockDesktop(t)
	win, fired := setupAcceleratorMenu(t, "accel-webview")
	hwnd := win.HWND()
	child := findWebViewInputChild(t, hwnd)
	// The chord must reach WebView2, not the host window: with focus on the host,
	// TranslateAcceleratorW in the message loop fires the item and the
	// AcceleratorKeyPressed path under test never runs. A click into the page
	// focuses it; another window can take the foreground on a CI desktop, so
	// retry until our window is foreground with a WebView2 window focused.
	focused := false
	for attempt := 0; attempt < 5 && !focused; attempt++ {
		bringToForeground(t, hwnd)
		clickClientCenter(t, hwnd)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			fg, _, _ := procAccelGetForeground.Call()
			f := threadFocus(child)
			if fg == hwnd && f != 0 && f != hwnd && strings.HasPrefix(accelClassName(f), "Chrome_WidgetWin") {
				focused = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		fg, _, _ := procAccelGetForeground.Call()
		f := threadFocus(child)
		t.Logf("attempt %d: foreground %#x (ours %#x), focus %#x (%s)", attempt+1, fg, hwnd, f, accelClassName(f))
	}
	if !focused {
		t.Fatal("keyboard focus never reached the WebView2 content")
	}

	pressChord(t, accelVKControl, accelVKShift, 'K')
	expectFired(t, fired, "custom-k")
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriruntimewry

import (
	"encoding/json"
	"flag"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	testUser32                           = syscall.NewLazyDLL("user32.dll")
	testGetWindowRgn                     = testUser32.NewProc("GetWindowRgn")
	testWindowFromPoint                  = testUser32.NewProc("WindowFromPoint")
	testGetClassName                     = testUser32.NewProc("GetClassNameW")
	testSendInput                        = testUser32.NewProc("SendInput")
	testInitializeTouchInjection         = testUser32.NewProc("InitializeTouchInjection")
	testInjectTouchInput                 = testUser32.NewProc("InjectTouchInput")
	testPtInRegion                       = win32.Gdi32DLL.NewProc("PtInRegion")
	testGetGuiResources                  = testUser32.NewProc("GetGuiResources")
	testGetCurrentProcess                = win32.Kernel32DLL.NewProc("GetCurrentProcess")
	testSetThreadDpiAwarenessCtx         = testUser32.NewProc("SetThreadDpiAwarenessContext")
	testPeekMessage                      = testUser32.NewProc("PeekMessageW")
	nativeSys                            = NativeResizeSys{}
	testOverlappedWindow                 = uintptr(0x00CF0000)
	testSwpNoZOrder              uintptr = 0x4
)

// resizeTestWindow makes a window that is never shown, as the tests of upstream do.
func resizeTestWindow(t *testing.T, x, y int32) uintptr {
	t.Helper()
	guitest.Require(t)
	runtime.LockOSThread()
	hwnd, _, err := win32.ProcCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(win32.UTF16Ptr("STATIC"))), uintptr(unsafe.Pointer(win32.UTF16Ptr("resize hit-test regression"))),
		testOverlappedWindow, signed(x), signed(y), 320, 240, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		win32.ProcDestroyWindow.Call(hwnd)
		resizingMu.Lock()
		if len(resizingBoxes)+len(resizingParents) != 0 {
			t.Errorf("left over: boxes %v, parents %v", resizingBoxes, resizingParents)
			clear(resizingBoxes)
			clear(resizingParents)
		}
		resizingMu.Unlock()
		runtime.UnlockOSThread()
	})
	return hwnd
}

func dragWindowOf(hwnd uintptr) uintptr {
	return nativeSys.FindWindowEx(hwnd, dragClassName, dragWindowName)
}

func attachNative(t *testing.T, hwnd uintptr, shadows bool) (child uintptr) {
	t.Helper()
	if err := AttachResizeHandler(nativeSys, hwnd, shadows); err != nil {
		t.Fatal(err)
	}
	if child = dragWindowOf(hwnd); child == 0 {
		t.Fatal("no drag window")
	}
	return child
}

func hitTestAt(child uintptr, x, y int32) int32 {
	r, _, _ := win32.ProcSendMessageW.Call(child, uintptr(wmNCHitTest), 0, makeLParam(x, y))
	return int32(r)
}

// inRegion says whether a point of the drag window is in its region.
func inRegion(t *testing.T, child uintptr, x, y int32) bool {
	t.Helper()
	region := nativeSys.CreateRectRgn(0, 0, 0, 0)
	defer nativeSys.DeleteObject(region)
	if r, _, _ := testGetWindowRgn.Call(child, region); int32(r) == 0 {
		t.Fatal("the drag window has no region")
	}
	in, _, _ := testPtInRegion.Call(region, signed(x), signed(y))
	return int32(in) != 0
}

// TestShadowResizeHitTestRespectsTheWindowRegion is the test of upstream.
func TestShadowResizeHitTestRespectsTheWindowRegion(t *testing.T) {
	guitest.Require(t)
	for _, at := range [][2]int32{{100, 100}, {-400, -300}} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			child := attachNative(t, resizeTestWindow(t, at[0], at[1]), true)
			rect, _ := nativeSys.GetWindowRect(child)
			width, height := rect.Right-rect.Left, rect.Bottom-rect.Top
			border := nativeSys.SystemMetricsForDPI(smCYFrame, nativeSys.WindowDPI(child))
			for _, d := range [][2]int32{{width / 2, height / 2}, {0, 0}, {width - 1, 0}, {width / 2, border - 1},
				{width / 2, border}, {0, height - 1}, {-1, 0}, {width, 0}, {width / 2, -1}} {
				want := htTransparent
				if inRegion(t, child, d[0], d[1]) {
					want = htTop
				}
				if got := hitTestAt(child, rect.Left+d[0], rect.Top+d[1]); got != want {
					t.Errorf("point %v at window origin (%d, %d) = %d, want %d", d, rect.Left, rect.Top, got, want)
				}
			}
		})
	}
}

// TestShadowlessResizeHitTestKeepsEdgesAndClientArea is the test of upstream.
func TestShadowlessResizeHitTestKeepsEdgesAndClientArea(t *testing.T) {
	child := attachNative(t, resizeTestWindow(t, -400, -300), false)
	rect, _ := nativeSys.GetWindowRect(child)
	for _, c := range []struct{ x, y, want int32 }{
		{rect.Left, rect.Top, htTopLeft}, {rect.Right - 1, rect.Top, htTopRight},
		{rect.Left, rect.Bottom - 1, htBottomLeft}, {rect.Right - 1, rect.Bottom - 1, htBottomRight},
		{(rect.Left + rect.Right) / 2, (rect.Top + rect.Bottom) / 2, htTransparent},
	} {
		if got := hitTestAt(child, c.x, c.y); got != c.want {
			t.Errorf("(%d, %d) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
}

// TestNativeResizing attaches, resizes, maximises, detaches and ends real windows, many times.
func TestNativeResizing(t *testing.T) {
	hwnd := resizeTestWindow(t, 100, 100)
	size := func(width, height int32) {
		t.Helper()
		win32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, signed(width), signed(height), uintptr(swpNoMove)|testSwpNoZOrder)
	}
	child := attachNative(t, hwnd, false)
	if again := attachNative(t, hwnd, true); again != child {
		t.Error("a second drag window")
	}
	size(500, 400)
	client, _ := nativeSys.GetClientRect(hwnd)
	if rect, _ := nativeSys.GetClientRect(child); rect != client {
		t.Errorf("drag window %v, client area %v", rect, client)
	}
	if !inRegion(t, child, 0, client.Bottom/2) || inRegion(t, child, client.Right/2, client.Bottom/2) {
		t.Error("the region is wrong")
	}
	UpdateDragHwndRgnForUndecorated(nativeSys, hwnd, true)
	if inRegion(t, child, 0, client.Bottom/2) || !inRegion(t, child, client.Right/2, 0) {
		t.Error("the region with shadows is wrong")
	}
	size(520, 420)
	if !inRegion(t, child, 0, client.Bottom/2) {
		t.Error("the shadows were not turned off, see the quirk")
	}

	resources := func() uintptr {
		process, _, _ := testGetCurrentProcess.Call()
		gdi, _, _ := testGetGuiResources.Call(process, 0)
		user, _, _ := testGetGuiResources.Call(process, 1)
		return gdi + user
	}
	var before uintptr
	for i := range 300 {
		if i == 50 {
			before = resources()
		}
		DetachResizeHandler(nativeSys, hwnd)
		DetachResizeHandler(nativeSys, hwnd)
		if dragWindowOf(hwnd) != 0 {
			t.Fatal("the drag window is still there")
		}
		size(300+int32(i), 200)
		attachNative(t, hwnd, i%2 == 0)
	}
	if after := resources(); after > before+10 {
		t.Errorf("%d handles more after 250 rounds", after-before)
	}
	if len(resizingBoxes) != 2 {
		t.Errorf("%d boxes", len(resizingBoxes))
	}

	// Detaching on another thread is refused, and attaching there makes no subclass.
	child = dragWindowOf(hwnd)
	elsewhere := func(fn func()) {
		done := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(done)
			fn()
		}()
		for {
			select {
			case <-done:
				return
			default: // answer the messages it sends
				var msg [64]byte
				testPeekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
				time.Sleep(time.Millisecond)
			}
		}
	}
	elsewhere(func() { DetachResizeHandler(nativeSys, hwnd) })
	if dragWindowOf(hwnd) != child {
		t.Error("detached on another thread")
	}
	DetachResizeHandler(nativeSys, hwnd)
	if len(resizingBoxes) != 1 {
		t.Errorf("%d boxes, want the one of the parent", len(resizingBoxes))
	}
	win32.ProcDestroyWindow.Call(hwnd) // without a drag window
	if len(resizingBoxes) != 0 {
		t.Errorf("%d boxes", len(resizingBoxes))
	}
	if err := AttachResizeHandler(nativeSys, hwnd, false); err != ErrClientRect {
		t.Errorf("attached to a window that is gone: %v", err)
	}
}

// TestNativeForgedMessages: a message with a wild address, or one after the end, reads nothing.
func TestNativeForgedMessages(t *testing.T) {
	hwnd := resizeTestWindow(t, 100, 100)
	child := attachNative(t, hwnd, false)
	for _, msg := range []uint32{wmCreate, wmSize, wmNCHitTest, wmUpdateUndecoratedShadows, wmNCLButtonDown} {
		win32.ProcSendMessageW.Call(child, uintptr(msg), 1, 0x10)
	}
	if data, ok := resizingBox(nativeSys.UserData(child)); !ok || data.child != child {
		t.Errorf("data %+v, %t", data, ok)
	}
}

var resizingLive = flag.String("resizing-live", "", "path of resizing-live.exe, for TestResizingLive")

const (
	liveCall         = 0x8001 // WM_APP + 1
	liveStyle        = 0x10CF0000
	mouseMoved       = 0x8001 // MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE
	mouseLeftDown    = 0x2
	mouseLeftUp      = 0x4
	pointerDown      = 0x10000
	pointerUpdate    = 0x20000
	pointerUp        = 0x40000
	pointerInContact = 0x2 | 0x4 // POINTER_FLAG_INRANGE | POINTER_FLAG_INCONTACT
)

var liveAt = [4]int32{200, 150, 320, 240}

type mouseInput struct {
	kind              uint32
	_                 uint32
	dx, dy            int32
	data, flags, time uint32
	extra             uintptr
}

// touchInfo is POINTER_TOUCH_INFO on a 64-bit system.
type touchInfo struct {
	pointerType, pointerID, frameID, flags uint32
	sourceDevice, hwndTarget               uintptr
	pixel, himetric, pixelRaw, himetricRaw [2]int32
	time, historyCount                     uint32
	inputData                              int32
	keyStates                              uint32
	performanceCount                       uint64
	buttonChange                           int32
	_                                      int32
	touchFlags, touchMask                  uint32
	contact, contactRaw                    [4]int32
	orientation, pressure                  uint32
}

type liveWindow struct {
	hwnd, content uintptr
	loops         atomic.Int32
	out           []string
}

func (l *liveWindow) proc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch uint32(msg) {
	case 0x0083: // WM_NCCALCSIZE
		if wparam != 0 {
			return 0 // the client area is the whole window, as in tao without decorations
		}
	case wmSize:
		win32.ProcSetWindowPos.Call(l.content, 0, 0, 0, uintptr(uint16(lparam)), uintptr(uint16(lparam>>16)), testSwpNoZOrder|uintptr(swpNoActivate))
	case 0x0231: // WM_ENTERSIZEMOVE
		l.loops.Add(1)
	case liveCall:
		switch wparam {
		case 0:
			_ = AttachResizeHandler(nativeSys, hwnd, lparam != 0)
		case 1:
			DetachResizeHandler(nativeSys, hwnd)
		case 2:
			UpdateDragHwndRgnForUndecorated(nativeSys, hwnd, lparam != 0)
		case 3:
			win32.ProcSetWindowLongPtrW.Call(hwnd, signed(-16), lparam)
			win32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, 0x20|0x2|0x1|0x4)
		case 4:
			win32.ProcShowWindow.Call(hwnd, lparam)
		case 5:
			win32.ProcSetWindowPos.Call(hwnd, ^uintptr(0), signed(liveAt[0]), signed(liveAt[1]), signed(liveAt[2]), signed(liveAt[3]), 0x40)
		default:
			win32.ProcDestroyWindow.Call(hwnd)
		}
		return 0
	case 0x0002: // WM_DESTROY
		win32.ProcPostQuitMessage.Call(0)
	}
	return nativeSys.DefWindowProc(hwnd, uint32(msg), wparam, lparam)
}

func liveMouse(t *testing.T, x, y int32, flags uint32) {
	metric := func(index uintptr) int32 { r, _, _ := win32.ProcGetSystemMetrics.Call(index); return int32(r) }
	cx, cy := metric(0), metric(1)
	in := mouseInput{dx: (x*65536 + cx - 1) / cx, dy: (y*65536 + cy - 1) / cy, flags: mouseMoved | flags}
	if n, _, err := testSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); n != 1 {
		t.Errorf("SendInput: %v", err)
	}
}

func liveTouch(x, y int32, flags uint32) bool {
	info := touchInfo{pointerType: 2, flags: flags, pixel: [2]int32{x, y}}
	r, _, _ := testInjectTouchInput.Call(1, uintptr(unsafe.Pointer(&info)))
	return int32(r) != 0
}

func (l *liveWindow) call(what, with uintptr) {
	nativeSys.SendMessage(l.hwnd, liveCall, what, with)
	time.Sleep(60 * time.Millisecond) // the drag window follows with SWP_ASYNCWINDOWPOS
}

func (l *liveWindow) drag(t *testing.T, name string, at, by [2]int32, finger bool) {
	l.loops.Store(0)
	before, _ := nativeSys.GetWindowRect(l.hwnd)
	x, y := before.Left+at[0], before.Top+at[1]
	under, _, _ := testWindowFromPoint.Call(uintptr(uint32(x)) | uintptr(uint32(y))<<32)
	var class [64]uint16
	testGetClassName.Call(under, uintptr(unsafe.Pointer(&class)), uintptr(len(class)))
	injected := true
	if finger {
		injected = liveTouch(x, y, pointerDown|pointerInContact)
		time.Sleep(120 * time.Millisecond)
		for i := int32(1); i <= 5; i++ {
			injected = liveTouch(x+by[0]*i/5, y+by[1]*i/5, pointerUpdate|pointerInContact) && injected
			time.Sleep(40 * time.Millisecond)
		}
		injected = liveTouch(x+by[0], y+by[1], pointerUp) && injected
	} else {
		liveMouse(t, x, y, 0)
		time.Sleep(50 * time.Millisecond)
		liveMouse(t, x, y, mouseLeftDown)
		time.Sleep(120 * time.Millisecond)
		for i := int32(1); i <= 5; i++ {
			liveMouse(t, x+by[0]*i/5, y+by[1]*i/5, 0)
			time.Sleep(40 * time.Millisecond)
		}
		liveMouse(t, x+by[0], y+by[1], mouseLeftUp)
	}
	time.Sleep(150 * time.Millisecond)
	after, _ := nativeSys.GetWindowRect(l.hwnd)
	line, _ := json.Marshal(map[string]any{"case": name, "at": at, "by": by, "class": syscall.UTF16ToString(class[:]),
		"injected": injected, "loops": l.loops.Load(), "before": [4]int32{before.Left, before.Top, before.Right, before.Bottom},
		"after": [4]int32{after.Left, after.Top, after.Right, after.Bottom}})
	l.out = append(l.out, string(line))
}

// drive is the function of the same name in testdata/undecorated_resizing/live.
func (l *liveWindow) drive(t *testing.T) {
	time.Sleep(500 * time.Millisecond)
	w, h := liveAt[2], liveAt[3]
	liveTouch(liveAt[0]+w/2, liveAt[1]+h/2, pointerDown|pointerInContact)
	time.Sleep(120 * time.Millisecond)
	liveTouch(liveAt[0]+w/2, liveAt[1]+h/2, pointerUp)
	time.Sleep(2 * time.Second)
	places := []struct {
		name string
		at   [2]int32
	}{
		{"left", [2]int32{1, h / 2}}, {"right", [2]int32{w - 2, h / 2}}, {"top", [2]int32{w / 2, 1}}, {"bottom", [2]int32{w / 2, h - 2}},
		{"top left", [2]int32{1, 1}}, {"top right", [2]int32{w - 2, 1}}, {"bottom left", [2]int32{1, h - 2}}, {"bottom right", [2]int32{w - 2, h - 2}},
		{"middle", [2]int32{w / 2, h / 2}}, {"next to the edge", [2]int32{12, 12}},
	}
	by := [2]int32{37, 23}
	for shadows := range uintptr(2) {
		drag := func(name string, at, by [2]int32, finger bool) {
			l.drag(t, fmt.Sprintf("shadows %d, %s", shadows, name), at, by, finger)
		}
		l.call(5, 0)
		l.call(0, shadows)
		for _, p := range places {
			for _, by := range [][2]int32{{37, 23}, {-29, -17}, {60, -40}} {
				l.call(5, 0)
				drag(p.name, p.at, by, false)
			}
		}
		for _, p := range places {
			l.call(5, 0)
			drag(p.name+", finger", p.at, by, true)
		}
		l.call(5, 0)
		l.call(3, liveStyle&^0x40000)
		drag("not resizable", [2]int32{1, 1}, by, false)
		l.call(3, liveStyle)
		l.call(4, 3) // SW_MAXIMIZE
		drag("maximised", [2]int32{300, 1}, [2]int32{}, false)
		drag("maximised, left", [2]int32{1, 300}, by, false)
		l.call(4, 9) // SW_RESTORE
		drag("restored", [2]int32{1, 1}, by, false)
		l.call(5, 0)
		l.call(2, 1-shadows)
		drag("updated, left", [2]int32{1, h / 2}, by, false)
		drag("updated, top", [2]int32{w / 2, 1}, by, false)
		drag("updated, left again", [2]int32{1, h / 2}, by, false)
		l.call(5, 0)
		l.call(1, 0)
		drag("detached", [2]int32{1, 1}, by, false)
	}
	l.call(0, 0)
	nativeSys.SendMessage(l.hwnd, liveCall, 99, 0)
}

// TestResizingLive drags every edge and corner of a real window with real input, and the program with the
// unmodified file does the same. It takes the mouse.
func TestResizingLive(t *testing.T) {
	if *resizingLive == "" {
		t.Skip("needs -resizing-live")
	}
	guitest.Require(t)
	reference, err := exec.Command(*resizingLive).Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, reference)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	perMonitorV2 := ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	old, _, _ := testSetThreadDpiAwarenessCtx.Call(perMonitorV2)
	defer testSetThreadDpiAwarenessCtx.Call(old)
	if r, _, err := testInitializeTouchInjection.Call(1, 3); int32(r) == 0 {
		t.Fatalf("InitializeTouchInjection: %v", err)
	}
	l := &liveWindow{}
	for name, proc := range map[string]uintptr{
		"ResizingLive": syscall.NewCallback(l.proc),
		"ResizingLiveContent": syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
			return nativeSys.DefWindowProc(hwnd, uint32(msg), wparam, lparam)
		}),
	} {
		c := resizeWndClassEx{wndProc: proc, instance: nativeSys.GetModuleHandle(), className: win32.UTF16Ptr(name)}
		c.size = uint32(unsafe.Sizeof(c))
		if r, _, err := win32.ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&c))); r == 0 {
			t.Fatal(err)
		}
	}
	create := func(ex uintptr, class string, style uintptr, x, y int32, parent uintptr) uintptr {
		hwnd, _, err := win32.ProcCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(win32.UTF16Ptr(class))),
			uintptr(unsafe.Pointer(win32.UTF16Ptr("resizing"))), style, signed(x), signed(y), signed(liveAt[2]), signed(liveAt[3]),
			parent, 0, nativeSys.GetModuleHandle(), 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		return hwnd
	}
	l.hwnd = create(8, "ResizingLive", liveStyle, liveAt[0], liveAt[1], 0)
	l.content = create(0, "ResizingLiveContent", uintptr(wsChild|wsVisible|wsClipSiblings), 0, 0, l.hwnd)
	win32.ProcSetWindowPos.Call(l.hwnd, 0, 0, 0, 0, 0, 0x20|0x2|0x1|0x4)
	var driver sync.WaitGroup
	driver.Add(1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		testSetThreadDpiAwarenessCtx.Call(perMonitorV2)
		defer driver.Done()
		l.drive(t)
	}()
	var msg [64]byte
	for {
		r, _, _ := win32.ProcGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		win32.ProcTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		win32.ProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	driver.Wait()

	canonical := func(line string) string {
		var v map[string]any
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatalf("%v in %q", err, line)
		}
		out, _ := json.Marshal(v)
		return string(out)
	}
	want := strings.Split(strings.TrimSpace(string(reference)), "\n")
	if len(want) != len(l.out) {
		t.Fatalf("%d cases, upstream %d", len(l.out), len(want))
	}
	resized := 0
	for i := range want {
		got, want := canonical(l.out[i]), canonical(want[i])
		t.Log(want)
		if got != want {
			t.Errorf("got %s", got)
		}
		var v struct{ Before, After [4]int }
		if json.Unmarshal([]byte(want), &v) == nil && v.Before != v.After {
			resized++
		}
	}
	t.Logf("%d of %d cases changed the window", resized, len(want))
	if resized < 30 {
		t.Error("the input did not arrive")
	}
	if len(resizingBoxes)+len(resizingParents) != 0 {
		t.Errorf("left over: boxes %v, parents %v", resizingBoxes, resizingParents)
	}
}

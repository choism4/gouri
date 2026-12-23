//go:build windows

// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
)

// TestMatchesUpstream runs a scenario file on this package and compares every line with what the program
// in testdata/upstream printed for the unmodified crate on the same computer. TRAY_REFERENCE is the file
// with that output, and TRAY_SCENARIOS the scenarios, with ",explorer" if they are for the real taskbar;
// .github/workflows/tray-windows-compare.yml has both.
//
// The scenarios run in a process of their own, so that the numbers of the icons start at 1 in both.
func TestMatchesUpstream(t *testing.T) {
	reference := os.Getenv("TRAY_REFERENCE")
	if reference == "" {
		t.Skip("TRAY_REFERENCE is not set")
	}
	// Do not take guitest.LockDesktop here and do not open windows or send input in
	// this parent test: the child TestScenarioProcess calls guitest.Require(t) and
	// holds the desktop lock for the scenario run.
	if !guitest.Enabled() {
		t.Skip("skipping GUI test: " + guitest.SkipReason("this test"))
	}
	want, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	out := cmp.Or(os.Getenv("TRAY_GO_OUTPUT"), filepath.Join(t.TempDir(), "go.txt"))
	args := []string{"-test.run=^TestScenarioProcess$"}
	if d, ok := t.Deadline(); ok {
		remaining := time.Until(d)
		budget := (remaining - 15*time.Second).Truncate(time.Millisecond)
		if budget <= 0 {
			t.Fatalf("not enough time left before parent deadline (%s) to run TestScenarioProcess", remaining.Truncate(time.Millisecond))
		}
		args = append(args, "-test.timeout="+budget.String())
	}
	run := exec.Command(os.Args[0], args...)
	run.Env = append(os.Environ(), "TRAY_SCENARIO_OUTPUT="+out)
	log, runErr := run.CombinedOutput()
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if runErr != nil {
		t.Errorf("%v\n%s", runErr, log)
	}
	wanted, printed, count := string(want), string(got), 35
	if strings.HasSuffix(os.Getenv("TRAY_SCENARIOS"), ",explorer") {
		wanted, printed, count = withoutRepeatedMoves(wanted), withoutRepeatedMoves(printed), 7
	}
	compareLogs(t, count, wanted, printed, func(string) bool { return false })
}

func TestScenarioProcess(t *testing.T) {
	path := os.Getenv("TRAY_SCENARIO_OUTPUT")
	if path == "" {
		t.Skip("only runs as a child of TestMatchesUpstream")
	}
	guitest.Require(t)
	runtime.LockOSThread()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	name, explorer := strings.CutSuffix(os.Getenv("TRAY_SCENARIOS"), ",explorer")
	r := newNativeRunner(out)
	r.explorer, r.noShell = explorer, !explorer
	r.scenarioFile(name, func(string) bool { return false })
	if n := len(given.values); n != 0 {
		t.Errorf("%d numbers are still given", n)
	}
}

// win32Call calls a function that only the tests use.
//
//go:uintptrescapes
func win32Call(name string, args ...uintptr) uintptr {
	var proc *syscall.LazyProc
	for _, dll := range []string{"user32.dll", "gdi32.dll", "kernel32.dll"} {
		if proc = syscall.NewLazyDLL(dll).NewProc(name); proc.Find() == nil {
			break
		}
	}
	r, _, _ := proc.Call(args...)
	return r
}

func ptr(text []uint16) uintptr { return uintptr(unsafe.Pointer(&text[0])) }

// at reads memory of Windows.
func at[T any](address uintptr) *T { return *(**T)(unsafe.Pointer(&address)) }

func classOf(hwnd HWND) string {
	var text [64]uint16
	n := win32Call("GetClassNameW", hwnd, uintptr(unsafe.Pointer(&text[0])), 64)
	return string(utf16.Decode(text[:n]))
}

type nativeDesktop struct {
	*scenarioRunner
	helper, shell HWND
}

// nativeRunner is for the window procedures of the tests.
var nativeRunner *nativeDesktop

func newNativeRunner(out io.Writer) *scenarioRunner {
	win32Call("SetProcessDpiAwarenessContext", ^uintptr(3)) // per monitor, version 2
	r := &scenarioRunner{out: out, dir: "testdata", tray: NewBackend(System), menu: menus.NewBackend(menus.System, func(fn func()) { fn() })}
	first := nativeRunner == nil
	nativeRunner = &nativeDesktop{scenarioRunner: r}
	r.desktop = nativeRunner
	if first {
		registerTestClass("Shell_TrayWnd", testShellProc)
		registerTestClass("tray reference", testHelperProc)
	}
	nativeRunner.helper = createTestWindow("tray reference", 0)
	r.listen()
	return r
}

var (
	testShellProc  = syscall.NewCallback(shellProc)
	testHelperProc = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
		if msg == WM_TIMER {
			nativeRunner.press()
			return 0
		}
		return System.DefWindowProcW(hwnd, uint32(msg), wparam, lparam)
	})
)

func registerTestClass(name string, proc uintptr) {
	text := encodeWide(name)
	class := wndClassW{wndProc: proc, className: &text[0], instance: System.GetInstanceHandle()}
	if win32Call("RegisterClassW", uintptr(unsafe.Pointer(&class))) == 0 {
		panic("RegisterClassW failed")
	}
}

func createTestWindow(class string, exStyle uintptr) HWND {
	const popup = 0x80000000
	text := encodeWide(class)
	hwnd := win32Call("CreateWindowExW", exStyle, uintptr(unsafe.Pointer(&text[0])), 0, popup, 0, 0, 1, 1, 0, 0, System.GetInstanceHandle(), 0)
	if hwnd == 0 {
		panic("CreateWindowExW failed")
	}
	return hwnd
}

// shellProc is the taskbar. shell32 looks for a window with this class and sends it WM_COPYDATA.
func shellProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if msg != 0x004a { // WM_COPYDATA
		return System.DefWindowProcW(hwnd, uint32(msg), wparam, lparam)
	}
	r := nativeRunner.scenarioRunner
	data := at[struct {
		kind  uintptr
		size  uint32
		bytes *byte
	}](lparam)
	bytes := unsafe.Slice(data.bytes, data.size)
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(bytes[i:]) }
	switch data.kind {
	case 1: // a signature, the message, and NOTIFYICONDATAW with 32-bit handles
		units := make([]uint16, 128)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(bytes[32+2*i:])
		}
		return usize(r.shellMessage(u32(4), classOf(uintptr(u32(12))), u32(16), u32(20), u32(24), uintptr(u32(28)),
			untilZero(units), u32(288), u32(292), bytes[944:960]))
	case 3: // a signature, 1 for the place or 2 for the size, padding, and NOTIFYICONIDENTIFIER
		if u32(4) == 1 {
			r.printf("  shell rect")
		}
		if r.refusesRect() {
			return 0
		}
		pack := func(a, b int16) uintptr { return uintptr(int32(uint32(uint16(b))<<16 | uint32(uint16(a)))) }
		if u32(4) == 1 {
			return pack(r.shellRect[0], r.shellRect[1])
		}
		return pack(r.shellRect[2]-r.shellRect[0], r.shellRect[3]-r.shellRect[1])
	}
	r.printf("  shell message %d", data.kind)
	return 0
}

func (d *nativeDesktop) setShell([4]int16, []string) {}

func (d *nativeDesktop) createShell() {
	d.shell = createTestWindow("Shell_TrayWnd", 0x8|WS_EX_TOOLWINDOW)
}

func (d *nativeDesktop) destroyShell() { win32Call("DestroyWindow", d.shell) }

func (d *nativeDesktop) press() {
	class := encodeWide("#32768")
	menu := win32Call("FindWindowW", ptr(class), 0)
	if menu == 0 || win32Call("IsWindowVisible", menu) == 0 {
		return
	}
	if len(d.keys) > 0 && d.keys[0] == "wait" && time.Since(d.eventAt) < 400*time.Millisecond {
		return // the timer comes again
	}
	key := d.pressNext(func() string {
		var rc RECT
		win32Call("GetWindowRect", menu, uintptr(unsafe.Pointer(&rc)))
		return fmt.Sprintf("menu with its lower left corner at %d,%d, foreground %s", rc.Left, rc.Bottom, classOf(win32Call("GetForegroundWindow")))
	})
	switch key {
	case "end":
		win32Call("KillTimer", d.helper, 1)
		win32Call("EndMenu")
	case "down", "enter", "esc":
		System.PostMessageW(menu, 0x0100, map[string]uintptr{"down": 0x28, "enter": 0x0d, "esc": 0x1b}[key], 0) // WM_KEYDOWN
	}
}

func (d *nativeDesktop) startKeys() { win32Call("SetTimer", d.helper, 1, 80, 0) }

func (d *nativeDesktop) pump(milliseconds int) {
	end := time.Now().Add(time.Duration(milliseconds) * time.Millisecond)
	for {
		var msg struct {
			hwnd           HWND
			message        uint32
			wparam, lparam uintptr
			time           uint32
			pt             POINT
			private        uint32
		}
		for win32Call("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
			if msg.message == WM_NULL && classOf(msg.hwnd) == "tray_icon_app" {
				d.printf("  posted WM_NULL")
			}
			win32Call("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
			win32Call("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
		}
		if !time.Now().Before(end) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type bitmap struct {
	kind, width, height, widthBytes int32
	planes, bitsPixel               uint16
	bits                            uintptr
}

func (d *nativeDesktop) look(icon HICON) []string {
	var info struct {
		icon, x, y  uint32
		mask, color uintptr
	}
	if win32Call("GetIconInfo", icon, uintptr(unsafe.Pointer(&info))) == 0 {
		return []string{"destroyed"}
	}
	defer win32Call("DeleteObject", info.mask)
	defer win32Call("DeleteObject", info.color)
	var bm bitmap
	win32Call("GetObjectW", info.color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	read := func(from uintptr) []byte {
		var head struct {
			size                 uint32
			width, height        int32
			planes, bits         uint16
			compression, image   uint32
			perMeterX, perMeterY int32
			used, important      uint32
			_                    [3]uint32
		}
		head.size, head.width, head.height, head.planes, head.bits = 40, bm.width, -bm.height, 1, 32
		out := make([]byte, bm.width*bm.height*4)
		dc := win32Call("GetDC", 0)
		win32Call("GetDIBits", dc, from, 0, uintptr(bm.height), uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&head)), 0)
		win32Call("ReleaseDC", 0, dc)
		return out
	}
	return iconLines(int(bm.width), int(bm.height), int(bm.bitsPixel), read(info.color), read(info.mask))
}

func (d *nativeDesktop) createIcon(width, height int32, and, xor []byte) HICON {
	icon, _ := System.CreateIcon(width, height, 1, 32, and, xor)
	return icon
}

func (d *nativeDesktop) describe(hwnd HWND) string {
	long := func(index int32) uintptr { return System.GetWindowLongPtrW(hwnd, index) }
	return fmt.Sprintf("%s style=%x exstyle=%x visible=%d parent=%v owner=%v title=%d", classOf(hwnd),
		long(-16), long(-20), win32Call("IsWindowVisible", hwnd), win32Call("GetParent", hwnd) != 0, win32Call("GetWindow", hwnd, 4) != 0,
		win32Call("GetWindowTextLengthW", hwnd))
}

// setCursor tries again, as a runner sometimes loses the first call.
func (d *nativeDesktop) setCursor(x, y int32) {
	for range 100 {
		win32Call("SetCursorPos", uintptr(x), uintptr(y))
		var now POINT
		if System.GetCursorPos(&now) && now == (POINT{X: x, Y: y}) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	panic(fmt.Sprintf("the cursor does not go to %d,%d", x, y))
}

func (d *nativeDesktop) pressMouse(button string) {
	if !guitest.Enabled() {
		d.printf("  no real clicks without %s", guitest.Env)
		return
	}
	down := map[string]uintptr{"left": 0x02, "right": 0x08, "middle": 0x20}[button]
	win32Call("mouse_event", down, 0, 0, 0, 0)
	win32Call("mouse_event", down<<1, 0, 0, 0, 0)
}

func (d *nativeDesktop) restartExplorer() {
	_ = exec.Command("taskkill", "/f", "/im", "explorer.exe").Run()
	d.pump(1000)
	_ = exec.Command("explorer.exe").Start()
}

func (d *nativeDesktop) setHighContrast(on bool) uintptr {
	var hc struct {
		size, flags uint32
		scheme      *uint16
	}
	hc.size = uint32(unsafe.Sizeof(hc))
	win32Call("SystemParametersInfoW", 0x42, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 0)
	if hc.flags &^= 1; on {
		hc.flags |= 1
	}
	return win32Call("SystemParametersInfoW", 0x43, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 2)
}

func (d *nativeDesktop) send(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	return System.SendMessageW(hwnd, msg, wparam, lparam)
}

func (d *nativeDesktop) destroyWindow(hwnd HWND) bool { return win32Call("DestroyWindow", hwnd) != 0 }

func (d *nativeDesktop) taskbarCreated() uint32 {
	return System.RegisterWindowMessageA("TaskbarCreated")
}

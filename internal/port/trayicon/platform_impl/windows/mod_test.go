// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/muda"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

func equal[T any](t testing.TB, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %+v, not %+v", what, got, want)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// bench is a fake Windows with one icon in it, and what the scenario words print.
type bench struct {
	*fakeSys
	out  *strings.Builder
	tray *trayicon.TrayIcon
	hwnd HWND
}

// newBench runs commands and takes the icon "a" from them.
func newBench(t *testing.T, commands ...string) *bench {
	out := &strings.Builder{}
	s, r := newFakeSys(t, out)
	b := &bench{fakeSys: s, out: out}
	b.do(commands...)
	if b.tray = r.trays["a"]; b.tray != nil {
		b.hwnd = must(WindowHandle(b.tray))
	}
	t.Cleanup(func() {
		r.noShell = false
		r.reset()
		s.checkNothingLeft()
	})
	b.log()
	return b
}

func (b *bench) do(commands ...string) {
	for _, command := range commands {
		b.r.run(scenarioWords(command))
	}
}

// log returns what was printed since the last time.
func (b *bench) log() string {
	text := b.out.String()
	b.out.Reset()
	return text
}

// uidPattern is the number of an icon, which depends on the tests before.
var uidPattern = regexp.MustCompile(`\buid=\d+`)

func (b *bench) expect(want ...string) {
	b.t.Helper()
	if want == nil {
		want = []string{}
	}
	got := []string{}
	for line := range strings.Lines(b.log()) {
		got = append(got, uidPattern.ReplaceAllString(strings.TrimSpace(line), "uid"))
	}
	equal(b.t, "log", got, want)
}

// platform is the native side of the icon.
func (b *bench) platform() (p *TrayIcon) {
	if err := b.tray.WithPlatform(func(i trayicon.PlatformTrayIcon) { p = i.(*TrayIcon) }); err != nil {
		b.t.Fatal(err)
	}
	return p
}

func TestLayoutOfStructs(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes are those of 64-bit Windows")
	}
	equal(t, "NOTIFYICONDATAW", notifyIconDataSize, 976)
	equal(t, "NOTIFYICONIDENTIFIER", unsafe.Sizeof(NOTIFYICONIDENTIFIER{}), 40)
	var d NOTIFYICONDATAW
	equal(t, "offsets", []uintptr{unsafe.Offsetof(d.HWnd), unsafe.Offsetof(d.HIcon), unsafe.Offsetof(d.SzTip), unsafe.Offsetof(d.DwState),
		unsafe.Offsetof(d.SzInfo), unsafe.Offsetof(d.UVersion), unsafe.Offsetof(d.DwInfoFlags), unsafe.Offsetof(d.GuidItem), unsafe.Offsetof(d.HBalloonIcon)},
		[]uintptr{8, 32, 40, 296, 304, 816, 948, 952, 968})
}

func TestWindow(t *testing.T) {
	b := newBench(t, "tray a id=a")
	w := b.windows[b.hwnd]
	equal(t, "class", w.class, "tray_icon_app")
	equal(t, "messages from less privileged programs", w.filtered, []uint32{b.taskbarCreated()})
}

func TestNoWindow(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open")
	b.refuseWindow = true
	b.do("tray a id=a icon=i menu=m")
	b.expect("error: no class (os error 1407)")
	b.do("drop i", "look i")
	b.expect("destroyed")
}

// Quirk: a tooltip has room for 128 units with the zero, and upstream leaves the zero out of a longer one.
func TestQuirkLongTooltip(t *testing.T) {
	b := newBench(t, "tray a id=a")
	var tips [][128]uint16
	b.onShell = func(_ uint32, data *NOTIFYICONDATAW) { tips = append(tips, data.SzTip) }
	for _, n := range []int{127, 128, 200} {
		text := strings.Repeat("x", n)
		if err := b.tray.SetTooltip(&text); err != nil {
			t.Fatal(err)
		}
	}
	b.do("taskbar a")
	b.onShell = nil
	equal(t, "last unit of 127", tips[0][127], 0)
	for _, i := range []int{1, 2, 4} { // 3 is the removal
		equal(t, fmt.Sprintf("last unit of tooltip %d", i), tips[i][127], 'x')
	}
	b.log()
}

// Quirk: the shell knows an icon with a GUID by that alone, and set_tooltip does not send it.
func TestQuirkTooltipWithoutTheGUID(t *testing.T) {
	b := newBench(t, "tray a id=a guid=0123456789abcdeffedcba9876543210")
	b.do("settooltip a tip")
	b.expect(`shell modify tray_icon_app uid flags=4 tip="tip"`, "ok")
	b.do("setvisible a 0")
	b.expect("shell modify tray_icon_app uid flags=28 state=1/1 guid=67452301ab89efcdfedcba9876543210", "ok")
	b.do("rect a")
	equal(t, "GUID when asking for the place", b.asked.GuidItem, GUID{Data1: 0x01234567, Data2: 0x89ab, Data3: 0xcdef, Data4: [8]byte{0xfe, 0xdc, 0xba, 0x98, 0x76, 0x54, 0x32, 0x10}})
}

func TestRectConversion(t *testing.T) {
	rect := func(left, top, right, bottom int32) RECT {
		return RECT{Left: left, Top: top, Right: right, Bottom: bottom}
	}
	for _, test := range []struct {
		rect RECT
		size [2]uint32
	}{
		{rect(1, 2, 4, 8), [2]uint32{3, 6}},
		{rect(10, 10, 4, 8), [2]uint32{0xfffffffa, 0xfffffffe}},
		{rect(-2147483648, 0, 2147483647, -2147483648), [2]uint32{0x7fffffff, 0x80000000}},
		{rect(2147483647, 0, -2147483648, 0), [2]uint32{0x80000000, 0}},
	} {
		got := fromRECT(test.rect)
		equal(t, "size", [2]uint32{got.Size.Width, got.Size.Height}, test.size)
		equal(t, "position", [2]float64{got.Position.X, got.Position.Y}, [2]float64{float64(test.rect.Left), float64(test.rect.Top)})
	}
}

// The timer of 15 milliseconds starts with the first move after the enter event, again with each move,
// and goes on until the cursor has left.
func TestTimer(t *testing.T) {
	b := newBench(t, "cursor 110 210", "tray a id=a")
	w := b.windows[b.hwnd]
	b.do("mouse a move")
	equal(t, "timer after enter", w.timer, 0)
	b.do("mouse a move")
	equal(t, "timer after move", [3]int{w.timer - b.now, w.timerEvery, int(w.timerID)}, [3]int{15, 15, 6007})
	b.do("wait 10", "cursor 111 210", "mouse a move")
	equal(t, "timer after another move", w.timer-b.now, 15)
	b.do("wait 100")
	equal(t, "the timer goes on", w.timer != 0, true)
	b.do("cursor 112 210", "mouse a move", "cursor 0 0")
	b.log()
	b.do("wait 10")
	b.expect()
	b.do("wait 5")
	b.expect("shell rect", "a: leave at 112,210 of 100,200 24x40")
	equal(t, "timer after leave", w.timer, 0)
}

// Quirk: the timer forgets the position before it knows whether the cursor has left.
func TestQuirkCursorCannotBeRead(t *testing.T) {
	b := newBench(t, "cursor 110 210", "tray a id=a", "mouse a move", "mouse a move")
	b.refuseCursor = true
	b.do("mouse a leftdown", "mouse a move")
	b.expect("result 0", "result 0")
	b.do("wait 20")
	b.refuseCursor = false
	b.do("cursor 0 0", "wait 100")
	b.expect()
}

// Two updates in one number, or a number that means something else, change nothing.
func TestMessagesFromSomeoneElse(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open", `tray a id=a icon=i tooltip=tip menu=m`)
	data := b.windows[b.hwnd].userData
	for _, msg := range []uint32{WM_USER_UPDATE_TRAYMENU, WM_USER_UPDATE_TRAYICON, WM_USER_UPDATE_TRAYTOOLTIP} {
		something := give("something")
		for _, number := range []uintptr{0, 1, data, 1 << 40, something} {
			b.send(b.hwnd, msg, number, 0)
		}
		_, left := take[string](something)
		equal(t, "the number is still given", left, true)
	}
	number := give(tooltipUpdate{})
	b.send(b.hwnd, WM_USER_UPDATE_TRAYICON, number, 0)
	_, left := take[tooltipUpdate](number)
	equal(t, "the number is still given", left, true)
	b.do("drop i", "taskbar a", "keys esc", "mouse a leftup", "wait 0")
	b.expect("shell delete tray_icon_app uid flags=2 icon=0", `shell add tray_icon_app uid flags=7 callback=6002 icon=i tip="tip"`, "result 0",
		"shell rect", "a: click left up at 0,0 of 100,200 24x40", "result 0", "posted WM_NULL")
}

// Windows does not send these, but anybody can.
func TestLifeOfTheWindowProcedure(t *testing.T) {
	b := newBench(t)
	w := b.addWindow("tray_icon_app")
	equal(t, "WM_CREATE without data", int(b.message(w, WM_CREATE, 0, 0)), -1)
	equal(t, "WM_NCCREATE without data", b.message(w, WM_NCCREATE, 0, 0), 0)
	equal(t, "data", w.userData, 0)
	equal(t, "WM_NCCREATE with an unknown number", b.message(w, WM_NCCREATE, 0, 12345678), 1)
	equal(t, "data", w.userData, 0)
	// Even a number that is given is not taken from the message, only from a creation in this thread.
	known := give(&trayUserData{})
	b.message(w, WM_NCCREATE, 0, known)
	equal(t, "data without a creation", w.userData, 0)
	beginCreation(b.fakeSys, known)
	b.otherThread = 1
	b.message(w, WM_NCCREATE, 0, 1)
	equal(t, "data during a creation in another thread", w.userData, 0)
	b.otherThread = 0
	b.message(w, WM_NCCREATE, 0, 1)
	equal(t, "data during a creation", w.userData, known)
	equal(t, "number of the creation after that", takeCreation(b.fakeSys), 0)
	beginCreation(b.fakeSys, 1)
	b.message(w, WM_NCCREATE, 0, 1)
	equal(t, "data during the creation of another window", w.userData, known)
	// A window can be made while another one is.
	beginCreation(b.fakeSys, 2)
	equal(t, "inner creation", takeCreation(b.fakeSys), 2)
	equal(t, "outer creation", takeCreation(b.fakeSys), 1)
	endCreation(b.fakeSys, known)
	w.userData = 0
	take[*trayUserData](known)
	equal(t, "another message without data", b.message(w, WM_USER_TRAYICON, 0, WM_LBUTTONDOWN), 0)
	b.expect()
	b.destroyWindow(w.hwnd)

	b.do("tray a id=a")
	b.log()
	hwnd := b.r.hwndOf("a")
	data, another := b.windows[hwnd].userData, give(&trayUserData{})
	b.send(hwnd, WM_NCCREATE, 0, another)
	equal(t, "data after a second WM_NCCREATE", b.windows[hwnd].userData, data)
	take[*trayUserData](another)
	b.send(hwnd, WM_DESTROY, 0, 0)
	b.send(hwnd, WM_DESTROY, 0, 0) // upstream frees the data again
	b.do("mouse a leftdown")
	b.expect("result 0")
	b.destroyWindow(hwnd)
}

func TestCloseInsideAnEvent(t *testing.T) {
	for _, test := range []struct{ kind, act string }{
		{"enter", "mouse a move"}, {"click", "mouse a leftup"}, {"click", "mouse a rightup"}, {"doubleclick", "mouse a leftdouble"},
	} {
		b := newBench(t, "icon i rgba:2x2:1", "menu m open", "tray a id=a icon=i menu=m", "drop i", "drop m", "on "+test.kind+" drop a")
		b.take()
		b.do(test.act)
		equal(t, "window left", b.windows[b.hwnd] != nil, false)
		// Upstream reads the freed data here to decide whether to show the menu.
		equal(t, test.act+" shows", b.take(), nil)
		b.do("look i")
		if !strings.HasSuffix(b.log(), "destroyed\n") {
			t.Error("the icon is still there")
		}
	}
}

func TestCloseInsideTheMenu(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open", "tray a id=a icon=i menu=m", "drop i", "drop m", `keys "drop a"`)
	b.do("mouse a leftup")
	b.expect("shell rect", "a: click left up at 0,0 of 100,200 24x40", "shell delete tray_icon_app uid flags=2 icon=0", "result 0")
	// ShowMenu borrows the icon, so it is closed when that is over.
	b.do("menu m open", "tray a id=a menu=m", `keys "drop a" esc`)
	b.log()
	b.do("showmenu a")
	b.expect("shell rect", "shell delete tray_icon_app uid flags=2 icon=0")
}

// While the program shows the menu, the icon is borrowed. Upstream panics when it is changed then.
func TestChangeWhileTheProgramShowsTheMenu(t *testing.T) {
	b := newBench(t, "menu m open", "tray a id=a menu=m", `keys "settooltip a tip" esc`)
	b.do("showmenu a")
	b.expect("shell rect", "error: "+trayicon.ErrBusy.Error())
	equal(t, "SetMenu", b.tray.WithPlatform(func(trayicon.PlatformTrayIcon) {
		equal(t, "error", b.tray.SetMenu(nil), trayicon.ErrBusy)
	}), nil)
	b.take()
	b.do("keys esc", "showmenu a")
	equal(t, "calls", b.take(), []string{"TrackPopupMenu(0x20, 100, 200)"})
}

// A menu that is closed, or that a change is going on in, cannot be used. Upstream has no closed ones
// and panics for the others.
func TestMenuThatCannotBeUsed(t *testing.T) {
	b := newBench(t, "menu m open", "menu n other", "tray a id=a menu=m")
	m, n := b.r.menus["m"].(*muda.Menu), b.r.menus["n"].(*muda.Menu)
	shows := func() int {
		b.take()
		b.do("keys esc", "mouse a leftup")
		return len(b.take())
	}
	subclasses := len(b.windows[b.hwnd].subclasses)
	during := func(menu *muda.Menu, fn func()) {
		equal(t, "WithPlatformMut", menu.WithPlatformMut(func(muda.PlatformContainer) { fn() }), nil)
	}
	during(n, func() { equal(t, "SetMenu", b.tray.SetMenu(n), muda.ErrBusy) })
	equal(t, "subclasses", len(b.windows[b.hwnd].subclasses), subclasses)
	equal(t, "the old menu shows", shows(), 1)
	during(m, func() {
		_, err := trayicon.NewTrayIconBuilder().WithMenu(m).Build(b.r.tray)
		equal(t, "error of the builder", errors.Is(err, muda.ErrBusy), true)
		b.take()
		b.foreground = 0
		_ = b.tray.ShowMenu()
		equal(t, "ShowMenu", b.take(), nil)
		equal(t, "in the foreground", b.foreground, 0)
		equal(t, "a click shows", shows(), 1)
	})
	closed := must(muda.NewMenu(b.r.menu))
	closed.Close()
	equal(t, "SetMenu of a closed one", b.tray.SetMenu(closed), muda.ErrClosed)
	equal(t, "the old menu shows", shows(), 1)
	during(m, func() {
		equal(t, "SetMenu while the old one is changed", b.tray.SetMenu(n), muda.ErrBusy)
		equal(t, "SetMenu without a menu", b.tray.SetMenu(nil), muda.ErrBusy)
	})
	equal(t, "subclasses", len(b.windows[b.hwnd].subclasses), subclasses)
	equal(t, "the old menu shows", shows(), 1)
	equal(t, "SetMenu", b.tray.SetMenu(n), nil)
	equal(t, "the new menu shows", shows(), 1)
	b.log()
}

// The window can be destroyed by someone else, and its number go to another window.
func TestWindowOfSomeoneElse(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open", "tray a id=a icon=i menu=m")
	b.destroyWindow(b.hwnd)
	b.reuse = b.hwnd
	other := b.addWindow("other")
	other.other = func(msg uint32, wparam uintptr) { t.Errorf("message %d to another window", msg) }
	b.take()
	b.do("showmenu a")
	equal(t, "ShowMenu", b.take(), nil)
	b.do("setvisible a 0", "left a 0", "right a 0", "setmenu a m", "setmenu a none", "showmenu a", "seticon a i", "settooltip a tip")
	b.do("drop a")
	b.log()
	equal(t, "the other window is still there", b.windows[b.hwnd] == other, true)
	other.other = nil
	delete(b.windows, b.hwnd)
}

// Without a menu nothing of the last one stays on the window.
func TestMenuIsDetached(t *testing.T) {
	b := newBench(t, "menu m open", "tray a id=a menu=m")
	equal(t, "with a menu", len(b.windows[b.hwnd].subclasses) > 0, true)
	b.do("setmenu a none")
	equal(t, "without", b.windows[b.hwnd].subclasses, []fakeSubclass{})
}

func TestWindowHandleOfAClosedIcon(t *testing.T) {
	b := newBench(t, "tray a id=a")
	tray := b.tray
	b.do("drop a")
	b.log()
	if hwnd, err := WindowHandle(tray); hwnd != 0 || err == nil {
		t.Errorf("%#x, %v", hwnd, err)
	}
}

// What cannot be returned is logged.
func TestLog(t *testing.T) {
	var log strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	logs := func(when, want string) {
		t.Helper()
		if (want == "") != (log.Len() == 0) || !strings.Contains(log.String(), want) {
			t.Errorf("%s logs %q, not %q", when, log.String(), want)
		}
		log.Reset()
	}
	b := newBench(t, "menu m open", "tray a id=a menu=m")
	m := b.r.menus["m"].(*muda.Menu)
	logs("a new icon", "")
	_ = m.WithPlatformMut(func(muda.PlatformContainer) {
		_ = b.tray.ShowMenu()
		logs("ShowMenu", "the menu is not shown")
	})
	b.do("shell refuse delete", "taskbar a")
	logs("a taskbar that refuses", "Error removing system tray icon")
	b.do("shell refuse", "drop a")
	logs("closing", "")
	b.log()
}

// Only the last Close works on another thread. The window does it then.
func TestAnotherThread(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open", "tray a id=a icon=i menu=m", "drop i", "drop m")
	text := "x"
	b.otherThread = 1
	equal(t, "SetTooltip", b.tray.SetTooltip(&text), trayicon.ErrNotMainThread)
	_, _, err := b.tray.Rect()
	equal(t, "Rect", err, trayicon.ErrNotMainThread)
	b.do("drop a")
	b.expect()
	equal(t, "the window is still there", b.windows[b.hwnd] != nil, true)
	b.otherThread = 0
	b.do("wait 0")
	b.expect("shell delete tray_icon_app uid flags=2 icon=0")
	b.checkNothingLeft()
}

func TestCloseOnAnotherThreadWithoutAWindow(t *testing.T) {
	b := newBench(t, "menu m open", "tray a id=a menu=m", "drop m")
	b.destroyWindow(b.hwnd)
	b.otherThread = 1
	b.do("drop a")
	b.expect("shell delete  uid flags=2 icon=0")
	b.otherThread = 0
	b.checkNothingLeft()
}

func TestNoOps(t *testing.T) {
	b := newBench(t, "tray a id=a")
	b.take()
	text := "x"
	icon := trayicon.Icon{}
	equal(t, "SetTitle", b.tray.SetTitle(&text), nil)
	equal(t, "SetTempDirPath", b.tray.SetTempDirPath(&text), nil)
	equal(t, "SetIconAsTemplate", b.tray.SetIconAsTemplate(true), nil)
	equal(t, "SetIconWithAsTemplate", b.tray.SetIconWithAsTemplate(&icon, true), nil)
	equal(t, "calls", b.take(), nil)
	b.expect()
}

func TestIconCalls(t *testing.T) {
	b := newBench(t)
	size := &[2]uint32{16, 24}
	backend := b.r.tray
	icons := []trayicon.Icon{
		must2(backend.IconFromPath(`a\ü.ico`, nil)), must2(backend.IconFromPath("b.ico", size)),
		must2(backend.IconFromResource(7, nil)), must2(backend.IconFromResource(8, size)),
		must2(backend.IconFromResourceName("main", nil)), must2(backend.IconFromResourceName("second", size)),
	}
	equal(t, "calls", b.take(), []string{
		`LoadImageW(0, "a\\ü.ico", 0, 1, 0, 0, 0x50)`, `LoadImageW(0, "b.ico", 0, 1, 16, 24, 0x50)`,
		`LoadImageW(42, "", 7, 1, 0, 0, 0x40)`, `LoadImageW(42, "", 8, 1, 16, 24, 0x40)`,
		`LoadImageW(42, "main", 0, 1, 0, 0, 0x40)`, `LoadImageW(42, "second", 0, 1, 16, 24, 0x40)`,
	})
	b.refuseIcon = true
	for _, make := range []func() (trayicon.Icon, trayicon.BadIcon){
		func() (trayicon.Icon, trayicon.BadIcon) { return backend.IconFromPath("a", nil) },
		func() (trayicon.Icon, trayicon.BadIcon) { return backend.IconFromResource(7, nil) },
		func() (trayicon.Icon, trayicon.BadIcon) { return backend.IconFromResourceName("a", nil) },
		func() (trayicon.Icon, trayicon.BadIcon) { return trayicon.IconFromRGBA(backend, make([]byte, 4), 1, 1) },
	} {
		_, err := make()
		var osError trayicon.BadIconOsError
		equal(t, "error of the system", errors.As(err, &osError), true)
	}
	own := backend.IconFromHandle(b.handle())
	b.icons[b.last] = &fakeIcon{}
	equal(t, "String", own.String(), fmt.Sprintf("RaiiIcon { handle: 0x%x }", b.last))
	for _, icon := range append(icons, own) {
		icon.Close()
	}
}

func must2(icon trayicon.Icon, err trayicon.BadIcon) trayicon.Icon {
	if err != nil {
		panic(err)
	}
	return icon
}

// CreateIcon of the fake Windows fails the test if it would read past the end of the mask. Upstream gives
// one byte for each pixel, and a row has at least two.
func TestMaskOfANarrowIcon(t *testing.T) {
	b := newBench(t)
	rgba := []byte{1, 2, 3, 255, 4, 5, 6, 0, 7, 8, 9, 254}
	given := slices.Clone(rgba)
	icon := must2(trayicon.IconFromRGBA(b.r.tray, rgba, 1, 3))
	defer icon.Close()
	equal(t, "the pixels of the caller", rgba, given)
	handle, _ := rawHandle(&icon)
	equal(t, "mask", b.icons[handle].and, []byte{0, 1, 0xff, 0, 0, 0})
	equal(t, "colors", b.icons[handle].xor, []byte{3, 2, 1, 255, 6, 5, 4, 0, 9, 8, 7, 254})
}

// The numbers of icons come from the counter that also makes the ids.
func TestInternalID(t *testing.T) {
	b := newBench(t, "tray a id=a")
	before := b.platform().internalID
	id := trayicon.NewTrayIconBuilder().ID()
	equal(t, "id", strings.HasSuffix(id.String(), fmt.Sprintf("-%d", before+1)), true)
	equal(t, "next", trayicon.NextInternalID(), before+2)
}

func TestNumbers(t *testing.T) {
	n := give("a")
	defer take[string](n)
	if _, ok := look[int](n); ok {
		t.Error("a string is no int")
	}
	if _, ok := take[int](n); ok {
		t.Error("a string is no int")
	}
	if v, ok := look[string](n); !ok || v != "a" {
		t.Error("the string is gone")
	}
	take[string](n)
	if _, ok := look[string](n); ok || give("b") == n {
		t.Error("the number is used again")
	}
	take[string](n + 1)
}

// closeElsewhere drops the icon "a" on another thread, with everything it owns.
func closeElsewhere(b *bench) {
	b.otherThread = 1
	b.do("drop a")
	b.otherThread = 0
}

const deleteLine = "shell delete tray_icon_app uid flags=2 icon=0"

func newFullBench(t *testing.T) *bench {
	b := newBench(t, "icon i rgba:2x2:1", "menu m open", "tray a id=a icon=i menu=m", "drop i", "drop m")
	b.take()
	return b
}

// The window is destroyed by someone else before the message arrives, and with it the message.
func TestWindowDestroyedAfterCloseOnAnotherThread(t *testing.T) {
	b := newFullBench(t)
	closeElsewhere(b)
	b.expect()
	b.destroyWindow(b.hwnd)
	b.expect(deleteLine)
	b.checkNothingLeft()
	b.do("wait 0")
	b.expect()
}

// The other way round, the message comes too late and ends nothing twice. The first message of any kind
// ends the icon, without being an event.
func TestFirstMessageAfterCloseOnAnotherThread(t *testing.T) {
	b := newFullBench(t)
	closeElsewhere(b)
	b.send(b.hwnd, WM_USER_TRAYICON, 0, WM_LBUTTONUP)
	b.expect(deleteLine)
	b.checkNothingLeft()
	b.do("wait 0")
	b.expect()
}

func TestCloseOnAnotherThreadWithoutPosting(t *testing.T) {
	b := newFullBench(t)
	b.refusePost = true
	closeElsewhere(b)
	equal(t, "calls", b.take(), []string{"SendNotifyMessageW(6011)"})
	b.do("wait 0")
	b.expect(deleteLine)
	b.checkNothingLeft()
}

// Neither way works. The next thing that happens on the right thread ends it.
func TestCloseOnAnotherThreadWithoutMessages(t *testing.T) {
	for _, test := range []struct {
		what string
		do   func(b *bench)
	}{
		{"a message", func(b *bench) { b.send(b.hwnd, WM_NULL, 0, 0) }},
		{"a message for another icon", func(b *bench) { b.send(b.r.hwndOf("b"), WM_NULL, 0, 0) }},
		{"another icon", func(b *bench) { b.do("tray c id=c") }},
		{"the end of the window", func(b *bench) { b.destroyWindow(b.hwnd) }},
	} {

		t.Run(test.what, func(t *testing.T) {
			b := newFullBench(t)
			b.do("tray b id=b")
			b.refusePost, b.refuseNotify = true, true
			closeElsewhere(b)
			b.do("wait 100")
			b.log()
			equal(t, "the window is still there", b.windows[b.hwnd] != nil, true)
			b.otherThread = 1 // a thread with its own icons does not take it
			settleWaiting(b.fakeSys)
			b.otherThread = 0
			b.expect()
			test.do(b)
			log := b.log()
			equal(t, "deleted by "+test.what, strings.Count(log, "shell delete tray_icon_app"), 1)
			equal(t, "the window is still there after "+test.what, b.windows[b.hwnd] != nil, false)
			b.send(b.r.hwndOf("b"), WM_NULL, 0, 0)
			b.expect()
		})
	}
}

// The window ends with its thread, and Windows sends no WM_DESTROY then. Its number may belong to another
// window by now, which gets nothing.
func TestCloseAfterTheThreadEnded(t *testing.T) {
	for _, test := range []struct {
		what  string
		other *fakeWindow
	}{
		{"no window", nil},
		{"a window of another thread", &fakeWindow{thread: 9}},
		{"a window of another thread with the same data", &fakeWindow{thread: 9, userData: 1}},
		{"a window of a new thread with the old number", &fakeWindow{}},
	} {
		closeAfterTheThreadEnded(t, test.what, test.other, closeElsewhere)
		closeAfterTheThreadEnded(t, test.what+", closed on a new thread with the number of the old one", test.other, func(b *bench) { b.do("drop a") })
	}
}

func closeAfterTheThreadEnded(t *testing.T, what string, other *fakeWindow, closeIcon func(*bench)) {
	t.Run(what, func(t *testing.T) {
		b := newFullBench(t)
		number := b.windows[b.hwnd].userData
		delete(b.windows, b.hwnd)
		b.threadEnded = true
		if other != nil {
			w := new(fakeWindow)
			*w = *other
			w.hwnd = b.hwnd
			w.other = func(msg uint32, _ uintptr) { t.Errorf("message %d to another window", msg) }
			w.userData *= number
			b.windows[b.hwnd] = w
		}
		closeIcon(b)
		b.expect("shell delete  uid flags=2 icon=0")
		equal(t, "calls", b.take(), nil)
		b.checkNothingLeft()
		delete(b.windows, b.hwnd)
	})
}

// The thread ends between the first look of Close and the message.
func TestThreadEndsDuringClose(t *testing.T) {
	b := newFullBench(t)
	b.refusePost, b.refuseNotify = true, true
	b.onPost = func() { delete(b.windows, b.hwnd); b.threadEnded = true }
	closeElsewhere(b)
	b.expect("shell delete  uid flags=2 icon=0")
	b.checkNothingLeft()
}

// The icon still waits for its thread when that ends, and a new thread has its number.
func TestWaitingIconOfAnEndedThread(t *testing.T) {
	b := newFullBench(t)
	b.refusePost, b.refuseNotify = true, true
	closeElsewhere(b)
	b.expect()
	b.windows[b.hwnd] = &fakeWindow{hwnd: b.hwnd, other: func(msg uint32, _ uintptr) { t.Errorf("message %d to another window", msg) }}
	b.threadEnded = true
	b.do("tray c id=c")
	equal(t, "deleted", strings.Count(b.log(), "shell delete"), 1)
	equal(t, "the other window is still there", b.windows[b.hwnd] != nil, true)
	delete(b.windows, b.hwnd)
	b.do("drop c")
	b.log()
	b.checkNothingLeft()
}

// The window goes between the first look of Close and the message.
func TestWindowDestroyedDuringCloseOnAnotherThread(t *testing.T) {
	b := newFullBench(t)
	p := b.platform()
	b.otherThread = 1
	b.onThread = func() {
		b.onThread = nil
		b.otherThread = 0
		b.destroyWindow(b.hwnd)
		b.otherThread = 1
	}
	b.do("drop a")
	b.otherThread = 0
	b.expect("shell delete  uid flags=2 icon=0")
	equal(t, "pending", p.userData.pending.Load(), nil)
	b.checkNothingLeft()
}

// The owner is gone when the shell is told, so messages inside of that call are no events, and the icon is
// not added again.
func TestMessagesInsideClose(t *testing.T) {
	b := newFullBench(t)
	b.do("keys esc")
	b.onShell = func(message uint32, _ *NOTIFYICONDATAW) {
		b.onShell = nil
		equal(t, "message", message, NIM_DELETE)
		for _, lparam := range []uintptr{WM_MOUSEMOVE, WM_LBUTTONDOWN, WM_LBUTTONUP, WM_LBUTTONDBLCLK} {
			b.send(b.hwnd, WM_USER_TRAYICON, 0, lparam)
		}
		b.send(b.hwnd, b.taskbarCreated(), 0, 0)
	}
	b.do("drop a")
	b.expect(deleteLine)
	equal(t, "calls", b.take(), nil)
	b.checkNothingLeft()
}

// The program closes its icon inside the call that sets it.
func TestIconClosedInsideSetIcon(t *testing.T) {
	for _, refuse := range []bool{false, true} {

		t.Run(fmt.Sprint(refuse), func(t *testing.T) {
			b := newBench(t, "icon i rgba:2x2:1", "icon j rgba:2x2:2", "tray a id=a icon=i", "drop i")
			b.onShell = func(uint32, *NOTIFYICONDATAW) {
				b.onShell = nil
				b.do("drop j")
				b.shell = !refuse
			}
			icon := b.r.icons["j"]
			err := b.tray.SetIcon(&icon)
			b.shell = true
			equal(t, "refused", err != nil, refuse)
			cached, _ := rawHandle(b.platform().userData.icon)
			equal(t, "the icon is there", b.icons[cached].destroyed, false)
			b.log()
			b.do("taskbar a")
			b.log()
		})
	}
}

func TestIconReplacedInsideTheRestart(t *testing.T) {
	b := newBench(t, "icon i rgba:2x2:1", "tray a id=a icon=i", "drop i")
	b.onShell = func(message uint32, _ *NOTIFYICONDATAW) {
		if message == NIM_ADD {
			b.onShell = nil
			b.do("seticon a none")
		}
	}
	b.do("taskbar a") // the fake shell fails the test for an icon that is destroyed
	b.log()
}

func TestCloseInsideTheRestart(t *testing.T) {
	b := newFullBench(t)
	b.onShell = func(uint32, *NOTIFYICONDATAW) {
		b.onShell = nil
		b.do("drop a")
	}
	b.do("taskbar a")
	b.expect(deleteLine, "shell delete  uid flags=2 icon=0", "result 0")
	b.checkNothingLeft()
}

// While the hidden window comes to the foreground, other windows get messages. The fake Windows fails the
// test for a menu, or a message, with a window or a menu that is not there.
func TestChangeInsideSetForegroundWindow(t *testing.T) {
	for _, change := range []string{"drop a", "setmenu a none", "setmenu a n"} {

		t.Run(change, func(t *testing.T) {
			b := newFullBench(t)
			b.do("menu n other")
			b.onForeground = func() { b.do(change) }
			b.do("keys esc", "mouse a leftup")
			equal(t, "calls after "+change, b.take(), nil)
			b.log()
			if change == "setmenu a n" {
				b.do("mouse a leftup")
				equal(t, "the new menu shows", len(b.take()), 1)
				b.log()
			}
		})
	}
	b := newFullBench(t) // the others are over
	b.onForeground = func() { b.destroyWindow(b.hwnd) }
	b.do("keys esc", "showmenu a")
	equal(t, "calls of ShowMenu", b.take(), nil)
	b.log()
}

// The menu that is shown stays until it is over, although all its owners are gone.
func TestMenuReplacedWhileItIsShown(t *testing.T) {
	b := newFullBench(t)
	b.do("menu n other", "setmenu a n", "drop n", `keys "setmenu a none" esc`, "mouse a leftup")
	equal(t, "menus left", len(b.popups), 0)
	b.log()
}

func TestCloseInsideTheQueryForThePlace(t *testing.T) {
	for _, act := range []string{"mouse a leftup", "mouse a move", "mouse a leftdouble", "wait 20", "showmenu a"} {

		t.Run(act, func(t *testing.T) {
			b := newFullBench(t)
			b.do("cursor 110 210", "mouse a move", "mouse a move", "cursor 0 0", "keys esc")
			b.log()
			b.take()
			b.onRect = func() { b.destroyWindow(b.hwnd) }
			b.do(act)
			if log := b.log(); strings.Contains(log, "a: ") {
				t.Errorf("%s: %s", act, log)
			}
			equal(t, "calls of "+act, b.take(), nil)
		})
	}
}

// Only the comparison with the real taskbar needs this. A repetition is one of the same icon in the same
// scenario.
func TestWithoutRepeatedMoves(t *testing.T) {
	log := `scenario one
  a: enter at 1,1 of the icon
> a: move at 1,1 of the icon
  a: move at 2,1 of the icon
> a: move at 2,1 of the icon
  b: move at 2,1 of the icon
> a: move at 2,1 of the icon
> b: move at 2,1 of the icon
  menu with its lower left corner at 5,5, foreground tray_icon_app
  a: click left down at 2,1 of the icon
> a: move at 2,1 of the icon
  a: click left down at 2,1 of the icon
scenario two
  a: move at 2,1 of the icon
  a: move at 1,1 of the icon
`
	want := ""
	for line := range strings.Lines(log) {
		if !strings.HasPrefix(line, ">") {
			want += line
		}
	}
	equal(t, "log", withoutRepeatedMoves(strings.ReplaceAll(log, "\n>", "\n ")), want)
}

func (s *fakeSys) SHGetStockIconInfo(id int32, flags uint32) (HICON, HRESULT) {
	equal(s.t, "stock id", id, int32(menus.SIID_FOLDER))
	equal(s.t, "stock flags", flags, uint32(menus.SHGSI_ICON|menus.SHGSI_SMALLICON))
	if s.refuseIcon {
		return 0, -1
	}
	return s.createIcon(1, 1, []byte{0, 0}, []byte{11, 12, 13, 255}), 0
}

func TestStockTrayIcon(t *testing.T) {
	s, _ := newFakeSys(t, &strings.Builder{})
	defer s.checkNothingLeft()
	folder, add := muda.NativeIconFromKind(muda.NativeIconFolder), muda.NativeIconFromKind(muda.NativeIconAdd)
	attrs := trayicon.DefaultTrayIconAttributes()
	attrs.NativeIcon = &add
	if _, err := newTrayIcon(s, trayicon.NewTrayIconId("unsupported"), attrs); !errors.Is(err, trayicon.ErrStockIconUnavailable) {
		t.Fatalf("Add: %v", err)
	}
	attrs.NativeIcon = &folder
	tray := must(newTrayIcon(s, trayicon.NewTrayIconId("native"), attrs))
	defer tray.Close()
	first, _ := rawHandle(tray.userData.icon)
	if first == 0 || s.icons[first].destroyed {
		t.Fatal("missing stock icon")
	}
	s.refuseIcon = true
	equal(t, "shell failure", tray.SetNativeIcon(&folder), trayicon.ErrStockIconUnavailable)
	s.refuseIcon = false
	equal(t, "preserved", s.icons[first].destroyed, false)
	equal(t, "set", tray.SetNativeIcon(&folder), nil)
	second, _ := rawHandle(tray.userData.icon)
	equal(t, "replaced", s.icons[first].destroyed, true)
	equal(t, "remove", tray.SetNativeIcon(nil), nil)
	equal(t, "released", s.icons[second].destroyed, true)
}

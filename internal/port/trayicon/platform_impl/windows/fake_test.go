// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// fakeSys is a small Windows with a shell, as far as this package and the menus in it need one. What it
// does was taken from the recordings in testdata. Calls that nothing here makes are those of a nil
// menus.Sys. Handles count up and are never used again, unless a test wants that (reuse).
type fakeSys struct {
	menus.Sys
	t testing.TB
	r *scenarioRunner
	// calls has the calls that the shell does not see.
	calls []string

	last    uintptr
	windows map[HWND]*fakeWindow
	icons   map[HICON]*fakeIcon
	popups  map[HMENU]*fakeMenu
	classes map[string]bool
	cursor  POINT
	now     int // milliseconds
	posted  []func()
	shell   bool

	// open is the menu on the screen.
	open             *fakeMenu
	foreground       HWND
	cornerX, cornerY int32
	keysAt           int // when the timer of the keys is next, 0 for never

	// onShell sees what the shell gets.
	onShell func(message uint32, data *NOTIFYICONDATAW)
	// onForeground and onRect run once, inside SetForegroundWindow and Shell_NotifyIconGetRect.
	onForeground, onRect func()
	// otherThread is not 0 while the test plays another thread.
	otherThread uint32
	// asked is the icon whose place was asked for last.
	asked NOTIFYICONIDENTIFIER

	refuseCursor, refuseWindow, refuseIcon bool
	onThread                               func() // in GetCurrentThreadId
	refusePost, refuseNotify               bool
	onPost                                 func() // in PostMessageW
	threadEnded                            bool   // that of the icon, without WM_DESTROY
	// reuse is the number of the next window.
	reuse HWND
}

type fakeWindow struct {
	hwnd           HWND
	class          string
	style, exStyle uint32
	userData       uintptr
	thread         uint32 // 0 for that of the test
	filtered       []uint32
	timer          int // when it fires next, 0 for never
	timerEvery     int
	timerID        uintptr
	subclasses     []fakeSubclass
	other          func(msg uint32, wparam uintptr) // of someone else
}

type fakeSubclass struct {
	proc     *menus.SubclassProc
	id, data uintptr
}

type fakeIcon struct {
	width, height int32
	and, xor      []byte
	destroyed     bool
}

type fakeMenu struct {
	rows     []uintptr
	tag      uintptr
	selected int
	ended    bool
}

func newFakeSys(t testing.TB, out io.Writer) (*fakeSys, *scenarioRunner) {
	s := &fakeSys{t: t, shell: true, last: 0x1000, windows: map[HWND]*fakeWindow{}, icons: map[HICON]*fakeIcon{},
		popups: map[HMENU]*fakeMenu{}, classes: map[string]bool{}}
	s.r = &scenarioRunner{desktop: s, out: out, dir: "testdata", tray: NewBackend(s), menu: menus.NewBackend(s, func(fn func()) { fn() })}
	s.r.trays, s.r.menus, s.r.icons = map[string]*trayicon.TrayIcon{}, map[string]muda.ContextMenu{}, map[string]trayicon.Icon{}
	s.r.shellRect = [4]int16{100, 200, 124, 240}
	s.r.listen()
	return s, s.r
}

func (s *fakeSys) handle() uintptr { s.last += 0x10; return s.last }

func (s *fakeSys) call(format string, args ...any) {
	s.calls = append(s.calls, fmt.Sprintf(format, args...))
}

// take returns the calls since the last time.
func (s *fakeSys) take() []string {
	calls := s.calls
	s.calls = nil
	return calls
}

func fakeError(code int, message string) trayicon.OsError {
	return trayicon.OsError{Code: int32(code), Message: message}
}

// Icons.

func (s *fakeSys) CreateIcon(width, height int32, planes, bitsPerPixel uint8, and, xor []byte) (HICON, trayicon.OsError) {
	if s.refuseIcon {
		return 0, fakeError(8, "no memory")
	}
	if width == 0 || height == 0 {
		return 0, trayicon.OsError{Code: 87, Kind: "InvalidInput", Message: "The parameter is incorrect."}
	}
	if planes != 1 || bitsPerPixel != 32 {
		s.t.Errorf("CreateIcon with %d planes and %d bits", planes, bitsPerPixel)
	}
	stride := int(width+15) / 16 * 2
	if len(and) < stride*int(height) || len(xor) < int(width*height*4) {
		s.t.Errorf("CreateIcon reads past the end: %dx%d with %d and %d bytes", width, height, len(and), len(xor))
	}
	icon := s.handle()
	s.icons[icon] = &fakeIcon{width: width, height: height, and: slices.Clone(and), xor: slices.Clone(xor)}
	return icon, trayicon.OsError{}
}

func (s *fakeSys) LoadImageW(instance HINSTANCE, name menus.ImageName, kind uint32, cx, cy int32, flags uint32) (HICON, trayicon.OsError) {
	s.call("LoadImageW(%d, %q, %d, %d, %d, %d, %#x)", instance, untilZero(name.Path), name.Ordinal, kind, cx, cy, flags)
	if s.refuseIcon {
		return 0, fakeError(2, "no file")
	}
	icon := s.handle()
	s.icons[icon] = &fakeIcon{}
	return icon, trayicon.OsError{}
}

func (s *fakeSys) DestroyIcon(handle HICON) bool {
	icon := s.icons[handle]
	if icon == nil || icon.destroyed {
		s.t.Errorf("DestroyIcon(%#x) of an icon that is not there", handle)
		return false
	}
	icon.destroyed = true
	return true
}

func (s *fakeSys) GetInstanceHandle() HINSTANCE { return 42 }

const testThread = 7

func (s *fakeSys) GetCurrentThreadId() uint32 {
	thread := testThread + s.otherThread
	if s.onThread != nil {
		s.onThread()
	}
	return thread
}

func (s *fakeSys) createIcon(width, height int32, and, xor []byte) HICON {
	icon, _ := s.CreateIcon(width, height, 1, 32, and, xor)
	return icon
}

func (s *fakeSys) look(handle HICON) []string {
	icon := s.icons[handle]
	if icon.destroyed {
		return []string{"destroyed"}
	}
	mask := make([]byte, 0, icon.width*icon.height*4)
	stride := int(icon.width+15) / 16 * 2
	for y := range int(icon.height) {
		for x := range int(icon.width) {
			bit := icon.and[y*stride+x/8] >> (7 - x%8) & 1
			mask = append(mask, bit, bit, bit, 0)
		}
	}
	return iconLines(int(icon.width), int(icon.height), 32, icon.xor, mask)
}

// Windows and messages.

func (s *fakeSys) RegisterClassW(className []uint16, instance HINSTANCE) bool {
	name := untilZero(className)
	if instance != s.GetInstanceHandle() || s.classes[name] {
		return false
	}
	s.classes[name] = true
	return true
}

func (s *fakeSys) CreateWindowExW(exStyle uint32, className []uint16, style uint32, x, y, width, height int32, instance HINSTANCE) (HWND, trayicon.OsError) {
	if s.refuseWindow || !s.classes[untilZero(className)] {
		return 0, fakeError(1407, "no class")
	}
	if x != CW_USEDEFAULT || y != 0 || width != CW_USEDEFAULT || height != 0 || instance != s.GetInstanceHandle() {
		s.t.Errorf("CreateWindowExW at %d,%d with %dx%d", x, y, width, height)
	}
	// An overlapped window always has a title bar.
	const caption, clipSiblings, windowEdge = 0x00c00000, 0x04000000, 0x100
	w := s.addWindow(untilZero(className))
	w.style, w.exStyle = style|caption|clipSiblings, exStyle|windowEdge
	if s.message(w, WM_NCCREATE, 0, 1) == 0 || int(s.message(w, WM_CREATE, 0, 1)) == -1 {
		s.destroyWindow(w.hwnd)
		return 0, fakeError(1400, "refused")
	}
	return w.hwnd, trayicon.OsError{}
}

func (s *fakeSys) addWindow(class string) *fakeWindow {
	hwnd := s.reuse
	if s.reuse = 0; hwnd == 0 {
		hwnd = s.handle()
	}
	w := &fakeWindow{hwnd: hwnd, class: class}
	s.windows[hwnd] = w
	return w
}

func (s *fakeSys) window(call string, hwnd HWND) *fakeWindow {
	w := s.windows[hwnd]
	if w == nil {
		return nil
	}
	if w.other != nil {
		s.t.Errorf("%s of a window of someone else", call)
	}
	return w
}

func (s *fakeSys) GetWindowThreadProcessId(hwnd HWND) uint32 {
	if w := s.windows[hwnd]; w == nil {
		return 0
	} else if w.thread != 0 {
		return w.thread
	}
	return testThread
}

func (s *fakeSys) GetWindowLongPtrW(hwnd HWND, index int32) uintptr {
	if w := s.windows[hwnd]; w != nil && index == GWL_USERDATA {
		return w.userData
	}
	return 0
}

func (s *fakeSys) SetWindowLongPtrW(hwnd HWND, index int32, value uintptr) uintptr {
	if w := s.window("SetWindowLongPtrW", hwnd); w != nil && index == GWL_USERDATA {
		w.userData = value
	}
	return 0
}

func (s *fakeSys) DestroyWindow(hwnd HWND) bool {
	if s.otherThread != 0 {
		s.t.Error("DestroyWindow on another thread")
		return false
	}
	s.window("DestroyWindow", hwnd)
	return s.destroyWindow(hwnd)
}

func (s *fakeSys) destroyWindow(hwnd HWND) bool {
	w := s.windows[hwnd]
	if w == nil {
		return false
	}
	s.message(w, WM_DESTROY, 0, 0)
	s.message(w, 0x0082, 0, 0) // WM_NCDESTROY
	delete(s.windows, hwnd)
	if s.foreground == hwnd && s.open != nil {
		s.open.ended = true // the menu goes with its window
	}
	return true
}

func (s *fakeSys) RegisterWindowMessageA(name string) uint32 {
	if name != "TaskbarCreated" {
		s.t.Errorf("RegisterWindowMessageA(%q)", name)
	}
	return s.taskbarCreated()
}

func (s *fakeSys) taskbarCreated() uint32 { return 0xc0de }

func (s *fakeSys) ChangeWindowMessageFilterEx(hwnd HWND, msg, action uint32) bool {
	w := s.window("ChangeWindowMessageFilterEx", hwnd)
	if action != MSGFLT_ALLOW {
		s.t.Errorf("ChangeWindowMessageFilterEx with action %d", action)
	}
	w.filtered = append(w.filtered, msg)
	return true
}

func (s *fakeSys) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	s.window("SendMessageW", hwnd)
	return s.send(hwnd, msg, wparam, lparam)
}

func (s *fakeSys) send(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if w := s.windows[hwnd]; w != nil {
		return s.message(w, msg, wparam, lparam)
	}
	return 0
}

// message calls the subclasses, the last first, and then the window procedure.
func (s *fakeSys) message(w *fakeWindow, msg uint32, wparam, lparam uintptr) uintptr {
	if w.other != nil {
		w.other(msg, wparam)
		return 0
	}
	return s.next(w, len(w.subclasses), msg, wparam, lparam)
}

var fakeChain []func(msg uint32, wparam, lparam uintptr) uintptr

func (s *fakeSys) next(w *fakeWindow, left int, msg uint32, wparam, lparam uintptr) uintptr {
	if left == 0 {
		return trayProc(s, w.hwnd, msg, wparam, lparam)
	}
	sub := w.subclasses[left-1]
	fakeChain = append(fakeChain, func(msg uint32, wparam, lparam uintptr) uintptr { return s.next(w, left-1, msg, wparam, lparam) })
	defer func() { fakeChain = fakeChain[:len(fakeChain)-1] }()
	return sub.proc.Fn(s, w.hwnd, msg, wparam, lparam, sub.id, sub.data)
}

func (s *fakeSys) DefSubclassProc(_ HWND, msg uint32, wparam, lparam uintptr) uintptr {
	return fakeChain[len(fakeChain)-1](msg, wparam, lparam)
}

func (s *fakeSys) SetWindowSubclass(hwnd HWND, proc *menus.SubclassProc, id, data uintptr) bool {
	w := s.window("SetWindowSubclass", hwnd)
	if w == nil {
		return false
	}
	for i := range w.subclasses {
		if w.subclasses[i].proc == proc && w.subclasses[i].id == id {
			w.subclasses[i].data = data
			return true
		}
	}
	w.subclasses = append(w.subclasses, fakeSubclass{proc, id, data})
	return true
}

func (s *fakeSys) RemoveWindowSubclass(hwnd HWND, proc *menus.SubclassProc, id uintptr) bool {
	if s.threadEnded { // the menu does not know; the window that has the number now has no such subclass
		return false
	}
	w := s.window("RemoveWindowSubclass", hwnd)
	if w == nil {
		return false
	}
	w.subclasses = slices.DeleteFunc(slices.Clone(w.subclasses), func(sub fakeSubclass) bool { return sub.proc == proc && sub.id == id })
	return true
}

func (s *fakeSys) DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case WM_NCCREATE:
		return usize(lparam != 0)
	case 0x0010: // WM_CLOSE
		s.destroyWindow(hwnd)
	case 0x0015, 0x001a, WM_NULL:
	}
	return 0
}

func (s *fakeSys) PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	if s.onPost != nil {
		s.onPost()
	}
	if s.refusePost {
		return false
	}
	return s.post(hwnd, msg, wparam, lparam)
}

func (s *fakeSys) SendNotifyMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	if s.otherThread == 0 {
		s.t.Error("SendNotifyMessageW on the thread of the window")
	}
	s.call("SendNotifyMessageW(%d)", msg)
	return !s.refuseNotify && s.post(hwnd, msg, wparam, lparam)
}

func (s *fakeSys) post(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	if msg == WM_NULL && s.windows[hwnd] == nil {
		s.t.Error("WM_NULL to a window that is not there")
	}
	s.posted = append(s.posted, func() {
		if s.windows[hwnd] == nil {
			return
		}
		if msg == WM_NULL {
			s.r.printf("  posted WM_NULL")
		}
		s.send(hwnd, msg, wparam, lparam)
	})
	return s.windows[hwnd] != nil
}

func (s *fakeSys) SetTimer(hwnd HWND, id uintptr, milliseconds uint32) uintptr {
	w := s.window("SetTimer", hwnd)
	w.timerID, w.timerEvery, w.timer = id, int(milliseconds), s.now+int(milliseconds)
	return id
}

func (s *fakeSys) KillTimer(hwnd HWND, id uintptr) bool {
	w := s.window("KillTimer", hwnd)
	if w == nil || w.timerID != id {
		return false
	}
	w.timer = 0
	return true
}

func (s *fakeSys) pump(milliseconds int) {
	for end := s.now + milliseconds; ; s.now += 5 {
		s.turn()
		if s.now >= end {
			return
		}
	}
}

// turn handles what is due.
func (s *fakeSys) turn() {
	for len(s.posted) > 0 {
		fn := s.posted[0]
		s.posted = s.posted[1:]
		fn()
	}
	for _, hwnd := range sortedKeys(s.windows) {
		if w := s.windows[hwnd]; w != nil && w.timer != 0 && w.timer <= s.now {
			w.timer = s.now + w.timerEvery
			trayTimerProc(s, hwnd, WM_TIMER, w.timerID, uint32(s.now))
		}
	}
	if s.keysAt != 0 && s.keysAt <= s.now {
		s.keysAt = s.now + 80
		s.press()
	}
}

func sortedKeys[V any](m map[uintptr]V) (keys []uintptr) {
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (s *fakeSys) GetCursorPos(pt *POINT) bool {
	*pt = s.cursor
	return !s.refuseCursor
}

func (s *fakeSys) setCursor(x, y int32) { s.cursor = POINT{X: x, Y: y} }

// Only the scenarios for the real taskbar use these.
func (s *fakeSys) pressMouse(string)            { panic("there is no mouse") }
func (s *fakeSys) restartExplorer()             { panic("there is no explorer") }
func (s *fakeSys) setHighContrast(bool) uintptr { panic("there is no theme") }

func (s *fakeSys) describe(hwnd HWND) string {
	w := s.windows[hwnd]
	return fmt.Sprintf("%s style=%x exstyle=%x visible=0 parent=false owner=false title=0", w.class, w.style, w.exStyle)
}

// Menus.

func (s *fakeSys) createMenu() HMENU {
	menu := s.handle()
	s.popups[menu] = &fakeMenu{}
	return menu
}

func (s *fakeSys) CreateMenu() HMENU      { return s.createMenu() }
func (s *fakeSys) CreatePopupMenu() HMENU { return s.createMenu() }

func (s *fakeSys) DestroyMenu(menu HMENU) bool {
	m := s.popups[menu]
	if m == nil {
		s.t.Errorf("DestroyMenu(%#x) of a menu that is not there", menu)
		return false
	}
	delete(s.popups, menu)
	if m == s.open {
		s.t.Errorf("DestroyMenu(%#x) of the menu that is shown", menu)
		m.rows = nil
	}
	return true
}

func (s *fakeSys) AppendMenuW(menu HMENU, _ uint32, id uintptr, _ []uint16) bool {
	s.popups[menu].rows = append(s.popups[menu].rows, id)
	return true
}

func (s *fakeSys) RemoveMenu(menu HMENU, position, flags uint32) bool {
	m := s.popups[menu]
	if m == nil {
		return false
	}
	n := len(m.rows)
	m.rows = slices.DeleteFunc(m.rows, func(id uintptr) bool { return uint32(id) == position })
	return len(m.rows) < n
}

func (s *fakeSys) GetMenuItemCount(menu HMENU) int32 { return int32(len(s.popups[menu].rows)) }
func (s *fakeSys) IsMenu(menu HMENU) bool            { return s.popups[menu] != nil }

func (s *fakeSys) SetMenuInfo(menu HMENU, info *menus.MENUINFO) bool {
	s.popups[menu].tag = info.DwMenuData
	return true
}

func (s *fakeSys) GetMenuInfo(menu HMENU, info *menus.MENUINFO) bool {
	m := s.popups[menu]
	if m != nil {
		info.DwMenuData = m.tag
	}
	return m != nil
}

func (s *fakeSys) SetForegroundWindow(hwnd HWND) bool {
	if s.windows[hwnd] == nil {
		s.t.Error("SetForegroundWindow of a window that is not there")
	}
	s.foreground = hwnd
	if fn := s.onForeground; fn != nil {
		s.onForeground = nil
		fn()
	}
	return true
}

func (s *fakeSys) TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32 {
	m := s.popups[menu]
	s.call("TrackPopupMenu(%#x, %d, %d)", flags, x, y)
	if m == nil || s.windows[hwnd] == nil {
		s.t.Errorf("TrackPopupMenu with a menu that is there: %v, and a window that is there: %v", m != nil, s.windows[hwnd] != nil)
	}
	if m == nil || s.windows[hwnd] == nil || s.open != nil {
		return 0
	}
	if s.foreground != hwnd {
		s.t.Error("TrackPopupMenu while the window is not in the foreground")
	}
	s.open, m.selected, m.ended = m, -1, false
	s.cornerX, s.cornerY = x, y
	for i := 0; !m.ended; i++ {
		if s.keysAt == 0 || i > 10000 {
			break // nobody is there to press a key
		}
		s.now += 5
		s.turn()
	}
	s.open = nil
	return 1
}

func (s *fakeSys) startKeys() { s.keysAt = s.now + 80 }

func (s *fakeSys) press() {
	m := s.open
	if m == nil {
		return
	}
	switch s.r.pressNext(func() string {
		return fmt.Sprintf("menu with its lower left corner at %d,%d, foreground %s", s.cornerX, s.cornerY, s.windows[s.foreground].class)
	}) {
	case "end":
		s.keysAt = 0
		m.ended = true
	case "esc":
		m.ended = true
	case "down":
		m.selected++
	case "enter":
		if m.selected >= 0 && m.selected < len(m.rows) {
			m.ended = true
			s.PostMessageW(s.foreground, 0x0111, m.rows[m.selected]&0xffff, 0) // WM_COMMAND
		}
	}
}

// The shell.

func (s *fakeSys) setShell([4]int16, []string) {}
func (s *fakeSys) createShell()                { s.shell = true }
func (s *fakeSys) destroyShell()               { s.shell = false }

func (s *fakeSys) Shell_NotifyIconW(message uint32, data *NOTIFYICONDATAW) (bool, trayicon.OsError) {
	if data.CbSize != notifyIconDataSize {
		s.t.Errorf("NOTIFYICONDATAW with size %d", data.CbSize)
	}
	if s.onShell != nil {
		s.onShell(message, data)
	}
	if !s.shell {
		return false, shellError
	}
	class := ""
	if w := s.windows[data.HWnd]; w != nil {
		class = w.class
	}
	guid := binary.LittleEndian.AppendUint32(nil, data.GuidItem.Data1)
	guid = binary.LittleEndian.AppendUint16(guid, data.GuidItem.Data2)
	guid = binary.LittleEndian.AppendUint16(guid, data.GuidItem.Data3)
	guid = append(guid, data.GuidItem.Data4[:]...)
	if data.UFlags&NIF_ICON != 0 && data.HIcon != 0 && s.icons[data.HIcon].destroyed {
		s.t.Errorf("the shell gets icon %#x, which is destroyed", data.HIcon)
	}
	// The shell keeps 127 units of the tooltip.
	if s.r.shellMessage(message, class, data.UID, data.UFlags, data.UCallbackMessage, data.HIcon, untilZero(data.SzTip[:127]), data.DwState, data.DwStateMask, guid) {
		return true, trayicon.OsError{}
	}
	return false, shellError
}

func (s *fakeSys) Shell_NotifyIconGetRect(identifier *NOTIFYICONIDENTIFIER, rect *RECT) HRESULT {
	s.asked = *identifier
	if fn := s.onRect; fn != nil {
		s.onRect = nil
		fn()
	}
	if !s.shell || s.r.refusesRect() { // Windows asks for the size first, and then not for the place
		return -1
	}
	s.r.printf("  shell rect")
	r := s.r.shellRect
	*rect = RECT{Left: int32(r[0]), Top: int32(r[1]), Right: int32(r[2]), Bottom: int32(r[3])}
	return S_OK
}

// shellError is what GetLastError says without a taskbar, and when it refuses.
var shellError = fakeError(-2147467259, "Unspecified error")

// checkNothingLeft fails if there is still something of a tray icon. The test has closed everything.
func (s *fakeSys) checkNothingLeft() {
	s.t.Helper()
	for hwnd, w := range s.windows {
		if w.other == nil {
			s.t.Errorf("window %#x is still there", hwnd)
		}
	}
	for handle, icon := range s.icons {
		if !icon.destroyed {
			s.t.Errorf("icon %#x is still there", handle)
		}
	}
	for handle := range s.popups {
		s.t.Errorf("menu %#x is still there", handle)
	}
	if n := len(given.values); n != 0 {
		s.t.Errorf("%d numbers are still given", n)
	}
	if n, m := len(creations.numbers), len(waiting.icons); n != 0 || m != 0 {
		s.t.Errorf("%d threads still make windows, and icons wait on %d", n, m)
	}
}

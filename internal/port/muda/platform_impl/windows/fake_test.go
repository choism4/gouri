// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/muda"
)

// fakeSys is a small Windows. It writes every call down, has real menus, windows, subclasses and
// messages, destroys what Windows destroys, and gives the number of a destroyed object to the next new
// one of its kind. A call with a number that is nobody's, or of a kind that the function does not take,
// fails the test: it would hit whatever gets the number next.
type fakeSys struct {
	t   testing.TB
	log []string

	objects map[uintptr]*fakeObject
	free    map[string][]uintptr // numbers to give out again, by kind
	last    uintptr
	counts  map[string]int // for names

	// menus are all that Windows keeps, dead ones included: a menu that a row or a window still has
	// loses its number at once, but its rows and their menus stay until it is let go.
	menus []*fakeObject

	windows []*fakeWindow // front to back
	frames  []fakeFrame
	posted  []func()
	threads []func()
	inputs  []string

	// during runs inside every call that sends or dispatches messages, before its effect is over.
	during func(call string)
	// track chooses in an open context menu. 0 is a cancel.
	track func(menu HMENU) int32

	dpi          uint32
	noWindowDPI  bool
	noMonitorDPI bool
	dpiAware     bool
	dark         bool
	highContrast bool
	notAllowed   bool // to be dark
	taskDialog   bool
	refuseIcon   bool
	refuseMenus  int
	refuseTags   int
	skipTags     int // before refuseTags counts
	refuseInfo   bool
	refuseInfoOf HMENU
	// refuseInfoAt refuses the call with that number, from 1, and only that one.
	refuseInfoAt int
	// refuseSubclass is for the subclass with the menu, not for the one that watches.
	refuseSubclass bool
	stockIcons     map[int32]bool
	cursor         POINT
	images         map[HBITMAP]bool

	menusMade []*PlatformMenu
	itemsMade []*PlatformMenuItem
}

type fakeObject struct {
	kind, name string
	number     uintptr
	dead       bool
	rows       []*fakeRow // of a menu
	tag        uintptr
	accels     []ACCEL
	window     *fakeWindow
	selected   *fakeObject // in a DC
}

type fakeRow struct {
	id     uint32
	sub    *fakeObject
	kind   uint32
	state  uint32
	text   string
	bitmap HBITMAP
}

type fakeWindow struct {
	*fakeObject
	foreign    bool // of another thread
	stranger   bool // the package does not know it, so any call with it is a mistake
	menu       *fakeObject
	subclasses []*fakeSubclass
	received   []string
	messages   func(msg uint32, wparam, lparam uintptr) uintptr
}

type fakeSubclass struct {
	proc    *SubclassProc
	id      uintptr
	data    uintptr
	removed bool
}

type fakeFrame struct {
	window *fakeWindow
	chain  []*fakeSubclass
}

func newFakeSys(t testing.TB) *fakeSys {
	s := &fakeSys{t: t, objects: map[uintptr]*fakeObject{}, free: map[string][]uintptr{}, last: 0x10000, counts: map[string]int{}, dpi: 96, stockIcons: map[int32]bool{}, taskDialog: true}
	events() // of the test before
	t.Cleanup(func() {
		s.during = nil
		// The test has closed all menus and items it made. Nothing may be left, although the windows
		// are still there.
		for _, m := range s.menusMade {
			if !m.closed {
				t.Error("a menu still has an owner")
			}
		}
		for _, i := range s.itemsMade {
			if !i.closed {
				t.Errorf("item %q still has an owner", i.click.ID)
			}
			if len(i.parents) != 0 || len(i.acceleratorTables) != 0 {
				t.Errorf("item %q still has %d parents and %d accelerator tables", i.click.ID, len(i.parents), len(i.acceleratorTables))
			}
		}
		for _, w := range s.windows {
			for _, sub := range w.subclasses {
				if sub.proc != &watchSubclassProc {
					t.Errorf("%s still has subclass %d", w.name, sub.id)
				}
			}
		}
		checkNothingLeft(t, s)
		for _, w := range slices.Clone(s.windows) {
			s.destroyWindow(w.number)
		}
		checkNothingLeft(t, s)
		for _, object := range s.objects {
			if object.kind != "brush" { // kept for the process
				t.Errorf("%s was not destroyed", object.name)
			}
		}
		s.forgetBrushes()
	})
	return s
}

// forgetBrushes is for the test process, which has many of these systems.
func (s *fakeSys) forgetBrushes() {
	brushes.Lock()
	defer brushes.Unlock()
	maps.DeleteFunc(brushes.made, func(key brushKey, _ HBRUSH) bool { return key.sys == Sys(s) })
}

func (s *fakeSys) backend() *testBackend {
	return &testBackend{NewBackend(s, func(fn func()) { fn() }), s}
}

// testBackend writes down what it makes, for the end of the test.
type testBackend struct {
	*Backend
	fake *fakeSys
}

func (b *testBackend) NewMenu() (muda.PlatformMenu, error) {
	m, err := b.Backend.NewMenu()
	if err != nil {
		return nil, err
	}
	b.fake.menusMade = append(b.fake.menusMade, m.(*PlatformMenu))
	return m, nil
}

func (b *testBackend) NewMenuItem(action muda.MenuItemAction) muda.PlatformMenuItem {
	return b.item(b.Backend.NewMenuItem(action))
}

func (b *testBackend) NewSubmenu(action muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	i, err := b.Backend.NewSubmenu(action)
	if err != nil {
		return nil, err
	}
	return b.item(i), nil
}

func (b *testBackend) item(i muda.PlatformMenuItem) muda.PlatformMenuItem {
	b.fake.itemsMade = append(b.fake.itemsMade, i.(*PlatformMenuItem))
	return i
}

func (s *fakeSys) make(kind string) *fakeObject {
	s.counts[kind]++
	o := &fakeObject{kind: kind, name: fmt.Sprintf("%s%d", kind, s.counts[kind])}
	pool := kind
	if kind == "popup" {
		pool = "menu"
	}
	if free := s.free[pool]; len(free) > 0 {
		o.number, s.free[pool] = free[len(free)-1], free[:len(free)-1]
	} else {
		s.last += 0x10
		o.number = s.last
	}
	s.objects[o.number] = o
	if pool == "menu" {
		s.menus = append(s.menus, o)
	}
	return o
}

func (s *fakeSys) kill(o *fakeObject) {
	o.dead = true
	delete(s.objects, o.number)
	s.free[o.kind] = append(s.free[o.kind], o.number)
}

// get returns a living object and fails the test for any other number.
func (s *fakeSys) get(call string, number uintptr, kinds ...string) *fakeObject {
	s.t.Helper()
	o := s.objects[number]
	if o == nil || !slices.Contains(kinds, o.kind) {
		s.t.Errorf("%s with %#x, which is no %s", call, number, strings.Join(kinds, " or "))
		return &fakeObject{kind: kinds[0], name: "nothing", dead: true}
	}
	return o
}

func (s *fakeSys) menu(call string, menu HMENU) *fakeObject {
	s.t.Helper()
	return s.get(call, menu, "menu", "popup")
}

func (s *fakeSys) window(call string, hwnd HWND) *fakeWindow {
	s.t.Helper()
	if o := s.get(call, hwnd, "window"); o.window != nil {
		if o.window.stranger && call != "DestroyWindow" {
			s.t.Errorf("%s with the window of someone else", call)
		}
		return o.window
	}
	return &fakeWindow{fakeObject: &fakeObject{name: "nothing", dead: true}}
}

func (s *fakeSys) name(number uintptr) string {
	if number == 0 {
		return "0"
	}
	if o := s.objects[number]; o != nil {
		return o.name
	}
	return fmt.Sprintf("%#x", number)
}

func (s *fakeSys) write(format string, args ...any) string {
	call := fmt.Sprintf(format, args...)
	s.log = append(s.log, call)
	return call
}

// nested is the part of a call in which the window procedures run.
func (s *fakeSys) nested(call string) {
	if s.during != nil {
		s.during(call)
	}
}

// take returns the calls since the last take. Calls that only read are left out.
func (s *fakeSys) take() []string {
	log := s.log
	s.log = nil
	return log
}

func (s *fakeSys) expect(want ...string) {
	s.t.Helper()
	if got := s.take(); !slices.Equal(got, want) {
		s.t.Errorf("calls:\n got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// Windows.

func (s *fakeSys) newWindow() *fakeWindow {
	w := &fakeWindow{fakeObject: s.make("window")}
	w.fakeObject.window = w
	s.windows = append(s.windows, w)
	return w
}

// destroyWindow is DestroyWindow, which only the application calls. WM_NCDESTROY comes before the menu
// is destroyed, and nothing comes after.
func (s *fakeSys) destroyWindow(hwnd HWND) {
	w := s.window("DestroyWindow", hwnd)
	if w.dead {
		return
	}
	s.windows = slices.DeleteFunc(s.windows, func(other *fakeWindow) bool { return other == w })
	s.send(w, WM_NCDESTROY, 0, 0)
	w.subclasses = nil
	if menu := w.menu; menu != nil {
		w.menu = nil
		s.destroyMenu(menu)
	}
	s.kill(w.fakeObject)
}

func (s *fakeSys) send(w *fakeWindow, msg uint32, wparam, lparam uintptr) uintptr {
	s.frames = append(s.frames, fakeFrame{window: w, chain: slices.Clone(w.subclasses)})
	defer func() { s.frames = s.frames[:len(s.frames)-1] }()
	return s.next(msg, wparam, lparam)
}

// next calls the subclass that was set last, and then those before it.
func (s *fakeSys) next(msg uint32, wparam, lparam uintptr) uintptr {
	frame := &s.frames[len(s.frames)-1]
	for len(frame.chain) > 0 {
		sub := frame.chain[len(frame.chain)-1]
		frame.chain = frame.chain[:len(frame.chain)-1]
		if !sub.removed {
			return sub.proc.Fn(s, frame.window.number, msg, wparam, lparam, sub.id, sub.data)
		}
	}
	w := frame.window
	if msg != WM_NCDESTROY {
		w.received = append(w.received, fmt.Sprintf("%#x %d", msg, wparam))
	}
	if w.messages != nil {
		return w.messages(msg, wparam, lparam)
	}
	if msg == WM_CLOSE {
		s.destroyWindow(w.number)
	}
	return 0
}

func (w *fakeWindow) take() []string {
	received := w.received
	w.received = nil
	return received
}

func (w *fakeWindow) subclass(proc *SubclassProc, id uintptr) *fakeSubclass {
	for _, sub := range w.subclasses {
		if sub.proc == proc && sub.id == id {
			return sub
		}
	}
	return nil
}

func (s *fakeSys) SetWindowSubclass(hwnd HWND, proc *SubclassProc, id, data uintptr) bool {
	w := s.window("SetWindowSubclass", hwnd)
	if w.foreign || w.dead || s.refuseSubclass && proc == &menuSubclassProc {
		return false
	}
	if proc == &menuSubclassProc {
		s.write("SetWindowSubclass(%s, %d)", w.name, id)
	}
	if sub := w.subclass(proc, id); sub != nil {
		sub.data = data
	} else {
		w.subclasses = append(w.subclasses, &fakeSubclass{proc: proc, id: id, data: data})
	}
	return true
}

func (s *fakeSys) RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, id uintptr) bool {
	w := s.window("RemoveWindowSubclass", hwnd)
	if proc == &menuSubclassProc {
		s.write("RemoveWindowSubclass(%s, %d)", w.name, id)
	}
	sub := w.subclass(proc, id)
	if sub == nil {
		return false
	}
	sub.removed = true
	w.subclasses = slices.DeleteFunc(w.subclasses, func(other *fakeSubclass) bool { return other == sub })
	return true
}

func (s *fakeSys) DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if len(s.frames) == 0 || s.frames[len(s.frames)-1].window.number != hwnd {
		s.t.Errorf("DefSubclassProc outside of a message of %s", s.name(hwnd))
		return 0
	}
	return s.next(msg, wparam, lparam)
}

func (s *fakeSys) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	w := s.window("SendMessageW", hwnd)
	s.write("SendMessage(%s, %#x, %d, %d)", w.name, msg, wparam, lparam)
	if w.dead {
		return 0
	}
	return s.send(w, msg, wparam, lparam)
}

func (s *fakeSys) PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	w := s.window("PostMessageW", hwnd)
	s.write("PostMessage(%s, %#x, %d, %d)", w.name, msg, wparam, lparam)
	s.posted = append(s.posted, func() {
		if !w.dead {
			s.send(w, msg, wparam, lparam)
		}
	})
	return true
}

// pump is a turn of the message loop.
func (s *fakeSys) pump() {
	for len(s.posted) > 0 {
		next := s.posted[0]
		s.posted = s.posted[1:]
		next()
	}
}

func (s *fakeSys) PostQuitMessage(code int32) { s.write("PostQuitMessage(%d)", code) }

func (s *fakeSys) GetActiveWindow() HWND {
	if len(s.windows) == 0 {
		return 0
	}
	return s.windows[0].number
}

func (s *fakeSys) SetForegroundWindow(hwnd HWND) bool {
	s.nested(s.write("SetForegroundWindow(%s)", s.window("SetForegroundWindow", hwnd).name))
	return true
}

func (s *fakeSys) ShowWindow(hwnd HWND, cmd int32) bool {
	s.nested(s.write("ShowWindow(%s, %d)", s.window("ShowWindow", hwnd).name, cmd))
	return true
}

func (s *fakeSys) SendInput(inputs []KEYBDINPUT) uint32 {
	var keys []string
	for _, in := range inputs {
		sign := "+"
		if in.Flags&KEYEVENTF_KEYUP != 0 {
			sign = "-"
		}
		keys = append(keys, fmt.Sprintf("%s%x", sign, in.Vk))
	}
	s.write("SendInput(%s)", strings.Join(keys, " "))
	return uint32(len(inputs))
}

func (s *fakeSys) ClientToScreen(hwnd HWND, pt *POINT) bool {
	s.window("ClientToScreen", hwnd)
	pt.X, pt.Y = pt.X+100, pt.Y+200
	return true
}

func (s *fakeSys) GetCursorPos(pt *POINT) bool { *pt = s.cursor; return true }

// Menus.

func (s *fakeSys) createMenu(kind string) HMENU {
	if s.refuseMenus > 0 {
		s.refuseMenus--
		return 0
	}
	o := s.make(kind)
	s.write("Create(%s)", o.name)
	return o.number
}

func (s *fakeSys) CreateMenu() HMENU      { return s.createMenu("menu") }
func (s *fakeSys) CreatePopupMenu() HMENU { return s.createMenu("popup") }

func (s *fakeSys) DestroyMenu(menu HMENU) bool {
	m := s.menu("DestroyMenu", menu)
	s.write("DestroyMenu(%s)", m.name)
	if m.dead {
		return false
	}
	s.destroyMenu(m)
	return true
}

// destroyMenu destroys the menus in m too, unless a row or a window still has m.
func (s *fakeSys) destroyMenu(m *fakeObject) {
	m.dead = true
	delete(s.objects, m.number)
	s.letGo(m)
}

// letGo is what happens when a row or a window does not have m any more.
func (s *fakeSys) letGo(m *fakeObject) {
	if m == nil || !m.dead || !slices.Contains(s.menus, m) {
		return
	}
	for _, w := range s.windows {
		if w.menu == m {
			return
		}
	}
	for _, other := range s.menus {
		if slices.ContainsFunc(other.rows, func(row *fakeRow) bool { return row.sub == m }) {
			return
		}
	}
	s.menus = slices.DeleteFunc(s.menus, func(other *fakeObject) bool { return other == m })
	s.free["menu"] = append(s.free["menu"], m.number)
	rows := m.rows
	m.rows = nil
	for _, row := range rows {
		if row.sub != nil {
			s.destroyMenu(row.sub)
		}
	}
}

func (s *fakeSys) newRow(flags uint32, id uintptr, text []uint16) *fakeRow {
	row := &fakeRow{id: uint32(id), kind: flags & MF_SEPARATOR, state: flags & (MF_GRAYED | MF_DISABLED | MF_CHECKED), text: decodeWide(text)}
	if flags&MF_POPUP != 0 {
		// A dead number makes an ordinary row.
		if sub := s.objects[id]; sub != nil && (sub.kind == "menu" || sub.kind == "popup") {
			row.sub = sub
		}
	}
	return row
}

func (s *fakeSys) AppendMenuW(menu HMENU, flags uint32, id uintptr, text []uint16) bool {
	m := s.menu("AppendMenuW", menu)
	s.write("AppendMenu(%s, %#x, %s, %q)", m.name, flags, s.rowID(id), decodeWide(text))
	m.rows = append(m.rows, s.newRow(flags, id, text))
	return true
}

// rowID hides the command ids, which depend on the tests before.
func (s *fakeSys) rowID(id uintptr) string {
	if o := s.objects[id]; o != nil {
		return o.name
	}
	return "item"
}

func (s *fakeSys) InsertMenuW(menu HMENU, position, flags uint32, id uintptr, text []uint16) bool {
	m := s.menu("InsertMenuW", menu)
	s.write("InsertMenu(%s, %d, %#x, %s, %q)", m.name, position, flags, s.rowID(id), decodeWide(text))
	if flags&MF_BYPOSITION == 0 {
		s.t.Errorf("InsertMenu not by position")
	}
	m.rows = slices.Insert(m.rows, min(int(position), len(m.rows)), s.newRow(flags, id, text))
	return true
}

// find looks for a row as Windows does: in the submenu of a row before the rows after it.
func (s *fakeSys) find(m *fakeObject, item uint32, byPosition bool) (*fakeObject, int) {
	if byPosition {
		if int(item) < len(m.rows) {
			return m, int(item)
		}
		return nil, 0
	}
	for i, row := range m.rows {
		if row.id == item {
			return m, i
		}
		if row.sub != nil { // dead or not
			if in, j := s.find(row.sub, item, false); in != nil {
				return in, j
			}
		}
	}
	return nil, 0
}

func (s *fakeSys) RemoveMenu(menu HMENU, position, flags uint32) bool {
	m := s.menu("RemoveMenu", menu)
	how := s.rowID(uintptr(position))
	if flags == MF_BYPOSITION {
		how = fmt.Sprint(position)
	}
	s.write("RemoveMenu(%s, %s)", m.name, how)
	in, i := s.find(m, position, flags == MF_BYPOSITION)
	if in == nil {
		return false
	}
	sub := in.rows[i].sub
	in.rows = slices.Delete(in.rows, i, i+1)
	s.letGo(sub)
	return true
}

func (s *fakeSys) GetMenuItemCount(menu HMENU) int32 {
	return int32(len(s.menu("GetMenuItemCount", menu).rows))
}

// GetMenuInfo is the one call that takes any number, as it is how the package asks.
func (s *fakeSys) GetMenuInfo(menu HMENU, info *MENUINFO) bool {
	if info.CbSize != uint32(unsafe.Sizeof(*info)) || info.FMask != MIM_MENUDATA {
		s.t.Errorf("GetMenuInfo with %+v", info)
	}
	s.refuseInfoAt--
	if !s.IsMenu(menu) || s.refuseInfo || s.refuseInfoOf == menu || s.refuseInfoAt == 0 {
		return false
	}
	info.DwMenuData = s.objects[menu].tag
	return true
}

// IsMenu takes any number too.
func (s *fakeSys) IsMenu(menu HMENU) bool {
	m := s.objects[menu]
	return m != nil && (m.kind == "menu" || m.kind == "popup")
}

func (s *fakeSys) SetMenuInfo(menu HMENU, info *MENUINFO) bool {
	if info.CbSize != uint32(unsafe.Sizeof(*info)) || info.FMask != MIM_MENUDATA {
		s.t.Errorf("SetMenuInfo with %+v", info)
	}
	m := s.menu("SetMenuInfo", menu)
	if s.skipTags > 0 {
		s.skipTags--
	} else if s.refuseTags > 0 {
		s.refuseTags--
		return false
	}
	m.tag = info.DwMenuData
	return true
}

func (s *fakeSys) GetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool {
	in, i := s.find(s.menu("GetMenuItemInfoW", menu), item, byPosition)
	if in == nil {
		return false
	}
	row := in.rows[i]
	if info.CbSize != uint32(unsafe.Sizeof(*info)) {
		s.t.Errorf("MENUITEMINFO with size %d", info.CbSize)
	}
	if info.FMask&MIIM_STATE != 0 {
		info.FState = row.state
	}
	if info.FMask&MIIM_STRING != 0 {
		text := encodeWide(row.text)
		if info.DwTypeData != nil {
			n := copy(unsafe.Slice(info.DwTypeData, info.Cch), text)
			info.Cch = uint32(n) - 1
		} else {
			info.Cch = uint32(len(text)) - 1
		}
	}
	return true
}

func (s *fakeSys) SetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool {
	m := s.menu("SetMenuItemInfoW", menu)
	in, i := s.find(m, item, byPosition)
	switch info.FMask {
	case MIIM_STRING:
		n := 0
		for *(*uint16)(unsafe.Add(unsafe.Pointer(info.DwTypeData), 2*n)) != 0 {
			n++
		}
		text := decodeWide(unsafe.Slice(info.DwTypeData, n))
		s.write("SetMenuItemInfo(%s, %s, %q)", m.name, s.rowID(uintptr(item)), text)
		if in != nil {
			in.rows[i].text = text
		}
	case MIIM_BITMAP:
		if info.HbmpItem != 0 {
			s.get("SetMenuItemInfoW", info.HbmpItem, "bitmap")
		}
		s.write("SetMenuItemInfo(%s, %s, %s)", m.name, s.rowID(uintptr(item)), s.name(info.HbmpItem))
		if in != nil {
			in.rows[i].bitmap = info.HbmpItem
		}
	default:
		s.t.Errorf("SetMenuItemInfo with mask %#x", info.FMask)
	}
	return in != nil
}

func (s *fakeSys) EnableMenuItem(menu HMENU, id, enable uint32) int32 {
	m := s.menu("EnableMenuItem", menu)
	s.write("EnableMenuItem(%s, %s, %d)", m.name, s.rowID(uintptr(id)), enable)
	in, i := s.find(m, id, false)
	if in == nil {
		return -1
	}
	in.rows[i].state = in.rows[i].state&^(MF_GRAYED|MF_DISABLED) | enable
	return 0
}

func (s *fakeSys) CheckMenuItem(menu HMENU, id, check uint32) uint32 {
	m := s.menu("CheckMenuItem", menu)
	s.write("CheckMenuItem(%s, %s, %d)", m.name, s.rowID(uintptr(id)), check)
	in, i := s.find(m, id, false)
	if in == nil {
		return ^uint32(0)
	}
	in.rows[i].state = in.rows[i].state&^MF_CHECKED | check
	return 0
}

func (s *fakeSys) SetMenu(hwnd HWND, menu HMENU) bool {
	w := s.window("SetMenu", hwnd)
	var m *fakeObject
	if menu != 0 {
		m = s.menu("SetMenu", menu)
	}
	call := s.write("SetMenu(%s, %s)", w.name, s.name(menu))
	old := w.menu
	w.menu = m
	s.letGo(old)
	s.nested(call)
	return true
}

func (s *fakeSys) GetMenu(hwnd HWND) HMENU {
	if w := s.window("GetMenu", hwnd); w.menu != nil && !w.menu.dead {
		return w.menu.number
	}
	return 0
}

func (s *fakeSys) DrawMenuBar(hwnd HWND) bool {
	s.nested(s.write("DrawMenuBar(%s)", s.window("DrawMenuBar", hwnd).name))
	return true
}

func (s *fakeSys) TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32 {
	m := s.menu("TrackPopupMenu", menu)
	w := s.window("TrackPopupMenu", hwnd)
	call := s.write("TrackPopupMenu(%s, %#x, %d, %d, %s)", m.name, flags, x, y, w.name)
	var chosen int32
	if s.track != nil {
		chosen = s.track(menu)
	}
	s.nested(call)
	return chosen
}

// shape writes a menu down, one row after the other.
func (s *fakeSys) shape(menu HMENU) string {
	return s.objects[menu].shape()
}

func (o *fakeObject) shape() string {
	if o == nil || o.dead {
		return "dead"
	}
	var rows []string
	for _, row := range o.rows {
		text := row.text
		if row.kind == MF_SEPARATOR {
			text = "---"
		}
		for flag, mark := range map[uint32]string{MF_CHECKED: "+"} {
			if row.state&flag != 0 {
				text += mark
			}
		}
		if row.state&(MF_GRAYED|MF_DISABLED) != 0 {
			text += "!"
		}
		if row.bitmap != 0 {
			text += "*"
		}
		if row.sub != nil {
			if row.sub.dead {
				text += "(dead)"
			} else {
				text += row.sub.shape()
			}
		}
		rows = append(rows, text)
	}
	return "[" + strings.Join(rows, " ") + "]"
}

// Accelerators.

func (s *fakeSys) CreateAcceleratorTableW(accels []ACCEL) HACCEL {
	o := s.make("table")
	o.accels = slices.Clone(accels)
	var keys []string
	for _, a := range accels {
		keys = append(keys, fmt.Sprintf("%x+%x", a.FVirt, a.Key))
	}
	s.write("CreateAcceleratorTable(%s)", strings.Join(keys, ", "))
	return o.number
}

func (s *fakeSys) DestroyAcceleratorTable(table HACCEL) bool {
	o := s.get("DestroyAcceleratorTable", table, "table")
	s.write("DestroyAcceleratorTable(%s)", o.name)
	if !o.dead {
		s.kill(o)
	}
	return true
}

// VkKeyScanW is that of the American layout, with one key as on layouts with AltGr.
func (s *fakeSys) VkKeyScanW(ch uint16) int16 {
	const (
		shift = 0x100
		altGr = 0x600
		plain = "`-=[]\\;',./"
		upper = "~_+{}|:\"<>?"
	)
	keys := []int16{VK_OEM_3, VK_OEM_MINUS, VK_OEM_PLUS, VK_OEM_4, VK_OEM_6, VK_OEM_5, VK_OEM_1, VK_OEM_7, VK_OEM_COMMA, VK_OEM_PERIOD, VK_OEM_2}
	switch {
	case ch >= 'a' && ch <= 'z':
		return int16(ch - 'a' + VK_A)
	case ch >= 'A' && ch <= 'Z':
		return int16(ch) | shift
	case ch >= '0' && ch <= '9', ch == ' ':
		return int16(ch)
	case ch == 'ł':
		return VK_E | altGr
	case ch > '~':
		return -1
	}
	if i := strings.IndexByte(")!@#$%^&*(", byte(ch)); i >= 0 {
		return int16(VK_0+i) | shift
	}
	if i := strings.IndexByte(plain, byte(ch)); i >= 0 {
		return keys[i]
	}
	if i := strings.IndexByte(upper, byte(ch)); i >= 0 {
		return keys[i] | shift
	}
	return -1
}

// Screens and drawing.

func (s *fakeSys) GetDpiForWindow(hwnd HWND) (uint32, bool) {
	if s.noWindowDPI {
		return 0, false
	}
	s.window("GetDpiForWindow", hwnd)
	return s.dpi, true
}

func (s *fakeSys) HasGetDpiForMonitor() bool { return !s.noMonitorDPI }

func (s *fakeSys) GetDpiForMonitor(monitor HMONITOR, kind int32) (uint32, HRESULT) {
	if monitor != 7 || kind != MDT_EFFECTIVE_DPI {
		s.t.Errorf("GetDpiForMonitor(%d, %d)", monitor, kind)
	}
	return s.dpi, S_OK
}

func (s *fakeSys) MonitorFromWindow(HWND, uint32) HMONITOR { return 7 }
func (s *fakeSys) IsProcessDPIAware() bool                 { return s.dpiAware }

func (s *fakeSys) GetDeviceCaps(hdc HDC, _ int32) int32 {
	s.get("GetDeviceCaps", hdc, "dc")
	return int32(s.dpi)
}

func (s *fakeSys) GetDC(HWND) HDC            { return s.make("dc").number }
func (s *fakeSys) GetWindowDC(hwnd HWND) HDC { s.window("GetWindowDC", hwnd); return s.GetDC(hwnd) }

func (s *fakeSys) ReleaseDC(_ HWND, hdc HDC) int32 {
	s.kill(s.get("ReleaseDC", hdc, "dc"))
	return 1
}

func (s *fakeSys) CreateCompatibleDC(HDC) HDC {
	o := s.make("memorydc")
	o.selected = &fakeObject{kind: "stock"}
	return o.number
}

func (s *fakeSys) DeleteDC(hdc HDC) bool {
	o := s.get("DeleteDC", hdc, "memorydc")
	if o.selected != nil && o.selected.kind != "stock" {
		s.t.Errorf("DeleteDC with %s in it", o.selected.name)
	}
	s.kill(o)
	return true
}

func (s *fakeSys) CreateDIBSection(hdc HDC, info *BITMAPINFO, _ uint32) HBITMAP {
	s.get("CreateDIBSection", hdc, "dc")
	if h := info.BmiHeader; h.BiSize != uint32(unsafe.Sizeof(h)) || h.BiWidth != 16 || h.BiHeight != 16 || h.BiBitCount != 32 {
		s.t.Errorf("CreateDIBSection with %+v", h)
	}
	o := s.make("bitmap")
	s.write("CreateDIBSection(%s)", o.name)
	return o.number
}

func (s *fakeSys) SelectObject(hdc HDC, object HGDIOBJ) HGDIOBJ {
	dc := s.get("SelectObject", hdc, "memorydc")
	old := dc.selected
	if object == 1 { // the bitmap a new DC has
		dc.selected = &fakeObject{kind: "stock"}
	} else {
		dc.selected = s.get("SelectObject", object, "bitmap")
	}
	if old == nil || old.kind == "stock" {
		return 1
	}
	return old.number
}

func (s *fakeSys) DeleteObject(object HGDIOBJ) bool {
	o := s.get("DeleteObject", object, "bitmap")
	s.write("DeleteObject(%s)", o.name)
	for _, m := range s.objects {
		for _, row := range m.rows {
			if row.bitmap == object && !o.dead {
				s.t.Errorf("%s was deleted while %s shows it", o.name, m.name)
			}
		}
	}
	if !o.dead {
		s.kill(o)
	}
	return true
}

func (s *fakeSys) DrawIconEx(hdc HDC, x, y int32, icon HICON, cx, cy int32, flags uint32) bool {
	s.get("DrawIconEx", hdc, "memorydc")
	s.write("DrawIcon(%s, %d, %d, %d, %d, %d)", s.get("DrawIconEx", icon, "icon").name, x, y, cx, cy, flags)
	return true
}

func (s *fakeSys) CreateSolidBrush(uint32) HBRUSH { return s.make("brush").number }

func (s *fakeSys) FillRect(hdc HDC, rc *RECT, brush HBRUSH) int32 {
	s.write("FillRect(%d %d %d %d, %s)", rc.Left, rc.Top, rc.Right, rc.Bottom, s.get("FillRect", brush, "brush").name)
	return 1
}

func (s *fakeSys) SetBkMode(_ HDC, mode int32) int32 { s.write("SetBkMode(%d)", mode); return 0 }
func (s *fakeSys) SetTextColor(_ HDC, color uint32) uint32 {
	s.write("SetTextColor(%06x)", color)
	return 0
}

func (s *fakeSys) DrawTextW(_ HDC, text []uint16, count int32, _ *RECT, format uint32) int32 {
	s.write("DrawText(%q, %d, %#x)", decodeWide(text), count, format)
	return 0
}

func (s *fakeSys) GetMenuBarInfo(hwnd HWND, object, item int32, info *MENUBARINFO) bool {
	s.window("GetMenuBarInfo", hwnd)
	if object != OBJID_MENU || item != 0 || info.CbSize != uint32(unsafe.Sizeof(*info)) {
		s.t.Errorf("GetMenuBarInfo(%d, %d, %d)", object, item, info.CbSize)
	}
	info.RcBar = RECT{Left: 108, Top: 131, Right: 732, Bottom: 151}
	return true
}

func (s *fakeSys) GetClientRect(_ HWND, rc *RECT) bool {
	*rc = RECT{Right: 624, Bottom: 341}
	return true
}

func (s *fakeSys) GetWindowRect(_ HWND, rc *RECT) bool {
	*rc = RECT{Left: 100, Top: 100, Right: 740, Bottom: 500}
	return true
}

func (s *fakeSys) MapWindowPoints(_, _ HWND, rc *RECT) int32 { rc.offset(108, 151); return 0 }

// Icons.

func (s *fakeSys) makeIcon() (HICON, muda.OsError) {
	if s.refuseIcon {
		return 0, muda.NewWindowsOsError(87, "The parameter is incorrect.")
	}
	return s.make("icon").number, muda.OsError{}
}

func (s *fakeSys) CreateIcon(width, height int32, planes, bits uint8, and, xor []byte) (HICON, muda.OsError) {
	s.write("CreateIcon(%d, %d, %d, %d, %x, %x)", width, height, planes, bits, and, xor)
	return s.makeIcon()
}

func (s *fakeSys) LoadImageW(instance HINSTANCE, name ImageName, kind uint32, cx, cy int32, flags uint32) (HICON, muda.OsError) {
	s.write("LoadImage(%d, %q, %d, %d, %d, %d, %#x)", instance, decodeWide(name.Path), name.Ordinal, kind, cx, cy, flags)
	return s.makeIcon()
}

func (s *fakeSys) DestroyIcon(icon HICON) bool {
	o := s.get("DestroyIcon", icon, "icon")
	s.write("DestroyIcon(%s)", o.name)
	if !o.dead {
		s.kill(o)
	}
	return true
}

func (s *fakeSys) SHGetStockIconInfo(id int32, flags uint32) (HICON, HRESULT) {
	s.write("SHGetStockIconInfo(%d, %#x)", id, flags)
	if s.refuseIcon {
		return 0, -2147024894
	}
	return s.make("icon").number, S_OK
}

func (s *fakeSys) GetInstanceHandle() HINSTANCE { return 42 }

// Theme and dialogs.

func (s *fakeSys) ShouldAppsUseDarkMode() bool { return s.dark }
func (s *fakeSys) IsDarkModeAllowedForWindow(hwnd HWND) bool {
	s.window("IsDarkModeAllowedForWindow", hwnd)
	return !s.notAllowed
}

func (s *fakeSys) SystemParametersInfoA(uiParam uint32, hc *HIGHCONTRASTA) bool {
	if uiParam != uint32(unsafe.Sizeof(*hc)) || hc.CbSize != 0 {
		s.t.Errorf("SystemParametersInfo(%d) with size %d", uiParam, hc.CbSize)
	}
	if s.highContrast {
		hc.DwFlags = 1
	}
	return true
}

func (s *fakeSys) TaskDialogIndirect(parent HWND, title, content []uint16) bool {
	if !s.taskDialog {
		s.nested("TaskDialogIndirect")
		return false
	}
	s.write("TaskDialog(%s, %q, %q)", s.window("TaskDialogIndirect", parent).name, decodeWide(title), decodeWide(content))
	return true
}

func (s *fakeSys) MessageBoxW(hwnd HWND, text, caption []uint16, flags uint32) int32 {
	s.write("MessageBox(%s, %q, %q, %#x)", s.window("MessageBoxW", hwnd).name, decodeWide(text), decodeWide(caption), flags)
	return 1
}

// SpawnThread keeps the function until runThreads, so a test decides what happens before.
func (s *fakeSys) SpawnThread(fn func()) { s.threads = append(s.threads, fn) }

func (s *fakeSys) runThreads() {
	threads := s.threads
	s.threads = nil
	for _, fn := range threads {
		fn()
	}
}

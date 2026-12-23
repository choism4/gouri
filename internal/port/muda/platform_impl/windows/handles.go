// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation. Upstream keeps handles as numbers and gives Windows the address of a menu. Windows
// destroys some of these objects itself and later gives their numbers to new ones, and it may send a
// message after the menu is gone. The three tables here tell. See the package comment.

package windows

import (
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"
)

// window is one window from now until it is destroyed. Whoever stores a HWND stores this instead.
type window struct {
	sys  Sys
	hwnd HWND
	// data is the reference data of the subclass that watches the window.
	data uintptr
	// gone is set when the window is destroyed. Any thread may read it, only the owner sets it.
	gone atomic.Bool
	// owners is how many places store it. The last one to release it stops watching.
	owners int
	// kept is one owner that is never released; see keep.
	kept bool
}

type handleKey struct {
	sys    Sys
	handle uintptr
}

// handles has what the package knows about handles of all threads. The lock is never held during a
// system call.
var handles struct {
	sync.Mutex
	windows map[handleKey]*window
	watched map[uintptr]*window // by reference data
	menus   map[handleKey]*container
	targets map[uintptr]any // *PlatformMenu or *PlatformMenuItem, by reference data
	// last is the last reference data. None is used twice.
	last uintptr
}

// watchSubclassID may be any number, as the procedure is part of the identity too.
const watchSubclassID = 1

// watchSubclassProc only waits for the end of the window.
var watchSubclassProc SubclassProc

func init() { watchSubclassProc.Fn = watchProc }

func watchProc(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, data uintptr) uintptr {
	if msg == WM_NCDESTROY {
		handles.Lock()
		w := handles.watched[data]
		handles.Unlock()
		if w != nil {
			w.destroyed()
		}
	}
	return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
}

// watch returns the window that hwnd is now, with one more owner. It is nil if hwnd is no window of
// this thread, because Windows does not let another thread watch it.
func watch(sys Sys, hwnd HWND) *window {
	key := handleKey{sys, hwnd}
	handles.Lock()
	if w := handles.windows[key]; w != nil {
		w.owners++
		handles.Unlock()
		return w
	}
	handles.last++
	w := &window{sys: sys, hwnd: hwnd, data: handles.last, owners: 1}
	if handles.windows == nil {
		handles.windows, handles.watched = map[handleKey]*window{}, map[uintptr]*window{}
	}
	handles.windows[key], handles.watched[w.data] = w, w
	handles.Unlock()

	if !sys.SetWindowSubclass(hwnd, &watchSubclassProc, watchSubclassID, w.data) {
		w.forget()
		return nil
	}
	return w
}

func (w *window) forget() {
	handles.Lock()
	defer handles.Unlock()
	if key := (handleKey{w.sys, w.hwnd}); handles.windows[key] == w {
		delete(handles.windows, key)
	}
	delete(handles.watched, w.data)
}

// alive is only right for an owner: a window without owners is not watched.
func (w *window) alive() bool { return !w.gone.Load() }

func (w *window) retain() *window {
	handles.Lock()
	defer handles.Unlock()
	w.owners++
	return w
}

// keep adds an owner that is never released, once for all callers.
func (w *window) keep() {
	handles.Lock()
	defer handles.Unlock()
	if !w.kept {
		w.kept = true
		w.owners++
	}
}

// destroyed runs in WM_NCDESTROY, the last message a window gets.
func (w *window) destroyed() {
	if w.gone.Swap(true) {
		return
	}
	w.forget()
}

// release gives up one owner.
func (w *window) release() {
	handles.Lock()
	w.owners--
	last := w.owners == 0
	handles.Unlock()
	if last && w.alive() {
		w.forget()
		w.sys.RemoveWindowSubclass(w.hwnd, &watchSubclassProc, watchSubclassID)
	}
}

// container is a menu that this package has made, from then until it is destroyed. Whoever stores a
// HMENU stores this instead.
type container struct {
	sys    Sys
	handle HMENU
	// tag is in the menu too. A menu of someone else that gets the number later does not have it.
	tag  uintptr
	gone bool
}

// newContainer makes a menu with create. The row of a submenu is found by the number of its menu, also
// after that is destroyed. So a new menu with such a number is given back, after another one is made.
func newContainer(sys Sys, create func() HMENU) *container {
	var refused []HMENU
	handle := create()
	for handle != 0 && inUse(sys, handle) {
		refused = append(refused, handle)
		handle = create()
	}
	for _, r := range refused {
		sys.DestroyMenu(r)
	}

	c := &container{sys: sys, handle: handle, gone: handle == 0}
	if !c.gone {
		handles.Lock()
		if handles.menus == nil {
			handles.menus = map[handleKey]*container{}
		}
		handles.menus[handleKey{sys, handle}] = c
		handles.last++
		c.tag = handles.last
		handles.Unlock()
		sys.SetMenuInfo(handle, &MENUINFO{CbSize: menuInfoSize, FMask: MIM_MENUDATA, DwMenuData: c.tag})
	}
	return c
}

const menuInfoSize = uint32(unsafe.Sizeof(MENUINFO{}))

func inUse(sys Sys, handle HMENU) bool {
	handles.Lock()
	defer handles.Unlock()
	return handles.menus[handleKey{sys, handle}] != nil
}

// alive asks Windows, which destroys menus together with a window or with a menu they are in, but not
// what is in a menu that another menu or window still has.
func (c *container) alive() bool {
	if !c.gone {
		info := MENUINFO{CbSize: menuInfoSize, FMask: MIM_MENUDATA}
		c.gone = !c.sys.GetMenuInfo(c.handle, &info) || info.DwMenuData != c.tag
	}
	return !c.gone
}

// forget gives up the number, when neither Windows nor a row has it any more.
func (c *container) forget() {
	handles.Lock()
	defer handles.Unlock()
	if key := (handleKey{c.sys, c.handle}); handles.menus[key] == c {
		delete(handles.menus, key)
	}
}

// destroy destroys the menu if Windows has not done it, and gives up its number. DestroyMenu also
// destroys every menu that is still in it, and those belong to someone else, so they are taken out
// first. RemoveMenu can leave some behind when an item is in the menu more than once; see removeRow.
func (c *container) destroy() {
	defer c.forget()
	if !c.alive() {
		return
	}
	for c.sys.GetMenuItemCount(c.handle) > 0 && c.sys.RemoveMenu(c.handle, 0, MF_BYPOSITION) {
	}
	c.gone = true
	c.sys.DestroyMenu(c.handle)
}

// newSubclassTarget returns the reference data for the subclass of a menu or submenu.
func newSubclassTarget(target any) uintptr {
	handles.Lock()
	defer handles.Unlock()
	if handles.targets == nil {
		handles.targets = map[uintptr]any{}
	}
	handles.last++
	handles.targets[handles.last] = target
	return handles.last
}

// subclassTarget returns nil if the menu is closed.
func subclassTarget(data uintptr) any {
	handles.Lock()
	defer handles.Unlock()
	return handles.targets[data]
}

func dropSubclassTarget(data uintptr) {
	handles.Lock()
	defer handles.Unlock()
	delete(handles.targets, data)
}

// subclassedWindows is the subclassed_windows field: the windows whose subclass has the menu as its
// data, each with one owner.
type subclassedWindows []*window

func (s *subclassedWindows) insert(w *window) {
	if slices.Contains(*s, w) {
		w.release()
		return
	}
	*s = append(*s, w)
}

func (s *subclassedWindows) remove(hwnd HWND) {
	var removed []*window
	*s = slices.DeleteFunc(*s, func(w *window) bool {
		if w.hwnd != hwnd && w.alive() {
			return false
		}
		removed = append(removed, w)
		return true
	})
	for _, w := range removed {
		w.release()
	}
}

func (s *subclassedWindows) drain() []*window {
	all := *s
	*s = nil
	return all
}

// windowSet is Rc<RefCell<HashMap<Hwnd, WindowState>>>, the windows that show a menu bar. A window that
// is gone counts as not in it. The order is that of insertion; upstream has none.
type windowSet struct {
	entries []*windowState
}

// get returns the state of a window in the set, or nil.
func (s *windowSet) get(hwnd HWND) *windowState {
	for _, e := range s.entries {
		if e.window.hwnd == hwnd && e.window.alive() {
			return e
		}
	}
	return nil
}

// insert replaces the state of the window if there is one. It takes over an owner of w.
func (s *windowSet) insert(w *window, state windowState) {
	state.window = w
	if e := s.get(w.hwnd); e != nil {
		*e = state
		w.release()
		return
	}
	s.entries = append(s.entries, &state)
}

// remove takes out hwnd, and windows that are gone. It returns the window for the caller to release,
// or nil if it was not in the set.
func (s *windowSet) remove(hwnd HWND) (removed *window) {
	var gone []*window
	s.entries = slices.DeleteFunc(s.entries, func(e *windowState) bool {
		switch {
		case !e.window.alive():
			gone = append(gone, e.window)
		case e.window.hwnd == hwnd:
			removed = e.window
		default:
			return false
		}
		return true
	})
	for _, w := range gone {
		w.release()
	}
	return removed
}

// each calls fn for every window that is in the set now and still there when its turn comes. fn may
// change the set or destroy windows.
func (s *windowSet) each(fn func(*window)) {
	all := make([]*window, len(s.entries))
	for i, e := range s.entries {
		all[i] = e.window.retain()
	}
	for _, w := range all {
		if w.alive() {
			fn(w)
		}
		w.release()
	}
}

func (s *windowSet) drain() []*window {
	all := make([]*window, len(s.entries))
	for i, e := range s.entries {
		all[i] = e.window
	}
	s.entries = nil
	return all
}

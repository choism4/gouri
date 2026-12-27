// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/windows/mod.rs.

package windows

import (
	"log/slog"
	"math"
	"sync/atomic"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

const (
	WM_USER_TRAYICON                 = 6002
	WM_USER_UPDATE_TRAYMENU          = 6003
	WM_USER_UPDATE_TRAYICON          = 6004
	WM_USER_SHOW_TRAYICON            = 6005
	WM_USER_UPDATE_TRAYTOOLTIP       = 6006
	WM_USER_LEAVE_TIMER_ID           = 6007
	WM_USER_SHOW_MENU_ON_LEFT_CLICK  = 6008
	WM_USER_SHOW_MENU_ON_RIGHT_CLICK = 6009

	// WM_USER_CLOSE is not in upstream. See TrayIcon.Close.
	WM_USER_CLOSE = 6011
)

// Backend makes tray icons and their icons.
type Backend struct{ sys Sys }

var (
	_ trayicon.PlatformBackend  = (*Backend)(nil)
	_ trayicon.PlatformTrayIcon = (*TrayIcon)(nil)
	_ trayicon.ThreadChecker    = (*TrayIcon)(nil)
)

// NewBackend returns the backend for the calling thread, which has to dispatch messages.
func NewBackend(sys Sys) *Backend { return &Backend{sys: sys} }

// IconFromRGBA implements trayicon.IconBackend.
func (b *Backend) IconFromRGBA(rgba []byte, width, height uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return iconFromRGBA(b.sys, rgba, width, height)
}

// NewTrayIcon implements trayicon.PlatformBackend.
func (b *Backend) NewTrayIcon(id trayicon.TrayIconId, attrs trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	t, err := newTrayIcon(b.sys, id, attrs)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// trayUserData is TrayUserData, what the window procedure needs. The window has its number.
type trayUserData struct {
	internalID uint32
	guid       *GUID
	id         trayicon.TrayIconId
	hwnd       HWND
	hpopupmenu *HMENU
	// menu is that of the TrayIcon, not an owner of its own: SetMenu brings the next one before it gives up
	// the last, and Close destroys the window first.
	menu muda.ContextMenu
	// icon is an owner of its own.
	icon             *trayicon.Icon
	tooltip          *string
	entered          bool
	lastPosition     *dpi.PhysicalPositionF64
	menuOnLeftClick  bool
	menuOnRightClick bool
	visible          bool

	// taskbarRestart is S_U_TASKBAR_RESTART. When the taskbar is created, it registers a message with the
	// "TaskbarCreated" string and then broadcasts this message to all top-level windows. When the
	// application receives this message, it should assume that any taskbar icons it added have been
	// removed and add them again.
	taskbarRestart uint32
	// closing is set when TrayIcon.finish begins. Nothing but WM_DESTROY is handled from then on.
	closing atomic.Bool
	// gone is set when the window is destroyed.
	gone atomic.Bool
	// pending is the TrayIcon after its last Close on another thread, until this thread takes it.
	pending atomic.Pointer[TrayIcon]
}

// open is false when the icon is closed or its window destroyed. Everything that lets Windows or the
// application run other code asks again after that.
func (u *trayUserData) open() bool { return !u.gone.Load() && !u.closing.Load() }

// settle does what a Close on another thread has left. It does nothing the second time.
func (u *trayUserData) settle() {
	if t := u.pending.Swap(nil); t != nil {
		t.finish()
	}
}

func (u *trayUserData) setTrayVisible(sys Sys, visible bool) {
	u.visible = visible
	nid := NOTIFYICONDATAW{
		UFlags:      NIF_STATE,
		HWnd:        u.hwnd,
		UID:         u.internalID,
		DwState:     NIS_HIDDEN,
		DwStateMask: NIS_HIDDEN,
		CbSize:      notifyIconDataSize,
	}
	if visible {
		nid.DwState = 0
	}
	applyGUID(&nid, u.guid)
	sys.Shell_NotifyIconW(NIM_MODIFY, &nid)
}

// drop gives up the icon.
func (u *trayUserData) drop() {
	u.gone.Store(true)
	closeIcon(u.icon)
	u.icon = nil
}

const notifyIconDataSize = uint32(unsafe.Sizeof(NOTIFYICONDATAW{}))

// TrayIcon is the TrayIcon of platform_impl: the hidden window, and with it the icon.
type TrayIcon struct {
	sys  Sys
	hwnd HWND
	// menu is an owner of its own.
	menu       muda.ContextMenu
	internalID uint32
	guid       *GUID
	// userData says if the window is still there.
	userData *trayUserData
	// number is what the window has for userData.
	number uintptr
	thread uint32
}

func newTrayIcon(sys Sys, id trayicon.TrayIconId, attrs trayicon.TrayIconAttributes) (*TrayIcon, error) {
	settleWaiting(sys)
	if attrs.Icon == nil && attrs.NativeIcon != nil {
		icon, err := stockIcon(sys, attrs.NativeIcon)
		if err != nil {
			return nil, err
		}
		defer closeIcon(icon)
		attrs.Icon = icon
	}
	internalID := trayicon.NextInternalID()
	guid := guidFromUint128(attrs.GUID)
	menu, hpopupmenu, err := ownMenu(attrs.Menu)
	if err != nil {
		return nil, err
	}

	className := encodeWide("tray_icon_app")
	hinstance := sys.GetInstanceHandle()
	sys.RegisterClassW(className, hinstance)

	userData := &trayUserData{
		id:               id,
		internalID:       internalID,
		guid:             guid,
		hpopupmenu:       hpopupmenu,
		menu:             menu,
		icon:             cloneIcon(attrs.Icon),
		tooltip:          attrs.Tooltip,
		menuOnLeftClick:  attrs.MenuOnLeftClick,
		menuOnRightClick: attrs.MenuOnRightClick,
		visible:          true,
		taskbarRestart:   sys.RegisterWindowMessageA("TaskbarCreated"),
	}
	number := give(userData)
	beginCreation(sys, number)
	hwnd, osError := sys.CreateWindowExW(
		// WS_EX_TOOLWINDOW prevents this window from ever showing up in the taskbar, which
		// we want to avoid. If you remove this style, this window won't show up in the
		// taskbar *initially*, but it can show up at some later point. This can sometimes
		// happen on its own after several hours have passed, although this has proven
		// difficult to reproduce. Alternatively, it can be manually triggered by killing
		// `explorer.exe` and then starting the process back up.
		// It is unclear why the bug is triggered by waiting for several hours.
		WS_EX_NOACTIVATE|WS_EX_TRANSPARENT|WS_EX_LAYERED|WS_EX_TOOLWINDOW,
		className,
		WS_OVERLAPPED,
		CW_USEDEFAULT,
		0,
		CW_USEDEFAULT,
		0,
		hinstance,
	)
	endCreation(sys, number)
	if hwnd == 0 {
		// Upstream leaks the data here, unless the window got as far as WM_NCCREATE.
		if _, ok := take[*trayUserData](number); ok {
			userData.drop()
		}
		closeMenu(menu)
		return nil, osError
	}

	// Allow "TaskbarCreated" through UIPI so elevated apps can re-register on explorer restart.
	sys.ChangeWindowMessageFilterEx(hwnd, userData.taskbarRestart, MSGFLT_ALLOW)

	// Explorer/taskbar may not be ready yet (e.g., app starts before explorer.exe). If this fails,
	// keep the window alive and wait for TaskbarCreated to re-register.
	registerTrayIcon(sys, hwnd, internalID, guid, attrs.Icon, attrs.Tooltip, true)

	t := &TrayIcon{sys: sys, hwnd: hwnd, menu: menu, internalID: internalID, guid: guid, userData: userData, number: number, thread: sys.GetCurrentThreadId()}
	if menu != nil {
		if err := withPopup(menu, t.attach); err != nil { // upstream panics
			t.Close()
			return nil, err
		}
	}
	return t, nil
}

func (t *TrayIcon) SetNativeIcon(native *muda.NativeIconValue) error {
	icon, err := stockIcon(t.sys, native)
	if err != nil {
		return err
	}
	defer closeIcon(icon)
	return t.SetIcon(icon)
}

// SetIcon is set_icon.
func (t *TrayIcon) SetIcon(icon *trayicon.Icon) error {
	nid := NOTIFYICONDATAW{
		UFlags: NIF_ICON,
		HWnd:   t.hwnd,
		UID:    t.internalID,
		CbSize: notifyIconDataSize,
	}
	// An owner before the call, because the caller may close icon in a message meanwhile. Upstream has the
	// icon by value.
	update := iconUpdate{cloneIcon(icon)}
	nid.HIcon, _ = rawHandle(update.icon)
	applyGUID(&nid, t.guid)

	if ok, osError := t.sys.Shell_NotifyIconW(NIM_MODIFY, &nid); !ok {
		closeIcon(update.icon)
		return osError
	}

	// send the new icon to the window procedure to store it in the tray data
	if !sendUpdate(t, WM_USER_UPDATE_TRAYICON, update) {
		closeIcon(update.icon)
	}
	return nil
}

// What the messages WM_USER_UPDATE_TRAY* bring. nil is None.
type (
	menuUpdate struct {
		hpopupmenu *HMENU
		menu       muda.ContextMenu
	}
	iconUpdate    struct{ icon *trayicon.Icon }
	tooltipUpdate struct{ tooltip *string }
)

// sendUpdate sends value to the window procedure, which takes it. Upstream sends its address. It is false
// if nobody took it.
func sendUpdate[T any](t *TrayIcon, msg uint32, value T) bool {
	number := give(value)
	t.send(msg, number)
	_, left := take[T](number)
	return !left
}

// send does nothing if the window is gone, as its handle may be that of another window by now.
func (t *TrayIcon) send(msg uint32, wparam uintptr) {
	if !t.userData.gone.Load() {
		t.sys.SendMessageW(t.hwnd, msg, wparam, 0)
	}
}

// SetMenu is set_menu. A menu that is closed, or that a change is going on in, is an error, and so is
// such a change in the old one. Upstream panics.
func (t *TrayIcon) SetMenu(menu muda.ContextMenu) error {
	old := t.menu
	var update menuUpdate
	var err error
	if menu == nil {
		err = t.detachMenu()
	} else if busy := withPopup(menu, func(p popupMenu) {
		if err = t.detachMenu(); err == nil {
			popup := p.Hpopupmenu()
			update.hpopupmenu = &popup
			t.attach(p)
			menu = menu.CloneContextMenu()
		}
	}); busy != nil {
		return busy
	}
	if err != nil {
		return err
	}
	t.menu = menu
	update.menu = menu

	// send the new menu to the window procedure where we will update there
	sendUpdate(t, WM_USER_UPDATE_TRAYMENU, update)
	closeMenu(old)
	return nil
}

// SetTooltip is set_tooltip. Quirk: it does not name the GUID, so it fails for an icon that has one.
func (t *TrayIcon) SetTooltip(tooltip *string) error {
	nid := NOTIFYICONDATAW{
		UFlags: NIF_TIP,
		HWnd:   t.hwnd,
		UID:    t.internalID,
		CbSize: notifyIconDataSize,
	}
	if tooltip != nil {
		copy(nid.SzTip[:], encodeWide(*tooltip))
	}

	if ok, osError := t.sys.Shell_NotifyIconW(NIM_MODIFY, &nid); !ok {
		return osError
	}

	// send the new tooltip to the window procedure to store it in the tray data
	sendUpdate(t, WM_USER_UPDATE_TRAYTOOLTIP, tooltipUpdate{tooltip})
	return nil
}

// SetShowMenuOnLeftClick is set_show_menu_on_left_click.
func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) {
	t.send(WM_USER_SHOW_MENU_ON_LEFT_CLICK, usize(enable))
}

// SetShowMenuOnRightClick is set_show_menu_on_right_click.
func (t *TrayIcon) SetShowMenuOnRightClick(enable bool) {
	t.send(WM_USER_SHOW_MENU_ON_RIGHT_CLICK, usize(enable))
}

func usize(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// ShowMenu is show_menu. It returns when the menu is closed again. trayicon keeps the icon until then.
func (t *TrayIcon) ShowMenu() {
	if t.menu == nil {
		return
	}
	if rect, ok := getTrayRect(t.sys, t.internalID, t.guid, t.hwnd); ok && t.userData.open() {
		hpopupmenu, err := popupOf(t.menu)
		if err != nil { // upstream panics
			slog.Error("tray-icon: the menu is not shown", "error", err)
			return
		}
		showTrayMenu(t.sys, t.userData, hpopupmenu, rect.Left, rect.Top)
	}
}

// SetTitle is set_title, which does nothing on Windows.
func (t *TrayIcon) SetTitle(*string) {}

// SetVisible is set_visible. Quirk: it returns no error if the shell refuses.
func (t *TrayIcon) SetVisible(visible bool) error {
	t.send(WM_USER_SHOW_TRAYICON, usize(visible))
	return nil
}

// Rect is rect.
func (t *TrayIcon) Rect() (trayicon.Rect, bool) {
	rect, ok := getTrayRect(t.sys, t.internalID, t.guid, t.hwnd)
	if !ok {
		return trayicon.Rect{}, false
	}
	return fromRECT(rect), true
}

// Hwnd is hwnd.
func (t *TrayIcon) Hwnd() HWND { return t.hwnd }

// SetTempDirPath does nothing: only Linux has it.
func (t *TrayIcon) SetTempDirPath(*string) {}

// SetIconAsTemplate does nothing: only macOS has it.
func (t *TrayIcon) SetIconAsTemplate(bool) {}

// SetIconWithAsTemplate does nothing, as TrayIcon::set_icon_with_as_template in src/lib.rs.
func (t *TrayIcon) SetIconWithAsTemplate(*trayicon.Icon, bool) error { return nil }

// CheckThread implements trayicon.ThreadChecker.
func (t *TrayIcon) CheckThread() error {
	if t.sys.GetCurrentThreadId() != t.thread {
		return trayicon.ErrNotMainThread
	}
	return nil
}

// Close is Drop. On another thread it leaves the work to the thread of the window, as only that can destroy
// it. The work is kept in the data of the window and not in a message, which can get lost: whatever comes
// first takes it, the message, another one, or WM_DESTROY.
func (t *TrayIcon) Close() {
	u := t.userData
	if t.CheckThread() == nil {
		t.lost() // a new thread can have the number of the one that ended with the window
		t.finish()
		return
	}
	u.pending.Store(t)
	switch {
	case t.lost(): // and WM_DESTROY may have come too early for this
		u.settle()
	case t.sys.PostMessageW(t.hwnd, WM_USER_CLOSE, 0, 0):
	// The queue for posted messages can be full. Those that are sent do not go through it.
	case t.sys.SendNotifyMessageW(t.hwnd, WM_USER_CLOSE, 0, 0):
	case t.lost(): // since the first look
		u.settle()
	default:
		wait(t)
	}
}

// lost says if the window is gone, and does the rest of WM_DESTROY if Windows did not send it: a window ends
// with its thread without that message. The number of the window can be that of another one by then, so the
// thread and the data have to be the right ones too.
func (t *TrayIcon) lost() bool {
	if t.userData.gone.Load() {
		return true
	}
	if t.sys.GetWindowThreadProcessId(t.hwnd) == t.thread && t.sys.GetWindowLongPtrW(t.hwnd, GWL_USERDATA) == t.number {
		return false
	}
	if userData, ok := take[*trayUserData](t.number); ok {
		userData.drop()
	}
	return true
}

// finish is the work of Close, on the thread of the window or, when there is no window any more, on any. The
// shell takes NIM_DELETE from every thread.
func (t *TrayIcon) finish() {
	// The shell and DestroyWindow let messages in. The owner is gone, so none becomes an event or adds the
	// icon again.
	t.userData.closing.Store(true)
	removeTrayIcon(t.sys, t.hwnd, t.internalID, t.guid)
	if err := t.detachMenu(); err != nil { // upstream panics
		slog.Error("tray-icon: the menu stays on the window", "error", err)
	}

	// destroy the hidden window used by the tray
	if !t.userData.gone.Load() {
		t.sys.DestroyWindow(t.hwnd)
	}
	closeMenu(t.menu)
	t.menu = nil
}

// popupMenu is the part of muda's ContextMenu that only Windows has.
type popupMenu interface {
	Hpopupmenu() HMENU
	AttachMenuSubclassForHwnd(hwnd HWND)
	DetachMenuSubclassFromHwnd(hwnd HWND)
}

func withPopup(menu muda.ContextMenu, fn func(popupMenu)) error {
	return menu.WithPlatform(func(c muda.PlatformContainer) { fn(c.(popupMenu)) })
}

func popupOf(menu muda.ContextMenu) (popup HMENU, err error) {
	err = withPopup(menu, func(p popupMenu) { popup = p.Hpopupmenu() })
	return popup, err
}

// ownMenu returns another owner of menu, and its handle. It fails if menu is closed or being changed.
func ownMenu(menu muda.ContextMenu) (muda.ContextMenu, *HMENU, error) {
	if menu == nil {
		return nil, nil, nil
	}
	popup, err := popupOf(menu)
	if err != nil {
		return nil, nil, err
	}
	return menu.CloneContextMenu(), &popup, nil
}

func closeMenu(menu muda.ContextMenu) {
	if menu != nil {
		menu.Close()
	}
}

// attach makes the clicks on the menu, which reach the window, events of the menu.
func (t *TrayIcon) attach(p popupMenu) {
	if !t.userData.gone.Load() {
		p.AttachMenuSubclassForHwnd(t.hwnd)
	}
}

func (t *TrayIcon) detachMenu() error {
	if t.menu == nil || t.userData.gone.Load() {
		return nil
	}
	return withPopup(t.menu, func(p popupMenu) { p.DetachMenuSubclassFromHwnd(t.hwnd) })
}

func cloneIcon(icon *trayicon.Icon) *trayicon.Icon {
	if icon == nil {
		return nil
	}
	clone := icon.Clone()
	return &clone
}

func closeIcon(icon *trayicon.Icon) {
	if icon != nil {
		icon.Close()
	}
}

// trayProc is tray_proc. What it reads through an address upstream has a number here; a number that is
// not known, from a message of someone else, does nothing.
//
// The address that WM_NCCREATE brings is not read, as anybody can send that message: the number is that of
// the creation which goes on in this thread.
func trayProc(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	number := sys.GetWindowLongPtrW(hwnd, GWL_USERDATA)
	switch {
	case number == 0 && msg == WM_NCCREATE:
		number = takeCreation(sys)
		if userData, ok := look[*trayUserData](number); ok {
			userData.hwnd = hwnd
			sys.SetWindowLongPtrW(hwnd, GWL_USERDATA, number)
		}
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	// Getting here should quite frankly be impossible,
	// but we'll make window creation fail here just in case.
	case number == 0 && msg == WM_CREATE:
		return ^uintptr(0)
	case msg == WM_CREATE:
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}
	userData, ok := look[*trayUserData](number)
	if !ok {
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}

	if msg == WM_DESTROY {
		take[*trayUserData](number)
		userData.drop()
		userData.settle()
		return 0
	}
	// Also when the message for it does not come.
	settleWaiting(sys)
	userData.settle()
	if !userData.open() {
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}

	switch msg {
	case WM_USER_UPDATE_TRAYMENU:
		if update, ok := take[menuUpdate](wparam); ok {
			userData.hpopupmenu, userData.menu = update.hpopupmenu, update.menu
		}
	case WM_USER_UPDATE_TRAYICON:
		if update, ok := take[iconUpdate](wparam); ok {
			old := userData.icon
			userData.icon = update.icon
			closeIcon(old)
		}
	case WM_USER_SHOW_TRAYICON:
		userData.setTrayVisible(sys, int32(wparam) == 1)
	case WM_USER_UPDATE_TRAYTOOLTIP:
		if update, ok := take[tooltipUpdate](wparam); ok {
			userData.tooltip = update.tooltip
		}
	case userData.taskbarRestart:
		removeTrayIcon(sys, userData.hwnd, userData.internalID, userData.guid)
		if !userData.open() {
			break
		}
		registerTrayIcon(sys, userData.hwnd, userData.internalID, userData.guid, userData.icon, userData.tooltip, userData.visible)
	case WM_USER_SHOW_MENU_ON_LEFT_CLICK:
		userData.menuOnLeftClick = wparam != 0
	case WM_USER_SHOW_MENU_ON_RIGHT_CLICK:
		userData.menuOnRightClick = wparam != 0

	case WM_USER_TRAYICON:
		event := trayicon.TrayIconEvent{Id: userData.id}
		switch uint32(lparam) {
		case WM_LBUTTONDOWN, WM_RBUTTONDOWN, WM_MBUTTONDOWN:
			event.Kind, event.ButtonState = trayicon.TrayIconEventClick, trayicon.MouseButtonStateDown
		case WM_LBUTTONUP, WM_RBUTTONUP, WM_MBUTTONUP:
			event.Kind, event.ButtonState = trayicon.TrayIconEventClick, trayicon.MouseButtonStateUp
		case WM_LBUTTONDBLCLK, WM_RBUTTONDBLCLK, WM_MBUTTONDBLCLK:
			event.Kind = trayicon.TrayIconEventDoubleClick
		case WM_MOUSEMOVE:
			event.Kind = trayicon.TrayIconEventMove
		default:
			return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
		}
		switch uint32(lparam) {
		case WM_LBUTTONDOWN, WM_LBUTTONUP, WM_LBUTTONDBLCLK:
			event.Button = trayicon.MouseButtonLeft
		case WM_RBUTTONDOWN, WM_RBUTTONUP, WM_RBUTTONDBLCLK:
			event.Button = trayicon.MouseButtonRight
		case WM_MBUTTONDOWN, WM_MBUTTONUP, WM_MBUTTONDBLCLK:
			event.Button = trayicon.MouseButtonMiddle
		}

		var cursor POINT
		if !sys.GetCursorPos(&cursor) {
			return 0
		}
		event.Position = dpi.PhysicalPositionF64{X: float64(cursor.X), Y: float64(cursor.Y)}

		rect, ok := getTrayRect(sys, userData.internalID, userData.guid, hwnd)
		if !ok || !userData.open() {
			return 0
		}
		event.Rect = fromRECT(rect)

		if event.Kind == trayicon.TrayIconEventMove {
			if !userData.entered {
				userData.entered = true
				event.Kind = trayicon.TrayIconEventEnter
			} else {
				// handle extra WM_MOUSEMOVE events, ignore if position hasn't changed
				cursorMoved := userData.lastPosition == nil || *userData.lastPosition != event.Position
				userData.lastPosition = &event.Position
				if !cursorMoved {
					return 0
				}
				// Set or update existing timer, where we check if cursor left. Quirk: Enter does
				// not start it, so a cursor that never moves on the icon never leaves.
				sys.SetTimer(hwnd, WM_USER_LEAVE_TIMER_ID, 15)
			}
		}

		trayicon.SendTrayIconEvent(event)
		// The handler may have closed the icon. Upstream goes on with the freed data then.
		if !userData.open() {
			break
		}

		if userData.menuOnRightClick && uint32(lparam) == WM_RBUTTONUP ||
			userData.menuOnLeftClick && uint32(lparam) == WM_LBUTTONUP {
			if userData.hpopupmenu != nil {
				showTrayMenu(sys, userData, *userData.hpopupmenu, cursor.X, cursor.Y)
			}
		}

	case WM_TIMER:
		if uint32(wparam) != WM_USER_LEAVE_TIMER_ID {
			break
		}
		if userData.lastPosition != nil {
			// Quirk: the position is used up although the calls below may fail. Then, and while the
			// cursor does not move, no later timer looks where it is.
			position := *userData.lastPosition
			userData.lastPosition = nil
			var cursor POINT
			if !sys.GetCursorPos(&cursor) {
				return 0
			}

			rect, ok := getTrayRect(sys, userData.internalID, userData.guid, hwnd)
			if !ok || !userData.open() {
				return 0
			}

			inX := rect.Left <= cursor.X && cursor.X < rect.Right
			inY := rect.Top <= cursor.Y && cursor.Y < rect.Bottom

			if !inX || !inY {
				sys.KillTimer(hwnd, WM_USER_LEAVE_TIMER_ID)
				userData.entered = false

				trayicon.SendTrayIconEvent(trayicon.TrayIconEvent{
					Kind:     trayicon.TrayIconEventLeave,
					Id:       userData.id,
					Rect:     fromRECT(rect),
					Position: position,
				})
			}
		}
		return 0
	}

	return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
}

// trayTimerProc is tray_timer_proc.
func trayTimerProc(sys Sys, hwnd HWND, msg uint32, id uintptr, time uint32) {
	trayProc(sys, hwnd, msg, id, uintptr(time))
}

// showTrayMenu is show_tray_menu, for the popup menu that u has now. It returns when the menu is closed
// again. Messages are dispatched meanwhile, in which the icon may be closed; Windows ends the menu with the
// window then. The menu itself has an owner here until that is over.
func showTrayMenu(sys Sys, u *trayUserData, menu HMENU, x, y int32) {
	if u.menu != nil {
		defer closeMenu(u.menu.CloneContextMenu())
	}
	hwnd := u.hwnd
	// bring the hidden window to the foreground so the pop up menu
	// would automatically hide on click outside
	sys.SetForegroundWindow(hwnd)
	// Windows were activated, so the icon may be closed or have another menu.
	if !u.open() || u.hpopupmenu == nil || *u.hpopupmenu != menu {
		return
	}
	sys.TrackPopupMenu(
		menu,
		// align bottom / right, maybe we could expose this later..
		TPM_BOTTOMALIGN|TPM_LEFTALIGN,
		x,
		y,
		hwnd,
	)
	if !u.open() {
		return
	}
	// The shell docs recommend posting a benign message after TrackPopupMenu
	// for notification area menus so the task switch is finalized correctly.
	sys.PostMessageW(hwnd, WM_NULL, 0, 0)
}

func registerTrayIcon(sys Sys, hwnd HWND, trayID uint32, guid *GUID, icon *trayicon.Icon, tooltip *string, visible bool) bool {
	// The shell gets the handle, and the icon can be replaced or closed before the call returns.
	icon = cloneIcon(icon)
	defer closeIcon(icon)
	nid := NOTIFYICONDATAW{
		UFlags:           NIF_MESSAGE,
		HWnd:             hwnd,
		UID:              trayID,
		UCallbackMessage: WM_USER_TRAYICON,
		CbSize:           notifyIconDataSize,
	}

	if hicon, ok := rawHandle(icon); ok {
		nid.UFlags |= NIF_ICON
		nid.HIcon = hicon
	}

	if tooltip != nil {
		nid.UFlags |= NIF_TIP
		copy(nid.SzTip[:], encodeWide(*tooltip))
	}

	if !visible {
		nid.UFlags |= NIF_STATE
		nid.DwState = NIS_HIDDEN
		nid.DwStateMask = NIS_HIDDEN
	}
	applyGUID(&nid, guid)

	ok, _ := sys.Shell_NotifyIconW(NIM_ADD, &nid)
	return ok
}

func removeTrayIcon(sys Sys, hwnd HWND, id uint32, guid *GUID) {
	nid := NOTIFYICONDATAW{
		UFlags: NIF_ICON,
		HWnd:   hwnd,
		UID:    id,
		CbSize: notifyIconDataSize,
	}
	applyGUID(&nid, guid)

	if ok, _ := sys.Shell_NotifyIconW(NIM_DELETE, &nid); !ok {
		slog.Error("Error removing system tray icon")
	}
}

// applyGUID stamps the optional stable identity onto a NOTIFYICONDATAW.
//
// With NIF_GUID set, the shell identifies the icon by guidItem instead of
// (hWnd, uID). That identity is what Windows keys the user's "always show"
// (promoted) setting on, so a fixed GUID lets the setting survive the binary
// being replaced by an update.
func applyGUID(nid *NOTIFYICONDATAW, guid *GUID) {
	if guid != nil {
		nid.UFlags |= NIF_GUID
		nid.GuidItem = *guid
	}
}

// guidFromUint128 is GUID::from_u128 of windows-sys.
func guidFromUint128(guid *trayicon.Uint128) *GUID {
	if guid == nil {
		return nil
	}
	out := &GUID{Data1: uint32(guid.Hi >> 32), Data2: uint16(guid.Hi >> 16), Data3: uint16(guid.Hi)}
	for i := range out.Data4 {
		out.Data4[i] = byte(guid.Lo >> (56 - 8*i))
	}
	return out
}

func getTrayRect(sys Sys, id uint32, guid *GUID, hwnd HWND) (RECT, bool) {
	nid := NOTIFYICONIDENTIFIER{
		HWnd:   hwnd,
		CbSize: uint32(unsafe.Sizeof(NOTIFYICONIDENTIFIER{})),
		UID:    id,
	}
	if guid != nil {
		nid.GuidItem = *guid
	}

	var rect RECT
	if sys.Shell_NotifyIconGetRect(&nid, &rect) != S_OK {
		return RECT{}, false
	}
	return rect, true
}

// fromRECT is From<RECT> for Rect.
func fromRECT(rect RECT) trayicon.Rect {
	return trayicon.Rect{
		Position: dpi.PhysicalPositionF64{X: float64(rect.Left), Y: float64(rect.Top)},
		Size: dpi.PhysicalSize{
			Width:  uint32(saturatingSub(rect.Right, rect.Left)),
			Height: uint32(saturatingSub(rect.Bottom, rect.Top)),
		},
	}
}

func saturatingSub(a, b int32) int32 {
	return int32(min(max(int64(a)-int64(b), math.MinInt32), math.MaxInt32))
}

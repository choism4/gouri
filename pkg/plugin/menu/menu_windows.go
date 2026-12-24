//go:build windows && !gouri_port

package menu

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
	"github.com/choism4/gouri/pkg/runtime/windows/winui"
)

var (
	user32DLL            = syscall.NewLazyDLL("user32.dll")
	procCreateMenu       = user32DLL.NewProc("CreateMenu")
	procCreatePopupMenu  = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32DLL.NewProc("AppendMenuW")
	procCheckMenuItem    = user32DLL.NewProc("CheckMenuItem")
	procEnableMenuItem   = user32DLL.NewProc("EnableMenuItem")
	procModifyMenuW      = user32DLL.NewProc("ModifyMenuW")
	procDrawMenuBar      = user32DLL.NewProc("DrawMenuBar")
	procTrackPopupMenu   = user32DLL.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32DLL.NewProc("DestroyMenu")
	procGetCursorPos     = user32DLL.NewProc("GetCursorPos")
	procSetForegroundWin = user32DLL.NewProc("SetForegroundWindow")
	procPostMessageW     = user32DLL.NewProc("PostMessageW")
	procClientToScreen   = user32DLL.NewProc("ClientToScreen")
)

const (
	mfString     uintptr = 0x00000000
	mfSeparator  uintptr = 0x00000800
	mfPopup      uintptr = 0x00000010
	mfGrayed     uintptr = 0x00000001
	mfDisabled   uintptr = 0x00000002
	mfEnabled    uintptr = 0x00000000
	mfChecked    uintptr = 0x00000008
	mfUnchecked  uintptr = 0x00000000
	mfByCommand  uintptr = 0x00000000
	tpmReturnCmd uintptr = 0x0100
	tpmRightBtn  uintptr = 0x0002
	wmNull               = 0x0000
)

type winPoint struct {
	X int32
	Y int32
}

// windowsMenuState is one native instance of a Menu. Win32 destroys a menu bar with
// its window, so each window gets its own bar instance, and popups get another.
type windowsMenuState struct {
	menu       *Menu
	hMenu      uintptr
	isPopup    bool
	hwnd       uintptr // window the bar is attached to (0 for popups)
	cmdToItem  map[uintptr]Item
	ridToCmd   map[uint64]uintptr
	ridToOwner map[uint64]uintptr
	nextCmdID  uintptr
}

type windowsBackend struct {
	mu        sync.RWMutex
	instances map[*Menu][]*windowsMenuState
	byH       map[uintptr]*windowsMenuState
	popup     map[*Menu]*windowsMenuState
	byHWND    map[uintptr]*windowsMenuState
	appMenu   *Menu
	hooksOnce sync.Once
	// tracking counts TrackPopupMenu calls in flight per HMENU; retired holds
	// replaced popup menus whose destruction waits until tracking ends.
	tracking map[uintptr]int
	retired  map[uintptr]*windowsMenuState
}

var (
	sharedWinBackendOnce sync.Once
	sharedWinBackend     *windowsBackend
)

func defaultBackend() Backend {
	return sharedWindowsBackend()
}

func sharedWindowsBackend() *windowsBackend {
	sharedWinBackendOnce.Do(func() {
		sharedWinBackend = &windowsBackend{
			instances: make(map[*Menu][]*windowsMenuState),
			byH:       make(map[uintptr]*windowsMenuState),
			popup:     make(map[*Menu]*windowsMenuState),
			tracking:  make(map[uintptr]int),
			retired:   make(map[uintptr]*windowsMenuState),
			byHWND:    make(map[uintptr]*windowsMenuState),
		}
	})
	return sharedWinBackend
}

// DispatchNativeCommand routes a command ID returned by TrackPopupMenu on hMenu (a
// handle obtained from Menu.NativeHandle) to the owning menu. It reports whether the
// command belonged to a known menu item.
func DispatchNativeCommand(hMenu, cmdID uintptr) bool {
	return sharedWindowsBackend().DispatchCommand(hMenu, cmdID)
}

func (b *windowsBackend) installHooks() {
	b.hooksOnce.Do(func() {
		winrt.AddMenuCommandHandler(func(hwnd uintptr, cmdID uint16) bool {
			b.mu.RLock()
			st := b.byHWND[hwnd]
			b.mu.RUnlock()
			if st == nil || winrt.AttachedMenuBar(hwnd) != st.hMenu {
				return false
			}
			return b.DispatchCommand(st.hMenu, uintptr(cmdID))
		})
		winrt.AddWindowCreatedHandler(func(hwnd uintptr, _ string) {
			b.mu.RLock()
			app := b.appMenu
			b.mu.RUnlock()
			if app != nil {
				// Already on the window's UI thread.
				if err := b.attachBarOnThread(hwnd, app); err != nil {
					// The window stays usable without its bar; there is no caller to
					// return the error to, so report it.
					slog.Error("menu_app_menu_attach_failed", "hwnd", fmt.Sprintf("%#x", hwnd), "error", err.Error())
				}
			}
		})
		winrt.AddWindowDestroyedHandler(func(hwnd uintptr, _ string) {
			b.mu.Lock()
			if st := b.byHWND[hwnd]; st != nil {
				delete(b.byHWND, hwnd)
				b.forgetLocked(st) // DestroyWindow already destroyed the HMENU
			}
			b.mu.Unlock()
		})
	})
}

func (b *windowsBackend) SyncMenu(m *Menu) (uintptr, error) {
	st, err := b.build(m, true)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	old := b.popup[m]
	b.popup[m] = st
	destroyOld := old != nil && b.retireLocked(old)
	b.mu.Unlock()
	if destroyOld {
		if err := destroyOnUIThread(old.hMenu); err != nil {
			return st.hMenu, err
		}
	}
	return st.hMenu, nil
}

// retireLocked drops a replaced popup menu (b.mu held). It reports true when the
// caller must destroy the HMENU now; a menu that TrackPopupMenu is still showing
// is kept (and its commands stay dispatchable) until TrackNativePopup finishes.
func (b *windowsBackend) retireLocked(st *windowsMenuState) bool {
	if b.tracking[st.hMenu] > 0 {
		b.retired[st.hMenu] = st
		return false
	}
	b.forgetLocked(st)
	return true
}

// destroyOnUIThread destroys a popup HMENU on the plugin UI thread, where popups
// are tracked.
func destroyOnUIThread(hMenu uintptr) error {
	ui, err := winui.Shared()
	if err != nil {
		return err
	}
	return ui.Call(func() error {
		if r, _, err := procDestroyMenu.Call(hMenu); r == 0 {
			return fmt.Errorf("DestroyMenu(%#x): %v", hMenu, err)
		}
		return nil
	})
}

// TrackNativePopup shows hMenu (a handle from Menu.NativeHandle) with track, which
// must call TrackPopupMenu(TPM_RETURNCMD) on the plugin UI thread and return the
// chosen command, then dispatches that command. While it runs, rebuilding the
// menu does not destroy hMenu, so a click is never lost to a concurrent edit.
func TrackNativePopup(hMenu uintptr, track func() uintptr) {
	sharedWindowsBackend().trackPopup(hMenu, track)
}

func (b *windowsBackend) trackPopup(hMenu uintptr, track func() uintptr) {
	b.mu.Lock()
	b.tracking[hMenu]++
	b.mu.Unlock()
	cmd := track()
	if cmd != 0 {
		b.DispatchCommand(hMenu, cmd)
	}
	b.mu.Lock()
	b.tracking[hMenu]--
	var st *windowsMenuState
	if b.tracking[hMenu] == 0 {
		delete(b.tracking, hMenu)
		if st = b.retired[hMenu]; st != nil {
			delete(b.retired, hMenu)
			b.forgetLocked(st)
		}
	}
	b.mu.Unlock()
	if st != nil {
		// Already on the plugin UI thread (track ran TrackPopupMenu here).
		if r, _, err := procDestroyMenu.Call(hMenu); r == 0 {
			slog.Error("menu_destroy_retired_failed", "hmenu", fmt.Sprintf("%#x", hMenu), "error", err.Error())
		}
	}
}

func (b *windowsBackend) build(m *Menu, popup bool) (*windowsMenuState, error) {
	if m == nil {
		return nil, fmt.Errorf("menu must not be nil")
	}
	var hMenu uintptr
	var err error
	if popup {
		hMenu, _, err = procCreatePopupMenu.Call()
	} else {
		hMenu, _, err = procCreateMenu.Call()
	}
	if hMenu == 0 {
		return nil, fmt.Errorf("create win32 menu: %v", err)
	}
	st := &windowsMenuState{
		menu:       m,
		hMenu:      hMenu,
		isPopup:    popup,
		cmdToItem:  make(map[uintptr]Item),
		ridToCmd:   make(map[uint64]uintptr),
		ridToOwner: make(map[uint64]uintptr),
		nextCmdID:  1000,
	}
	if err := populateWinMenu(hMenu, m.Items(), st); err != nil {
		_, _, _ = procDestroyMenu.Call(hMenu)
		return nil, err
	}
	b.mu.Lock()
	b.instances[m] = append(b.instances[m], st)
	b.byH[hMenu] = st
	b.mu.Unlock()
	return st, nil
}

// forgetLocked drops st from the indexes (b.mu held); it does not destroy the HMENU.
func (b *windowsBackend) forgetLocked(st *windowsMenuState) {
	delete(b.byH, st.hMenu)
	list := b.instances[st.menu]
	for i, s := range list {
		if s == st {
			b.instances[st.menu] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(b.instances[st.menu]) == 0 {
		delete(b.instances, st.menu)
	}
	if b.popup[st.menu] == st {
		delete(b.popup, st.menu)
	}
}

func appendItem(parent, flags, idOrSub uintptr, label string) error {
	p, err := syscall.UTF16PtrFromString(strings.ReplaceAll(label, "\x00", ""))
	if err != nil {
		return err
	}
	if r, _, callErr := procAppendMenuW.Call(parent, flags, idOrSub, uintptr(unsafe.Pointer(p))); r == 0 {
		return fmt.Errorf("AppendMenuW(%q): %v", label, callErr)
	}
	return nil
}

func populateWinMenu(parent uintptr, items []Item, state *windowsMenuState) error {
	for _, it := range items {
		if it == nil {
			continue
		}
		switch v := it.(type) {
		case *PredefinedMenuItem:
			if v.Predefined() == PredefinedSeparator {
				if r, _, err := procAppendMenuW.Call(parent, mfSeparator, 0, 0); r == 0 {
					return fmt.Errorf("AppendMenuW(separator): %v", err)
				}
				continue
			}
			if err := appendLeaf(parent, v, state, false); err != nil {
				return err
			}

		case *Submenu:
			subH, _, err := procCreatePopupMenu.Call()
			if subH == 0 {
				return fmt.Errorf("CreatePopupMenu: %v", err)
			}
			if err := populateWinMenu(subH, v.Items(), state); err != nil {
				_, _, _ = procDestroyMenu.Call(subH)
				return err
			}
			flags := mfPopup | mfString
			if !v.IsEnabled() {
				flags |= mfGrayed | mfDisabled
			}
			if err := appendItem(parent, flags, subH, v.Text()); err != nil {
				_, _, _ = procDestroyMenu.Call(subH)
				return err
			}
			state.ridToCmd[v.RID()] = subH
			state.ridToOwner[v.RID()] = parent

		case *CheckMenuItem:
			if err := appendLeaf(parent, v, state, v.IsChecked()); err != nil {
				return err
			}

		case *MenuItem:
			if err := appendLeaf(parent, v, state, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func appendLeaf(parent uintptr, it Item, state *windowsMenuState, checked bool) error {
	cmdID := state.nextCmdID
	state.nextCmdID++
	flags := mfString
	if !it.IsEnabled() {
		flags |= mfGrayed | mfDisabled
	}
	if checked {
		flags |= mfChecked
	}
	if err := appendItem(parent, flags, cmdID, formatWinMenuLabel(it.Text(), it.Accelerator())); err != nil {
		return err
	}
	state.cmdToItem[cmdID] = it
	state.ridToCmd[it.RID()] = cmdID
	state.ridToOwner[it.RID()] = parent
	return nil
}

// SetAsAppMenu attaches m as the menu bar of every Gouri window, including windows
// created later (Windows has no application-wide menu bar; tauri does the same).
func (b *windowsBackend) SetAsAppMenu(m *Menu) error {
	if m == nil {
		return fmt.Errorf("menu must not be nil")
	}
	b.installHooks()
	b.mu.Lock()
	b.appMenu = m
	b.mu.Unlock()
	var errs []string
	for label, hwnd := range winrt.WindowHWNDs() {
		if err := b.attachBar(hwnd, m); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", label, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("set app menu: %s", strings.Join(errs, "; "))
	}
	return nil
}

// SetAsWindowMenu attaches m as the menu bar of the window labelled windowLabel
// ("" selects the default "main" window).
func (b *windowsBackend) SetAsWindowMenu(m *Menu, windowLabel string) error {
	if m == nil {
		return fmt.Errorf("menu must not be nil")
	}
	b.installHooks()
	label := strings.TrimSpace(windowLabel)
	if label == "" {
		label = core.DefaultWindowLabel
	}
	hwnd, ok := winrt.WindowHWNDs()[label]
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return b.attachBar(hwnd, m)
}

func (b *windowsBackend) attachBar(hwnd uintptr, m *Menu) error {
	var err error
	if runErr := winrt.RunOnWindowThread(hwnd, func() { err = b.attachBarOnThread(hwnd, m) }); runErr != nil {
		return runErr
	}
	return err
}

// attachBarOnThread runs on the window's UI thread.
func (b *windowsBackend) attachBarOnThread(hwnd uintptr, m *Menu) error {
	st, err := b.build(m, false)
	if err != nil {
		return err
	}
	accels, err := windowAccelerators(st)
	if err == nil {
		err = winrt.SetWindowMenuBar(hwnd, st.hMenu)
	}
	if err == nil {
		if err = winrt.SetWindowAccelerators(hwnd, menuAccelSource, accels); err != nil {
			_ = winrt.SetWindowMenuBar(hwnd, 0)
		}
	}
	if err != nil {
		b.mu.Lock()
		b.forgetLocked(st)
		b.mu.Unlock()
		_, _, _ = procDestroyMenu.Call(st.hMenu)
		return err
	}
	st.hwnd = hwnd
	b.mu.Lock()
	old := b.byHWND[hwnd]
	b.byHWND[hwnd] = st
	if old != nil {
		b.forgetLocked(old)
	}
	b.mu.Unlock()
	if old != nil {
		_, _, _ = procDestroyMenu.Call(old.hMenu)
	}
	return nil
}

// Popup shows m as a context menu on the plugin UI thread (TrackPopupMenu needs an
// owner window on the calling thread and a message loop). pos is in physical client
// coordinates of windowLabel's window; without pos the menu opens at the cursor.
func (b *windowsBackend) Popup(m *Menu, windowLabel string, pos *PopupPosition) error {
	ui, err := winui.Shared()
	if err != nil {
		return err
	}
	var screen winPoint
	haveScreen := false
	if pos != nil {
		label := strings.TrimSpace(windowLabel)
		if label == "" {
			label = core.DefaultWindowLabel
		}
		if hwnd, ok := winrt.WindowHWNDs()[label]; ok {
			screen = winPoint{X: int32(pos.X), Y: int32(pos.Y)}
			if r, _, cErr := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&screen))); r == 0 {
				return fmt.Errorf("ClientToScreen: %v", cErr)
			}
			haveScreen = true
		} else {
			return fmt.Errorf("window %q not found", label)
		}
	}
	hMenu, err := b.SyncMenu(m)
	if err != nil {
		return err
	}
	return ui.Call(func() error {
		if !haveScreen {
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&screen)))
		}
		owner := ui.HWND()
		// The owner must be foreground or the menu will not close when the user
		// clicks elsewhere; the posted message after it closes is the documented
		// companion workaround (Microsoft KB 135788).
		_, _, _ = procSetForegroundWin.Call(owner)
		b.trackPopup(hMenu, func() uintptr {
			cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmReturnCmd|tpmRightBtn, uintptr(screen.X), uintptr(screen.Y), 0, owner, 0)
			_, _, _ = procPostMessageW.Call(owner, wmNull, 0, 0)
			return cmd
		})
		return nil
	})
}

// DispatchCommand routes a Win32 TrackPopupMenu/WM_COMMAND command ID to the owning Menu.
func (b *windowsBackend) DispatchCommand(hMenu, cmdID uintptr) bool {
	b.mu.RLock()
	state := b.byH[hMenu]
	var it Item
	if state != nil {
		it = state.cmdToItem[cmdID]
	}
	b.mu.RUnlock()
	if it == nil {
		return false
	}
	go state.menu.DispatchClick(it.ID())
	return true
}

// UpdateItem applies item's current text/enabled/checked state to every native
// instance of its menu (each window bar and the popup).
func (b *windowsBackend) UpdateItem(item Item) error {
	if item == nil {
		return nil
	}
	owner := item.ownerMenu()
	if owner == nil {
		return nil
	}
	b.mu.RLock()
	states := append([]*windowsMenuState(nil), b.instances[owner]...)
	b.mu.RUnlock()
	var updateErr error
	for _, st := range states {
		cmdID, ok := st.ridToCmd[item.RID()]
		if !ok {
			continue
		}
		parentH := st.ridToOwner[item.RID()]
		if parentH == 0 {
			parentH = st.hMenu
		}
		update := func() {
			enableFlag := mfByCommand | mfEnabled
			if !item.IsEnabled() {
				enableFlag = mfByCommand | mfGrayed | mfDisabled
			}
			_, _, _ = procEnableMenuItem.Call(parentH, cmdID, enableFlag)
			if _, isSub := item.(*Submenu); isSub {
				return // ModifyMenu by command cannot address a submenu entry
			}
			if chk, ok := item.(*CheckMenuItem); ok {
				chkFlag := mfByCommand | mfUnchecked
				if chk.IsChecked() {
					chkFlag = mfByCommand | mfChecked
				}
				_, _, _ = procCheckMenuItem.Call(parentH, cmdID, chkFlag)
			}
			modFlags := mfByCommand | mfString
			if !item.IsEnabled() {
				modFlags |= mfGrayed | mfDisabled
			}
			if chk, ok := item.(*CheckMenuItem); ok && chk.IsChecked() {
				modFlags |= mfChecked
			}
			label, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(formatWinMenuLabel(item.Text(), item.Accelerator()), "\x00", ""))
			_, _, _ = procModifyMenuW.Call(parentH, cmdID, modFlags, cmdID, uintptr(unsafe.Pointer(label)))
			if st.hwnd != 0 {
				_, _, _ = procDrawMenuBar.Call(st.hwnd)
				// The accelerator text may have changed; rebuild the window's table.
				if accels, aErr := windowAccelerators(st); aErr != nil {
					updateErr = aErr
				} else if aErr := winrt.SetWindowAccelerators(st.hwnd, menuAccelSource, accels); aErr != nil {
					updateErr = aErr
				}
			}
		}
		if st.hwnd != 0 {
			if err := winrt.RunOnWindowThread(st.hwnd, update); err != nil {
				continue // window already gone; its bar went with it
			}
		} else {
			update()
		}
	}
	return updateErr
}

func (b *windowsBackend) DestroyMenu(handle uintptr) error {
	if handle == 0 {
		return nil
	}
	b.mu.Lock()
	st, ok := b.byH[handle]
	if ok {
		b.forgetLocked(st)
		if st.hwnd != 0 && b.byHWND[st.hwnd] == st {
			delete(b.byHWND, st.hwnd)
		}
	}
	b.mu.Unlock()
	destroy := func() error {
		if r, _, err := procDestroyMenu.Call(handle); r == 0 {
			return fmt.Errorf("DestroyMenu(%#x): %v", handle, err)
		}
		return nil
	}
	if ok && st.hwnd != 0 {
		// A window bar is detached and destroyed on its window's UI thread: destroying
		// a menu that is still a window's bar leaves the window pointing at a freed handle.
		var destroyErr error
		runErr := winrt.RunOnWindowThread(st.hwnd, func() {
			if winrt.AttachedMenuBar(st.hwnd) == handle {
				if err := winrt.SetWindowMenuBar(st.hwnd, 0); err != nil {
					destroyErr = err
					return
				}
				if err := winrt.SetWindowAccelerators(st.hwnd, menuAccelSource, nil); err != nil {
					destroyErr = err
					return
				}
			}
			destroyErr = destroy()
		})
		if runErr == nil {
			return destroyErr
		}
		if !errors.Is(runErr, winrt.ErrNotGouriWindow) {
			return runErr
		}
		// The window is gone; DestroyWindow already freed its bar.
		return nil
	}
	// Menus that are not a window bar (popups, unattached menus) are built and
	// tracked on the plugin UI thread, so they are destroyed there too.
	ui, err := winui.Shared()
	if err != nil {
		return err
	}
	return ui.Call(destroy)
}

func formatWinMenuLabel(text, accel string) string {
	if accel == "" {
		return text
	}
	return text + "\t" + accel
}

const menuAccelSource = "menu"

// windowAccelerators builds the accelerator table entries for a menu bar instance
// (muda registers one per item with an accelerator). Predefined items are left out:
// their actions are the web view's own editing shortcuts, which already work there.
func windowAccelerators(st *windowsMenuState) ([]winrt.WindowAccelerator, error) {
	var out []winrt.WindowAccelerator
	for cmdID, it := range st.cmdToItem {
		if _, predefined := it.(*PredefinedMenuItem); predefined {
			continue
		}
		accel := strings.TrimSpace(it.Accelerator())
		if accel == "" {
			continue
		}
		parsed, err := winrt.ParseMenuAccelerator(accel)
		if err != nil {
			return nil, fmt.Errorf("menu item %q: %w", it.Text(), err)
		}
		out = append(out, winrt.WindowAccelerator{Accel: parsed, Cmd: uint16(cmdID)})
	}
	return out, nil
}

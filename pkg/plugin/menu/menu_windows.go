//go:build windows

package menu

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32DLL            = syscall.NewLazyDLL("user32.dll")
	procCreateMenu       = user32DLL.NewProc("CreateMenu")
	procCreatePopupMenu  = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32DLL.NewProc("AppendMenuW")
	procCheckMenuItem    = user32DLL.NewProc("CheckMenuItem")
	procEnableMenuItem   = user32DLL.NewProc("EnableMenuItem")
	procModifyMenuW      = user32DLL.NewProc("ModifyMenuW")
	procSetMenu          = user32DLL.NewProc("SetMenu")
	procDrawMenuBar      = user32DLL.NewProc("DrawMenuBar")
	procTrackPopupMenu   = user32DLL.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32DLL.NewProc("DestroyMenu")
	procGetActiveWindow  = user32DLL.NewProc("GetActiveWindow")
	procGetCursorPos     = user32DLL.NewProc("GetCursorPos")
	procSetForegroundWin = user32DLL.NewProc("SetForegroundWindow")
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
)

type winPoint struct {
	X int32
	Y int32
}

type windowsMenuState struct {
	menu       *Menu
	hMenu      uintptr
	isPopup    bool
	cmdToItem  map[uintptr]Item
	ridToCmd   map[uint64]uintptr
	ridToOwner map[uint64]uintptr
	nextCmdID  uintptr
}

type windowsBackend struct {
	mu     sync.RWMutex
	states map[*Menu]*windowsMenuState
	byH    map[uintptr]*windowsMenuState
}

var (
	sharedWinBackendOnce sync.Once
	sharedWinBackend     *windowsBackend
)

func defaultBackend() Backend {
	sharedWinBackendOnce.Do(func() {
		sharedWinBackend = &windowsBackend{
			states: make(map[*Menu]*windowsMenuState),
			byH:    make(map[uintptr]*windowsMenuState),
		}
	})
	return sharedWinBackend
}

func (b *windowsBackend) SyncMenu(m *Menu) (uintptr, error) {
	return b.buildMenu(m, true)
}

func (b *windowsBackend) buildMenu(m *Menu, popup bool) (uintptr, error) {
	if m == nil {
		return 0, fmt.Errorf("menu must not be nil")
	}
	var hMenu uintptr
	var err error
	if popup {
		hMenu, _, err = procCreatePopupMenu.Call()
	} else {
		hMenu, _, err = procCreateMenu.Call()
	}
	if hMenu == 0 {
		return 0, fmt.Errorf("create win32 menu: %v", err)
	}

	state := &windowsMenuState{
		menu:       m,
		hMenu:      hMenu,
		isPopup:    popup,
		cmdToItem:  make(map[uintptr]Item),
		ridToCmd:   make(map[uint64]uintptr),
		ridToOwner: make(map[uint64]uintptr),
		nextCmdID:  1000,
	}
	b.populateWinMenu(hMenu, m.Items(), state)

	b.mu.Lock()
	old := b.states[m]
	b.states[m] = state
	b.byH[hMenu] = state
	if old != nil && old.hMenu != 0 && old.hMenu != hMenu {
		delete(b.byH, old.hMenu)
	}
	b.mu.Unlock()

	if old != nil && old.hMenu != 0 {
		_, _, _ = procDestroyMenu.Call(old.hMenu)
	}
	return hMenu, nil
}

func (b *windowsBackend) populateWinMenu(parent uintptr, items []Item, state *windowsMenuState) {
	for _, it := range items {
		if it == nil {
			continue
		}
		switch v := it.(type) {
		case *PredefinedMenuItem:
			if v.Predefined() == PredefinedSeparator {
				_, _, _ = procAppendMenuW.Call(parent, mfSeparator, 0, 0)
				continue
			}
			cmdID := state.nextCmdID
			state.nextCmdID++
			flags := mfString
			if !v.IsEnabled() {
				flags |= mfGrayed | mfDisabled
			}
			label := formatWinMenuLabel(v.Text(), v.Accelerator())
			_, _, _ = procAppendMenuW.Call(parent, flags, cmdID, uintptr(unsafe.Pointer(winUTF16Ptr(label))))
			state.cmdToItem[cmdID] = v
			state.ridToCmd[v.RID()] = cmdID
			state.ridToOwner[v.RID()] = parent

		case *Submenu:
			subH, _, _ := procCreatePopupMenu.Call()
			if subH == 0 {
				continue
			}
			b.populateWinMenu(subH, v.Items(), state)
			flags := mfPopup | mfString
			if !v.IsEnabled() {
				flags |= mfGrayed | mfDisabled
			}
			_, _, _ = procAppendMenuW.Call(parent, flags, subH, uintptr(unsafe.Pointer(winUTF16Ptr(v.Text()))))
			state.ridToCmd[v.RID()] = subH
			state.ridToOwner[v.RID()] = parent

		case *CheckMenuItem:
			cmdID := state.nextCmdID
			state.nextCmdID++
			flags := mfString
			if !v.IsEnabled() {
				flags |= mfGrayed | mfDisabled
			}
			if v.IsChecked() {
				flags |= mfChecked
			}
			label := formatWinMenuLabel(v.Text(), v.Accelerator())
			_, _, _ = procAppendMenuW.Call(parent, flags, cmdID, uintptr(unsafe.Pointer(winUTF16Ptr(label))))
			state.cmdToItem[cmdID] = v
			state.ridToCmd[v.RID()] = cmdID
			state.ridToOwner[v.RID()] = parent

		case *MenuItem:
			cmdID := state.nextCmdID
			state.nextCmdID++
			flags := mfString
			if !v.IsEnabled() {
				flags |= mfGrayed | mfDisabled
			}
			label := formatWinMenuLabel(v.Text(), v.Accelerator())
			_, _, _ = procAppendMenuW.Call(parent, flags, cmdID, uintptr(unsafe.Pointer(winUTF16Ptr(label))))
			state.cmdToItem[cmdID] = v
			state.ridToCmd[v.RID()] = cmdID
			state.ridToOwner[v.RID()] = parent
		}
	}
}

func (b *windowsBackend) SetAsAppMenu(m *Menu) error {
	return b.SetAsWindowMenu(m, "")
}

func (b *windowsBackend) SetAsWindowMenu(m *Menu, _ string) error {
	hMenu, err := b.buildMenu(m, false)
	if err != nil {
		return err
	}
	hwnd, _, _ := procGetActiveWindow.Call()
	if hwnd != 0 {
		_, _, _ = procSetMenu.Call(hwnd, hMenu)
		_, _, _ = procDrawMenuBar.Call(hwnd)
	}
	return nil
}

func (b *windowsBackend) Popup(m *Menu, _ string, pos *PopupPosition) error {
	hMenu, err := b.buildMenu(m, true)
	if err != nil {
		return err
	}
	hwnd, _, _ := procGetActiveWindow.Call()
	var pt winPoint
	if pos != nil {
		pt.X = int32(pos.X)
		pt.Y = int32(pos.Y)
	} else {
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	}
	if hwnd != 0 {
		_, _, _ = procSetForegroundWin.Call(hwnd)
	}
	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmReturnCmd|tpmRightBtn,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	if cmd != 0 {
		b.DispatchCommand(hMenu, cmd)
	}
	return nil
}

// DispatchCommand routes a Win32 TrackPopupMenu/WM_COMMAND command ID to the owning Menu.
func (b *windowsBackend) DispatchCommand(hMenu, cmdID uintptr) {
	b.mu.RLock()
	state := b.byH[hMenu]
	b.mu.RUnlock()
	if state == nil {
		return
	}
	if it, ok := state.cmdToItem[cmdID]; ok && it != nil {
		go state.menu.DispatchClick(it.ID())
	}
}

func (b *windowsBackend) UpdateItem(item Item) error {
	if item == nil {
		return nil
	}
	owner := item.ownerMenu()
	if owner == nil {
		return nil
	}
	b.mu.RLock()
	state := b.states[owner]
	b.mu.RUnlock()
	if state == nil {
		return nil
	}
	cmdID, ok := state.ridToCmd[item.RID()]
	if !ok {
		return nil
	}
	parentH := state.ridToOwner[item.RID()]
	if parentH == 0 {
		parentH = state.hMenu
	}

	enableFlag := mfByCommand | mfEnabled
	if !item.IsEnabled() {
		enableFlag = mfByCommand | mfGrayed | mfDisabled
	}
	_, _, _ = procEnableMenuItem.Call(parentH, cmdID, enableFlag)

	if chk, ok := item.(*CheckMenuItem); ok {
		chkFlag := mfByCommand | mfUnchecked
		if chk.IsChecked() {
			chkFlag = mfByCommand | mfChecked
		}
		_, _, _ = procCheckMenuItem.Call(parentH, cmdID, chkFlag)
	}

	label := formatWinMenuLabel(item.Text(), item.Accelerator())
	modFlags := mfByCommand | mfString
	if !item.IsEnabled() {
		modFlags |= mfGrayed | mfDisabled
	}
	if chk, ok := item.(*CheckMenuItem); ok && chk.IsChecked() {
		modFlags |= mfChecked
	}
	_, _, _ = procModifyMenuW.Call(parentH, cmdID, modFlags, cmdID, uintptr(unsafe.Pointer(winUTF16Ptr(label))))
	return nil
}

func (b *windowsBackend) DestroyMenu(handle uintptr) error {
	if handle == 0 {
		return nil
	}
	b.mu.Lock()
	if state, ok := b.byH[handle]; ok {
		delete(b.byH, handle)
		if b.states[state.menu] == state {
			delete(b.states, state.menu)
		}
	}
	b.mu.Unlock()
	_, _, _ = procDestroyMenu.Call(handle)
	return nil
}

func formatWinMenuLabel(text, accel string) string {
	if accel == "" {
		return text
	}
	return text + "\t" + accel
}

func winUTF16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

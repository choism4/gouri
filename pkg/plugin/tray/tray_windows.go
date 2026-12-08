//go:build windows

package tray

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/pkg/plugin/menu"
)

var (
	shell32DLL          = syscall.NewLazyDLL("shell32.dll")
	user32DLL           = syscall.NewLazyDLL("user32.dll")
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procShellNotifyIcon = shell32DLL.NewProc("Shell_NotifyIconW")
	procTrackPopupMenu  = user32DLL.NewProc("TrackPopupMenu")
	procGetCursorPos    = user32DLL.NewProc("GetCursorPos")
	procSetForeground   = user32DLL.NewProc("SetForegroundWindow")
	procCreateWindowExW = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow   = user32DLL.NewProc("DestroyWindow")
	procLoadIconW       = user32DLL.NewProc("LoadIconW")
	procGetModuleHandle = kernel32DLL.NewProc("GetModuleHandleW")
)

const (
	nimAdd    uintptr = 0x00000000
	nimModify uintptr = 0x00000001
	nimDelete uintptr = 0x00000002

	nifMessage uint32 = 0x00000001
	nifIcon    uint32 = 0x00000002
	nifTip     uint32 = 0x00000004
	nifState   uint32 = 0x00000008

	nisHidden uint32 = 0x00000001

	wmApp          uint32  = 0x8000
	wmTrayCallback uint32  = wmApp + 42
	hwndMessage    uintptr = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	idiApplication uintptr = 32512
	tpmReturnCmd   uintptr = 0x0100
	tpmRightButton uintptr = 0x0002
)

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type windowsTrayState struct {
	uid     uint32
	hwnd    uintptr
	icon    *TrayIcon
	menu    *menu.Menu
	nid     notifyIconDataW
	visible bool
}

type windowsBackend struct {
	mu      sync.RWMutex
	nextUID atomic.Uint32
	states  map[uintptr]*windowsTrayState
}

var (
	sharedWinBackendOnce sync.Once
	sharedWinBackend     *windowsBackend
)

func defaultBackend() Backend {
	sharedWinBackendOnce.Do(func() {
		sharedWinBackend = &windowsBackend{
			states: make(map[uintptr]*windowsTrayState),
		}
	})
	return sharedWinBackend
}

func (b *windowsBackend) Create(icon *TrayIcon) (uintptr, error) {
	if icon == nil {
		return 0, fmt.Errorf("tray icon must not be nil")
	}
	uid := b.nextUID.Add(1)
	hInst, _, _ := procGetModuleHandle.Call(0)
	clsPtr, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsPtr)),
		0,
		0,
		0, 0, 0, 0,
		hwndMessage,
		0,
		hInst,
		0,
	)

	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = uid
	nid.UFlags = nifMessage | nifIcon | nifTip | nifState
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = hIcon
	copyUTF16Fixed(nid.SzTip[:], icon.Tooltip())
	nid.DwStateMask = nisHidden
	if !icon.IsVisible() {
		nid.DwState = nisHidden
	}

	_, _, _ = procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

	handle := uintptr(uid)
	b.mu.Lock()
	b.states[handle] = &windowsTrayState{
		uid:     uid,
		hwnd:    hwnd,
		icon:    icon,
		menu:    icon.Menu(),
		nid:     nid,
		visible: icon.IsVisible(),
	}
	b.mu.Unlock()
	return handle, nil
}

func (b *windowsBackend) SetTitle(_ uintptr, _ string) error {
	// Windows notification area icons do not display inline title text.
	return nil
}

func (b *windowsBackend) SetTooltip(handle uintptr, tooltip string) error {
	b.mu.Lock()
	st := b.states[handle]
	if st == nil {
		b.mu.Unlock()
		return nil
	}
	st.nid.UFlags = nifTip
	copyUTF16Fixed(st.nid.SzTip[:], tooltip)
	nid := st.nid
	b.mu.Unlock()
	_, _, _ = procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	return nil
}

func (b *windowsBackend) SetIcon(_ uintptr, _ []byte, _ bool) error {
	return nil
}

func (b *windowsBackend) SetIconAsTemplate(_ uintptr, _ bool) error {
	return nil
}

func (b *windowsBackend) SetMenu(handle uintptr, m *menu.Menu) error {
	b.mu.Lock()
	if st := b.states[handle]; st != nil {
		st.menu = m
	}
	b.mu.Unlock()
	return nil
}

// PopupMenu displays the tray icon's attached menu via TrackPopupMenu at the current cursor position.
func (b *windowsBackend) PopupMenu(handle uintptr) error {
	b.mu.RLock()
	st := b.states[handle]
	b.mu.RUnlock()
	if st == nil || st.menu == nil {
		return nil
	}
	hMenu, err := st.menu.NativeHandle()
	if err != nil || hMenu == 0 {
		return err
	}
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if st.hwnd != 0 {
		_, _, _ = procSetForeground.Call(st.hwnd)
	}
	_, _, _ = procTrackPopupMenu.Call(
		hMenu,
		tpmReturnCmd|tpmRightButton,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		st.hwnd,
		0,
	)
	return nil
}

func (b *windowsBackend) SetVisible(handle uintptr, visible bool) error {
	b.mu.Lock()
	st := b.states[handle]
	if st == nil {
		b.mu.Unlock()
		return nil
	}
	st.visible = visible
	st.nid.UFlags = nifState
	st.nid.DwStateMask = nisHidden
	if visible {
		st.nid.DwState = 0
	} else {
		st.nid.DwState = nisHidden
	}
	nid := st.nid
	b.mu.Unlock()
	_, _, _ = procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	return nil
}

func (b *windowsBackend) Remove(handle uintptr) error {
	b.mu.Lock()
	st := b.states[handle]
	delete(b.states, handle)
	b.mu.Unlock()
	if st == nil {
		return nil
	}
	nid := st.nid
	_, _, _ = procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	if st.hwnd != 0 {
		_, _, _ = procDestroyWindow.Call(st.hwnd)
	}
	return nil
}

func copyUTF16Fixed(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	if len(dst) == 0 || s == "" {
		return
	}
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst, encoded)
}

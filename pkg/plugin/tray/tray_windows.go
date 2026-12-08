//go:build windows

package tray

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"  // decode GIF tray icons
	_ "image/jpeg" // decode JPEG tray icons
	_ "image/png"  // decode PNG tray icons (the format Tauri passes)
	"log/slog"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/runtime/windows/winui"
)

var (
	shell32DLL                 = syscall.NewLazyDLL("shell32.dll")
	user32DLL                  = syscall.NewLazyDLL("user32.dll")
	procShellNotifyIcon        = shell32DLL.NewProc("Shell_NotifyIconW")
	procShellNotifyIconGetRect = shell32DLL.NewProc("Shell_NotifyIconGetRect")
	procTrackPopupMenu         = user32DLL.NewProc("TrackPopupMenu")
	procGetCursorPos           = user32DLL.NewProc("GetCursorPos")
	procSetForeground          = user32DLL.NewProc("SetForegroundWindow")
	procPostMessageW           = user32DLL.NewProc("PostMessageW")
	procLoadIconW              = user32DLL.NewProc("LoadIconW")
	procCreateIcon             = user32DLL.NewProc("CreateIcon")
	procDestroyIcon            = user32DLL.NewProc("DestroyIcon")
	procSetTimer               = user32DLL.NewProc("SetTimer")
	procKillTimer              = user32DLL.NewProc("KillTimer")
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

	wmNull          = 0x0000
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmRButtonDblClk = 0x0206
	wmMButtonDown   = 0x0207
	wmMButtonUp     = 0x0208
	wmMButtonDblClk = 0x0209

	// wmTrayCallback is the notify-icon callback message on the plugin UI window.
	wmTrayCallback uint32 = 0x8000 + 42 // WM_APP + 42

	idiApplication uintptr = 32512
	tpmReturnCmd   uintptr = 0x0100
	tpmRightButton uintptr = 0x0002

	// Leave detection polls the cursor against the icon rect, like tray-icon does:
	// the shell sends no mouse-leave notification for legacy notify icons.
	trayLeaveTimerBase = 0x54520000
	trayLeavePollMS    = 100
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

type notifyIconIdentifier struct {
	CbSize   uint32
	HWnd     uintptr
	UID      uint32
	GuidItem [16]byte
}

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type windowsTrayState struct {
	uid       uint32
	icon      *TrayIcon
	menu      *menu.Menu
	tooltip   string
	hIcon     uintptr
	ownsIcon  bool
	visible   bool
	hovering  bool
	addedToOS bool
}

// windowsBackend drives Shell_NotifyIconW from the plugin UI thread, whose hidden
// window receives the icon's callback messages and the TaskbarCreated broadcast.
type windowsBackend struct {
	mu      sync.Mutex
	nextUID uint32
	states  map[uintptr]*windowsTrayState

	once  sync.Once
	ui    *winui.Thread
	uiErr error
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

func (b *windowsBackend) thread() (*winui.Thread, error) {
	b.once.Do(func() {
		b.ui, b.uiErr = winui.Shared()
		if b.uiErr != nil {
			return
		}
		b.ui.AddHandler(wmTrayCallback, func(_ uintptr, _ uint32, wParam, lParam uintptr) (uintptr, bool) {
			b.onCallback(uint32(wParam), uint32(lParam))
			return 0, true
		})
		b.ui.AddHandler(wmTimer, func(_ uintptr, _ uint32, wParam, _ uintptr) (uintptr, bool) {
			if wParam < trayLeaveTimerBase || wParam >= trayLeaveTimerBase+0x10000 {
				return 0, false
			}
			b.onLeavePoll(uint32(wParam - trayLeaveTimerBase))
			return 0, true
		})
		// Explorer restarts (crash, update, sign-in race) drop every notify icon and
		// broadcast "TaskbarCreated"; icons must be added again (tray-icon does too).
		if msg, err := winui.RegisterWindowMessage("TaskbarCreated"); err == nil {
			b.ui.AddHandler(msg, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) {
				b.readdAll()
				return 0, false
			})
		}
	})
	return b.ui, b.uiErr
}

func (b *windowsBackend) buildNID(st *windowsTrayState, flags uint32) notifyIconDataW {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = b.ui.HWND()
	nid.UID = st.uid
	nid.UFlags = flags
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = st.hIcon
	copyUTF16Fixed(nid.SzTip[:], st.tooltip)
	nid.DwStateMask = nisHidden
	if !st.visible {
		nid.DwState = nisHidden
	}
	return nid
}

func shellNotifyIcon(op uintptr, nid *notifyIconDataW) error {
	r1, _, err := procShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(nid)))
	if r1 == 0 {
		names := map[uintptr]string{nimAdd: "NIM_ADD", nimModify: "NIM_MODIFY", nimDelete: "NIM_DELETE"}
		return fmt.Errorf("Shell_NotifyIconW(%s): %v", names[op], err)
	}
	return nil
}

func (b *windowsBackend) Create(icon *TrayIcon) (uintptr, error) {
	if icon == nil {
		return 0, fmt.Errorf("tray icon must not be nil")
	}
	ui, err := b.thread()
	if err != nil {
		return 0, err
	}
	hIcon, owns, err := iconHandleFromBytes(icon.Icon())
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	b.nextUID++
	st := &windowsTrayState{
		uid:      b.nextUID,
		icon:     icon,
		menu:     icon.Menu(),
		tooltip:  icon.Tooltip(),
		hIcon:    hIcon,
		ownsIcon: owns,
		visible:  icon.IsVisible(),
	}
	handle := uintptr(st.uid)
	b.states[handle] = st
	b.mu.Unlock()

	err = ui.Call(func() error {
		nid := b.buildNID(st, nifMessage|nifIcon|nifTip|nifState)
		if err := shellNotifyIcon(nimAdd, &nid); err != nil {
			return err
		}
		st.addedToOS = true
		return nil
	})
	if err != nil {
		b.mu.Lock()
		delete(b.states, handle)
		b.mu.Unlock()
		if owns {
			_, _, _ = procDestroyIcon.Call(hIcon)
		}
		return 0, err
	}
	return handle, nil
}

func (b *windowsBackend) lookup(handle uintptr) (*windowsTrayState, error) {
	b.mu.Lock()
	st := b.states[handle]
	b.mu.Unlock()
	if st == nil {
		return nil, fmt.Errorf("tray icon handle %d is not registered", handle)
	}
	return st, nil
}

// SetTitle is a no-op: Windows notification-area icons have no title text
// (tauri's set_title is macOS/Linux only).
func (b *windowsBackend) SetTitle(_ uintptr, _ string) error {
	return nil
}

func (b *windowsBackend) SetTooltip(handle uintptr, tooltip string) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	st, err := b.lookup(handle)
	if err != nil {
		return err
	}
	return ui.Call(func() error {
		st.tooltip = tooltip
		nid := b.buildNID(st, nifTip)
		return shellNotifyIcon(nimModify, &nid)
	})
}

func (b *windowsBackend) SetIcon(handle uintptr, imgBytes []byte, _ bool) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	st, err := b.lookup(handle)
	if err != nil {
		return err
	}
	hIcon, owns, err := iconHandleFromBytes(imgBytes)
	if err != nil {
		return err
	}
	return ui.Call(func() error {
		oldIcon, oldOwned := st.hIcon, st.ownsIcon
		st.hIcon, st.ownsIcon = hIcon, owns
		nid := b.buildNID(st, nifIcon)
		if err := shellNotifyIcon(nimModify, &nid); err != nil {
			st.hIcon, st.ownsIcon = oldIcon, oldOwned
			if owns {
				_, _, _ = procDestroyIcon.Call(hIcon)
			}
			return err
		}
		if oldOwned && oldIcon != 0 {
			_, _, _ = procDestroyIcon.Call(oldIcon)
		}
		return nil
	})
}

// SetIconAsTemplate is a no-op: template images are a macOS concept.
func (b *windowsBackend) SetIconAsTemplate(_ uintptr, _ bool) error {
	return nil
}

func (b *windowsBackend) SetMenu(handle uintptr, m *menu.Menu) error {
	st, err := b.lookup(handle)
	if err != nil {
		return err
	}
	b.mu.Lock()
	st.menu = m
	b.mu.Unlock()
	return nil
}

func (b *windowsBackend) SetVisible(handle uintptr, visible bool) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	st, err := b.lookup(handle)
	if err != nil {
		return err
	}
	return ui.Call(func() error {
		st.visible = visible
		nid := b.buildNID(st, nifState)
		return shellNotifyIcon(nimModify, &nid)
	})
}

func (b *windowsBackend) Remove(handle uintptr) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	b.mu.Lock()
	st := b.states[handle]
	delete(b.states, handle)
	b.mu.Unlock()
	if st == nil {
		return nil
	}
	return ui.Call(func() error {
		_, _, _ = procKillTimer.Call(ui.HWND(), trayLeaveTimerBase+uintptr(st.uid))
		var delErr error
		if st.addedToOS {
			nid := b.buildNID(st, 0)
			delErr = shellNotifyIcon(nimDelete, &nid)
			st.addedToOS = false
		}
		if st.ownsIcon && st.hIcon != 0 {
			_, _, _ = procDestroyIcon.Call(st.hIcon)
			st.hIcon = 0
		}
		return delErr
	})
}

// readdAll runs on the UI thread after Explorer restarted.
func (b *windowsBackend) readdAll() {
	b.mu.Lock()
	states := make([]*windowsTrayState, 0, len(b.states))
	for _, st := range b.states {
		states = append(states, st)
	}
	b.mu.Unlock()
	for _, st := range states {
		nid := b.buildNID(st, nifMessage|nifIcon|nifTip|nifState)
		if shellNotifyIcon(nimAdd, &nid) == nil {
			st.addedToOS = true
			continue
		}
		// The broadcast also reaches us when the shell kept the icon (e.g. a DPI
		// change re-creates the taskbar); then refresh it instead.
		st.addedToOS = shellNotifyIcon(nimModify, &nid) == nil
	}
}

func (b *windowsBackend) stateByUID(uid uint32) *windowsTrayState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.states[uintptr(uid)]
}

// onCallback runs on the UI thread for the notify icon's callback message.
func (b *windowsBackend) onCallback(uid uint32, mouseMsg uint32) {
	st := b.stateByUID(uid)
	if st == nil || st.icon == nil {
		return
	}
	icon := st.icon
	switch mouseMsg {
	case wmMouseMove:
		if !st.hovering {
			st.hovering = true
			go icon.dispatchEvent(Event{ID: icon.ID(), Type: EventEnter})
			_, _, _ = procSetTimer.Call(b.ui.HWND(), trayLeaveTimerBase+uintptr(uid), trayLeavePollMS, 0)
		}
		go icon.dispatchEvent(Event{ID: icon.ID(), Type: EventMove})
	case wmLButtonDown:
		go icon.DispatchClick("Left", "Down")
	case wmRButtonDown:
		go icon.DispatchClick("Right", "Down")
	case wmMButtonDown:
		go icon.DispatchClick("Middle", "Down")
	case wmMButtonUp:
		go icon.DispatchClick("Middle", "Up")
	case wmLButtonDblClk:
		go icon.dispatchEvent(Event{ID: icon.ID(), Type: EventDoubleClick, Button: "Left"})
	case wmRButtonDblClk:
		go icon.dispatchEvent(Event{ID: icon.ID(), Type: EventDoubleClick, Button: "Right"})
	case wmMButtonDblClk:
		go icon.dispatchEvent(Event{ID: icon.ID(), Type: EventDoubleClick, Button: "Middle"})
	case wmLButtonUp:
		go icon.DispatchClick("Left", "Up")
		icon.mu.RLock()
		onLeft := icon.menuOnLeftClick
		icon.mu.RUnlock()
		if onLeft {
			b.showMenu(st)
		}
	case wmRButtonUp:
		go icon.DispatchClick("Right", "Up")
		b.showMenu(st)
	}
}

func (b *windowsBackend) onLeavePoll(uid uint32) {
	st := b.stateByUID(uid)
	if st == nil {
		_, _, _ = procKillTimer.Call(b.ui.HWND(), trayLeaveTimerBase+uintptr(uid))
		return
	}
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	id := notifyIconIdentifier{HWnd: b.ui.HWND(), UID: uid}
	id.CbSize = uint32(unsafe.Sizeof(id))
	var rc winRect
	hr, _, _ := procShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&rc)))
	inside := int32(hr) >= 0 && pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom
	if inside {
		return
	}
	_, _, _ = procKillTimer.Call(b.ui.HWND(), trayLeaveTimerBase+uintptr(uid))
	st.hovering = false
	if st.icon != nil {
		go st.icon.dispatchEvent(Event{ID: st.icon.ID(), Type: EventLeave})
	}
}

// showMenu runs on the UI thread. The owner must be foreground while the menu is
// open, and a message must be posted after it closes, or the menu does not dismiss
// when the user clicks elsewhere (Microsoft KB 135788).
func (b *windowsBackend) showMenu(st *windowsTrayState) {
	b.mu.Lock()
	m := st.menu
	b.mu.Unlock()
	if m == nil {
		return
	}
	hMenu, err := m.NativeHandle()
	if err != nil || hMenu == 0 {
		slog.Error("tray_menu_build_failed", "error", fmt.Sprint(err))
		return
	}
	hwnd := b.ui.HWND()
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForeground.Call(hwnd)
	menu.TrackNativePopup(hMenu, func() uintptr {
		cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmReturnCmd|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
		_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
		return cmd
	})
}

// iconHandleFromBytes converts encoded image bytes into an HICON. Empty input
// selects the stock application icon (not owned, never destroyed).
func iconHandleFromBytes(data []byte) (hIcon uintptr, owned bool, err error) {
	if len(data) == 0 {
		h, _, callErr := procLoadIconW.Call(0, idiApplication)
		if h == 0 {
			return 0, false, fmt.Errorf("LoadIconW(IDI_APPLICATION): %v", callErr)
		}
		return h, false, nil
	}
	img, _, decErr := image.Decode(bytes.NewReader(data))
	if decErr != nil {
		return 0, false, fmt.Errorf("tray icon: decode image: %w", decErr)
	}
	bgra, andMask, w, h := IconBitsFromImage(img)
	hi, _, callErr := procCreateIcon.Call(
		0,
		uintptr(w),
		uintptr(h),
		1,
		32,
		uintptr(unsafe.Pointer(&andMask[0])),
		uintptr(unsafe.Pointer(&bgra[0])),
	)
	if hi == 0 {
		return 0, false, fmt.Errorf("CreateIcon(%dx%d): %v", w, h, callErr)
	}
	return hi, true, nil
}

// IconBitsFromImage converts img into CreateIcon inputs: top-down 32-bpp BGRA color
// bits with straight alpha, and a 1-bpp AND mask (WORD-aligned rows) that marks fully
// transparent pixels.
func IconBitsFromImage(img image.Image) (bgra, andMask []byte, w, h int) {
	bounds := img.Bounds()
	w, h = bounds.Dx(), bounds.Dy()
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	bgra = make([]byte, w*h*4)
	stride := ((w + 15) / 16) * 2
	andMask = make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := rgba.PixOffset(x, y)
			r, g, bl, a := rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3]
			o := (y*w + x) * 4
			bgra[o], bgra[o+1], bgra[o+2], bgra[o+3] = bl, g, r, a
			if a == 0 {
				andMask[y*stride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	return bgra, andMask, w, h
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

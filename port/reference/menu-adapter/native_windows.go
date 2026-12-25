// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"fmt"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

const perWindow = true

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	findWindow      = user32.NewProc("FindWindowW")
	getMenu         = user32.NewProc("GetMenu")
	getSubMenu      = user32.NewProc("GetSubMenu")
	getMenuItemID   = user32.NewProc("GetMenuItemID")
	getMenuState    = user32.NewProc("GetMenuState")
	postMessage     = user32.NewProc("PostMessageW")
	setFocus        = user32.NewProc("SetFocus")
	getForeground   = user32.NewProc("GetForegroundWindow")
	setForeground   = user32.NewProc("SetForegroundWindow")
	setWindowPos    = user32.NewProc("SetWindowPos")
	getWindowRect   = user32.NewProc("GetWindowRect")
	isWindowVisible = user32.NewProc("IsWindowVisible")
	findWindowEx    = user32.NewProc("FindWindowExW")
	windowFromPoint = user32.NewProc("WindowFromPoint")
	getClassName    = user32.NewProc("GetClassNameW")
	getWindowText   = user32.NewProc("InternalGetWindowText") // asks the window itself nothing, so it cannot hang
	getWindowThread = user32.NewProc("GetWindowThreadProcessId")
	getGUIThread    = user32.NewProc("GetGUIThreadInfo")
	getAncestor     = user32.NewProc("GetAncestor")
	queryImageName  = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
	notifyIconRect  = syscall.NewLazyDLL("shell32.dll").NewProc("Shell_NotifyIconGetRect")
)

type native struct{ app application }

func window(class, title string) uintptr {
	pointer := func(s string) *uint16 {
		if s == "" {
			return nil
		}
		p, _ := syscall.UTF16PtrFromString(s)
		return p
	}
	h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(pointer(class))), uintptr(unsafe.Pointer(pointer(title))))
	return h
}

func submenu(title string) (hwnd, sub uintptr) {
	hwnd = window("", title)
	bar, _, _ := getMenu.Call(hwnd)
	sub, _, _ = getSubMenu.Call(bar, 0)
	return hwnd, sub
}

// click sends what Windows sends for a click on an item of the bar.
func (native) click(title string, position int) error {
	hwnd, sub := submenu(title)
	id, _, _ := getMenuItemID.Call(sub, uintptr(position))
	if hwnd == 0 || sub == 0 || uint32(id) == ^uint32(0) {
		return fmt.Errorf("window %#x, submenu %#x, item %#x", hwnd, sub, id)
	}
	postMessage.Call(hwnd, 0x0111, id&0xFFFF, 0)
	return nil
}

func (native) checked(title string, position int) bool {
	_, sub := submenu(title)
	state, _, _ := getMenuState.Call(sub, uintptr(position), 0x400)
	return state&8 != 0
}

// describe names a window, its owner and what its thread is doing.
func describe(hwnd uintptr) string {
	if hwnd == 0 {
		return "no window"
	}
	var class, text, image [260]uint16
	getClassName.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	getWindowText.Call(hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
	var process uint32
	thread, _, _ := getWindowThread.Call(hwnd, uintptr(unsafe.Pointer(&process)))
	name := "?"
	const queryLimitedInformation = 0x1000
	if h, err := syscall.OpenProcess(queryLimitedInformation, false, process); err == nil {
		size := uint32(len(image))
		if ok, _, _ := queryImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&image[0])), uintptr(unsafe.Pointer(&size))); ok != 0 {
			name = filepath.Base(syscall.UTF16ToString(image[:]))
		}
		_ = syscall.CloseHandle(h)
	}
	info := struct {
		size, flags                                        uint32
		active, focus, capture, menuOwner, moveSize, caret uintptr
		rect                                               [4]int32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	getGUIThread.Call(thread, uintptr(unsafe.Pointer(&info)))
	var r [4]int32
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return fmt.Sprintf("%#x class %q title %q of %s (%d) at %v, thread flags %#x, capture %#x, menu of %#x",
		hwnd, syscall.UTF16ToString(class[:]), syscall.UTF16ToString(text[:]), name, process, r, info.flags, info.capture, info.menuOwner)
}

// front describes the window in front, and an open menu of any program.
func front() string {
	hwnd, _, _ := getForeground.Call()
	s := describe(hwnd)
	if popup := window("#32768", ""); popup != 0 {
		if visible, _, _ := isWindowVisible.Call(popup); visible != 0 {
			s += "; an open menu " + describe(popup)
		}
	}
	return s
}

// toFront brings the window in front for the first time. A menu or a flyout of the taskbar can take the first click
// away. It clicks again so that the later steps say something, but the first refusal stays an error.
func (n native) toFront(title string, in osinput.Injector) error {
	var refused error
	for range 3 {
		before := front()
		err := n.focusPage(title, in)
		if err == nil {
			break
		}
		err = fmt.Errorf("before the click %s; after it %w", before, err)
		if refused == nil {
			refused = err
		} else {
			fmt.Println("to the front again:", err)
		}
	}
	return refused
}

// focusPage clicks into the page, as a person does.
func (native) focusPage(title string, in osinput.Injector) error {
	hwnd := window("", title)
	if ok, _, _ := setForeground.Call(hwnd); ok == 0 {
		// Windows can refuse it to a program that a script has started, and then opens its window behind the one in
		// front. On Server 2022 that is the console of the runner, which got the click. The order needs no right.
		for _, after := range []uintptr{^uintptr(0) /* HWND_TOPMOST */, ^uintptr(1) /* HWND_NOTOPMOST */} {
			setWindowPos.Call(hwnd, after, 0, 0, 0, 0, 0x13) // SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
		}
	}
	var r [4]int32
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	x, y := (r[0]+r[2])/2, (r[1]+3*r[3])/4
	under, _, _ := windowFromPoint.Call(uintptr(uint32(x)) | uintptr(uint32(y))<<32)
	err := in.Click(osinput.Left, float64(x), float64(y), 1)
	time.Sleep(400 * time.Millisecond)
	if now, _, _ := getForeground.Call(); err == nil && now != hwnd {
		root, _, _ := getAncestor.Call(under, 2)
		err = fmt.Errorf("the window in front is %s, not %#x; the click went to %s", front(), hwnd, describe(root))
	}
	return err
}

// focusFrame takes the keys away from the page.
func (n native) focusFrame(title string) bool {
	n.app.main(func() { setFocus.Call(window("", title)) })
	time.Sleep(300 * time.Millisecond)
	return true
}

func (native) popupOpen() bool {
	visible, _, _ := isWindowVisible.Call(window("#32768", ""))
	return visible != 0
}

func (n native) trayShown() bool { _, _, ok := n.trayPlace(); return ok }

func (n native) trayState() string {
	x, y, ok := n.trayPlace()
	return fmt.Sprintf("the shell has it at %g,%g, %t", x, y, ok)
}

// trayPlace is the middle of the tray icon. Its window is hidden and belongs to the backend.
func (native) trayPlace() (x, y float64, ok bool) {
	type identifier struct {
		size   uint32
		window uintptr
		id     uint32
		guid   [16]byte
	}
	for _, class := range []string{"tray_icon_app", "GouriPluginUIThread"} {
		name, _ := syscall.UTF16PtrFromString(class)
		for _, parent := range []uintptr{0, ^uintptr(2)} { // HWND_MESSAGE is -3
			hwnd := uintptr(0)
			for {
				if hwnd, _, _ = findWindowEx.Call(parent, hwnd, uintptr(unsafe.Pointer(name)), 0); hwnd == 0 {
					break
				}
				for id := range uint32(64) {
					i := identifier{window: hwnd, id: id}
					i.size = uint32(unsafe.Sizeof(i))
					var r [4]int32
					if hr, _, _ := notifyIconRect.Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&r))); hr == 0 && r[2] > r[0] {
						return float64(r[0]+r[2]) / 2, float64(r[1]+r[3]) / 2, true
					}
				}
			}
		}
	}
	return 0, 0, false
}

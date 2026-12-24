// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"fmt"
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
	getWindowRect   = user32.NewProc("GetWindowRect")
	isWindowVisible = user32.NewProc("IsWindowVisible")
	findWindowEx    = user32.NewProc("FindWindowExW")
	notifyIconRect  = syscall.NewLazyDLL("shell32.dll").NewProc("Shell_NotifyIconGetRect")
)

type native struct{ app application }

func window(class, title string) uintptr {
	pointer := func(s string) uintptr {
		if s == "" {
			return 0
		}
		p, _ := syscall.UTF16PtrFromString(s)
		return uintptr(unsafe.Pointer(p))
	}
	h, _, _ := findWindow.Call(pointer(class), pointer(title))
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

// focusPage clicks into the page, as a person does.
func (native) focusPage(title string, in osinput.Injector) error {
	hwnd := window("", title)
	setForeground.Call(hwnd)
	var r [4]int32
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	err := in.Click(osinput.Left, float64(r[0]+r[2])/2, float64(r[1]+3*r[3])/4, 1)
	time.Sleep(400 * time.Millisecond)
	if front, _, _ := getForeground.Call(); err == nil && front != hwnd {
		err = fmt.Errorf("the window in front is %#x, not %#x", front, hwnd)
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

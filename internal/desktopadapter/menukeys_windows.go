// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"fmt"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	wry "github.com/choism4/gouri/internal/port/wry/webview2"
)

// The keys of a menu bar arrive in two places. If a window of ours has the focus, they come through
// the message loop. If the page has it, they go to the browser process, and only AcceleratorKeyPressed
// tells about them. A key never comes both ways.

var (
	getAncestor = win32.User32DLL.NewProc("GetAncestor")
	getKeyState = win32.User32DLL.NewProc("GetKeyState")

	iidAcceleratorKeyPressed = win32.MustParseGUID("{B29C7E28-FA79-41A8-8E44-65811C76DCB2}")
)

const (
	wmKeyDown    = 0x0100
	wmSysKeyDown = 0x0104
	wmCommand    = 0x0111
	gaRoot       = 2

	vkShift, vkControl, vkMenu = 0x10, 0x11, 0x12

	// fromAccelerator is the high word of WM_COMMAND for a key.
	fromAccelerator = 1 << 16

	keyDown, systemKeyDown = 0, 2 // COREWEBVIEW2_KEY_EVENT_KIND

	// The slots of ICoreWebView2AcceleratorKeyPressedEventArgs.
	slotKeyEventKind, slotVirtualKey, slotPutHandled = 3, 4, 8
)

// down asks for the state of a key at the time of the message that is being handled, which also holds
// for the event of the webview.
func down(key uintptr) bool {
	state, _, _ := getKeyState.Call(key)
	return int16(state) < 0
}

func pressed(w *tauri.Window, key uint16, expected *nativeMenu) (command uint32, ok bool) {
	if w == nil {
		return 0, false
	}
	bar := w.Menu()
	if bar == nil {
		return 0, false
	}
	defer bar.Close()
	if expected != nil && bar.ID() != expected.port.ID() {
		return 0, false
	}
	return bar.KeyCommand(key, down(vkControl), down(vkShift), down(vkMenu))
}

// connectKeys is for the message loop. The port asks for each menu of the application. Here the menu
// of the window that has the focus answers, once, and the other questions are left out: every window
// has menus with commands of its own.
func (m *Menus) connectKeys(context *tauri.Context) {
	var asked uintptr
	var at uint32
	context.TranslateAccelerator = func(msg, _ uintptr) bool {
		v := (*win32.MSG)(win32.PtrFromUintptr(msg))
		if v.Message != wmKeyDown && v.Message != wmSysKeyDown || asked == v.LParam && at == v.Time {
			return false
		}
		asked, at = v.LParam, v.Time
		root, _, _ := getAncestor.Call(v.HWnd, gaRoot)
		command, ok := pressed(m.windowOf(root), uint16(v.WParam), nil)
		if ok {
			_, _, _ = win32.ProcSendMessageW.Call(root, wmCommand, uintptr(command&0xFFFF)|fromAccelerator, 0)
		}
		return ok
	}
}

func (m *Menus) windowOf(hwnd uintptr) *tauri.Window {
	if m.handle == nil {
		return nil
	}
	for _, w := range m.handle.Windows() {
		if h, err := w.HWND(); err == nil && h == hwnd {
			return w
		}
	}
	return nil
}

func (m *Menus) attachKeys(w *tauri.Webview) {
	err := m.attachMenuKeys(w)
	if err != nil {
		m.app.opts.Logger.Error("menu_keys_attach_failed", "webview", w.Label(), "error", err)
	}
}

// attachMenuKeys reports the items of the menu bar whose key is pressed in the page. It is the only
// place that departs from Tauri here, see port/ADOPTION.md. The page does not get a key that
// belongs to an item.
func (m *Menus) attachMenuKeys(w *tauri.Webview) error {
	var failed error
	err := w.WithWebview(func(v tauri.PlatformWebview) {
		windows, _ := v.Inner.(tauriruntimewry.WebviewWindows)
		owned, ok := windows.Controller.(wry.Owned[wry.Controller])
		if !ok || owned.IsEmpty() {
			failed = fmt.Errorf("no controller in %T", v.Inner)
			return
		}
		object, ok := owned.Get().(interface{ Pointer() unsafe.Pointer })
		if !ok {
			failed = fmt.Errorf("no pointer in %T", owned.Get())
			return
		}
		handler := webview2.NewCOMHandler(iidAcceleratorKeyPressed, func(_, args uintptr) uintptr {
			var kind int32
			var key uint32
			if args == 0 || !win32.SucceededHRESULT(slot(args, slotKeyEventKind, uintptr(unsafe.Pointer(&kind)))) ||
				kind != keyDown && kind != systemKeyDown ||
				!win32.SucceededHRESULT(slot(args, slotVirtualKey, uintptr(unsafe.Pointer(&key)))) {
				return win32.HRESULT_S_OK
			}
			// The view can move or a Tauri command can replace the bar.
			// A page keeps its keys whenever the public menu is absent.
			owner := w.Window()
			bar := m.bars[owner]
			if bar == nil {
				return win32.HRESULT_S_OK
			}
			command, ok := pressed(owner, uint16(key), bar)
			if !ok {
				return win32.HRESULT_S_OK
			}
			hwnd, err := owner.HWND()
			if err != nil {
				return win32.HRESULT_S_OK
			}
			slot(args, slotPutHandled, 1)
			// Not at once: the item may close this webview.
			_, _, _ = win32.ProcPostMessageW.Call(hwnd, wmCommand, uintptr(command&0xFFFF)|fromAccelerator, 0)
			return win32.HRESULT_S_OK
		})
		controller := (*webview2.ICoreWebView2Controller)(object.Pointer())
		var token webview2.EventRegistrationToken
		hr, _, _ := win32.ComSyscall(controller.Vtbl.AddAcceleratorKeyPressed, uintptr(unsafe.Pointer(controller)), handler, uintptr(unsafe.Pointer(&token)))
		if !win32.SucceededHRESULT(hr) {
			failed = fmt.Errorf("add_AcceleratorKeyPressed: HRESULT 0x%08x", uint32(hr))
		}
		// The controller has its own reference now and gives it up with its end.
		win32.ComRelease(win32.PtrFromUintptr(handler))
	})
	if err != nil {
		return err
	}
	return failed
}

//go:uintptrescapes
func slot(object uintptr, index uintptr, args ...uintptr) uintptr {
	table := *(*uintptr)(win32.PtrFromUintptr(object))
	method := *(*uintptr)(win32.PtrFromUintptr(table + index*unsafe.Sizeof(uintptr(0))))
	hr, _, _ := win32.ComSyscall(method, append([]uintptr{object}, args...)...)
	return hr
}

// RunCommand does what a click on an item of a menu from SyncMenu does.
func (m *Menus) RunCommand(handle, command uintptr) bool {
	ran := false
	_ = m.do(func() error {
		w, err := m.popupWindow("", false)
		if err != nil {
			return err
		}
		for _, n := range m.shared {
			if n.handle == handle {
				ran = n.port.RunCommand(w, uint32(command))
				break
			}
		}
		return nil
	})
	return ran
}

// Hold keeps a menu from SyncMenu as it is while something else shows it.
func (m *Menus) Hold(handle uintptr, during func()) {
	var held *nativeMenu
	_ = m.do(func() error {
		for _, n := range m.shared {
			if n.handle == handle {
				held = n
				n.open++
			}
		}
		return nil
	})
	if held != nil {
		defer func() { _ = m.do(func() error { m.shut(held); return nil }) }()
	}
	during()
}

//go:build windows

package windows

import (
	"time"
	"os"
	"fmt"
	"sort"
	"sync"
	"unsafe"
)

// Menu accelerators (muda src/platform_impl/windows): each window gets an ACCEL
// table built from its menu items, applied with TranslateAcceleratorW in the UI
// message loop. While WebView2 has focus its keystrokes never reach that loop, so
// the controller's AcceleratorKeyPressed event is matched against the same table
// and the command is posted to the window as an accelerator WM_COMMAND.

var (
	procCreateAcceleratorTableW = user32DLL.NewProc("CreateAcceleratorTableW")
	procDestroyAcceleratorTable = user32DLL.NewProc("DestroyAcceleratorTable")
	procTranslateAcceleratorW   = user32DLL.NewProc("TranslateAcceleratorW")
	procGetAncestor             = user32DLL.NewProc("GetAncestor")
	procGetAsyncKeyState        = user32DLL.NewProc("GetAsyncKeyState")
	procGetMenuState            = user32DLL.NewProc("GetMenuState")

	iidAcceleratorKeyPressedEventHandler = MustParseGUID("{B29C7E28-FA79-41A8-8E44-65811C76DCB2}")
)

const (
	wmKeyDown    = 0x0100
	wmSysKeyDown = 0x0104

	gaRoot             = 2
	mfByCommand        = 0x00000000
	mfGrayedState      = 0x00000001
	mfDisabledState    = 0x00000002
	accelCommandHiWord = 1 // HIWORD(wParam) of WM_COMMAND sent by an accelerator

	keyEventKindKeyDown       = 0
	keyEventKindSystemKeyDown = 2

	// ICoreWebView2AcceleratorKeyPressedEventArgs slots.
	slotAccelArgsKeyEventKind = 3
	slotAccelArgsVirtualKey   = 4
	slotAccelArgsPutHandled   = 8
)

// WindowAccelerator binds a shortcut to a WM_COMMAND id on one window.
type WindowAccelerator struct {
	Accel MenuAccelerator
	Cmd   uint16
}

type winACCEL struct {
	FVirt byte
	_     byte
	Key   uint16
	Cmd   uint16
}

type windowAccelState struct {
	sources map[string][]WindowAccelerator
	merged  []WindowAccelerator
	table   uintptr

	ctrl    *ICoreWebView2Controller
	token   EventRegistrationToken
	handler uintptr
}

var (
	accelMu     sync.Mutex
	accelWindow = map[uintptr]*windowAccelState{}
)

func accelStateLocked(hwnd uintptr) *windowAccelState {
	st := accelWindow[hwnd]
	if st == nil {
		st = &windowAccelState{sources: map[string][]WindowAccelerator{}}
		accelWindow[hwnd] = st
	}
	return st
}

// SetWindowAccelerators replaces the accelerators that source (e.g. "core" for
// App.SetMenu, "menu" for the menu plugin) contributes to hwnd and rebuilds the
// window's accelerator table. Must run on the window's UI thread: that is also
// where translateAccelerator uses the table, so the old table is never destroyed
// while TranslateAcceleratorW holds it.
func SetWindowAccelerators(hwnd uintptr, source string, accels []WindowAccelerator) error {
	accelMu.Lock()
	defer accelMu.Unlock()
	st := accelStateLocked(hwnd)
	if len(accels) == 0 {
		delete(st.sources, source)
	} else {
		st.sources[source] = append([]WindowAccelerator(nil), accels...)
	}
	names := make([]string, 0, len(st.sources))
	for name := range st.sources {
		names = append(names, name)
	}
	sort.Strings(names)
	var merged []WindowAccelerator
	for _, name := range names {
		merged = append(merged, st.sources[name]...)
	}
	var table uintptr
	if len(merged) > 0 {
		raw := make([]winACCEL, len(merged))
		for i, a := range merged {
			raw[i] = winACCEL{FVirt: a.Accel.FVirt(), Key: a.Accel.VK, Cmd: a.Cmd}
		}
		h, _, err := procCreateAcceleratorTableW.Call(uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)))
		if h == 0 {
			return fmt.Errorf("CreateAcceleratorTableW(%d entries): %v", len(raw), err)
		}
		table = h
	}
	if st.table != 0 {
		_, _, _ = procDestroyAcceleratorTable.Call(st.table)
	}
	st.table = table
	st.merged = merged
	return nil
}

// WindowAcceleratorCount reports how many accelerators are active on hwnd.
func WindowAcceleratorCount(hwnd uintptr) int {
	accelMu.Lock()
	defer accelMu.Unlock()
	if st := accelWindow[hwnd]; st != nil {
		return len(st.merged)
	}
	return 0
}

// translateAccelerator applies the accelerator table of msg's top-level window.
// Runs on the UI thread from the message loop; true means msg was consumed.
func translateAccelerator(msg *MSG) bool {
	if msg.HWnd == 0 || (msg.Message != wmKeyDown && msg.Message != wmSysKeyDown) {
		return false
	}
	fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05.000")+" ACCELDIAG loop keydown hwnd=%#x vk=%#x\n", msg.HWnd, msg.WParam)
	root, _, _ := procGetAncestor.Call(msg.HWnd, gaRoot)
	if root == 0 {
		return false
	}
	accelMu.Lock()
	var table uintptr
	if st := accelWindow[root]; st != nil {
		table = st.table
	}
	accelMu.Unlock()
	if table == 0 {
		return false
	}
	r, _, _ := procTranslateAcceleratorW.Call(root, table, uintptr(unsafe.Pointer(msg)))
	return r != 0
}

// keyDown reports the global state of a modifier. GetKeyState reads this UI
// thread's input queue, which never sees keys typed while WebView2 (a browser
// process window) has focus, so the async (global) state is used instead.
func keyDown(vk uintptr) bool {
	r, _, _ := diagGetKeyState.Call(vk)
	return int16(r) < 0
}

// matchWindowAccelerator returns the command bound to vk with the current modifier
// state, skipping commands whose menu item is disabled (as TranslateAcceleratorW does).
func matchWindowAccelerator(hwnd uintptr, vk uint16) (uint16, bool) {
	want := MenuAccelerator{Ctrl: keyDown(vkControl), Shift: keyDown(vkShift), Alt: keyDown(vkMenu), VK: vk}
	accelMu.Lock()
	var cmd uint16
	found := false
	if st := accelWindow[hwnd]; st != nil {
		for _, a := range st.merged {
			if a.Accel == want {
				cmd, found = a.Cmd, true
				break
			}
		}
	}
	accelMu.Unlock()
	if !found {
		return 0, false
	}
	if hMenu, _, _ := procGetMenu.Call(hwnd); hMenu != 0 {
		state, _, _ := procGetMenuState.Call(hMenu, uintptr(cmd), mfByCommand)
		if int32(state) != -1 && state&(mfGrayedState|mfDisabledState) != 0 {
			return 0, false
		}
	}
	return cmd, true
}

// attachAcceleratorForwarding subscribes to the controller's AcceleratorKeyPressed
// so menu shortcuts work while WebView2 has keyboard focus. UI thread.
func attachAcceleratorForwarding(hwnd uintptr, ctrl *ICoreWebView2Controller) error {
	if hwnd == 0 || ctrl == nil {
		return nil
	}
	handler := newCOMHandler(iidAcceleratorKeyPressedEventHandler, func(_, args uintptr) uintptr {
		if args == 0 {
			return HRESULT_S_OK
		}
		var kind int32
		if hr := comVtblCall(args, slotAccelArgsKeyEventKind, uintptr(unsafe.Pointer(&kind))); !SucceededHRESULT(hr) {
			return HRESULT_S_OK
		}
		if kind != keyEventKindKeyDown && kind != keyEventKindSystemKeyDown {
			return HRESULT_S_OK
		}
		var vk uint32
		if hr := comVtblCall(args, slotAccelArgsVirtualKey, uintptr(unsafe.Pointer(&vk))); !SucceededHRESULT(hr) {
			return HRESULT_S_OK
		}
		cmd, ok := matchWindowAccelerator(hwnd, uint16(vk))
		fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05.000")+" ACCELDIAG akp kind=%d vk=%#x async c/s/a=%v/%v/%v match=%v cmd=%d sync c/s/a=%v/%v/%v\n", kind, vk, keyDown(vkControl), keyDown(vkShift), keyDown(vkMenu), ok, cmd, diagSync(vkControl), diagSync(vkShift), diagSync(vkMenu))
		if !ok {
			return HRESULT_S_OK
		}
		comVtblCall(args, slotAccelArgsPutHandled, 1)
		_, _, _ = procPostMessageW.Call(hwnd, WM_COMMAND, uintptr(cmd)|accelCommandHiWord<<16, 0)
		return HRESULT_S_OK
	})
	var token EventRegistrationToken
	hr, _, _ := comSyscall(ctrl.Vtbl.AddAcceleratorKeyPressed, uintptr(unsafe.Pointer(ctrl)), handler, uintptr(unsafe.Pointer(&token)))
	if !SucceededHRESULT(hr) {
		comRelease(ptrFromUintptr(handler))
		return fmt.Errorf("add_AcceleratorKeyPressed: HRESULT 0x%08x", uint32(hr))
	}
	fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05.000")+" ACCELDIAG attached hwnd=%#x token=%#x\n", hwnd, token.Value)
	accelMu.Lock()
	st := accelStateLocked(hwnd)
	st.ctrl, st.token, st.handler = ctrl, token, handler
	accelMu.Unlock()
	return nil
}

// releaseWindowAccelerators drops hwnd's table and WebView2 subscription. Called
// before the controller is closed and on WM_DESTROY.
func releaseWindowAccelerators(hwnd uintptr) {
	accelMu.Lock()
	st := accelWindow[hwnd]
	delete(accelWindow, hwnd)
	accelMu.Unlock()
	if st == nil {
		return
	}
	if st.table != 0 {
		_, _, _ = procDestroyAcceleratorTable.Call(st.table)
	}
	if st.ctrl != nil && st.token.Value != 0 {
		_, _, _ = comSyscall(st.ctrl.Vtbl.RemoveAcceleratorKeyPressed, uintptr(unsafe.Pointer(st.ctrl)), uintptr(st.token.Value))
	}
	if st.handler != 0 {
		comRelease(ptrFromUintptr(st.handler))
	}
}

// comCall invokes vtable slot of a raw COM pointer.
func comVtblCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(ptrFromUintptr(obj))
	fn := *(*uintptr)(ptrFromUintptr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r1, _, _ := comSyscall(fn, append([]uintptr{obj}, args...)...)
	return r1
}

var diagGetKeyState = user32DLL.NewProc("GetKeyState")

func diagSync(vk uintptr) bool {
	r, _, _ := diagGetKeyState.Call(vk)
	return int16(r) < 0
}

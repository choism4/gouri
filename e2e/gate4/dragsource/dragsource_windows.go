//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
)

const (
	wsPopup        = 0x80000000
	wsVisible      = 0x10000000
	wsBorder       = 0x00800000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	vkLButton      = 0x01
	pmRemove       = 0x0001
	dropEffectCopy = 1
	smCYScreen     = 1
	srcSize        = 140
)

type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

// IID_IDataObject {0000010e-0000-0000-C000-000000000046}
var iidIDataObject = guid{0x0000010e, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
	private uint32
}

type rect struct{ left, top, right, bottom int32 }

func lib(name string) uintptr {
	h, err := syscall.LoadLibrary(name)
	if err != nil {
		panic(fmt.Sprintf("load %s: %v", name, err))
	}
	return uintptr(h)
}

// run shows a topmost window in the bottom-left corner. When the left mouse
// button goes down over it, it starts a shell drag (SHDoDragDrop) of the file;
// the OLE modal loop then follows the real pointer until the button is released.
func run(path string) error {
	runtime.LockOSThread()
	user32, ole32, shell32 := lib("user32.dll"), lib("ole32.dll"), lib("shell32.dll")
	var (
		setDpiCtx          func(ctx uintptr) int32
		createWindowExW    func(ex uint32, cls, title *uint16, style uint32, x, y, w, h int32, parent, menu, inst, param uintptr) uintptr
		getSystemMetrics   func(i int32) int32
		getWindowRect      func(hwnd uintptr, r *rect) int32
		peekMessageW       func(m *msg, hwnd uintptr, min, max, remove uint32) int32
		translateMessage   func(m *msg) int32
		dispatchMessageW   func(m *msg) uintptr
		getAsyncKeyState   func(vk int32) uint16
		getCursorPos       func(p *[2]int32) int32
		oleInitialize      func(reserved uintptr) int32
		shParseDisplayName func(name *uint16, bc uintptr, pidl *uintptr, sfgao uint32, out uintptr) int32
		shCreateDataObject func(folder uintptr, n uint32, apidl *uintptr, inner uintptr, riid *guid, out *uintptr) int32
		shDoDragDrop       func(hwnd uintptr, data uintptr, src uintptr, effect uint32, out *uint32) int32
		ilClone            func(pidl uintptr) uintptr
		ilRemoveLastID     func(pidl uintptr) int32
		ilFindLastID       func(pidl uintptr) uintptr
	)
	purego.RegisterLibFunc(&setDpiCtx, user32, "SetProcessDpiAwarenessContext")
	purego.RegisterLibFunc(&createWindowExW, user32, "CreateWindowExW")
	purego.RegisterLibFunc(&getSystemMetrics, user32, "GetSystemMetrics")
	purego.RegisterLibFunc(&getWindowRect, user32, "GetWindowRect")
	purego.RegisterLibFunc(&peekMessageW, user32, "PeekMessageW")
	purego.RegisterLibFunc(&translateMessage, user32, "TranslateMessage")
	purego.RegisterLibFunc(&dispatchMessageW, user32, "DispatchMessageW")
	purego.RegisterLibFunc(&getAsyncKeyState, user32, "GetAsyncKeyState")
	purego.RegisterLibFunc(&getCursorPos, user32, "GetCursorPos")
	purego.RegisterLibFunc(&oleInitialize, ole32, "OleInitialize")
	purego.RegisterLibFunc(&shParseDisplayName, shell32, "SHParseDisplayName")
	purego.RegisterLibFunc(&shCreateDataObject, shell32, "SHCreateDataObject")
	purego.RegisterLibFunc(&shDoDragDrop, shell32, "SHDoDragDrop")
	purego.RegisterLibFunc(&ilClone, shell32, "ILClone")
	purego.RegisterLibFunc(&ilRemoveLastID, shell32, "ILRemoveLastID")
	purego.RegisterLibFunc(&ilFindLastID, shell32, "ILFindLastID")

	setDpiCtx(^uintptr(3)) // per-monitor aware v2: physical pixels like the injector
	if hr := oleInitialize(0); hr < 0 {
		return fmt.Errorf("OleInitialize: 0x%08x", uint32(hr))
	}
	wpath, _ := syscall.UTF16PtrFromString(path)
	var pidl uintptr
	if hr := shParseDisplayName(wpath, 0, &pidl, 0, 0); hr < 0 {
		return fmt.Errorf("SHParseDisplayName: 0x%08x", uint32(hr))
	}
	// SHCreateDataObject takes the parent folder's PIDL and child PIDLs relative to
	// it. Passing the absolute PIDL with no folder yields a data object that carries
	// only drag-image formats (no CF_HDROP, no Shell IDList Array), so no drop
	// target can read the file, as Explorer's drags provide.
	folder := ilClone(pidl)
	if folder == 0 || ilRemoveLastID(folder) == 0 {
		return fmt.Errorf("split PIDL of %s into folder and item", path)
	}
	child := ilFindLastID(pidl)
	var data uintptr
	if hr := shCreateDataObject(folder, 1, &child, 0, &iidIDataObject, &data); hr < 0 {
		return fmt.Errorf("SHCreateDataObject: 0x%08x", uint32(hr))
	}

	cls, _ := syscall.UTF16PtrFromString("STATIC")
	title, _ := syscall.UTF16PtrFromString("drag source")
	y := getSystemMetrics(smCYScreen) - srcSize - 80
	hwnd := createWindowExW(wsExTopmost|wsExToolWindow, cls, title, wsPopup|wsVisible|wsBorder, 10, y, srcSize, srcSize, 0, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed")
	}
	pump := func() {
		var m msg
		for peekMessageW(&m, 0, 0, 0, pmRemove) != 0 {
			translateMessage(&m)
			dispatchMessageW(&m)
		}
	}
	pump()
	var r rect
	getWindowRect(hwnd, &r)
	emit(map[string]any{"x": float64(r.left+r.right) / 2, "y": float64(r.top+r.bottom) / 2})

	for {
		pump()
		if getAsyncKeyState(vkLButton)&0x8000 != 0 {
			var p [2]int32
			getCursorPos(&p)
			if p[0] >= r.left && p[0] < r.right && p[1] >= r.top && p[1] < r.bottom {
				emit(map[string]any{"began": true})
				var effect uint32
				hr := shDoDragDrop(hwnd, data, 0, dropEffectCopy, &effect)
				emit(map[string]any{"ended": true, "hr": uint32(hr), "effect": effect})
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
}

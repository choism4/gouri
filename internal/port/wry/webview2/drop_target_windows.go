// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The system calls of the second half of mod.rs and of drag_drop.rs, with the COM object
// that #[implement(IDropTarget)] makes upstream.

//go:build windows

package webview2

import (
	"log"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	procGetCurrentThreadId     = win32.Kernel32DLL.NewProc("GetCurrentThreadId")
	procRegisterWindowMessageA = win32.User32DLL.NewProc("RegisterWindowMessageA")
	procRedrawWindow           = win32.User32DLL.NewProc("RedrawWindow")
	procEnumChildWindows       = win32.User32DLL.NewProc("EnumChildWindows")
	procScreenToClient         = win32.User32DLL.NewProc("ScreenToClient")
	procRegisterDragDrop       = win32.Ole32DLL.NewProc("RegisterDragDrop")
	procRevokeDragDrop         = win32.Ole32DLL.NewProc("RevokeDragDrop")
	procDragFinish             = win32.Shell32DLL.NewProc("DragFinish")
	procShellItemArrayFromData = win32.Shell32DLL.NewProc("SHCreateShellItemArrayFromDataObject")
)

func (NativeSys) GetCurrentThreadId() uint32 {
	id, _, _ := procGetCurrentThreadId.Call()
	return uint32(id)
}

func (NativeSys) RegisterWindowMessageA(name string) uint32 {
	text := append([]byte(name), 0)
	id, _, _ := procRegisterWindowMessageA.Call(uintptr(unsafe.Pointer(&text[0])))
	return uint32(id)
}

func (s NativeSys) PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) error {
	ok, _, errno := win32.ProcPostMessageW.Call(hwnd, uintptr(msg), wparam, lparam)
	return s.checkBool(ok, errno)
}

func (NativeSys) RedrawWindow(hwnd HWND, flags uint32) bool {
	ok, _, _ := procRedrawWindow.Call(hwnd, 0, 0, uintptr(flags))
	return uint32(ok) != 0
}

// The functions of the EnumChildWindows calls that run. A native callback is never
// freed, so there is one, and lparam says which function it is for.
var (
	enumMu        sync.Mutex
	enumLast      uintptr
	enumFunctions = map[uintptr]func(HWND){}
	enumCallback  = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, id uintptr) uintptr {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("webview2: panic in EnumChildWindows: %v", r)
				}
			}()
			enumMu.Lock()
			function := enumFunctions[id]
			enumMu.Unlock()
			function(hwnd)
			return 1
		})
	})
)

func (NativeSys) EnumChildWindows(hwnd HWND, function func(HWND)) {
	enumMu.Lock()
	enumLast++
	id := enumLast
	enumFunctions[id] = function
	enumMu.Unlock()
	_, _, _ = procEnumChildWindows.Call(hwnd, enumCallback(), id)
	enumMu.Lock()
	delete(enumFunctions, id)
	enumMu.Unlock()
}

func (NativeSys) ScreenToClient(hwnd HWND, pt *POINT) bool {
	ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(pt)))
	return uint32(ok) != 0
}

func (s NativeSys) RegisterDragDrop(hwnd HWND, target COMObject) error {
	r, _, _ := procRegisterDragDrop.Call(hwnd, uintptr(target.(comObject).pointer))
	return s.check(HRESULT(r))
}

func (s NativeSys) RevokeDragDrop(hwnd HWND) error {
	r, _, _ := procRevokeDragDrop.Call(hwnd)
	return s.check(HRESULT(r))
}

func (NativeSys) DragQueryFileCount(drop HDROP) uint32 {
	n, _, _ := win32.ProcDragQueryFileW.Call(drop, 0xFFFFFFFF, 0, 0)
	return uint32(n)
}

func (NativeSys) DragQueryFile(drop HDROP, index uint32) string {
	// Get the length of the path string NOT including the terminating null character.
	n, _, _ := win32.ProcDragQueryFileW.Call(drop, uintptr(index), 0, 0)
	path := make([]uint16, uint32(n)+1)
	_, _, _ = win32.ProcDragQueryFileW.Call(drop, uintptr(index), uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return syscall.UTF16ToString(path[:uint32(n)])
}

func (NativeSys) DragFinish(drop HDROP) { _, _, _ = procDragFinish.Call(drop) }

var iidShellItemArray = win32.MustParseGUID("{B63EA76D-1F85-456F-A19C-48159EFA858B}")

func (s NativeSys) SHCreateShellItemArrayFromDataObject(data DataObject) (ShellItemArray, error) {
	var out unsafe.Pointer
	r, _, _ := procShellItemArrayFromData.Call(uintptr(data.(dataObject).pointer),
		uintptr(unsafe.Pointer(&iidShellItemArray)), uintptr(unsafe.Pointer(&out)))
	if err := s.check(HRESULT(r)); err != nil {
		return nil, err
	}
	object, err := notNil(out)
	return shellItemArray{object}, err
}

type shellItemArray struct{ comObject }

func (a shellItemArray) GetCount() (uint32, error) { return a.uint32(7) }

func (a shellItemArray) GetItemAt(index uint32) (ShellItem, error) {
	var out unsafe.Pointer
	if err := a.call(8, uintptr(index), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	object, err := notNil(out)
	return shellItem{object}, err
}

type shellItem struct{ comObject }

func (i shellItem) FileSystemPath() (string, error) {
	const fileSystemPath = 0x80058000 // SIGDN_FILESYSPATH
	var name *uint16
	if err := i.call(5, fileSystemPath, uintptr(unsafe.Pointer(&name))); err != nil {
		return "", err
	}
	defer win32.CoTaskMemFree(unsafe.Pointer(name))
	n := 0
	for name != nil && *(*uint16)(unsafe.Add(unsafe.Pointer(name), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(name, n)), nil
}

type dataObject struct{ comObject }

// formatEtc is FORMATETC and storageMedium is STGMEDIUM, on 64 bits.
type formatEtc struct {
	format uint16
	ptd    uintptr
	aspect uint32
	index  int32
	tymed  uint32
}

type storageMedium struct {
	tymed   uint32
	hglobal uintptr
	release uintptr
}

func (d dataObject) GetHDrop() (HDROP, error) {
	const hdrop, content, global = 15, 1, 1 // CF_HDROP, DVASPECT_CONTENT, TYMED_HGLOBAL
	format := formatEtc{format: hdrop, aspect: content, index: -1, tymed: global}
	var medium storageMedium
	err := d.call(3, uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium)))
	return medium.hglobal, err
}

// --- IDropTarget ---

// dropTargetObject is the Go side of an object. Its native memory is a vtable address and a
// number.
type dropTargetObject struct {
	refs   uint32
	target DropTarget
}

var iidDropTarget = win32.MustParseGUID("{00000122-0000-0000-C000-000000000046}")

var (
	dropTargetMu      sync.Mutex
	dropTargetLast    uintptr
	dropTargetObjects = map[uintptr]*dropTargetObject{}

	// A package variable does not move.
	dropTargetVtable     [7]uintptr
	dropTargetVtableOnce sync.Once
)

func initDropTargetVtable() {
	dropTargetVtable = [7]uintptr{
		syscall.NewCallback(dropTargetQueryInterface),
		syscall.NewCallback(func(this uintptr) uintptr { return dropTargetCount(this, 1) }),
		syscall.NewCallback(func(this uintptr) uintptr { return dropTargetCount(this, ^uint32(0)) }),
		// POINTL is passed by value, as one register.
		syscall.NewCallback(func(this, data, _, pt, effect uintptr) uintptr {
			return dropTargetCall(this, func(t DropTarget) error {
				return t.DragEnter(borrowedData(data), pointOf(pt), (*uint32)(win32.PtrFromUintptr(effect)))
			})
		}),
		syscall.NewCallback(func(this, _, pt, effect uintptr) uintptr {
			return dropTargetCall(this, func(t DropTarget) error {
				return t.DragOver(pointOf(pt), (*uint32)(win32.PtrFromUintptr(effect)))
			})
		}),
		syscall.NewCallback(func(this uintptr) uintptr { return dropTargetCall(this, DropTarget.DragLeave) }),
		syscall.NewCallback(func(this, data, _, pt, _ uintptr) uintptr {
			return dropTargetCall(this, func(t DropTarget) error { return t.Drop(borrowedData(data), pointOf(pt)) })
		}),
	}
}

func pointOf(pt uintptr) POINT {
	return POINT{X: int32(uint32(pt)), Y: int32(uint32(uint64(pt) >> 32))}
}

func borrowedData(data uintptr) DataObject {
	return borrowed(win32.PtrFromUintptr(data), func(o comObject) DataObject { return dataObject{o} })
}

func (NativeSys) NewDropTarget(target DropTarget) COMObject {
	dropTargetVtableOnce.Do(initDropTargetVtable)
	memory := win32.CoTaskMemAlloc(unsafe.Sizeof(optionsHeader{}))
	dropTargetMu.Lock()
	defer dropTargetMu.Unlock()
	dropTargetLast++
	dropTargetObjects[dropTargetLast] = &dropTargetObject{refs: 1, target: target}
	*(*optionsHeader)(memory) = optionsHeader{uintptr(unsafe.Pointer(&dropTargetVtable)), dropTargetLast}
	return comObject{memory}
}

func dropTargetQueryInterface(this, riid, result uintptr) uintptr {
	if riid == 0 || result == 0 {
		return win32.HRESULT_E_POINTER
	}
	iid := *(*win32.GUID)(win32.PtrFromUintptr(riid))
	out := (*uintptr)(win32.PtrFromUintptr(result))
	*out = 0
	if iid != iidDropTarget && iid != win32.IIDUnknown {
		return win32.HRESULT_E_NOINTERFACE
	}
	dropTargetCount(this, 1)
	*out = this
	return win32.HRESULT_S_OK
}

// dropTargetCount is AddRef and Release.
func dropTargetCount(this uintptr, change uint32) uintptr {
	id := optionsID(this)
	dropTargetMu.Lock()
	defer dropTargetMu.Unlock()
	object := dropTargetObjects[id]
	if object == nil {
		return 0
	}
	object.refs += change
	if object.refs == 0 {
		delete(dropTargetObjects, id)
		win32.CoTaskMemFree(win32.PtrFromUintptr(this))
	}
	return uintptr(object.refs)
}

// dropTargetCall runs a method. The handler may revoke the target meanwhile.
func dropTargetCall(this uintptr, method func(DropTarget) error) (result uintptr) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("webview2: panic in a drop target: %v", r)
			result = win32.HRESULT_E_FAIL
		}
	}()
	dropTargetMu.Lock()
	object := dropTargetObjects[optionsID(this)]
	dropTargetMu.Unlock()
	if object == nil {
		return win32.HRESULT_E_FAIL
	}
	return resultOf(method(object.target))
}

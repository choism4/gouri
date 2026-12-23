//go:build windows

package windows

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	shell32DLL = syscall.NewLazyDLL("shell32.dll")
	ole32DLL   = syscall.NewLazyDLL("ole32.dll")

	procSetCapture                 = user32DLL.NewProc("SetCapture")
	procReleaseCapture             = user32DLL.NewProc("ReleaseCapture")
	procTrackMouseEvent            = user32DLL.NewProc("TrackMouseEvent")
	procLoadCursorW                = user32DLL.NewProc("LoadCursorW")
	procSetCursor                  = user32DLL.NewProc("SetCursor")
	procSetCursorPos               = user32DLL.NewProc("SetCursorPos")
	procSystemParametersInfoW      = user32DLL.NewProc("SystemParametersInfoW")
	procScreenToClient             = user32DLL.NewProc("ScreenToClient")
	procFlashWindowEx              = user32DLL.NewProc("FlashWindowEx")
	procFillRect                   = user32DLL.NewProc("FillRect")
	procGetTouchInputInfo          = user32DLL.NewProc("GetTouchInputInfo")
	procCloseTouchInputHandle      = user32DLL.NewProc("CloseTouchInputHandle")
	procGetPointerFrameInfoHistory = user32DLL.NewProc("GetPointerFrameInfoHistory")
	procSkipPointerFrameMessages   = user32DLL.NewProc("SkipPointerFrameMessages")
	procGetPointerDeviceRects      = user32DLL.NewProc("GetPointerDeviceRects")
	procGetPointerTouchInfo        = user32DLL.NewProc("GetPointerTouchInfo")
	procGetPointerPenInfo          = user32DLL.NewProc("GetPointerPenInfo")
	procToUnicode                  = user32DLL.NewProc("ToUnicode")
	procCreateSolidBrush           = gdi32DLL.NewProc("CreateSolidBrush")
	procSHAppBarMessage            = shell32DLL.NewProc("SHAppBarMessage")
	procDragQueryFileW             = shell32DLL.NewProc("DragQueryFileW")
	procReleaseStgMedium           = ole32DLL.NewProc("ReleaseStgMedium")
	procOleInitialize              = ole32DLL.NewProc("OleInitialize")
	procRegisterDragDrop           = ole32DLL.NewProc("RegisterDragDrop")
	procOleUninitialize            = ole32DLL.NewProc("OleUninitialize")
	procRevokeDragDrop             = ole32DLL.NewProc("RevokeDragDrop")
	procCoTaskMemAlloc             = ole32DLL.NewProc("CoTaskMemAlloc")
	procCoTaskMemFree              = ole32DLL.NewProc("CoTaskMemFree")
	procImmSetCompositionWindow    = imm32DLL.NewProc("ImmSetCompositionWindow")
	procImmSetCandidateWindow      = imm32DLL.NewProc("ImmSetCandidateWindow")
)

// publicWindowProc is made once: callbacks are never freed.
var publicWindowProc = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
		return PublicWindowCallback(hwnd, uint32(msg), wParam, lParam)
	})
})

func (user32) PublicWindowProc() uintptr { return publicWindowProc() }

func (user32) CreateParams(lParam uintptr) *InitData {
	if lParam == 0 {
		return nil
	}
	// lpCreateParams is the first field of CREATESTRUCTW.
	d, _ := LookupInitData(*structAt[uintptr](lParam))
	return d
}

func (user32) SetCapture(hwnd HWND) { _, _, _ = procSetCapture.Call(hwnd) }
func (user32) ReleaseCapture()      { _, _, _ = procReleaseCapture.Call() }

func (user32) TrackMouseLeave(hwnd HWND) {
	const TME_LEAVE, HOVER_DEFAULT = 0x00000002, 0xFFFFFFFF
	event := struct {
		cbSize      uint32
		dwFlags     uint32
		hwndTrack   HWND
		dwHoverTime uint32
	}{dwFlags: TME_LEAVE, hwndTrack: hwnd, dwHoverTime: HOVER_DEFAULT}
	event.cbSize = uint32(unsafe.Sizeof(event))
	_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&event)))
}

func (user32) LoadCursor(name uint16) uintptr {
	r, _, _ := procLoadCursorW.Call(0, uintptr(name))
	return r
}

func (user32) SetCursor(cursor uintptr) { _, _, _ = procSetCursor.Call(cursor) }

func (user32) SetCursorPos(x, y int32) error {
	r, _, err := procSetCursorPos.Call(uintptr(x), uintptr(y))
	if int32(r) == 0 {
		return err
	}
	return nil
}

func (user32) SystemParameter(action uint32) (uint32, bool) {
	var value uint32
	r, _, _ := procSystemParametersInfoW.Call(uintptr(action), 0, uintptr(unsafe.Pointer(&value)), 0)
	return value, int32(r) != 0
}

func (user32) ScreenToClient(hwnd HWND, p POINT) (POINT, bool) {
	r, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, int32(r) != 0
}

func (user32) FlashWindowEx(hwnd HWND, flags, count uint32) {
	info := struct {
		cbSize    uint32
		hwnd      HWND
		dwFlags   uint32
		uCount    uint32
		dwTimeout uint32
	}{hwnd: hwnd, dwFlags: flags, uCount: count}
	info.cbSize = uint32(unsafe.Sizeof(info))
	_, _, _ = procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}

func (user32) CreateSolidBrush(color uint32) uintptr {
	r, _, _ := procCreateSolidBrush.Call(uintptr(color))
	return r
}

func (user32) FillRect(hdc HDC, rect RECT, brush uintptr) {
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rect)), brush)
}

func (user32) HasAutoHideBar(edge uint32) bool {
	const ABM_GETAUTOHIDEBAR = 0x00000007
	data := struct {
		cbSize           uint32
		hWnd             HWND
		uCallbackMessage uint32
		uEdge            uint32
		rc               RECT
		lParam           uintptr
	}{uEdge: edge}
	data.cbSize = uint32(unsafe.Sizeof(data))
	r, _, _ := procSHAppBarMessage.Call(ABM_GETAUTOHIDEBAR, uintptr(unsafe.Pointer(&data)))
	return r != 0
}

func (user32) GetTouchInputInfo(handle uintptr, inputs []TOUCHINPUT) bool {
	r, _, _ := procGetTouchInputInfo.Call(handle, uintptr(len(inputs)), uintptr(unsafe.Pointer(unsafe.SliceData(inputs))), unsafe.Sizeof(TOUCHINPUT{}))
	return int32(r) != 0
}

func (user32) CloseTouchInputHandle(handle uintptr) {
	_, _, _ = procCloseTouchInputHandle.Call(handle)
}

var hasPointerFrames = sync.OnceValue(func() bool {
	return procGetPointerFrameInfoHistory.Find() == nil &&
		procSkipPointerFrameMessages.Find() == nil &&
		procGetPointerDeviceRects.Find() == nil
})

func (user32) HasPointerFrames() bool { return hasPointerFrames() }

func (user32) GetPointerFrameInfoHistory(pointerID uint32, entries, pointers *uint32, infos []POINTER_INFO) bool {
	r, _, _ := procGetPointerFrameInfoHistory.Call(
		uintptr(pointerID),
		uintptr(unsafe.Pointer(entries)),
		uintptr(unsafe.Pointer(pointers)),
		uintptr(unsafe.Pointer(unsafe.SliceData(infos))),
	)
	return int32(r) != 0
}

func (user32) SkipPointerFrameMessages(pointerID uint32) {
	_, _, _ = procSkipPointerFrameMessages.Call(uintptr(pointerID))
}

func (user32) GetPointerDeviceRects(device uintptr) (deviceRect, displayRect RECT, ok bool) {
	r, _, _ := procGetPointerDeviceRects.Call(device, uintptr(unsafe.Pointer(&deviceRect)), uintptr(unsafe.Pointer(&displayRect)))
	return deviceRect, displayRect, int32(r) != 0
}

func (user32) GetPointerTouchInfo(pointerID uint32) (info POINTER_TOUCH_INFO, ok bool) {
	if procGetPointerTouchInfo.Find() != nil {
		return info, false
	}
	r, _, _ := procGetPointerTouchInfo.Call(uintptr(pointerID), uintptr(unsafe.Pointer(&info)))
	return info, int32(r) != 0
}

func (user32) GetPointerPenInfo(pointerID uint32) (info POINTER_PEN_INFO, ok bool) {
	if procGetPointerPenInfo.Find() != nil {
		return info, false
	}
	r, _, _ := procGetPointerPenInfo.Call(uintptr(pointerID), uintptr(unsafe.Pointer(&info)))
	return info, int32(r) != 0
}

func (user32) ImmSetCompositionWindow(himc HIMC, form COMPOSITIONFORM) {
	_, _, _ = procImmSetCompositionWindow.Call(himc, uintptr(unsafe.Pointer(&form)))
}

func (user32) ImmSetCandidateWindow(himc HIMC, form CANDIDATEFORM) {
	_, _, _ = procImmSetCandidateWindow.Call(himc, uintptr(unsafe.Pointer(&form)))
}

func (user32) ToUnicode(vkey, scancode uint32, keyState *[256]byte, buf []uint16, flags uint32) int32 {
	r, _, _ := procToUnicode.Call(
		uintptr(vkey),
		uintptr(scancode),
		uintptr(unsafe.Pointer(keyState)),
		uintptr(unsafe.Pointer(unsafe.SliceData(buf))),
		uintptr(len(buf)),
		uintptr(flags),
	)
	return int32(r)
}

func (user32) OleInitialize() uint32 {
	r, _, _ := procOleInitialize.Call(0)
	return uint32(r)
}

func (user32) OleUninitialize() { _, _, _ = procOleUninitialize.Call() }

func (user32) RegisterDragDrop(hwnd HWND, handler *FileDropHandler) uint32 {
	r, _, _ := procRegisterDragDrop.Call(hwnd, newDropTarget(handler))
	return uint32(r)
}

func (user32) RevokeDragDrop(hwnd HWND) uint32 {
	r, _, _ := procRevokeDragDrop.Call(hwnd)
	return uint32(r)
}

func (user32) ReleaseDropTarget(handler *FileDropHandler) {
	if p := handler.native; p != 0 {
		handler.native = 0
		dropTargetRelease(p)
	}
}

func (user32) GetHDrop(dataObj uintptr) (medium STGMEDIUM, hr uint32) {
	const CF_HDROP, DVASPECT_CONTENT, TYMED_HGLOBAL, slotGetData = 15, 1, 1, 3
	format := struct {
		cfFormat uint16
		ptd      uintptr
		dwAspect uint32
		lindex   int32
		tymed    uint32
	}{cfFormat: CF_HDROP, dwAspect: DVASPECT_CONTENT, lindex: -1, tymed: TYMED_HGLOBAL}
	vtbl := *structAt[uintptr](dataObj)
	getData := *structAt[uintptr](vtbl + slotGetData*unsafe.Sizeof(uintptr(0)))
	// The provider can deliver messages to a window procedure of this thread, which can
	// move the stack. Unlike syscall.SyscallN, ComSyscall keeps medium off the stack.
	r, _, _ := syswin32.ComSyscall(getData, dataObj, uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium)))
	return medium, uint32(r)
}

func (user32) DragQueryFile(hdrop uintptr, index uint32, buf []uint16) uint32 {
	r, _, _ := procDragQueryFileW.Call(hdrop, uintptr(index), uintptr(unsafe.Pointer(unsafe.SliceData(buf))), uintptr(len(buf)))
	runtime.KeepAlive(buf)
	return uint32(r)
}

func (user32) ReleaseStgMedium(medium *STGMEDIUM) {
	_, _, _ = procReleaseStgMedium.Call(uintptr(unsafe.Pointer(medium)))
}

// dropTargetObject is the COM object of a FileDropHandler. It is in COM's memory and has a
// number instead of a Go pointer.
type dropTargetObject struct {
	vtbl uintptr
	id   uintptr
}

type dropTarget struct {
	refs    atomic.Int32
	handler *FileDropHandler
}

var (
	dropTargetsMu    sync.Mutex
	dropTargetNextID uintptr
	dropTargets      = map[uintptr]*dropTarget{}
)

type comGUID struct {
	data1        uint32
	data2, data3 uint16
	data4        [8]byte
}

var (
	iidIUnknown    = comGUID{0, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDropTarget = comGUID{0x122, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

const (
	comOK          = 0
	comNoInterface = 0x80004002
	comPointer     = 0x80004003
)

var dropTargetVtbl = sync.OnceValue(func() *[7]uintptr {
	return &[7]uintptr{
		syscall.NewCallback(dropTargetQueryInterface),
		syscall.NewCallback(dropTargetAddRef),
		syscall.NewCallback(dropTargetRelease),
		syscall.NewCallback(func(this, dataObj, _, _, effect uintptr) uintptr {
			if t := dropTargetOf(this); t != nil {
				setDropEffect(effect, t.handler.DragEnter(dataObj))
			}
			return comOK
		}),
		syscall.NewCallback(func(this, _, _, effect uintptr) uintptr {
			if t := dropTargetOf(this); t != nil {
				setDropEffect(effect, t.handler.DragOver())
			}
			return comOK
		}),
		syscall.NewCallback(func(this uintptr) uintptr {
			if t := dropTargetOf(this); t != nil {
				t.handler.DragLeave()
			}
			return comOK
		}),
		syscall.NewCallback(func(this, dataObj, _, _, _ uintptr) uintptr {
			if t := dropTargetOf(this); t != nil {
				t.handler.Drop(dataObj)
			}
			return comOK
		}),
	}
})

// newDropTarget returns a new COM object with one reference, which ReleaseDropTarget
// drops, or 0.
func newDropTarget(handler *FileDropHandler) uintptr {
	p, _, _ := procCoTaskMemAlloc.Call(unsafe.Sizeof(dropTargetObject{}))
	if p == 0 {
		return 0
	}
	t := &dropTarget{handler: handler}
	t.refs.Store(1)
	dropTargetsMu.Lock()
	dropTargetNextID++
	id := dropTargetNextID
	dropTargets[id] = t
	dropTargetsMu.Unlock()
	// The table stays reachable through dropTargetVtbl, and Go does not move it.
	*structAt[dropTargetObject](p) = dropTargetObject{vtbl: uintptr(unsafe.Pointer(dropTargetVtbl())), id: id}
	handler.native = p
	return p
}

func dropTargetOf(this uintptr) *dropTarget {
	id := structAt[dropTargetObject](this).id
	dropTargetsMu.Lock()
	defer dropTargetsMu.Unlock()
	return dropTargets[id]
}

func dropTargetQueryInterface(this, iid, object uintptr) uintptr {
	if iid == 0 || object == 0 {
		return comPointer
	}
	if g := *structAt[comGUID](iid); g != iidIUnknown && g != iidIDropTarget {
		*structAt[uintptr](object) = 0
		return comNoInterface
	}
	dropTargetAddRef(this)
	*structAt[uintptr](object) = this
	return comOK
}

func dropTargetAddRef(this uintptr) uintptr {
	t := dropTargetOf(this)
	if t == nil {
		return 0
	}
	return uintptr(t.refs.Add(1))
}

func dropTargetRelease(this uintptr) uintptr {
	t := dropTargetOf(this)
	if t == nil {
		return 0
	}
	refs := t.refs.Add(-1)
	if refs == 0 {
		dropTargetsMu.Lock()
		delete(dropTargets, structAt[dropTargetObject](this).id)
		dropTargetsMu.Unlock()
		_, _, _ = procCoTaskMemFree.Call(this)
	}
	return uintptr(refs)
}

func setDropEffect(p uintptr, effect uint32) {
	if p != 0 {
		*structAt[uint32](p) = effect
	}
}

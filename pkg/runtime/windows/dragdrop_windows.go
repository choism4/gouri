//go:build windows

package windows

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// OS file drag-and-drop (wry src/webview2/drag_drop.rs). WebView2 renders in
// browser-process child windows that own the OLE drop target, so the parent's
// DragAcceptFiles/WM_DROPFILES never fires. As in wry, AllowExternalDrop is turned
// off (WebView2 then stops accepting external drops and never navigates to a
// dropped file) and a Go IDropTarget is registered on every descendant
// window. Drags that carry files (CF_HDROP) emit tauri://drag-enter, drag-over,
// drag-leave and drag-drop with physical client positions; other external drags
// are refused. As with Tauri's default dragDropEnabled=true on Windows, HTML5 drag
// and drop inside the page does not work while this handler is installed.

var (
	procOleInitialize    = ole32DLL.NewProc("OleInitialize")
	procRegisterDragDrop = ole32DLL.NewProc("RegisterDragDrop")
	procRevokeDragDrop   = ole32DLL.NewProc("RevokeDragDrop")
	procReleaseStgMedium = ole32DLL.NewProc("ReleaseStgMedium")
	procEnumChildWindows = user32DLL.NewProc("EnumChildWindows")
	procScreenToClient   = user32DLL.NewProc("ScreenToClient")

	procRegisterClipboardFormatW = user32DLL.NewProc("RegisterClipboardFormatW")
	procGlobalLock               = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock             = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalSize               = kernel32DLL.NewProc("GlobalSize")
	procILCombine                = shell32DLL.NewProc("ILCombine")
	procILFree                   = shell32DLL.NewProc("ILFree")
	procSHGetPathFromIDListW     = shell32DLL.NewProc("SHGetPathFromIDListW")

	cfShellIDListOnce sync.Once
	cfShellIDList     uint16

	iidIUnknown    = MustParseGUID("{00000000-0000-0000-C000-000000000046}")
	iidIDropTarget = MustParseGUID("{00000122-0000-0000-C000-000000000046}")
	iidController4 = MustParseGUID("{97D418D5-A426-4E49-A151-E1A10F327D9E}")
)

const (
	cfHDROP          = 15
	dvaspectContent  = 1
	tymedHGlobal     = 1
	dropEffectNone   = 0
	dropEffectCopy   = 1
	hresultEFail     = 0x80004005
	hresultNoIface   = 0x80004002
	slotIDataGetData = 3

	slotIDropTargetDragEnter = 3
	slotIDropTargetDragOver  = 4
	slotIDropTargetDragLeave = 5
	slotIDropTargetDrop      = 6

	slotController4GetAllowExternalDrop = 36
	slotController4PutAllowExternalDrop = 37
)

type formatEtc struct {
	cfFormat uint16
	_        [6]byte
	ptd      uintptr
	dwAspect uint32
	lindex   int32
	tymed    uint32
	_        uint32
}

type stgMedium struct {
	tymed          uint32
	_              uint32
	hGlobal        uintptr
	pUnkForRelease uintptr
}

type dropTargetVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	DragEnter      uintptr
	DragOver       uintptr
	DragLeave      uintptr
	Drop           uintptr
}

type dropTargetEntry struct {
	refs     atomic.Int32
	stub     unsafe.Pointer
	win      *Window
	parent   uintptr
	fileDrag bool // the current drag carries files
}

// DragOverPayload is the event payload emitted for tauri://drag-over events.
type DragOverPayload struct {
	Position DragDropPosition `json:"position"`
}

type windowDropTarget struct {
	child  uintptr
	target uintptr
}

var (
	dropVtblOnce sync.Once
	dropVtblAddr uintptr

	dropMu      sync.Mutex
	dropTargets = map[uintptr]*dropTargetEntry{} // stub id -> entry
	dropNextID  uintptr
	dropByHWND  = map[uintptr][]windowDropTarget{} // app window -> registrations
)

func initDropTargetVtbl() {
	dropVtblOnce.Do(func() {
		v := (*dropTargetVtbl)(coTaskMemAlloc(unsafe.Sizeof(dropTargetVtbl{})))
		v.QueryInterface = syscall.NewCallback(dropTargetQueryInterface)
		v.AddRef = syscall.NewCallback(dropTargetAddRef)
		v.Release = syscall.NewCallback(dropTargetRelease)
		v.DragEnter = syscall.NewCallback(dropTargetDragEnter)
		v.DragOver = syscall.NewCallback(dropTargetDragOver)
		v.DragLeave = syscall.NewCallback(dropTargetDragLeave)
		v.Drop = syscall.NewCallback(dropTargetDrop)
		dropVtblAddr = uintptr(unsafe.Pointer(v))
	})
}

func lookupDropTarget(this uintptr) *dropTargetEntry {
	if this == 0 {
		return nil
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	dropMu.Lock()
	defer dropMu.Unlock()
	return dropTargets[stub.id]
}

func newDropTarget(win *Window, parent uintptr) uintptr {
	initDropTargetVtbl()
	raw := coTaskMemAlloc(unsafe.Sizeof(unmanagedCOMStub{}))
	stub := (*unmanagedCOMStub)(raw)
	stub.vtbl = dropVtblAddr
	entry := &dropTargetEntry{stub: raw, win: win, parent: parent}
	entry.refs.Store(1)
	dropMu.Lock()
	dropNextID++
	stub.id = dropNextID
	dropTargets[stub.id] = entry
	dropMu.Unlock()
	return uintptr(raw)
}

func dropTargetQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 {
		return HRESULT_E_POINTER
	}
	iid := *(*GUID)(ptrFromUintptr(riid))
	if iid != iidIUnknown && iid != iidIDropTarget {
		*(*uintptr)(ptrFromUintptr(ppv)) = 0
		return hresultNoIface
	}
	dropTargetAddRef(this)
	*(*uintptr)(ptrFromUintptr(ppv)) = this
	return HRESULT_S_OK
}

func dropTargetAddRef(this uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		return 0
	}
	return uintptr(e.refs.Add(1))
}

func dropTargetRelease(this uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		return 0
	}
	rem := e.refs.Add(-1)
	if rem > 0 {
		return uintptr(rem)
	}
	stub := (*unmanagedCOMStub)(ptrFromUintptr(this))
	dropMu.Lock()
	delete(dropTargets, stub.id)
	dropMu.Unlock()
	coTaskMemFree(e.stub)
	return 0
}

// dropPoint converts a POINTL passed by value (x in the low, y in the high 32 bits)
// from screen to physical client coordinates of the app window.
func (e *dropTargetEntry) dropPoint(pt uintptr) DragDropPosition {
	p := POINT{X: int32(uint32(pt)), Y: int32(uint32(pt >> 32))}
	_, _, _ = procScreenToClient.Call(e.parent, uintptr(unsafe.Pointer(&p)))
	return DragDropPosition{X: float64(p.X), Y: float64(p.Y)}
}

func setDropEffect(pdwEffect uintptr, effect uint32) {
	if pdwEffect != 0 {
		*(*uint32)(ptrFromUintptr(pdwEffect)) = effect
	}
}

func dropTargetDragEnter(this, dataObj, keyState, pt, pdwEffect uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	paths := dataObjectFilePaths(dataObj)
	e.fileDrag = len(paths) > 0
	if !e.fileDrag {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	e.win.emitEvent("tauri://drag-enter", DragDropPayload{Paths: paths, Position: e.dropPoint(pt)})
	setDropEffect(pdwEffect, dropEffectCopy)
	return HRESULT_S_OK
}

func dropTargetDragOver(this, keyState, pt, pdwEffect uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	if !e.fileDrag {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	e.win.emitEvent("tauri://drag-over", DragOverPayload{Position: e.dropPoint(pt)})
	setDropEffect(pdwEffect, dropEffectCopy)
	return HRESULT_S_OK
}

func dropTargetDragLeave(this uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		return HRESULT_S_OK
	}
	if !e.fileDrag {
		return HRESULT_S_OK
	}
	e.fileDrag = false
	e.win.emitEvent("tauri://drag-leave", nil)
	return HRESULT_S_OK
}

func dropTargetDrop(this, dataObj, keyState, pt, pdwEffect uintptr) uintptr {
	e := lookupDropTarget(this)
	if e == nil {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	if !e.fileDrag {
		setDropEffect(pdwEffect, dropEffectNone)
		return HRESULT_S_OK
	}
	e.fileDrag = false
	paths := dataObjectFilePaths(dataObj)
	e.win.emitEvent("tauri://drag-drop", DragDropPayload{Paths: paths, Position: e.dropPoint(pt)})
	setDropEffect(pdwEffect, dropEffectCopy)
	return HRESULT_S_OK
}

// dataObjectFilePaths returns the file-system paths a drag carries, or nil. It
// reads CF_HDROP and falls back to the shell's "Shell IDList Array" (CIDA), which
// every shell data object offers (SHCreateDataObject, shell items) even when it
// renders no CF_HDROP.
func dataObjectFilePaths(dataObj uintptr) []string {
	if dataObj == 0 {
		return nil
	}
	if paths := withHGlobalFormat(dataObj, cfHDROP, hdropPaths); len(paths) > 0 {
		return paths
	}
	cfShellIDListOnce.Do(func() {
		name, _ := syscall.UTF16PtrFromString("Shell IDList Array")
		r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(name)))
		cfShellIDList = uint16(r)
	})
	if cfShellIDList == 0 {
		return nil
	}
	return withHGlobalFormat(dataObj, cfShellIDList, cidaPaths)
}

// withHGlobalFormat fetches format cf as an HGLOBAL and passes it to read; the
// medium is released afterwards (read must not free the handle).
func withHGlobalFormat(dataObj uintptr, cf uint16, read func(h uintptr) []string) []string {
	fe := formatEtc{cfFormat: cf, dwAspect: dvaspectContent, lindex: -1, tymed: tymedHGlobal}
	var med stgMedium
	if hr := dropComCall(dataObj, slotIDataGetData, uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&med))); !SucceededHRESULT(hr) {
		return nil
	}
	defer procReleaseStgMedium.Call(uintptr(unsafe.Pointer(&med)))
	if med.tymed != tymedHGlobal || med.hGlobal == 0 {
		return nil
	}
	return read(med.hGlobal)
}

// cidaPaths resolves a CIDA (folder PIDL plus relative item PIDLs) to paths.
// Items without a file-system path (virtual shell items) are skipped.
func cidaPaths(h uintptr) []string {
	size, _, _ := procGlobalSize.Call(h)
	base, _, _ := procGlobalLock.Call(h)
	if base == 0 || size < 8 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	raw := unsafe.Slice((*byte)(ptrFromUintptr(base)), int(size))
	u32 := func(off int) (uint32, bool) {
		if off < 0 || off+4 > len(raw) {
			return 0, false
		}
		return uint32(raw[off]) | uint32(raw[off+1])<<8 | uint32(raw[off+2])<<16 | uint32(raw[off+3])<<24, true
	}
	cidl, ok := u32(0)
	if !ok || cidl == 0 || int(cidl) > (len(raw)-8)/4 {
		return nil
	}
	folderOff, _ := u32(4)
	if int(folderOff) >= len(raw) {
		return nil
	}
	var paths []string
	for i := 1; i <= int(cidl); i++ {
		itemOff, ok := u32(4 + 4*i)
		if !ok || int(itemOff) >= len(raw) {
			continue
		}
		full, _, _ := procILCombine.Call(base+uintptr(folderOff), base+uintptr(itemOff))
		if full == 0 {
			continue
		}
		buf := make([]uint16, 32768)
		r, _, _ := procSHGetPathFromIDListW.Call(full, uintptr(unsafe.Pointer(&buf[0])))
		_, _, _ = procILFree.Call(full)
		if r != 0 {
			paths = append(paths, syscall.UTF16ToString(buf))
		}
	}
	return paths
}

// installDropTargets registers the Go drop target on every descendant window of w
// not registered yet (wry drag_drop.rs). It runs again after navigations, which can recreate
// WebView2's child windows. Our own bookkeeping decides what is registered: the
// "OleDropTargetInterface" window property is an OLE implementation detail and is
// not an IDropTarget pointer that may be called. UI thread.
func (w *Window) installDropTargets() error {
	parent := w.HWND()
	if parent == 0 || !w.dragDropEnabled {
		return nil
	}
	dropMu.Lock()
	// Forget children WebView2 destroyed (OLE dropped their registration with the
	// window): a recycled HWND value must not look registered already.
	live := dropByHWND[parent][:0]
	for _, r := range dropByHWND[parent] {
		if isLiveChild(parent, r.child) {
			live = append(live, r)
		}
	}
	dropByHWND[parent] = live
	done := make(map[uintptr]bool, len(live))
	for _, r := range live {
		done[r.child] = true
	}
	dropMu.Unlock()

	var firstErr error
	for _, child := range childWindows(parent) {
		if done[child] {
			continue
		}
		target := newDropTarget(w, parent)
		_, _, _ = procRevokeDragDrop.Call(child)
		hr, _, _ := procRegisterDragDrop.Call(child, target)
		comRelease(ptrFromUintptr(target)) // OLE holds its own reference on success
		if !SucceededHRESULT(hr) {
			if firstErr == nil {
				firstErr = fmt.Errorf("RegisterDragDrop(%#x): HRESULT 0x%08x", child, uint32(hr))
			}
			continue
		}
		dropMu.Lock()
		dropByHWND[parent] = append(dropByHWND[parent], windowDropTarget{child: child, target: target})
		dropMu.Unlock()
	}
	return firstErr
}

func isLiveChild(parent, child uintptr) bool {
	if r, _, _ := procIsWindow.Call(child); r == 0 {
		return false
	}
	r, _, _ := procIsChild.Call(parent, child)
	return r != 0
}

var (
	enumChildOnce sync.Once
	enumChildCB   uintptr
	enumChildMu   sync.Mutex
	enumChildOut  []uintptr
)

// childWindows lists every descendant of parent, including WebView2's
// browser-process windows (Chrome_WidgetWin_1 and below): as in wry, the target
// is registered on all of them, because OLE finds the drop target from the window
// under the cursor, which belongs to the browser process.
func childWindows(parent uintptr) []uintptr {
	enumChildOnce.Do(func() {
		enumChildCB = syscall.NewCallback(func(child, _ uintptr) uintptr {
			enumChildOut = append(enumChildOut, child)
			return 1
		})
	})
	enumChildMu.Lock()
	defer enumChildMu.Unlock()
	enumChildOut = nil
	procEnumChildWindows.Call(parent, enumChildCB, 0)
	out := enumChildOut
	enumChildOut = nil
	return out
}

// releaseDropTargets revokes the wrappers registered for parent. UI thread.
func releaseDropTargets(parent uintptr) {
	dropMu.Lock()
	regs := dropByHWND[parent]
	delete(dropByHWND, parent)
	dropMu.Unlock()
	for _, r := range regs {
		_, _, _ = procRevokeDragDrop.Call(r.child)
	}
}

// disableExternalDrop turns off ICoreWebView2Controller4::AllowExternalDrop so
// WebView2 never navigates to dropped content.
func disableExternalDrop(ctrl *ICoreWebView2Controller) error {
	var c4 uintptr
	hr, _, _ := comSyscall(ctrl.Vtbl.QueryInterface, uintptr(unsafe.Pointer(ctrl)), uintptr(unsafe.Pointer(&iidController4)), uintptr(unsafe.Pointer(&c4)))
	if !SucceededHRESULT(hr) || c4 == 0 {
		return fmt.Errorf("QueryInterface(ICoreWebView2Controller4): HRESULT 0x%08x", uint32(hr))
	}
	defer comRelease(ptrFromUintptr(c4))
	if hr := dropComCall(c4, slotController4PutAllowExternalDrop, 0); !SucceededHRESULT(hr) {
		return fmt.Errorf("put_AllowExternalDrop: HRESULT 0x%08x", uint32(hr))
	}
	return nil
}

// oleInitialize enables OLE drag and drop on the UI thread (RegisterDragDrop fails
// with CO_E_NOTINITIALIZED after only CoInitializeEx).
func oleInitialize() error {
	hr, _, _ := procOleInitialize.Call(0)
	if !SucceededHRESULT(hr) {
		return fmt.Errorf("OleInitialize: HRESULT 0x%08x", uint32(hr))
	}
	return nil
}

// dropComCall invokes a vtable slot of a raw COM pointer (see comSyscall for why
// out-parameters must escape).
//
//go:uintptrescapes
//go:noinline
func dropComCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(ptrFromUintptr(obj))
	fn := *(*uintptr)(ptrFromUintptr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r1, _, _ := comSyscall(fn, append([]uintptr{obj}, args...)...)
	return r1
}

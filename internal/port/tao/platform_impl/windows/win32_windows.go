//go:build windows

package windows

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

func init() { sys = user32{} }

var (
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")
	shcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	dwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	ntdllDLL    = syscall.NewLazyDLL("ntdll.dll")

	procChangeDisplaySettingsExW = user32DLL.NewProc("ChangeDisplaySettingsExW")
	procClientToScreen           = user32DLL.NewProc("ClientToScreen")
	procClipCursor               = user32DLL.NewProc("ClipCursor")
	procEnableMenuItem           = user32DLL.NewProc("EnableMenuItem")
	procEnableWindow             = user32DLL.NewProc("EnableWindow")
	procGetActiveWindow          = user32DLL.NewProc("GetActiveWindow")
	procGetClientRect            = user32DLL.NewProc("GetClientRect")
	procGetClipCursor            = user32DLL.NewProc("GetClipCursor")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procGetMonitorInfoW          = user32DLL.NewProc("GetMonitorInfoW")
	procGetSystemMenu            = user32DLL.NewProc("GetSystemMenu")
	procGetSystemMetrics         = user32DLL.NewProc("GetSystemMetrics")
	procGetWindowPlacement       = user32DLL.NewProc("GetWindowPlacement")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procInvalidateRgn            = user32DLL.NewProc("InvalidateRgn")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procMonitorFromRect          = user32DLL.NewProc("MonitorFromRect")
	procMonitorFromWindow        = user32DLL.NewProc("MonitorFromWindow")
	procPeekMessageW             = user32DLL.NewProc("PeekMessageW")
	procRegisterWindowMessageW   = user32DLL.NewProc("RegisterWindowMessageW")
	procSendMessageW             = user32DLL.NewProc("SendMessageW")
	procSetWindowLongW           = user32DLL.NewProc("SetWindowLongW")
	procSetWindowPlacement       = user32DLL.NewProc("SetWindowPlacement")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
	procShowCursor               = user32DLL.NewProc("ShowCursor")
	procShowWindow               = user32DLL.NewProc("ShowWindow")

	// Optional DPI procs (probed via Find()).
	procSetProcessDpiAwarenessContext = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareness        = shcoreDLL.NewProc("SetProcessDpiAwareness")
	procSetProcessDPIAware            = user32DLL.NewProc("SetProcessDPIAware")
	procEnableNonClientDpiScaling     = user32DLL.NewProc("EnableNonClientDpiScaling")
	procGetDpiForMonitor              = shcoreDLL.NewProc("GetDpiForMonitor")
	procGetDpiForWindow               = user32DLL.NewProc("GetDpiForWindow")
	procIsProcessDPIAware             = user32DLL.NewProc("IsProcessDPIAware")
	procGetDC                         = user32DLL.NewProc("GetDC")
	procGetDeviceCaps                 = gdi32DLL.NewProc("GetDeviceCaps")
	procReleaseDC                     = user32DLL.NewProc("ReleaseDC")
	procGetSystemMetricsForDpi        = user32DLL.NewProc("GetSystemMetricsForDpi")
	procAdjustWindowRectExForDpi      = user32DLL.NewProc("AdjustWindowRectExForDpi")
	procAdjustWindowRectEx            = user32DLL.NewProc("AdjustWindowRectEx")
	procRtlGetVersion                 = ntdllDLL.NewProc("RtlGetVersion")

	// Monitors.
	procEnumDisplayMonitors    = user32DLL.NewProc("EnumDisplayMonitors")
	procMonitorFromPoint       = user32DLL.NewProc("MonitorFromPoint")
	procEnumDisplaySettingsExW = user32DLL.NewProc("EnumDisplaySettingsExW")

	// Window queries and geometry.
	procGetWindowLongW           = user32DLL.NewProc("GetWindowLongW")
	procGetMenu                  = user32DLL.NewProc("GetMenu")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procGetWindowTextLengthW     = user32DLL.NewProc("GetWindowTextLengthW")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procSetWindowTextW           = user32DLL.NewProc("SetWindowTextW")
	procRedrawWindow             = user32DLL.NewProc("RedrawWindow")
	procInvalidateRect           = user32DLL.NewProc("InvalidateRect")
	procUpdateWindow             = user32DLL.NewProc("UpdateWindow")
	procSetWindowDisplayAffinity = user32DLL.NewProc("SetWindowDisplayAffinity")

	// Window creation, class and DWM.
	procGetModuleHandleExW        = kernel32DLL.NewProc("GetModuleHandleExW")
	procRegisterClassExW          = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow             = user32DLL.NewProc("DestroyWindow")
	procRegisterTouchWindow       = user32DLL.NewProc("RegisterTouchWindow")
	procCreateRectRgn             = gdi32DLL.NewProc("CreateRectRgn")
	procDeleteObject              = gdi32DLL.NewProc("DeleteObject")
	procDwmEnableBlurBehindWindow = dwmapiDLL.NewProc("DwmEnableBlurBehindWindow")

	// Icons.
	procLoadImageW  = user32DLL.NewProc("LoadImageW")
	procDestroyIcon = user32DLL.NewProc("DestroyIcon")

	// Activation, input and messaging.
	procSetForegroundWindow = user32DLL.NewProc("SetForegroundWindow")
	procMapVirtualKeyW      = user32DLL.NewProc("MapVirtualKeyW")
	procSendInput           = user32DLL.NewProc("SendInput")
	procPostMessageW        = user32DLL.NewProc("PostMessageW")
)

// user32 implements win32. Structs are passed by pointer inside the argument list
// of LazyProc.Call, which keeps them alive and in place for the call.
type user32 struct{}

// isTrue is BOOL::as_bool of the result of a call. A BOOL has 32 bits; what the rest of
// the register holds is not defined.
func isTrue(r uintptr) bool { return int32(r) != 0 }

func (user32) ChangeDisplaySettingsEx(deviceName []uint16, mode *DEVMODEW, flags uint32) int32 {
	var name *uint16
	if len(deviceName) > 0 {
		name = &deviceName[0]
	}
	r, _, _ := procChangeDisplaySettingsExW.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(mode)), 0, uintptr(flags), 0)
	runtime.KeepAlive(deviceName)
	return int32(r)
}

func (user32) ClientToScreen(hwnd HWND, p POINT) (POINT, bool) {
	r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, isTrue(r)
}

func (user32) ClipCursor(rect *RECT) bool {
	r, _, _ := procClipCursor.Call(uintptr(unsafe.Pointer(rect)))
	return isTrue(r)
}

func (user32) EnableMenuItem(menu uintptr, item, flags uint32) {
	_, _, _ = procEnableMenuItem.Call(menu, uintptr(item), uintptr(flags))
}

func (user32) EnableWindow(hwnd HWND, enabled bool) bool {
	r, _, _ := procEnableWindow.Call(hwnd, boolArg(enabled))
	return isTrue(r)
}

func (user32) GetActiveWindow() HWND {
	r, _, _ := procGetActiveWindow.Call()
	return r
}

func (user32) GetForegroundWindow() HWND {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

func (user32) GetClientRect(hwnd HWND) (rect RECT, ok bool) {
	r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, isTrue(r)
}

func (user32) GetClipCursor() (rect RECT, ok bool) {
	r, _, _ := procGetClipCursor.Call(uintptr(unsafe.Pointer(&rect)))
	return rect, isTrue(r)
}

func (user32) GetMonitorInfo(monitor MonitorHandle) (MONITORINFOEXW, bool) {
	info := MONITORINFOEXW{CbSize: uint32(unsafe.Sizeof(MONITORINFOEXW{}))}
	r, _, _ := procGetMonitorInfoW.Call(uintptr(monitor), uintptr(unsafe.Pointer(&info)))
	return info, isTrue(r)
}

func (user32) GetSystemMenu(hwnd HWND) uintptr {
	r, _, _ := procGetSystemMenu.Call(hwnd, 0)
	return r
}

func (user32) GetSystemMetrics(index int32) int32 {
	r, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(r)
}

func (user32) GetWindowPlacement(hwnd HWND) (WINDOWPLACEMENT, bool) {
	// Upstream passes a zeroed struct although the documentation asks for Length.
	// Windows accepts that and fills in Length, so the saved placement can be set
	// again (port/reference/windows-window, scenario "placement"): no difference.
	p := WINDOWPLACEMENT{Length: uint32(unsafe.Sizeof(WINDOWPLACEMENT{}))}
	r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, isTrue(r)
}

func (user32) GetWindowRect(hwnd HWND) (rect RECT, ok bool) {
	r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, isTrue(r)
}

func (user32) InvalidateRgn(hwnd HWND) { _, _, _ = procInvalidateRgn.Call(hwnd, 0, 0) }

func (user32) IsIconic(hwnd HWND) bool {
	r, _, _ := procIsIconic.Call(hwnd)
	return isTrue(r)
}

func (user32) MonitorFromRect(rect RECT, flags uint32) MonitorHandle {
	r, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rect)), uintptr(flags))
	return MonitorHandle(r)
}

func (user32) MonitorFromWindow(hwnd HWND, flags uint32) MonitorHandle {
	r, _, _ := procMonitorFromWindow.Call(hwnd, uintptr(flags))
	return MonitorHandle(r)
}

func (user32) PeekMessageNoRemove() {
	const pmNoRemove = 0
	var msg struct {
		hwnd           uintptr
		message        uint32
		wParam, lParam uintptr
		time           uint32
		pt             POINT
		private        uint32
	}
	_, _, _ = procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmNoRemove)
}

func (user32) RegisterWindowMessage(name string) uint32 {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(r)
}

func (user32) SendMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) {
	_, _, _ = procSendMessageW.Call(hwnd, uintptr(msg), wParam, lParam)
}

func (user32) SetWindowLong(hwnd HWND, index int32, value uint32) {
	_, _, _ = procSetWindowLongW.Call(hwnd, uintptr(index), uintptr(value))
}

func (user32) SetWindowPlacement(hwnd HWND, placement WINDOWPLACEMENT) {
	_, _, _ = procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&placement)))
}

func (user32) SetWindowPos(hwnd, after HWND, x, y, cx, cy int32, flags uint32) {
	_, _, _ = procSetWindowPos.Call(hwnd, after, uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
}

func (user32) ShowCursor(show bool) { _, _, _ = procShowCursor.Call(boolArg(show)) }

func (user32) ShowWindow(hwnd HWND, cmd int32) { _, _, _ = procShowWindow.Call(hwnd, uintptr(cmd)) }

// Package-level single callback slot for EnumDisplayMonitors.
// EnumDisplayMonitors passes an opaque integer ID via LPARAM instead of a Go
// pointer.
var monitorEnumCallbackOnce = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(monitorEnumProc)
})

func monitorEnumProc(hmonitor, hdc, lprc, lParam uintptr) uintptr {
	if !dispatchMonitorEnum(lParam, MonitorHandle(hmonitor)) {
		return 0
	}
	return 1
}

// initDataTable stores active *InitData pointers by opaque ID for the duration
// of CreateWindowExW, avoiding raw Go pointers in lParam.
var (
	initDataMu     sync.Mutex
	initDataNextID uintptr
	initDataTable  = make(map[uintptr]*InitData)
)

// LookupInitData retrieves an active *InitData by the opaque ID passed as
// CREATESTRUCTW.lpCreateParams. Used by the window procedure on WM_NCCREATE
// and WM_CREATE.
func LookupInitData(id uintptr) (*InitData, bool) {
	initDataMu.Lock()
	defer initDataMu.Unlock()
	d, ok := initDataTable[id]
	return d, ok
}

func registerInitData(d *InitData) uintptr {
	initDataMu.Lock()
	defer initDataMu.Unlock()
	initDataNextID++
	id := initDataNextID
	initDataTable[id] = d
	return id
}

func unregisterInitData(id uintptr) {
	initDataMu.Lock()
	defer initDataMu.Unlock()
	delete(initDataTable, id)
}

func (user32) SetProcessDpiAwarenessContext(context uintptr) (bool, bool) {
	if procSetProcessDpiAwarenessContext.Find() != nil {
		return false, false
	}
	r, _, _ := procSetProcessDpiAwarenessContext.Call(context)
	return isTrue(r), true
}

func (user32) SetProcessDpiAwareness(value int32) (int32, bool) {
	if procSetProcessDpiAwareness.Find() != nil {
		return 0, false
	}
	r, _, _ := procSetProcessDpiAwareness.Call(uintptr(value))
	return int32(r), true
}

func (user32) SetProcessDPIAware() (bool, bool) {
	if procSetProcessDPIAware.Find() != nil {
		return false, false
	}
	r, _, _ := procSetProcessDPIAware.Call()
	return isTrue(r), true
}

func (user32) EnableNonClientDpiScaling(hwnd HWND) (bool, bool) {
	if procEnableNonClientDpiScaling.Find() != nil {
		return false, false
	}
	r, _, _ := procEnableNonClientDpiScaling.Call(hwnd)
	return isTrue(r), true
}

func (user32) HasGetDpiForMonitor() bool {
	return procGetDpiForMonitor.Find() == nil
}

func (user32) GetDpiForMonitor(monitor MonitorHandle, dpiType int32) (uint32, uint32, bool, bool) {
	if procGetDpiForMonitor.Find() != nil {
		return 0, 0, false, false
	}
	var dpiX, dpiY uint32
	r, _, _ := procGetDpiForMonitor.Call(uintptr(monitor), uintptr(dpiType), uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
	return dpiX, dpiY, int32(r) >= 0, true // HRESULT::is_ok
}

func (user32) GetDpiForWindow(hwnd HWND) (uint32, bool) {
	if procGetDpiForWindow.Find() != nil {
		return 0, false
	}
	r, _, _ := procGetDpiForWindow.Call(hwnd)
	return uint32(r), true
}

func (user32) IsProcessDPIAware() bool {
	if procIsProcessDPIAware.Find() != nil {
		return false
	}
	r, _, _ := procIsProcessDPIAware.Call()
	return isTrue(r)
}

func (user32) GetDC(hwnd HWND) HDC {
	r, _, _ := procGetDC.Call(hwnd)
	return r
}

func (user32) GetDeviceCaps(hdc HDC, index int32) int32 {
	r, _, _ := procGetDeviceCaps.Call(hdc, uintptr(index))
	return int32(r)
}

func (user32) ReleaseDC(hwnd HWND, hdc HDC) int32 {
	r, _, _ := procReleaseDC.Call(hwnd, hdc)
	return int32(r)
}

func (user32) GetSystemMetricsForDPI(index int32, dpi uint32) (int32, bool) {
	if procGetSystemMetricsForDpi.Find() != nil {
		return 0, false
	}
	r, _, _ := procGetSystemMetricsForDpi.Call(uintptr(index), uintptr(dpi))
	return int32(r), true
}

func (user32) HasAdjustWindowRectExForDPI() bool {
	return procAdjustWindowRectExForDpi.Find() == nil
}

func (user32) AdjustWindowRectExForDPI(rect RECT, style uint32, hasMenu bool, exStyle uint32, dpi uint32) (RECT, bool) {
	r, _, _ := procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&rect)), uintptr(style), boolArg(hasMenu), uintptr(exStyle), uintptr(dpi))
	return rect, isTrue(r)
}

func (user32) AdjustWindowRectEx(rect RECT, style uint32, hasMenu bool, exStyle uint32) (RECT, error) {
	r, _, err := procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rect)), uintptr(style), boolArg(hasMenu), uintptr(exStyle))
	if !isTrue(r) {
		return rect, err
	}
	return rect, nil
}

func (user32) GetWindowsBuildVersion() uint32 {
	if procRtlGetVersion.Find() != nil {
		return 0
	}
	var info OSVERSIONINFOEXW
	info.DwOSVersionInfoSize = uint32(unsafe.Sizeof(info))
	r, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info)))
	if int32(r) != 0 { // an NTSTATUS
		return 0
	}
	return info.DwBuildNumber
}

func (user32) EnumDisplayMonitors(fn func(MonitorHandle) bool) {
	id := registerMonitorEnum(fn)
	defer unregisterMonitorEnum(id)
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, monitorEnumCallbackOnce(), id)
}

func (user32) MonitorFromPoint(pt POINT, flags uint32) MonitorHandle {
	// POINT is two int32 fields (8 bytes), passed by value as one register/slot on
	// both amd64 and arm64.
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32
	r, _, _ := procMonitorFromPoint.Call(packed, uintptr(flags))
	return MonitorHandle(r)
}

func (user32) EnumDisplaySettingsEx(deviceName []uint16, modeNum uint32, flags uint32) (DEVMODEW, bool) {
	var name *uint16
	if len(deviceName) > 0 {
		name = &deviceName[0]
	}
	var mode DEVMODEW
	mode.DmSize = uint16(unsafe.Sizeof(mode))
	r, _, _ := procEnumDisplaySettingsExW.Call(uintptr(unsafe.Pointer(name)), uintptr(modeNum), uintptr(unsafe.Pointer(&mode)), uintptr(flags))
	runtime.KeepAlive(deviceName)
	return mode, isTrue(r)
}

func (user32) GetWindowLong(hwnd HWND, index int32) uint32 {
	r, _, _ := procGetWindowLongW.Call(hwnd, uintptr(index))
	return uint32(r)
}

func (user32) GetMenu(hwnd HWND) HMENU {
	r, _, _ := procGetMenu.Call(hwnd)
	return r
}

func (user32) IsWindowVisible(hwnd HWND) bool {
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return isTrue(r)
}

func (user32) GetWindowTextLength(hwnd HWND) int32 {
	r, _, _ := procGetWindowTextLengthW.Call(hwnd)
	return int32(r)
}

func (user32) GetWindowText(hwnd HWND, buf []uint16) int32 {
	if len(buf) == 0 {
		return 0
	}
	r, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	runtime.KeepAlive(buf)
	return int32(r)
}

func (user32) SetWindowText(hwnd HWND, text []uint16) bool {
	var p *uint16
	if len(text) > 0 {
		p = &text[0]
	}
	r, _, _ := procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(text)
	return isTrue(r)
}

func (user32) RedrawWindow(hwnd HWND, flags uint32) bool {
	r, _, _ := procRedrawWindow.Call(hwnd, 0, 0, uintptr(flags))
	return isTrue(r)
}

func (user32) InvalidateRect(hwnd HWND, erase bool) bool {
	r, _, _ := procInvalidateRect.Call(hwnd, 0, boolArg(erase))
	return isTrue(r)
}

func (user32) UpdateWindow(hwnd HWND) bool {
	r, _, _ := procUpdateWindow.Call(hwnd)
	return isTrue(r)
}

func (user32) SetWindowDisplayAffinity(hwnd HWND, affinity uint32) bool {
	r, _, _ := procSetWindowDisplayAffinity.Call(hwnd, uintptr(affinity))
	return isTrue(r)
}

func (user32) GetInstanceHandle() HINSTANCE {
	const (
		getModuleHandleExFlagUnchangedRefcount = 0x00000002
		getModuleHandleExFlagFromAddress       = 0x00000004
	)
	var hModule HINSTANCE
	// Pass the address of a package-level variable so the module containing this
	// code is returned (matching upstream __ImageBase, including in DLLs).
	r, _, _ := procGetModuleHandleExW.Call(
		getModuleHandleExFlagFromAddress|getModuleHandleExFlagUnchangedRefcount,
		uintptr(unsafe.Pointer(&user32DLL)),
		uintptr(unsafe.Pointer(&hModule)),
	)
	if !isTrue(r) {
		// Upstream reads a linker symbol, which cannot fail. The executable is the
		// right module unless this code is in a DLL.
		_, _, _ = procGetModuleHandleExW.Call(getModuleHandleExFlagUnchangedRefcount, 0, uintptr(unsafe.Pointer(&hModule)))
	}
	return hModule
}

func (user32) RegisterClassEx(class *WNDCLASSEXW, className []uint16) bool {
	cls := *class
	if len(className) > 0 {
		cls.LpszClassName = &className[0]
	}
	r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))
	runtime.KeepAlive(className)
	return uint16(r) != 0 // an ATOM
}

func (user32) CreateWindowEx(exStyle uint32, className, windowName []uint16, style uint32, x, y, width, height int32, parent HWND, menu HMENU, instance HINSTANCE, initData *InitData) (HWND, error) {
	var clsPtr, titlePtr *uint16
	if len(className) > 0 {
		clsPtr = &className[0]
	}
	if len(windowName) > 0 {
		titlePtr = &windowName[0]
	}
	var lpParam uintptr
	if initData != nil {
		lpParam = registerInitData(initData)
		defer unregisterInitData(lpParam)
	}
	r, _, lastErr := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(style),
		uintptr(uint32(x)),
		uintptr(uint32(y)),
		uintptr(uint32(width)),
		uintptr(uint32(height)),
		parent,
		menu,
		instance,
		lpParam,
	)
	runtime.KeepAlive(className)
	runtime.KeepAlive(windowName)
	if r == 0 {
		if lastErr != nil && lastErr != syscall.Errno(0) {
			return 0, lastErr
		}
		return 0, fmt.Errorf("CreateWindowExW returned null")
	}
	return r, nil
}

func (user32) DestroyWindow(hwnd HWND) bool {
	r, _, _ := procDestroyWindow.Call(hwnd)
	return isTrue(r)
}

func (user32) RegisterTouchWindow(hwnd HWND, flags uint32) bool {
	r, _, _ := procRegisterTouchWindow.Call(hwnd, uintptr(flags))
	return isTrue(r)
}

func (user32) CreateRectRgn(left, top, right, bottom int32) HRGN {
	r, _, _ := procCreateRectRgn.Call(uintptr(uint32(left)), uintptr(uint32(top)), uintptr(uint32(right)), uintptr(uint32(bottom)))
	return r
}

func (user32) DeleteObject(obj uintptr) bool {
	r, _, _ := procDeleteObject.Call(obj)
	return isTrue(r)
}

func (user32) DwmEnableBlurBehindWindow(hwnd HWND, bb *DWM_BLURBEHIND) int32 {
	if bb == nil {
		return -1
	}
	// DWM_BLURBEHIND uses 1-byte packing in dwmapi.h:
	// offset 0: dwFlags (u32), 4: fEnable (BOOL/i32), 8: hRgnBlur (HRGN),
	// 8+ptrSize: fTransitionOnMaximized (BOOL/i32).
	const ptrSize = unsafe.Sizeof(uintptr(0))
	if ptrSize == 8 {
		var buf [20]byte
		binary.LittleEndian.PutUint32(buf[0:4], bb.DwFlags)
		binary.LittleEndian.PutUint32(buf[4:8], uint32(bb.FEnable))
		binary.LittleEndian.PutUint64(buf[8:16], uint64(bb.HRgnBlur))
		binary.LittleEndian.PutUint32(buf[16:20], uint32(bb.FTransitionOnMaximized))
		r, _, _ := procDwmEnableBlurBehindWindow.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])))
		return int32(r)
	}
	var buf [16]byte
	binary.LittleEndian.PutUint32(buf[0:4], bb.DwFlags)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(bb.FEnable))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(bb.HRgnBlur))
	binary.LittleEndian.PutUint32(buf[12:16], uint32(bb.FTransitionOnMaximized))
	r, _, _ := procDwmEnableBlurBehindWindow.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])))
	return int32(r)
}

func (user32) LoadImage(instance HINSTANCE, name []uint16, imgType uint32, cx, cy int32, flags uint32) (HICON, error) {
	var namePtr *uint16
	if len(name) > 0 {
		namePtr = &name[0]
	}
	r, _, lastErr := procLoadImageW.Call(
		instance,
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(imgType),
		uintptr(uint32(cx)),
		uintptr(uint32(cy)),
		uintptr(flags),
	)
	runtime.KeepAlive(name)
	if r == 0 {
		if lastErr != nil && lastErr != syscall.Errno(0) {
			return 0, lastErr
		}
		return 0, fmt.Errorf("LoadImageW returned null")
	}
	return HICON(r), nil
}

func (user32) DestroyIcon(icon HICON) bool {
	r, _, _ := procDestroyIcon.Call(icon)
	return isTrue(r)
}

func (user32) SetForegroundWindow(hwnd HWND) bool {
	r, _, _ := procSetForegroundWindow.Call(hwnd)
	return isTrue(r)
}

func (user32) MapVirtualKey(code, mapType uint32) uint32 {
	r, _, _ := procMapVirtualKeyW.Call(uintptr(code), uintptr(mapType))
	return uint32(r)
}

func (user32) SendInput(inputs []INPUT) uint32 {
	if len(inputs) == 0 {
		return 0
	}
	r, _, _ := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	runtime.KeepAlive(inputs)
	return uint32(r)
}

func (user32) PostMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) bool {
	r, _, _ := procPostMessageW.Call(hwnd, uintptr(msg), wParam, lParam)
	return isTrue(r)
}

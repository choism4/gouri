//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	ole32DLL    = syscall.NewLazyDLL("ole32.dll")
	comdlg32DLL = syscall.NewLazyDLL("comdlg32.dll")
	shlwapiDLL  = syscall.NewLazyDLL("shlwapi.dll")
	advapi32DLL = syscall.NewLazyDLL("advapi32.dll")
	shell32DLL  = syscall.NewLazyDLL("shell32.dll")
	shcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	dwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	dcompDLL    = syscall.NewLazyDLL("dcomp.dll")

	procRegisterClassExW  = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32DLL.NewProc("CreateWindowExW")
	procShowWindow        = user32DLL.NewProc("ShowWindow")
	procUpdateWindow      = user32DLL.NewProc("UpdateWindow")
	procSetWindowTextW    = user32DLL.NewProc("SetWindowTextW")
	procSetWindowPos      = user32DLL.NewProc("SetWindowPos")
	procGetClientRect            = user32DLL.NewProc("GetClientRect")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procGetWindowPlacement       = user32DLL.NewProc("GetWindowPlacement")
	procSetWindowPlacement       = user32DLL.NewProc("SetWindowPlacement")
	procAdjustWindowRectE        = user32DLL.NewProc("AdjustWindowRectEx")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsWindow                 = user32DLL.NewProc("IsWindow")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procIsZoomed                 = user32DLL.NewProc("IsZoomed")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procGetWindowLongPtrW        = user32DLL.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32DLL.NewProc("SetWindowLongPtrW")
	procGetWindowLongW           = user32DLL.NewProc("GetWindowLongW")
	procSetWindowLongW           = user32DLL.NewProc("SetWindowLongW")
	procClientToScreen           = user32DLL.NewProc("ClientToScreen")
	procSetCursor                = user32DLL.NewProc("SetCursor")
	procSetCapture               = user32DLL.NewProc("SetCapture")
	procGetCapture               = user32DLL.NewProc("GetCapture")
	procTrackMouseEvent          = user32DLL.NewProc("TrackMouseEvent")
	procMonitorFromWindow        = user32DLL.NewProc("MonitorFromWindow")
	procMonitorFromRect          = user32DLL.NewProc("MonitorFromRect")
	procMonitorFromPoint         = user32DLL.NewProc("MonitorFromPoint")
	procEnumDisplayMonitors      = user32DLL.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW          = user32DLL.NewProc("GetMonitorInfoW")
	procSetParent                = user32DLL.NewProc("SetParent")
	procFindWindowExW            = user32DLL.NewProc("FindWindowExW")
	procGetDpiForWindow          = user32DLL.NewProc("GetDpiForWindow")
	procGetDpiForSystem          = user32DLL.NewProc("GetDpiForSystem")
	procAdjustWindowRectExForDpi = user32DLL.NewProc("AdjustWindowRectExForDpi")
	procSetProcessDpiAwarenessCtx = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procGetThreadDpiAwarenessCtx  = user32DLL.NewProc("GetThreadDpiAwarenessContext")
	procGetAwarenessFromDpiCtx    = user32DLL.NewProc("GetAwarenessFromDpiAwarenessContext")
	procSetProcessDPIAware        = user32DLL.NewProc("SetProcessDPIAware")
	procGetFocus                  = user32DLL.NewProc("GetFocus")
	procIsChild                   = user32DLL.NewProc("IsChild")
	procGetCursorPos              = user32DLL.NewProc("GetCursorPos")
	procDestroyWindow     = user32DLL.NewProc("DestroyWindow")
	procPostMessageW      = user32DLL.NewProc("PostMessageW")
	procSendMessageW      = user32DLL.NewProc("SendMessageW")
	procPostQuitMessage   = user32DLL.NewProc("PostQuitMessage")
	procGetMessageW       = user32DLL.NewProc("GetMessageW")
	procTranslateMessage  = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW  = user32DLL.NewProc("DispatchMessageW")
	procDefWindowProcW    = user32DLL.NewProc("DefWindowProcW")
	procLoadCursorW          = user32DLL.NewProc("LoadCursorW")
	procGetSystemMetrics     = user32DLL.NewProc("GetSystemMetrics")
	procGetSystemMetricsForDpi = user32DLL.NewProc("GetSystemMetricsForDpi")
	procFillRect             = user32DLL.NewProc("FillRect")
	procInvalidateRect       = user32DLL.NewProc("InvalidateRect")
	procSetForegroundWin     = user32DLL.NewProc("SetForegroundWindow")

	procCreateSolidBrush = gdi32DLL.NewProc("CreateSolidBrush")
	procCreateDIBSection = gdi32DLL.NewProc("CreateDIBSection")
	procCreateBitmap     = gdi32DLL.NewProc("CreateBitmap")
	procDeleteObject     = gdi32DLL.NewProc("DeleteObject")
	procSetFocus          = user32DLL.NewProc("SetFocus")
	procReleaseCapture    = user32DLL.NewProc("ReleaseCapture")
	procMessageBoxW       = user32DLL.NewProc("MessageBoxW")

	procGetCurrentThreadID   = kernel32DLL.NewProc("GetCurrentThreadId")
	procGetCurrentProcessID  = kernel32DLL.NewProc("GetCurrentProcessId")
	procProcessIdToSessionId = kernel32DLL.NewProc("ProcessIdToSessionId")
	procGetModuleHandleW     = kernel32DLL.NewProc("GetModuleHandleW")
	procLoadLibraryW       = kernel32DLL.NewProc("LoadLibraryW")
	procGetProcAddress     = kernel32DLL.NewProc("GetProcAddress")

	procCoInitializeEx = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize = ole32DLL.NewProc("CoUninitialize")
	procCoTaskMemAlloc = ole32DLL.NewProc("CoTaskMemAlloc")
	procCoTaskMemFree  = ole32DLL.NewProc("CoTaskMemFree")

	procGetOpenFileNameW = comdlg32DLL.NewProc("GetOpenFileNameW")
	procGetSaveFileNameW = comdlg32DLL.NewProc("GetSaveFileNameW")

	procSHCreateMemStream = shlwapiDLL.NewProc("SHCreateMemStream")

	procRegOpenKeyExW    = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32DLL.NewProc("RegQueryValueExW")
	procRegGetValueW     = advapi32DLL.NewProc("RegGetValueW")
	procRegCloseKey      = advapi32DLL.NewProc("RegCloseKey")

	procDragQueryFileW                          = shell32DLL.NewProc("DragQueryFileW")
	procSHAppBarMessage                         = shell32DLL.NewProc("SHAppBarMessage")
	procSetCurrentProcessExplicitAppUserModelID = shell32DLL.NewProc("SetCurrentProcessExplicitAppUserModelID")
	procGetCurrentProcessExplicitAppUserModelID = shell32DLL.NewProc("GetCurrentProcessExplicitAppUserModelID")

	procDwmSetWindowAttribute       = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrameIntoClientArea = dwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")

	procSetProcessDpiAwareness = shcoreDLL.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor       = shcoreDLL.NewProc("GetDpiForMonitor")

	procDCompositionCreateDevice = dcompDLL.NewProc("DCompositionCreateDevice")
)

const (
	hkeyCurrentUser  uintptr = 0x80000001
	hkeyLocalMachine uintptr = 0x80000002
	keyRead          uintptr = 0x20019
	regSZ            uint32  = 1
)

// ptrFromUintptr converts a native Win32/COM address returned in a uintptr register
// into an unsafe.Pointer. Used exclusively for unmanaged Win32/COM memory addresses.
func ptrFromUintptr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		// Strip embedded NULs if any so Win32 never fails silently.
		cleaned := make([]rune, 0, len(s))
		for _, r := range s {
			if r != 0 {
				cleaned = append(cleaned, r)
			}
		}
		p, _ = syscall.UTF16PtrFromString(string(cleaned))
	}
	return p
}

func utf16PtrOrNil(s string) *uint16 {
	if s == "" {
		return nil
	}
	return utf16Ptr(s)
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var units []uint16
	for i := 0; ; i++ {
		u := *(*uint16)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*2))
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

func coInitializeSTA() (bool, error) {
	hr, _, _ := procCoInitializeEx.Call(0, COINIT_APARTMENTTHREADED)
	switch hr {
	case HRESULT_S_OK, HRESULT_S_FALSE:
		return true, nil
	case HRESULT_RPC_E_CHANGED_MODE:
		// Thread already initialized COM (e.g., MTA or STA by caller); do not call CoUninitialize.
		return false, nil
	default:
		return false, fmt.Errorf("CoInitializeEx failed: HRESULT 0x%08x", uint32(hr))
	}
}

func coUninitialize() {
	_, _, _ = procCoUninitialize.Call()
}

func coTaskMemAlloc(size uintptr) unsafe.Pointer {
	if size == 0 {
		size = 1
	}
	addr, _, _ := procCoTaskMemAlloc.Call(size)
	if addr == 0 {
		return nil
	}
	return ptrFromUintptr(addr)
}

func coTaskMemFree(p unsafe.Pointer) {
	if p != nil {
		_, _, _ = procCoTaskMemFree.Call(uintptr(p))
	}
}

func coTaskMemAllocUTF16(s string) *uint16 {
	units := utf16.Encode([]rune(s))
	byteLen := uintptr(len(units)+1) * 2
	raw := coTaskMemAlloc(byteLen)
	if raw == nil {
		return nil
	}
	dst := unsafe.Slice((*uint16)(raw), len(units)+1)
	copy(dst, units)
	dst[len(units)] = 0
	return (*uint16)(raw)
}

func takeCOMString(p *uint16) string {
	if p == nil {
		return ""
	}
	s := utf16PtrToString(p)
	coTaskMemFree(unsafe.Pointer(p))
	return s
}

func shCreateMemStream(data []byte) *IStream {
	var addr uintptr
	if len(data) == 0 {
		addr, _, _ = procSHCreateMemStream.Call(0, 0)
	} else {
		addr, _, _ = procSHCreateMemStream.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	}
	if addr == 0 {
		return nil
	}
	return (*IStream)(ptrFromUintptr(addr))
}

func getCurrentThreadID() uint32 {
	r1, _, _ := procGetCurrentThreadID.Call()
	return uint32(r1)
}

func isValidWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r1, _, _ := procIsWindow.Call(hwnd)
	return r1 != 0
}

func isWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r1, _, _ := procIsWindowVisible.Call(hwnd)
	return r1 != 0
}

func getWindowThreadID(hwnd uintptr) uint32 {
	if hwnd == 0 {
		return 0
	}
	r1, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	return uint32(r1)
}

func getCurrentSessionID() (uint32, bool) {
	pid, _, _ := procGetCurrentProcessID.Call()
	if pid == 0 {
		return 0, false
	}
	var sess uint32
	r1, _, _ := procProcessIdToSessionId.Call(pid, uintptr(unsafe.Pointer(&sess)))
	return sess, r1 != 0
}

func getModuleHandle() uintptr {
	r1, _, _ := procGetModuleHandleW.Call(0)
	return r1
}

func win32LoadLibrary(path string) (syscall.Handle, error) {
	if path == "" {
		return 0, fmt.Errorf("empty DLL path")
	}
	r1, _, err := procLoadLibraryW.Call(uintptr(unsafe.Pointer(utf16Ptr(path))))
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return 0, fmt.Errorf("LoadLibraryW(%q): %w", path, err)
		}
		return 0, fmt.Errorf("LoadLibraryW(%q) failed", path)
	}
	return syscall.Handle(r1), nil
}

func win32GetProcAddress(h syscall.Handle, name string) (uintptr, error) {
	nameBytes := append([]byte(name), 0)
	r1, _, err := procGetProcAddress.Call(uintptr(h), uintptr(unsafe.Pointer(&nameBytes[0])))
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return 0, fmt.Errorf("GetProcAddress(%q): %w", name, err)
		}
		return 0, fmt.Errorf("GetProcAddress(%q) failed", name)
	}
	return r1, nil
}

func regQueryStringValue(rootKey uintptr, subKey, valueName string) (string, bool) {
	var hKey uintptr
	r1, _, _ := procRegOpenKeyExW.Call(
		rootKey,
		uintptr(unsafe.Pointer(utf16Ptr(subKey))),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 || hKey == 0 {
		return "", false
	}
	defer procRegCloseKey.Call(hKey)

	var typ uint32
	var cbData uint32
	vPtr := utf16Ptr(valueName)
	r1, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(vPtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 != 0 || typ != regSZ || cbData < 2 {
		return "", false
	}

	buf := make([]uint16, (cbData+1)/2)
	r1, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(vPtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 != 0 {
		return "", false
	}
	return utf16SliceToString(buf), true
}

// computeOuterWindowSize converts a physical client size into the physical outer
// window size for style/exStyle at dpi. hasMenu must report whether the window has
// a menu bar, whose height comes out of the client area (tao adjust_size passes
// GetMenu(hwnd) != 0 as bMenu). The DPI-specific variant matters for a
// per-monitor-aware process: frame metrics scale with the monitor, and plain
// AdjustWindowRectEx always uses the system DPI.
func computeOuterWindowSize(clientW, clientH int, style, exStyle uint32, hasMenu bool, dpi uint32) (int32, int32) {
	rc := RECT{Left: 0, Top: 0, Right: int32(clientW), Bottom: int32(clientH)}
	var bMenu uintptr
	if hasMenu {
		bMenu = 1
	}
	if dpi != 0 && procAdjustWindowRectExForDpi.Find() == nil {
		_, _, _ = procAdjustWindowRectExForDpi.Call(
			uintptr(unsafe.Pointer(&rc)),
			uintptr(style),
			bMenu,
			uintptr(exStyle),
			uintptr(dpi),
		)
	} else {
		_, _, _ = procAdjustWindowRectE.Call(
			uintptr(unsafe.Pointer(&rc)),
			uintptr(style),
			bMenu,
			uintptr(exStyle),
		)
	}
	return rc.Right - rc.Left, rc.Bottom - rc.Top
}

// DPI awareness contexts and PROCESS_DPI_AWARENESS values (windef.h / shellscalingapi.h).
const (
	dpiAwarenessContextPerMonitorAware   = ^uintptr(2) // (DPI_AWARENESS_CONTEXT)-3
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	processPerMonitorDPIAware            = 2
	dpiAwarenessPerMonitorAware          = 2 // DPI_AWARENESS_PER_MONITOR_AWARE
)

var (
	dpiAwarenessOnce sync.Once
)

// enableProcessDPIAwareness opts the process into per-monitor DPI awareness (V2 where
// available) before the first window is created, mirroring tao's become_dpi_aware.
// Without it Windows bitmap-stretches the whole WebView2 surface on any display above
// 100% scale and GetDpiForWindow always reports 96, so ScaleFactor() is wrong.
// A process that already set its awareness (application manifest or host) keeps it.
func enableProcessDPIAwareness() {
	dpiAwarenessOnce.Do(func() {
		if procSetProcessDpiAwarenessCtx.Find() == nil {
			if r1, _, _ := procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2); r1 != 0 {
				return
			}
			// V2 needs Windows 10 1703; fall back to V1.
			_, _, _ = procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAware)
			return
		}
		if procSetProcessDpiAwareness.Find() == nil {
			_, _, _ = procSetProcessDpiAwareness.Call(processPerMonitorDPIAware)
			return
		}
		if procSetProcessDPIAware.Find() == nil {
			_, _, _ = procSetProcessDPIAware.Call()
		}
	})
}

// threadDPIAwareness returns the DPI_AWARENESS of the calling thread (-1 if unavailable).
func threadDPIAwareness() int {
	if procGetThreadDpiAwarenessCtx.Find() != nil || procGetAwarenessFromDpiCtx.Find() != nil {
		return -1
	}
	ctx, _, _ := procGetThreadDpiAwarenessCtx.Call()
	aw, _, _ := procGetAwarenessFromDpiCtx.Call(ctx)
	return int(int32(aw))
}

func getSystemDPI() uint32 {
	if procGetDpiForSystem.Find() != nil {
		return 96
	}
	dpi, _, _ := procGetDpiForSystem.Call()
	if dpi == 0 {
		return 96
	}
	return uint32(dpi)
}

func getWindowLongStyle(hwnd uintptr) uint32 {
	if procGetWindowLongPtrW.Find() == nil {
		r1, _, _ := procGetWindowLongPtrW.Call(hwnd, GWL_STYLE)
		return uint32(r1)
	}
	r1, _, _ := procGetWindowLongW.Call(hwnd, GWL_STYLE)
	return uint32(r1)
}

func setWindowLongStyle(hwnd uintptr, style uint32) {
	if procSetWindowLongPtrW.Find() == nil {
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, GWL_STYLE, uintptr(style))
		return
	}
	_, _, _ = procSetWindowLongW.Call(hwnd, GWL_STYLE, uintptr(style))
}

func getWindowMonitorInfo(hwnd uintptr) (MONITORINFO, bool) {
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
	if hMon == 0 {
		return MONITORINFO{}, false
	}
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	return mi, ok != 0
}

func getWindowDPI(hwnd uintptr) uint32 {
	if hwnd == 0 || procGetDpiForWindow.Find() != nil {
		return 96
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 96
	}
	return uint32(dpi)
}

func init() {
	querySystemDarkMode = queryWindowsAppsUseDarkTheme
}

// queryWindowsAppsUseDarkTheme queries
// HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize\AppsUseLightTheme
// via advapi32.dll RegGetValueW. Returns true when AppsUseLightTheme == 0
// (dark mode enabled), defaulting cleanly to false if the key/value is absent.
func queryWindowsAppsUseDarkTheme() bool {
	if procRegGetValueW.Find() != nil {
		return false
	}
	subKey := utf16Ptr(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	valueName := utf16Ptr("AppsUseLightTheme")
	var data uint32
	dataSize := uint32(unsafe.Sizeof(data))
	status, _, _ := procRegGetValueW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		uintptr(unsafe.Pointer(valueName)),
		uintptr(RRF_RT_REG_DWORD),
		0,
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&dataSize)),
	)
	runtime.KeepAlive(subKey)
	runtime.KeepAlive(valueName)
	if status != 0 {
		return false
	}
	return data == 0
}

// computeWindowOuterSize converts a physical client size into the physical outer
// window size. For undecorated windows, WM_NCCALCSIZE removes the non-client
// frame so outer size equals client size directly (matching tao).
func computeWindowOuterSize(clientW, clientH int, style, exStyle uint32, decorated, hasMenu bool, dpi uint32) (int32, int32) {
	if !decorated {
		return int32(clientW), int32(clientH)
	}
	return computeOuterWindowSize(clientW, clientH, style, exStyle, hasMenu, dpi)
}

func getSystemMetricsForDPI(index, dpi uint32) int32 {
	if dpi != 0 && procGetSystemMetricsForDpi.Find() == nil {
		v, _, _ := procGetSystemMetricsForDpi.Call(uintptr(index), uintptr(dpi))
		return int32(v)
	}
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(v)
}

func getMonitorInfoForRectOrWindow(rc *RECT, hwnd uintptr) (MONITORINFO, bool) {
	var hMon uintptr
	if rc != nil && procMonitorFromRect.Find() == nil {
		hMon, _, _ = procMonitorFromRect.Call(uintptr(unsafe.Pointer(rc)), MONITOR_DEFAULTTONULL)
	}
	if hMon == 0 && hwnd != 0 {
		hMon, _, _ = procMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
	}
	if hMon == 0 {
		return MONITORINFO{}, false
	}
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	return mi, ok != 0
}

func queryAutoHideTaskbarEdges() AutoHideTaskbarEdges {
	if procSHAppBarMessage.Find() != nil {
		return AutoHideTaskbarEdges{}
	}
	hasEdge := func(edge uint32) bool {
		data := APPBARDATA{
			CbSize: uint32(unsafe.Sizeof(APPBARDATA{})),
			UEdge:  edge,
		}
		r1, _, _ := procSHAppBarMessage.Call(ABM_GETAUTOHIDEBAR, uintptr(unsafe.Pointer(&data)))
		return r1 != 0
	}
	return AutoHideTaskbarEdges{
		Left:   hasEdge(ABE_LEFT),
		Top:    hasEdge(ABE_TOP),
		Right:  hasEdge(ABE_RIGHT),
		Bottom: hasEdge(ABE_BOTTOM),
	}
}

func setDwmFrameMargins(hwnd uintptr, margins MARGINS) {
	if hwnd == 0 || procDwmExtendFrameIntoClientArea.Find() != nil {
		return
	}
	_, _, _ = procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
}

func setDwmCornerPreference(hwnd uintptr, pref uint32) {
	if hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	_, _, _ = procDwmSetWindowAttribute.Call(
		hwnd,
		DWMWA_WINDOW_CORNER_PREFERENCE,
		uintptr(unsafe.Pointer(&pref)),
		unsafe.Sizeof(pref),
	)
}

func setDwmDarkMode(hwnd uintptr, darkVal uint32) {
	if hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	hr, _, _ := procDwmSetWindowAttribute.Call(
		hwnd,
		DWMWA_USE_IMMERSIVE_DARK_MODE,
		uintptr(unsafe.Pointer(&darkVal)),
		unsafe.Sizeof(darkVal),
	)
	if !SucceededHRESULT(hr) {
		_, _, _ = procDwmSetWindowAttribute.Call(
			hwnd,
			DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1,
			uintptr(unsafe.Pointer(&darkVal)),
			unsafe.Sizeof(darkVal),
		)
	}
}

// hdropPaths lists the files of an HDROP without taking ownership of it (the
// caller frees it, e.g. with ReleaseStgMedium).
func hdropPaths(hDrop uintptr) []string {
	if hDrop == 0 {
		return nil
	}
	count, _, _ := procDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	paths := make([]string, 0, int(count))
	for i := uintptr(0); i < count; i++ {
		nChars, _, _ := procDragQueryFileW.Call(hDrop, i, 0, 0)
		if nChars == 0 {
			continue
		}
		buf := make([]uint16, nChars+1)
		written, _, _ := procDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), nChars+1)
		if written > 0 {
			if s := utf16SliceToString(buf[:written]); s != "" {
				paths = append(paths, s)
			}
		}
	}
	return paths
}

// comSyscall invokes a COM vtable method. Unlike syscall.SyscallN (which is only
// //go:uintptrkeepalive), //go:uintptrescapes forces every &local passed as a
// uintptr onto the heap, as (*syscall.Proc).Call does. That matters for COM:
// WebView2 synchronously calls back into Go (AddRef/QueryInterface/Invoke on our
// NewCallback-backed objects) while the out-parameter is still being filled in, and
// a stack copy during that callback would leave the callee writing into the
// goroutine's old, freed stack (lost event tokens / out values, memory corruption).
//
//go:uintptrescapes
//go:noinline
func comSyscall(fn uintptr, args ...uintptr) (r1, r2 uintptr, err syscall.Errno) {
	return syscall.SyscallN(fn, args...)
}

var (
	procLoadImageW         = user32DLL.NewProc("LoadImageW")
	procLoadIconW          = user32DLL.NewProc("LoadIconW")
	procCreateIconIndirect = user32DLL.NewProc("CreateIconIndirect")
	procDestroyIcon        = user32DLL.NewProc("DestroyIcon")
)

const (
	appIconResourceID = 32512 // IDI_APPLICATION slot; the bundler embeds the app icon here
	imageIcon         = 1
	lrShared          = 0x00008000
	smCxIcon          = 11
	smCyIcon          = 12
	smCxSmIcon        = 49
	smCySmIcon        = 50
)

// loadAppIcons returns the window class icons: the executable's icon resource
// 32512 at the system large/small icon sizes (as tao does for Tauri-bundled exes),
// or the stock application icon when the executable carries none.
func createDCompositionDevice() (*IDCompositionDevice, error) {
	if err := procDCompositionCreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("dcomp.dll DCompositionCreateDevice unavailable: %w", err)
	}
	iid := IIDDCompositionDevice
	var dev *IDCompositionDevice
	hr, _, _ := procDCompositionCreateDevice.Call(
		0, // nullptr DXGI device -> system default desktop composition device
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&dev)),
	)
	if !SucceededHRESULT(hr) || dev == nil {
		return nil, fmt.Errorf("DCompositionCreateDevice failed: HRESULT 0x%08x", uint32(hr))
	}
	return dev, nil
}

func getMonitorDPI(hMon uintptr) uint32 {
	if hMon != 0 && procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := procGetDpiForMonitor.Call(
			hMon,
			MDT_EFFECTIVE_DPI,
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		if SucceededHRESULT(hr) && dpiX > 0 {
			return dpiX
		}
	}
	return getSystemDPI()
}

func loadAppIcons(hInst uintptr) (large, small uintptr) {
	load := func(cxMetric, cyMetric uintptr) uintptr {
		cx, _, _ := procGetSystemMetrics.Call(cxMetric)
		cy, _, _ := procGetSystemMetrics.Call(cyMetric)
		h, _, _ := procLoadImageW.Call(hInst, appIconResourceID, imageIcon, cx, cy, lrShared)
		return h
	}
	large = load(smCxIcon, smCyIcon)
	small = load(smCxSmIcon, smCySmIcon)
	if large == 0 || small == 0 {
		stock, _, _ := procLoadIconW.Call(0, appIconResourceID)
		if large == 0 {
			large = stock
		}
		if small == 0 {
			small = stock
		}
	}
	return large, small
}

// setProcessAppUserModelID applies the application identifier as the Windows
// process AppUserModelID via shell32.dll (non-fatal best-effort when non-empty).
func setProcessAppUserModelID(identifier string) {
	id := NormalizeAppUserModelID(identifier)
	if id == "" || procSetCurrentProcessExplicitAppUserModelID.Find() != nil {
		return
	}
	p := utf16Ptr(id)
	_, _, _ = procSetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

// getProcessAppUserModelID queries the process's current explicit AppUserModelID
// via shell32.dll, returning ("", false) when unset or unavailable.
func getProcessAppUserModelID() (string, bool) {
	if procGetCurrentProcessExplicitAppUserModelID.Find() != nil {
		return "", false
	}
	var raw *uint16
	hr, _, _ := procGetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(hr) || raw == nil {
		return "", false
	}
	return takeCOMString(raw), true
}

// createHICONFromRGBA builds a Win32 HICON from tightly-packed top-down 32-bit
// RGBA pixel data via CreateDIBSection + CreateBitmap + CreateIconIndirect.
func createHICONFromRGBA(rgba []byte, width, height int) (uintptr, error) {
	colorBits, andMask, err := BuildWin32IconBuffers(rgba, width, height)
	if err != nil {
		return 0, err
	}

	bmi := BITMAPINFO{
		BmiHeader: BITMAPINFOHEADER{
			BiSize:        uint32(unsafe.Sizeof(BITMAPINFOHEADER{})),
			BiWidth:       int32(width),
			BiHeight:      -int32(height), // negative = top-down DIB
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: BI_RGB,
			BiSizeImage:   uint32(len(colorBits)),
		},
	}

	var dibBits unsafe.Pointer
	hbmColor, _, callErr := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bmi)),
		DIB_RGB_COLORS,
		uintptr(unsafe.Pointer(&dibBits)),
		0,
		0,
	)
	if hbmColor == 0 || dibBits == nil {
		if hbmColor != 0 {
			_, _, _ = procDeleteObject.Call(hbmColor)
		}
		return 0, fmt.Errorf("windows: CreateDIBSection(%dx%d): %v", width, height, callErr)
	}
	defer procDeleteObject.Call(hbmColor)

	dst := unsafe.Slice((*byte)(dibBits), len(colorBits))
	copy(dst, colorBits)

	var maskPtr uintptr
	if len(andMask) > 0 {
		maskPtr = uintptr(unsafe.Pointer(&andMask[0]))
	}
	hbmMask, _, maskErr := procCreateBitmap.Call(
		uintptr(width),
		uintptr(height),
		1,
		1,
		maskPtr,
	)
	runtime.KeepAlive(andMask)
	if hbmMask == 0 {
		return 0, fmt.Errorf("windows: CreateBitmap(%dx%d): %v", width, height, maskErr)
	}
	defer procDeleteObject.Call(hbmMask)

	ii := ICONINFO{
		FIcon:    1,
		HbmMask:  hbmMask,
		HbmColor: hbmColor,
	}
	hIcon, _, iconErr := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if hIcon == 0 {
		return 0, fmt.Errorf("windows: CreateIconIndirect(%dx%d): %v", width, height, iconErr)
	}
	return hIcon, nil
}

func destroyHICON(hIcon uintptr) {
	if hIcon != 0 {
		_, _, _ = procDestroyIcon.Call(hIcon)
	}
}

func setWindowIconHandlesOnMain(hwnd, hIcon uintptr) {
	if hwnd == 0 {
		return
	}
	for _, pair := range WMSetIconArgs(hIcon) {
		_, _, _ = procSendMessageW.Call(hwnd, WM_SETICON, pair[0], pair[1])
	}
}

func getWindowPlacement(hwnd uintptr) (WINDOWPLACEMENT, bool) {
	if hwnd == 0 || procGetWindowPlacement.Find() != nil {
		return WINDOWPLACEMENT{}, false
	}
	wp := WINDOWPLACEMENT{Length: uint32(unsafe.Sizeof(WINDOWPLACEMENT{}))}
	ok, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
	return wp, ok != 0
}

func setWindowPlacement(hwnd uintptr, wp *WINDOWPLACEMENT) bool {
	if hwnd == 0 || wp == nil || procSetWindowPlacement.Find() != nil {
		return false
	}
	wp.Length = uint32(unsafe.Sizeof(WINDOWPLACEMENT{}))
	ok, _, _ := procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(wp)))
	return ok != 0
}

// markTaskbarFullscreenWindow notifies the Windows shell taskbar of a window's
// fullscreen state via ITaskbarList2::MarkFullscreenWindow (non-fatal best-effort).
func markTaskbarFullscreenWindow(hwnd uintptr, fullscreen bool) {
	if hwnd == 0 || procCoCreateInstance.Find() != nil {
		return
	}
	clsid := CLSIDTaskbarList
	iid := IIDTaskbarList2
	var taskbar *ITaskbarList2
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsid)),
		0,
		CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&taskbar)),
	)
	if !SucceededHRESULT(hr) || taskbar == nil {
		return
	}
	defer taskbar.Release()
	if !SucceededHRESULT(taskbar.HrInit()) {
		return
	}
	_ = taskbar.MarkFullscreenWindow(hwnd, fullscreen)
}

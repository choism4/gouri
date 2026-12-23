//go:build windows

package win32

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	User32DLL   = syscall.NewLazyDLL("user32.dll")
	Gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")
	Kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	Ole32DLL    = syscall.NewLazyDLL("ole32.dll")
	Comdlg32DLL = syscall.NewLazyDLL("comdlg32.dll")
	ShlwapiDLL  = syscall.NewLazyDLL("shlwapi.dll")
	Advapi32DLL = syscall.NewLazyDLL("advapi32.dll")
	Shell32DLL  = syscall.NewLazyDLL("shell32.dll")
	ShcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	DwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	DcompDLL    = syscall.NewLazyDLL("dcomp.dll")

	ProcRegisterClassExW          = User32DLL.NewProc("RegisterClassExW")
	ProcCreateWindowExW           = User32DLL.NewProc("CreateWindowExW")
	ProcShowWindow                = User32DLL.NewProc("ShowWindow")
	ProcUpdateWindow              = User32DLL.NewProc("UpdateWindow")
	ProcSetWindowTextW            = User32DLL.NewProc("SetWindowTextW")
	ProcSetWindowPos              = User32DLL.NewProc("SetWindowPos")
	ProcGetClientRect             = User32DLL.NewProc("GetClientRect")
	ProcGetWindowRect             = User32DLL.NewProc("GetWindowRect")
	ProcGetWindowPlacement        = User32DLL.NewProc("GetWindowPlacement")
	ProcSetWindowPlacement        = User32DLL.NewProc("SetWindowPlacement")
	ProcAdjustWindowRectE         = User32DLL.NewProc("AdjustWindowRectEx")
	ProcIsWindowVisible           = User32DLL.NewProc("IsWindowVisible")
	ProcIsWindow                  = User32DLL.NewProc("IsWindow")
	ProcGetWindowThreadProcessId  = User32DLL.NewProc("GetWindowThreadProcessId")
	ProcIsZoomed                  = User32DLL.NewProc("IsZoomed")
	ProcIsIconic                  = User32DLL.NewProc("IsIconic")
	ProcGetForegroundWindow       = User32DLL.NewProc("GetForegroundWindow")
	ProcGetWindowLongPtrW         = User32DLL.NewProc("GetWindowLongPtrW")
	ProcSetWindowLongPtrW         = User32DLL.NewProc("SetWindowLongPtrW")
	ProcGetWindowLongW            = User32DLL.NewProc("GetWindowLongW")
	ProcSetWindowLongW            = User32DLL.NewProc("SetWindowLongW")
	ProcClientToScreen            = User32DLL.NewProc("ClientToScreen")
	ProcSetCursor                 = User32DLL.NewProc("SetCursor")
	ProcSetCapture                = User32DLL.NewProc("SetCapture")
	ProcGetCapture                = User32DLL.NewProc("GetCapture")
	ProcTrackMouseEvent           = User32DLL.NewProc("TrackMouseEvent")
	ProcMonitorFromWindow         = User32DLL.NewProc("MonitorFromWindow")
	ProcMonitorFromRect           = User32DLL.NewProc("MonitorFromRect")
	ProcMonitorFromPoint          = User32DLL.NewProc("MonitorFromPoint")
	ProcEnumDisplayMonitors       = User32DLL.NewProc("EnumDisplayMonitors")
	ProcGetMonitorInfoW           = User32DLL.NewProc("GetMonitorInfoW")
	ProcSetParent                 = User32DLL.NewProc("SetParent")
	ProcFindWindowExW             = User32DLL.NewProc("FindWindowExW")
	ProcGetDpiForWindow           = User32DLL.NewProc("GetDpiForWindow")
	ProcGetDpiForSystem           = User32DLL.NewProc("GetDpiForSystem")
	ProcAdjustWindowRectExForDpi  = User32DLL.NewProc("AdjustWindowRectExForDpi")
	ProcSetProcessDpiAwarenessCtx = User32DLL.NewProc("SetProcessDpiAwarenessContext")
	ProcGetThreadDpiAwarenessCtx  = User32DLL.NewProc("GetThreadDpiAwarenessContext")
	ProcGetAwarenessFromDpiCtx    = User32DLL.NewProc("GetAwarenessFromDpiAwarenessContext")
	ProcSetProcessDPIAware        = User32DLL.NewProc("SetProcessDPIAware")
	ProcGetFocus                  = User32DLL.NewProc("GetFocus")
	ProcIsChild                   = User32DLL.NewProc("IsChild")
	ProcGetCursorPos              = User32DLL.NewProc("GetCursorPos")
	ProcDestroyWindow             = User32DLL.NewProc("DestroyWindow")
	ProcPostMessageW              = User32DLL.NewProc("PostMessageW")
	ProcSendMessageW              = User32DLL.NewProc("SendMessageW")
	ProcPostQuitMessage           = User32DLL.NewProc("PostQuitMessage")
	ProcGetMessageW               = User32DLL.NewProc("GetMessageW")
	ProcTranslateMessage          = User32DLL.NewProc("TranslateMessage")
	ProcDispatchMessageW          = User32DLL.NewProc("DispatchMessageW")
	ProcDefWindowProcW            = User32DLL.NewProc("DefWindowProcW")
	ProcLoadCursorW               = User32DLL.NewProc("LoadCursorW")
	ProcGetSystemMetrics          = User32DLL.NewProc("GetSystemMetrics")
	ProcGetSystemMetricsForDpi    = User32DLL.NewProc("GetSystemMetricsForDpi")
	ProcFillRect                  = User32DLL.NewProc("FillRect")
	ProcInvalidateRect            = User32DLL.NewProc("InvalidateRect")
	ProcSetForegroundWin          = User32DLL.NewProc("SetForegroundWindow")

	ProcCreateSolidBrush = Gdi32DLL.NewProc("CreateSolidBrush")
	ProcCreateDIBSection = Gdi32DLL.NewProc("CreateDIBSection")
	ProcCreateBitmap     = Gdi32DLL.NewProc("CreateBitmap")
	ProcDeleteObject     = Gdi32DLL.NewProc("DeleteObject")
	ProcReleaseCapture   = User32DLL.NewProc("ReleaseCapture")
	ProcMessageBoxW      = User32DLL.NewProc("MessageBoxW")

	ProcGetCurrentThreadID   = Kernel32DLL.NewProc("GetCurrentThreadId")
	ProcGetCurrentProcessID  = Kernel32DLL.NewProc("GetCurrentProcessId")
	ProcProcessIdToSessionId = Kernel32DLL.NewProc("ProcessIdToSessionId")
	ProcGetModuleHandleW     = Kernel32DLL.NewProc("GetModuleHandleW")
	ProcLoadLibraryW         = Kernel32DLL.NewProc("LoadLibraryW")
	ProcGetProcAddress       = Kernel32DLL.NewProc("GetProcAddress")

	ProcCoInitializeEx = Ole32DLL.NewProc("CoInitializeEx")
	ProcCoUninitialize = Ole32DLL.NewProc("CoUninitialize")
	ProcCoTaskMemAlloc = Ole32DLL.NewProc("CoTaskMemAlloc")
	ProcCoTaskMemFree  = Ole32DLL.NewProc("CoTaskMemFree")

	ProcGetOpenFileNameW = Comdlg32DLL.NewProc("GetOpenFileNameW")
	ProcGetSaveFileNameW = Comdlg32DLL.NewProc("GetSaveFileNameW")

	ProcSHCreateMemStream = ShlwapiDLL.NewProc("SHCreateMemStream")

	ProcRegOpenKeyExW    = Advapi32DLL.NewProc("RegOpenKeyExW")
	ProcRegQueryValueExW = Advapi32DLL.NewProc("RegQueryValueExW")
	ProcRegGetValueW     = Advapi32DLL.NewProc("RegGetValueW")
	ProcRegCloseKey      = Advapi32DLL.NewProc("RegCloseKey")

	ProcDragQueryFileW                          = Shell32DLL.NewProc("DragQueryFileW")
	ProcSHAppBarMessage                         = Shell32DLL.NewProc("SHAppBarMessage")
	ProcSetCurrentProcessExplicitAppUserModelID = Shell32DLL.NewProc("SetCurrentProcessExplicitAppUserModelID")
	ProcSHGetKnownFolderPath                    = Shell32DLL.NewProc("SHGetKnownFolderPath")
	ProcGetCurrentProcessExplicitAppUserModelID = Shell32DLL.NewProc("GetCurrentProcessExplicitAppUserModelID")

	ProcDwmSetWindowAttribute        = DwmapiDLL.NewProc("DwmSetWindowAttribute")
	ProcDwmExtendFrameIntoClientArea = DwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")

	ProcSetProcessDpiAwareness = ShcoreDLL.NewProc("SetProcessDpiAwareness")
	ProcGetDpiForMonitor       = ShcoreDLL.NewProc("GetDpiForMonitor")

	ProcDCompositionCreateDevice = DcompDLL.NewProc("DCompositionCreateDevice")
)

// ptrFromUintptr converts a native Win32/COM address returned in a uintptr register
// into an unsafe.Pointer. Used exclusively for unmanaged Win32/COM memory addresses.
func PtrFromUintptr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func UTF16Ptr(s string) *uint16 {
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

func UTF16PtrOrNil(s string) *uint16 {
	if s == "" {
		return nil
	}
	return UTF16Ptr(s)
}

func UTF16PtrToString(p *uint16) string {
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

func CoInitializeSTA() (bool, error) {
	hr, _, _ := ProcCoInitializeEx.Call(0, COINIT_APARTMENTTHREADED)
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

func CoUninitialize() {
	_, _, _ = ProcCoUninitialize.Call()
}

func CoTaskMemAlloc(size uintptr) unsafe.Pointer {
	if size == 0 {
		size = 1
	}
	addr, _, _ := ProcCoTaskMemAlloc.Call(size)
	if addr == 0 {
		return nil
	}
	return PtrFromUintptr(addr)
}

func CoTaskMemFree(p unsafe.Pointer) {
	if p != nil {
		_, _, _ = ProcCoTaskMemFree.Call(uintptr(p))
	}
}

func CoTaskMemAllocUTF16(s string) *uint16 {
	units := utf16.Encode([]rune(s))
	byteLen := uintptr(len(units)+1) * 2
	raw := CoTaskMemAlloc(byteLen)
	if raw == nil {
		return nil
	}
	dst := unsafe.Slice((*uint16)(raw), len(units)+1)
	copy(dst, units)
	dst[len(units)] = 0
	return (*uint16)(raw)
}

func TakeCOMString(p *uint16) string {
	if p == nil {
		return ""
	}
	s := UTF16PtrToString(p)
	CoTaskMemFree(unsafe.Pointer(p))
	return s
}

func SHCreateMemStream(data []byte) *IStream {
	var addr uintptr
	if len(data) == 0 {
		addr, _, _ = ProcSHCreateMemStream.Call(0, 0)
	} else {
		addr, _, _ = ProcSHCreateMemStream.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	}
	if addr == 0 {
		return nil
	}
	return (*IStream)(PtrFromUintptr(addr))
}

func GetCurrentThreadID() uint32 {
	r1, _, _ := ProcGetCurrentThreadID.Call()
	return uint32(r1)
}

func IsValidWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r1, _, _ := ProcIsWindow.Call(hwnd)
	return r1 != 0
}

func IsWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r1, _, _ := ProcIsWindowVisible.Call(hwnd)
	return r1 != 0
}

func GetWindowThreadID(hwnd uintptr) uint32 {
	if hwnd == 0 {
		return 0
	}
	r1, _, _ := ProcGetWindowThreadProcessId.Call(hwnd, 0)
	return uint32(r1)
}

func GetCurrentSessionID() (uint32, bool) {
	pid, _, _ := ProcGetCurrentProcessID.Call()
	if pid == 0 {
		return 0, false
	}
	var sess uint32
	r1, _, _ := ProcProcessIdToSessionId.Call(pid, uintptr(unsafe.Pointer(&sess)))
	return sess, r1 != 0
}

func GetModuleHandle() uintptr {
	r1, _, _ := ProcGetModuleHandleW.Call(0)
	return r1
}

func Win32LoadLibrary(path string) (syscall.Handle, error) {
	if path == "" {
		return 0, fmt.Errorf("empty DLL path")
	}
	r1, _, err := ProcLoadLibraryW.Call(uintptr(unsafe.Pointer(UTF16Ptr(path))))
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return 0, fmt.Errorf("LoadLibraryW(%q): %w", path, err)
		}
		return 0, fmt.Errorf("LoadLibraryW(%q) failed", path)
	}
	return syscall.Handle(r1), nil
}

func Win32GetProcAddress(h syscall.Handle, name string) (uintptr, error) {
	nameBytes := append([]byte(name), 0)
	r1, _, err := ProcGetProcAddress.Call(uintptr(h), uintptr(unsafe.Pointer(&nameBytes[0])))
	if r1 == 0 {
		if err != nil && err != syscall.Errno(0) {
			return 0, fmt.Errorf("GetProcAddress(%q): %w", name, err)
		}
		return 0, fmt.Errorf("GetProcAddress(%q) failed", name)
	}
	return r1, nil
}

func RegQueryStringValue(rootKey uintptr, subKey, valueName string) (string, bool) {
	var hKey uintptr
	r1, _, _ := ProcRegOpenKeyExW.Call(
		rootKey,
		uintptr(unsafe.Pointer(UTF16Ptr(subKey))),
		0,
		KeyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 || hKey == 0 {
		return "", false
	}
	defer ProcRegCloseKey.Call(hKey)

	var typ uint32
	var cbData uint32
	vPtr := UTF16Ptr(valueName)
	r1, _, _ = ProcRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(vPtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 != 0 || typ != RegSZ || cbData < 2 {
		return "", false
	}

	buf := make([]uint16, (cbData+1)/2)
	r1, _, _ = ProcRegQueryValueExW.Call(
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
	return UTF16SliceToString(buf), true
}

// computeOuterWindowSize converts a physical client size into the physical outer
// window size for style/exStyle at dpi. hasMenu must report whether the window has
// a menu bar, whose height comes out of the client area (tao adjust_size passes
// GetMenu(hwnd) != 0 as bMenu). The DPI-specific variant matters for a
// per-monitor-aware process: frame metrics scale with the monitor, and plain
// AdjustWindowRectEx always uses the system DPI.
func ComputeOuterWindowSize(clientW, clientH int, style, exStyle uint32, hasMenu bool, dpi uint32) (int32, int32) {
	rc := RECT{Left: 0, Top: 0, Right: int32(clientW), Bottom: int32(clientH)}
	var bMenu uintptr
	if hasMenu {
		bMenu = 1
	}
	if dpi != 0 && ProcAdjustWindowRectExForDpi.Find() == nil {
		_, _, _ = ProcAdjustWindowRectExForDpi.Call(
			uintptr(unsafe.Pointer(&rc)),
			uintptr(style),
			bMenu,
			uintptr(exStyle),
			uintptr(dpi),
		)
	} else {
		_, _, _ = ProcAdjustWindowRectE.Call(
			uintptr(unsafe.Pointer(&rc)),
			uintptr(style),
			bMenu,
			uintptr(exStyle),
		)
	}
	return rc.Right - rc.Left, rc.Bottom - rc.Top
}

var (
	dpiAwarenessOnce sync.Once
)

// enableProcessDPIAwareness opts the process into per-monitor DPI awareness (V2 where
// available) before the first window is created, mirroring tao's become_dpi_aware.
// Without it Windows bitmap-stretches the whole WebView2 surface on any display above
// 100% scale and GetDpiForWindow always reports 96, so ScaleFactor() is wrong.
// A process that already set its awareness (application manifest or host) keeps it.
func EnableProcessDPIAwareness() {
	dpiAwarenessOnce.Do(func() {
		if ProcSetProcessDpiAwarenessCtx.Find() == nil {
			if r1, _, _ := ProcSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2); r1 != 0 {
				return
			}
			// V2 needs Windows 10 1703; fall back to V1.
			_, _, _ = ProcSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAware)
			return
		}
		if ProcSetProcessDpiAwareness.Find() == nil {
			_, _, _ = ProcSetProcessDpiAwareness.Call(processPerMonitorDPIAware)
			return
		}
		if ProcSetProcessDPIAware.Find() == nil {
			_, _, _ = ProcSetProcessDPIAware.Call()
		}
	})
}

// threadDPIAwareness returns the DPI_AWARENESS of the calling thread (-1 if unavailable).
func ThreadDPIAwareness() int {
	if ProcGetThreadDpiAwarenessCtx.Find() != nil || ProcGetAwarenessFromDpiCtx.Find() != nil {
		return -1
	}
	ctx, _, _ := ProcGetThreadDpiAwarenessCtx.Call()
	aw, _, _ := ProcGetAwarenessFromDpiCtx.Call(ctx)
	return int(int32(aw))
}

func GetSystemDPI() uint32 {
	if ProcGetDpiForSystem.Find() != nil {
		return 96
	}
	dpi, _, _ := ProcGetDpiForSystem.Call()
	if dpi == 0 {
		return 96
	}
	return uint32(dpi)
}

func GetWindowLongStyle(hwnd uintptr) uint32 {
	if ProcGetWindowLongPtrW.Find() == nil {
		r1, _, _ := ProcGetWindowLongPtrW.Call(hwnd, GWL_STYLE)
		return uint32(r1)
	}
	r1, _, _ := ProcGetWindowLongW.Call(hwnd, GWL_STYLE)
	return uint32(r1)
}

func SetWindowLongStyle(hwnd uintptr, style uint32) {
	if ProcSetWindowLongPtrW.Find() == nil {
		_, _, _ = ProcSetWindowLongPtrW.Call(hwnd, GWL_STYLE, uintptr(style))
		return
	}
	_, _, _ = ProcSetWindowLongW.Call(hwnd, GWL_STYLE, uintptr(style))
}

func GetWindowMonitorInfo(hwnd uintptr) (MONITORINFO, bool) {
	hMon, _, _ := ProcMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
	if hMon == 0 {
		return MONITORINFO{}, false
	}
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	ok, _, _ := ProcGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	return mi, ok != 0
}

func GetWindowDPI(hwnd uintptr) uint32 {
	if hwnd == 0 || ProcGetDpiForWindow.Find() != nil {
		return 96
	}
	dpi, _, _ := ProcGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 96
	}
	return uint32(dpi)
}

// queryWindowsAppsUseDarkTheme queries
// HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize\AppsUseLightTheme
// via advapi32.dll RegGetValueW. Returns true when AppsUseLightTheme == 0
// (dark mode enabled), defaulting cleanly to false if the key/value is absent.
func QueryWindowsAppsUseDarkTheme() bool {
	if ProcRegGetValueW.Find() != nil {
		return false
	}
	subKey := UTF16Ptr(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	valueName := UTF16Ptr("AppsUseLightTheme")
	var data uint32
	dataSize := uint32(unsafe.Sizeof(data))
	status, _, _ := ProcRegGetValueW.Call(
		HkeyCurrentUser,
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
func ComputeWindowOuterSize(clientW, clientH int, style, exStyle uint32, decorated, hasMenu bool, dpi uint32) (int32, int32) {
	if !decorated {
		return int32(clientW), int32(clientH)
	}
	return ComputeOuterWindowSize(clientW, clientH, style, exStyle, hasMenu, dpi)
}

func GetSystemMetricsForDPI(index, dpi uint32) int32 {
	if dpi != 0 && ProcGetSystemMetricsForDpi.Find() == nil {
		v, _, _ := ProcGetSystemMetricsForDpi.Call(uintptr(index), uintptr(dpi))
		return int32(v)
	}
	v, _, _ := ProcGetSystemMetrics.Call(uintptr(index))
	return int32(v)
}

func GetMonitorInfoForRectOrWindow(rc *RECT, hwnd uintptr) (MONITORINFO, bool) {
	var hMon uintptr
	if rc != nil && ProcMonitorFromRect.Find() == nil {
		hMon, _, _ = ProcMonitorFromRect.Call(uintptr(unsafe.Pointer(rc)), MONITOR_DEFAULTTONULL)
	}
	if hMon == 0 && hwnd != 0 {
		hMon, _, _ = ProcMonitorFromWindow.Call(hwnd, MONITOR_DEFAULTTONEAREST)
	}
	if hMon == 0 {
		return MONITORINFO{}, false
	}
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	ok, _, _ := ProcGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	return mi, ok != 0
}

func QueryAutoHideTaskbarEdges() AutoHideTaskbarEdges {
	if ProcSHAppBarMessage.Find() != nil {
		return AutoHideTaskbarEdges{}
	}
	hasEdge := func(edge uint32) bool {
		data := APPBARDATA{
			CbSize: uint32(unsafe.Sizeof(APPBARDATA{})),
			UEdge:  edge,
		}
		r1, _, _ := ProcSHAppBarMessage.Call(ABM_GETAUTOHIDEBAR, uintptr(unsafe.Pointer(&data)))
		return r1 != 0
	}
	return AutoHideTaskbarEdges{
		Left:   hasEdge(ABE_LEFT),
		Top:    hasEdge(ABE_TOP),
		Right:  hasEdge(ABE_RIGHT),
		Bottom: hasEdge(ABE_BOTTOM),
	}
}

func SetDwmFrameMargins(hwnd uintptr, margins MARGINS) {
	if hwnd == 0 || ProcDwmExtendFrameIntoClientArea.Find() != nil {
		return
	}
	_, _, _ = ProcDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
}

func SetDwmCornerPreference(hwnd uintptr, pref uint32) {
	if hwnd == 0 || ProcDwmSetWindowAttribute.Find() != nil {
		return
	}
	_, _, _ = ProcDwmSetWindowAttribute.Call(
		hwnd,
		DWMWA_WINDOW_CORNER_PREFERENCE,
		uintptr(unsafe.Pointer(&pref)),
		unsafe.Sizeof(pref),
	)
}

func SetDwmDarkMode(hwnd uintptr, darkVal uint32) {
	if hwnd == 0 || ProcDwmSetWindowAttribute.Find() != nil {
		return
	}
	hr, _, _ := ProcDwmSetWindowAttribute.Call(
		hwnd,
		DWMWA_USE_IMMERSIVE_DARK_MODE,
		uintptr(unsafe.Pointer(&darkVal)),
		unsafe.Sizeof(darkVal),
	)
	if !SucceededHRESULT(hr) {
		_, _, _ = ProcDwmSetWindowAttribute.Call(
			hwnd,
			DWMWA_USE_IMMERSIVE_DARK_MODE_PRE20H1,
			uintptr(unsafe.Pointer(&darkVal)),
			unsafe.Sizeof(darkVal),
		)
	}
}

// hdropPaths lists the files of an HDROP without taking ownership of it (the
// caller frees it, e.g. with ReleaseStgMedium).
func HDropPaths(hDrop uintptr) []string {
	if hDrop == 0 {
		return nil
	}
	count, _, _ := ProcDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	paths := make([]string, 0, int(count))
	for i := uintptr(0); i < count; i++ {
		nChars, _, _ := ProcDragQueryFileW.Call(hDrop, i, 0, 0)
		if nChars == 0 {
			continue
		}
		buf := make([]uint16, nChars+1)
		written, _, _ := ProcDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), nChars+1)
		if written > 0 {
			if s := UTF16SliceToString(buf[:written]); s != "" {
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
func ComSyscall(fn uintptr, args ...uintptr) (r1, r2 uintptr, err syscall.Errno) {
	return syscall.SyscallN(fn, args...)
}

var (
	ProcLoadImageW         = User32DLL.NewProc("LoadImageW")
	ProcLoadIconW          = User32DLL.NewProc("LoadIconW")
	ProcCreateIconIndirect = User32DLL.NewProc("CreateIconIndirect")
	ProcDestroyIcon        = User32DLL.NewProc("DestroyIcon")
)

func GetMonitorDPI(hMon uintptr) uint32 {
	if hMon != 0 && ProcGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := ProcGetDpiForMonitor.Call(
			hMon,
			MDT_EFFECTIVE_DPI,
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		if SucceededHRESULT(hr) && dpiX > 0 {
			return dpiX
		}
	}
	return GetSystemDPI()
}

// LoadAppIcons returns the window class icons: the executable's icon resource
// 32512 at the system large/small icon sizes (as tao does for Tauri-bundled exes),
// or the stock application icon when the executable carries none.
func LoadAppIcons(hInst uintptr) (large, small uintptr) {
	load := func(cxMetric, cyMetric uintptr) uintptr {
		cx, _, _ := ProcGetSystemMetrics.Call(cxMetric)
		cy, _, _ := ProcGetSystemMetrics.Call(cyMetric)
		h, _, _ := ProcLoadImageW.Call(hInst, appIconResourceID, imageIcon, cx, cy, lrShared)
		return h
	}
	large = load(smCxIcon, smCyIcon)
	small = load(smCxSmIcon, smCySmIcon)
	if large == 0 || small == 0 {
		stock, _, _ := ProcLoadIconW.Call(0, appIconResourceID)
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
func SetProcessAppUserModelID(identifier string) {
	id := NormalizeAppUserModelID(identifier)
	if id == "" || ProcSetCurrentProcessExplicitAppUserModelID.Find() != nil {
		return
	}
	p := UTF16Ptr(id)
	_, _, _ = ProcSetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

// getProcessAppUserModelID queries the process's current explicit AppUserModelID
// via shell32.dll, returning ("", false) when unset or unavailable.
func GetProcessAppUserModelID() (string, bool) {
	if ProcGetCurrentProcessExplicitAppUserModelID.Find() != nil {
		return "", false
	}
	var raw *uint16
	hr, _, _ := ProcGetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(&raw)))
	if !SucceededHRESULT(hr) || raw == nil {
		return "", false
	}
	return TakeCOMString(raw), true
}

// SHGetKnownFolderPath queries a Windows Known Folder via shell32.dll
// (matching dirs-sys 0.5.0 target_windows::known_folder). Always frees the
// returned COM buffer via TakeCOMString / CoTaskMemFree.
func SHGetKnownFolderPath(folderID GUID) (string, bool) {
	if ProcSHGetKnownFolderPath.Find() != nil {
		return "", false
	}
	var raw *uint16
	hr, _, _ := ProcSHGetKnownFolderPath.Call(
		uintptr(unsafe.Pointer(&folderID)),
		0,
		0,
		uintptr(unsafe.Pointer(&raw)),
	)
	runtime.KeepAlive(&folderID)
	if !SucceededHRESULT(hr) || raw == nil {
		if raw != nil {
			CoTaskMemFree(unsafe.Pointer(raw))
		}
		return "", false
	}
	return TakeCOMString(raw), true
}

// createHICONFromRGBA builds a Win32 HICON from tightly-packed top-down 32-bit
// RGBA pixel data via CreateDIBSection + CreateBitmap + CreateIconIndirect.
func CreateHICONFromRGBA(rgba []byte, width, height int) (uintptr, error) {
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
	hbmColor, _, callErr := ProcCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bmi)),
		DIB_RGB_COLORS,
		uintptr(unsafe.Pointer(&dibBits)),
		0,
		0,
	)
	if hbmColor == 0 || dibBits == nil {
		if hbmColor != 0 {
			_, _, _ = ProcDeleteObject.Call(hbmColor)
		}
		return 0, fmt.Errorf("windows: CreateDIBSection(%dx%d): %v", width, height, callErr)
	}
	defer ProcDeleteObject.Call(hbmColor)

	dst := unsafe.Slice((*byte)(dibBits), len(colorBits))
	copy(dst, colorBits)

	var maskPtr uintptr
	if len(andMask) > 0 {
		maskPtr = uintptr(unsafe.Pointer(&andMask[0]))
	}
	hbmMask, _, maskErr := ProcCreateBitmap.Call(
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
	defer ProcDeleteObject.Call(hbmMask)

	ii := ICONINFO{
		FIcon:    1,
		HbmMask:  hbmMask,
		HbmColor: hbmColor,
	}
	hIcon, _, iconErr := ProcCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if hIcon == 0 {
		return 0, fmt.Errorf("windows: CreateIconIndirect(%dx%d): %v", width, height, iconErr)
	}
	return hIcon, nil
}

func DestroyHICON(hIcon uintptr) {
	if hIcon != 0 {
		_, _, _ = ProcDestroyIcon.Call(hIcon)
	}
}

func SetWindowIconHandlesOnMain(hwnd, hIcon uintptr) {
	if hwnd == 0 {
		return
	}
	for _, pair := range WMSetIconArgs(hIcon) {
		_, _, _ = ProcSendMessageW.Call(hwnd, WM_SETICON, pair[0], pair[1])
	}
}

// markTaskbarFullscreenWindow notifies the Windows shell taskbar of a window's
// fullscreen state via ITaskbarList2::MarkFullscreenWindow (non-fatal best-effort).
func MarkTaskbarFullscreenWindow(hwnd uintptr, fullscreen bool) {
	if hwnd == 0 || ProcCoCreateInstance.Find() != nil {
		return
	}
	clsid := CLSIDTaskbarList
	iid := IIDTaskbarList2
	var taskbar *ITaskbarList2
	hr, _, _ := ProcCoCreateInstance.Call(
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

var ProcCoCreateInstance = Ole32DLL.NewProc("CoCreateInstance")

// --- COM Interface Method Wrappers ---

func ComAddRef(obj unsafe.Pointer) uint32 {
	if obj == nil {
		return 0
	}
	vtbl := *(**IUnknownVtbl)(obj)
	r1, _, _ := ComSyscall(vtbl.AddRef, uintptr(obj))
	return uint32(r1)
}

func ComRelease(obj unsafe.Pointer) uint32 {
	if obj == nil {
		return 0
	}
	vtbl := *(**IUnknownVtbl)(obj)
	r1, _, _ := ComSyscall(vtbl.Release, uintptr(obj))
	return uint32(r1)
}

func (t *ITaskbarList2) Release() {
	if t == nil || t.Vtbl == nil {
		return
	}
	_, _, _ = ComSyscall(t.Vtbl.Release, uintptr(unsafe.Pointer(t)))
}

func (t *ITaskbarList2) HrInit() uintptr {
	if t == nil || t.Vtbl == nil {
		return HRESULT_E_POINTER
	}
	r1, _, _ := ComSyscall(t.Vtbl.HrInit, uintptr(unsafe.Pointer(t)))
	return r1
}

func (t *ITaskbarList2) MarkFullscreenWindow(hwnd uintptr, fullscreen bool) uintptr {
	if t == nil || t.Vtbl == nil {
		return HRESULT_E_POINTER
	}
	var flag uintptr
	if fullscreen {
		flag = 1
	}
	r1, _, _ := ComSyscall(t.Vtbl.MarkFullscreenWindow, uintptr(unsafe.Pointer(t)), hwnd, flag)
	return r1
}

func (s *IStream) Release() uint32 { return ComRelease(unsafe.Pointer(s)) }

// ReadAll reads the stream to its end. It fails instead of truncating when the stream
// is larger than maxBytes, and reports read errors instead of returning a short body.
func (s *IStream) ReadAll(maxBytes int) ([]byte, error) {
	if s == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxRequestBodyBytes
	}
	var out []byte
	buf := make([]byte, 16*1024)
	for {
		var readCount uint32
		r1, _, _ := ComSyscall(
			s.Vtbl.Read,
			uintptr(unsafe.Pointer(s)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&readCount)),
		)
		if !SucceededHRESULT(r1) {
			return nil, fmt.Errorf("IStream.Read failed after %d bytes: HRESULT 0x%08x", len(out), uint32(r1))
		}
		if readCount > 0 {
			if len(out)+int(readCount) > maxBytes {
				return nil, fmt.Errorf("%w (%d bytes)", ErrStreamTooLarge, maxBytes)
			}
			out = append(out, buf[:readCount]...)
		}
		if readCount == 0 || r1 == HRESULT_S_FALSE {
			return out, nil
		}
	}
}

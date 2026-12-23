//go:build windows

package windows

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	advapi32DLL = syscall.NewLazyDLL("advapi32.dll")
	uxthemeDLL  = syscall.NewLazyDLL("uxtheme.dll")

	procGetCurrentThreadId          = kernel32DLL.NewProc("GetCurrentThreadId")
	procGetProcAddress              = kernel32DLL.NewProc("GetProcAddress")
	procGetMessageW                 = user32DLL.NewProc("GetMessageW")
	procTranslateMessage            = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW            = user32DLL.NewProc("DispatchMessageW")
	procPostThreadMessageW          = user32DLL.NewProc("PostThreadMessageW")
	procMsgWaitForMultipleObjectsEx = user32DLL.NewProc("MsgWaitForMultipleObjectsEx")
	procDefWindowProcW              = user32DLL.NewProc("DefWindowProcW")
	procValidateRect                = user32DLL.NewProc("ValidateRect")
	procGetUpdateRect               = user32DLL.NewProc("GetUpdateRect")
	procGetCursorPos                = user32DLL.NewProc("GetCursorPos")
	procQueryPerformanceCounter     = kernel32DLL.NewProc("QueryPerformanceCounter")
	procQueryPerformanceFrequency   = kernel32DLL.NewProc("QueryPerformanceFrequency")
	procRegisterRawInputDevices     = user32DLL.NewProc("RegisterRawInputDevices")
	procGetRawInputData             = user32DLL.NewProc("GetRawInputData")
	procGetRawInputDeviceList       = user32DLL.NewProc("GetRawInputDeviceList")
	procGetRawInputDeviceInfoW      = user32DLL.NewProc("GetRawInputDeviceInfoW")
	procSystemParametersInfoA       = user32DLL.NewProc("SystemParametersInfoA")
	procDwmSetWindowAttribute       = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procRegGetValueW                = advapi32DLL.NewProc("RegGetValueW")
)

// mainThreadID is MAIN_THREAD_ID. Upstream reads it before main, from .CRT$XCU. The Go
// runtime runs package initialization on the main thread.
var mainThreadID = user32{}.GetCurrentThreadId()

func (user32) MainThreadId() uint32 { return mainThreadID }

func (user32) GetCurrentThreadId() uint32 {
	r, _, _ := procGetCurrentThreadId.Call()
	return uint32(r)
}

// threadEventTargetProc is made once: callbacks are never freed.
var threadEventTargetProc = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
		return ThreadEventTargetCallback(hwnd, uint32(msg), wParam, lParam)
	})
})

func (user32) ThreadEventTargetProc() uintptr { return threadEventTargetProc() }

func (user32) GetMessage(msg *MSG, hwnd HWND, msgMin, msgMax uint32) bool {
	r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(msg)), hwnd, uintptr(msgMin), uintptr(msgMax))
	return int32(r) != 0
}

func (user32) PeekMessage(msg *MSG, hwnd HWND, msgMin, msgMax, remove uint32) bool {
	r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(msg)), hwnd, uintptr(msgMin), uintptr(msgMax), uintptr(remove))
	return int32(r) != 0
}

func (user32) TranslateMessage(msg *MSG) {
	_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(msg)))
}

func (user32) DispatchMessage(msg *MSG) {
	_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(msg)))
}

func (user32) PostThreadMessage(threadID, msg uint32, wParam, lParam uintptr) bool {
	r, _, _ := procPostThreadMessageW.Call(uintptr(threadID), uintptr(msg), wParam, lParam)
	return int32(r) != 0
}

func (user32) MsgWaitForMultipleObjectsEx(milliseconds, wakeMask, flags uint32) uint32 {
	r, _, _ := procMsgWaitForMultipleObjectsEx.Call(0, 0, uintptr(milliseconds), uintptr(wakeMask), uintptr(flags))
	return uint32(r)
}

func (user32) DefWindowProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (user32) ValidateRect(hwnd HWND) { _, _, _ = procValidateRect.Call(hwnd, 0) }

func (user32) GetUpdateRect(hwnd HWND) bool {
	var rect RECT
	r, _, _ := procGetUpdateRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)), 0)
	return int32(r) != 0
}

func (user32) GetCursorPos() (POINT, error) {
	var pt POINT
	r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if int32(r) == 0 {
		return POINT{}, err
	}
	return pt, nil
}

// performanceFrequency is the number of counts in a second. It never changes and is not
// 0 on any supported Windows.
var performanceFrequency = sync.OnceValue(func() int64 {
	var f int64
	_, _, _ = procQueryPerformanceFrequency.Call(uintptr(unsafe.Pointer(&f)))
	return f
})

func (user32) PerformanceCounter() time.Duration {
	var c int64
	_, _, _ = procQueryPerformanceCounter.Call(uintptr(unsafe.Pointer(&c)))
	return countsToDuration(c, performanceFrequency())
}

func (user32) RegisterRawInputDevices(devices []RAWINPUTDEVICE) bool {
	if len(devices) == 0 {
		return false
	}
	r, _, _ := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&devices[0])), uintptr(len(devices)), unsafe.Sizeof(devices[0]))
	runtime.KeepAlive(devices)
	return int32(r) != 0
}

func (user32) GetRawInputData(handle uintptr, data *RAWINPUT) uint32 {
	size := uint32(unsafe.Sizeof(*data))
	r, _, _ := procGetRawInputData.Call(handle, uintptr(RID_INPUT), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(data.Header))
	return uint32(r)
}

func (user32) GetRawInputDeviceList(list []RAWINPUTDEVICELIST) (uint32, bool) {
	var first *RAWINPUTDEVICELIST
	if len(list) > 0 {
		first = &list[0]
	} else if list != nil {
		return 0, true
	}
	count := uint32(len(list))
	r, _, _ := procGetRawInputDeviceList.Call(uintptr(unsafe.Pointer(first)), uintptr(unsafe.Pointer(&count)), unsafe.Sizeof(RAWINPUTDEVICELIST{}))
	runtime.KeepAlive(list)
	if uint32(r) == ^uint32(0) {
		return 0, false
	}
	if first == nil {
		return count, true
	}
	return uint32(r), true
}

func (user32) GetRawInputDeviceInfo(handle uintptr, info *RID_DEVICE_INFO) uint32 {
	size := uint32(unsafe.Sizeof(*info))
	r, _, _ := procGetRawInputDeviceInfoW.Call(handle, uintptr(RIDI_DEVICEINFO), uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&size)))
	return uint32(r)
}

func (user32) GetRawInputDeviceName(handle uintptr, name []uint16, size *uint32) uint32 {
	var first *uint16
	if len(name) > 0 {
		first = &name[0]
	}
	r, _, _ := procGetRawInputDeviceInfoW.Call(handle, uintptr(RIDI_DEVICENAME), uintptr(unsafe.Pointer(first)), uintptr(unsafe.Pointer(size)))
	runtime.KeepAlive(name)
	return uint32(r)
}

// uxthemeOrdinal finds a function of uxtheme.dll that has a number but no name. It is 0
// if there is none.
func uxthemeOrdinal(ordinal uintptr) func() uintptr {
	return sync.OnceValue(func() uintptr {
		if uxthemeDLL.Load() != nil {
			return 0
		}
		r, _, _ := procGetProcAddress.Call(uxthemeDLL.Handle(), ordinal)
		return r
	})
}

var (
	uxthemeRefreshImmersiveColorPolicyState = uxthemeOrdinal(104)
	uxthemeShouldAppsUseDarkMode            = uxthemeOrdinal(132)
	uxthemeAllowDarkModeForWindow           = uxthemeOrdinal(133)
	// AllowDarkModeForApp before build 18362, SetPreferredAppMode from then on.
	uxthemeAppMode = uxthemeOrdinal(135)
)

func (user32) UxthemeAllowDarkModeForApp(allow bool) {
	if p := uxthemeAppMode(); p != 0 {
		_, _, _ = syscall.SyscallN(p, boolArg(allow))
	}
}

func (user32) UxthemeSetPreferredAppMode(mode int32) {
	if p := uxthemeAppMode(); p != 0 {
		_, _, _ = syscall.SyscallN(p, uintptr(mode))
	}
}

func (user32) UxthemeRefreshImmersiveColorPolicyState() {
	if p := uxthemeRefreshImmersiveColorPolicyState(); p != 0 {
		_, _, _ = syscall.SyscallN(p)
	}
}

func (user32) UxthemeAllowDarkModeForWindow(hwnd HWND, allow bool) {
	if p := uxthemeAllowDarkModeForWindow(); p != 0 {
		_, _, _ = syscall.SyscallN(p, hwnd, boolArg(allow))
	}
}

func (user32) UxthemeShouldAppsUseDarkMode() bool {
	p := uxthemeShouldAppsUseDarkMode()
	if p == 0 {
		return false
	}
	r, _, _ := syscall.SyscallN(p)
	return byte(r) != 0 // a C++ bool
}

func (user32) DwmSetWindowAttributeBool(hwnd HWND, attribute uint32, value bool) {
	v := int32(boolArg(value))
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, uintptr(attribute), uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
}

func (user32) RegGetCurrentUserDWORD(subKey, value string) (uint32, bool) {
	const RRF_RT_REG_DWORD = 0x00000010
	key, name := encodeWide(subKey), encodeWide(value)
	var data uint32
	size := uint32(unsafe.Sizeof(data))
	r, _, _ := procRegGetValueW.Call(
		uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(&key[0])),
		uintptr(unsafe.Pointer(&name[0])),
		RRF_RT_REG_DWORD,
		0,
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&size)),
	)
	return data, uint32(r) == 0
}

func (user32) GetHighContrastFlags() (uint32, bool) {
	const SPI_GETHIGHCONTRAST = 0x0042
	var hc struct {
		cbSize            uint32
		dwFlags           uint32
		lpszDefaultScheme *byte
	}
	r, _, _ := procSystemParametersInfoA.Call(SPI_GETHIGHCONTRAST, unsafe.Sizeof(hc), uintptr(unsafe.Pointer(&hc)), 0)
	return hc.dwFlags, int32(r) != 0
}

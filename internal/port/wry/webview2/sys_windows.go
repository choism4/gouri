// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Sys on real Windows. The slots and interface ids are those of webview2-com-sys 0.39.1.

//go:build windows

package webview2

import (
	"errors"
	"log"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

// NativeSys is the Windows this process runs on.
type NativeSys struct{}

var _ Sys = NativeSys{}

var (
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")

	procGetClassInfoExW          = win32.User32DLL.NewProc("GetClassInfoExW")
	procUnregisterClassW         = win32.User32DLL.NewProc("UnregisterClassW")
	procMapWindowPoints          = win32.User32DLL.NewProc("MapWindowPoints")
	procSetFocus                 = win32.User32DLL.NewProc("SetFocus")
	procIsChild                  = win32.User32DLL.NewProc("IsChild")
	procGetWindow                = win32.User32DLL.NewProc("GetWindow")
	procGetMessageA              = win32.User32DLL.NewProc("GetMessageA")
	procDispatchMessageA         = win32.User32DLL.NewProc("DispatchMessageA")
	procIsProcessDPIAware        = win32.User32DLL.NewProc("IsProcessDPIAware")
	procGetDC                    = win32.User32DLL.NewProc("GetDC")
	procGetDeviceCaps            = win32.Gdi32DLL.NewProc("GetDeviceCaps")
	procGetModuleHandleExW       = win32.Kernel32DLL.NewProc("GetModuleHandleExW")
	procGetUserDefaultUILanguage = win32.Kernel32DLL.NewProc("GetUserDefaultUILanguage")
	procLCIDToLocaleName         = win32.Kernel32DLL.NewProc("LCIDToLocaleName")
	procSetWindowSubclass        = comctl32.NewProc("SetWindowSubclass")
	procRemoveWindowSubclass     = comctl32.NewProc("RemoveWindowSubclass")
	procDefSubclassProc          = comctl32.NewProc("DefSubclassProc")
	procRtlGetVersion            = ntdll.NewProc("RtlGetVersion")
)

// wide is HSTRING::from: UTF-16 with a zero at the end.
func wide(s string) *uint16 { return &append(utf16.Encode([]rune(s)), 0)[0] }

// lastError is Error::from_thread. errno is the last error of the call that failed.
func (s NativeSys) lastError(errno error) error {
	code := HRESULT(0)
	var n syscall.Errno
	if errors.As(errno, &n) && n != 0 {
		code = HRESULT(n)
		if code > 0 {
			code = HRESULT(uint32(n)&0xFFFF | 0x80070000)
		}
	}
	return WindowsError{Code: code, Message: s.ErrorMessage(code)}
}

// ErrorMessage is HRESULT::message. The windows crate prefers the text of an IErrorInfo of
// the thread, which is not read here.
func (NativeSys) ErrorMessage(code HRESULT) string {
	var buf [512]uint16
	n, _ := syscall.FormatMessage(syscall.FORMAT_MESSAGE_FROM_SYSTEM|syscall.FORMAT_MESSAGE_IGNORE_INSERTS,
		0, uint32(code), 0, buf[:], nil)
	return strings.TrimRight(string(utf16.Decode(buf[:n])), " \t\r\n")
}

// --- Procedures ---

// A native callback is never freed, so there is one for each procedure.
var (
	callbackMu    sync.Mutex
	wndProcs      = map[*WndProc]uintptr{}
	subclassProcs = map[*SubclassProc]uintptr{}
)

func wndProcCallback(proc *WndProc) uintptr {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	if wndProcs[proc] == 0 {
		wndProcs[proc] = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) (result uintptr) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("webview2: panic in the window procedure: %v", r)
					result = NativeSys{}.DefWindowProcW(hwnd, uint32(msg), wparam, lparam)
				}
			}()
			return proc.Fn(NativeSys{}, hwnd, uint32(msg), wparam, lparam)
		})
	}
	return wndProcs[proc]
}

func subclassCallback(proc *SubclassProc) uintptr {
	callbackMu.Lock()
	defer callbackMu.Unlock()
	if subclassProcs[proc] == 0 {
		subclassProcs[proc] = syscall.NewCallback(func(hwnd, msg, wparam, lparam, uid, data uintptr) (result uintptr) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("webview2: panic in the subclass procedure: %v", r)
					result = NativeSys{}.DefSubclassProc(hwnd, uint32(msg), wparam, lparam)
				}
			}()
			return proc.Fn(NativeSys{}, hwnd, uint32(msg), wparam, lparam, uid, data)
		})
	}
	return subclassProcs[proc]
}

// --- Class and windows ---

// GetInstanceHandle finds the module by an address in it. The linker of Go has no
// __ImageBase.
func (NativeSys) GetInstanceHandle() HINSTANCE {
	const fromAddress, unchangedRefcount = 0x4, 0x2
	var module HINSTANCE
	_, _, _ = procGetModuleHandleExW.Call(fromAddress|unchangedRefcount,
		reflect.ValueOf(wndProcCallback).Pointer(), uintptr(unsafe.Pointer(&module)))
	return module
}

func (NativeSys) RegisterClassExW(class *WNDCLASSEXW) uint16 {
	native := win32.WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(win32.WNDCLASSEXW{})),
		Style:         class.Style,
		LpfnWndProc:   wndProcCallback(class.LpfnWndProc),
		HInstance:     class.HInstance,
		LpszClassName: wide(class.LpszClassName),
	}
	atom, _, _ := win32.ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&native)))
	runtime.KeepAlive(&native)
	return uint16(atom)
}

func (NativeSys) GetClassInfoExW(hinstance HINSTANCE, className string) (WNDCLASSEXW, bool) {
	native := win32.WNDCLASSEXW{CbSize: uint32(unsafe.Sizeof(win32.WNDCLASSEXW{}))}
	ok, _, _ := procGetClassInfoExW.Call(hinstance, uintptr(unsafe.Pointer(wide(className))), uintptr(unsafe.Pointer(&native)))
	class := WNDCLASSEXW{Style: native.Style, HInstance: native.HInstance, LpszClassName: className}
	callbackMu.Lock()
	defer callbackMu.Unlock()
	for proc, callback := range wndProcs {
		if callback == native.LpfnWndProc {
			class.LpfnWndProc = proc
		}
	}
	return class, ok != 0
}

func (s NativeSys) UnregisterClassW(className string, hinstance HINSTANCE) error {
	ok, _, errno := procUnregisterClassW.Call(uintptr(unsafe.Pointer(wide(className))), hinstance)
	return s.checkBool(ok, errno)
}

// checkBool is BOOL::ok.
func (s NativeSys) checkBool(ok uintptr, errno error) error {
	if uint32(ok) != 0 {
		return nil
	}
	return s.lastError(errno)
}

// checkHandle is for calls whose zero result is an error.
func (s NativeSys) checkHandle(handle uintptr, _ uintptr, errno error) (uintptr, error) {
	if handle != 0 {
		return handle, nil
	}
	return 0, s.lastError(errno)
}

func (s NativeSys) CreateWindowExW(exStyle uint32, className string, style uint32, x, y, width, height int32, parent HWND, hinstance HINSTANCE) (HWND, error) {
	return s.checkHandle(win32.ProcCreateWindowExW.Call(uintptr(exStyle), uintptr(unsafe.Pointer(wide(className))), 0, uintptr(style),
		uintptr(x), uintptr(y), uintptr(width), uintptr(height), parent, 0, hinstance, 0))
}

func (s NativeSys) DestroyWindow(hwnd HWND) error {
	ok, _, errno := win32.ProcDestroyWindow.Call(hwnd)
	return s.checkBool(ok, errno)
}

func (s NativeSys) SetWindowPos(hwnd, hwndInsertAfter HWND, x, y, cx, cy int32, flags uint32) error {
	ok, _, errno := win32.ProcSetWindowPos.Call(hwnd, hwndInsertAfter, uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
	return s.checkBool(ok, errno)
}

func (s NativeSys) GetClientRect(hwnd HWND) (RECT, error) {
	var rect RECT
	ok, _, errno := win32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, s.checkBool(ok, errno)
}

func (NativeSys) MapWindowPoints(from, to HWND, points []POINT) int32 {
	n, _, _ := procMapWindowPoints.Call(from, to, uintptr(unsafe.Pointer(unsafe.SliceData(points))), uintptr(len(points)))
	return int32(n)
}

func (NativeSys) ShowWindow(hwnd HWND, cmdShow int32) bool {
	was, _, _ := win32.ProcShowWindow.Call(hwnd, uintptr(cmdShow))
	return uint32(was) != 0
}

func (s NativeSys) SetFocus(hwnd HWND) (HWND, error) {
	return s.checkHandle(procSetFocus.Call(hwnd))
}

func (s NativeSys) GetWindow(hwnd HWND, cmd uint32) (HWND, error) {
	return s.checkHandle(procGetWindow.Call(hwnd, uintptr(cmd)))
}

func (s NativeSys) SetParent(child, newParent HWND) (HWND, error) {
	return s.checkHandle(win32.ProcSetParent.Call(child, newParent))
}

func (NativeSys) IsChild(parent, hwnd HWND) bool {
	r, _, _ := procIsChild.Call(parent, hwnd)
	return uint32(r) != 0
}

// --- Messages ---

func (NativeSys) DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := win32.ProcDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (NativeSys) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := win32.ProcSendMessageW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (s NativeSys) GetMessageA(msg *MSG) (int32, error) {
	r, _, errno := procGetMessageA.Call(uintptr(unsafe.Pointer(msg)), 0, 0, 0)
	if int32(r) == -1 {
		return -1, s.lastError(errno)
	}
	return int32(r), nil
}

func (NativeSys) TranslateMessage(msg *MSG) bool {
	r, _, _ := win32.ProcTranslateMessage.Call(uintptr(unsafe.Pointer(msg)))
	return uint32(r) != 0
}

func (NativeSys) DispatchMessageA(msg *MSG) uintptr {
	r, _, _ := procDispatchMessageA.Call(uintptr(unsafe.Pointer(msg)))
	return r
}

// --- Subclasses ---

func (NativeSys) SetWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass, dwRefData uintptr) bool {
	r, _, _ := procSetWindowSubclass.Call(hwnd, subclassCallback(proc), uidSubclass, dwRefData)
	return uint32(r) != 0
}

func (NativeSys) RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass uintptr) bool {
	r, _, _ := procRemoveWindowSubclass.Call(hwnd, subclassCallback(proc), uidSubclass)
	return uint32(r) != 0
}

func (NativeSys) DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := procDefSubclassProc.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

// --- COM, locale and versions ---

func (s NativeSys) CoInitializeEx(coInit uint32) error {
	r, _, _ := win32.ProcCoInitializeEx.Call(0, uintptr(coInit))
	return s.check(HRESULT(r))
}

func (NativeSys) GetUserDefaultUILanguage() uint16 {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	return uint16(r)
}

func (NativeSys) LCIDToLocaleName(locale uint32, flags uint32) string {
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH
	_, _, _ = procLCIDToLocaleName.Call(uintptr(locale), uintptr(unsafe.Pointer(&buf)), uintptr(len(buf)), uintptr(flags))
	return syscall.UTF16ToString(buf[:])
}

func (NativeSys) OsVersion() OsVersion {
	var info struct {
		size, major, minor, build, platform uint32
		servicePack                         [128]uint16
	}
	info.size = uint32(unsafe.Sizeof(info))
	_, _, _ = procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info)))
	return OsVersion{Major: info.major, Minor: info.minor}
}

// --- DPI ---

func (NativeSys) HasGetDpiForWindow() bool { return win32.ProcGetDpiForWindow.Find() == nil }

func (NativeSys) GetDpiForWindow(hwnd HWND) uint32 {
	r, _, _ := win32.ProcGetDpiForWindow.Call(hwnd)
	return uint32(r)
}

func (NativeSys) HasGetDpiForMonitor() bool { return win32.ProcGetDpiForMonitor.Find() == nil }

func (NativeSys) MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR {
	r, _, _ := win32.ProcMonitorFromWindow.Call(hwnd, uintptr(flags))
	return r
}

func (NativeSys) GetDpiForMonitor(hmonitor HMONITOR, dpiType uint32) (dpiX, dpiY uint32, hr HRESULT) {
	var x, y uint32
	r, _, _ := win32.ProcGetDpiForMonitor.Call(hmonitor, uintptr(dpiType), uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	return x, y, HRESULT(r)
}

func (NativeSys) GetDC(hwnd HWND) HDC {
	r, _, _ := procGetDC.Call(hwnd)
	return r
}

func (NativeSys) IsProcessDPIAware() bool {
	r, _, _ := procIsProcessDPIAware.Call()
	return uint32(r) != 0
}

func (NativeSys) GetDeviceCaps(hdc HDC, index int32) int32 {
	r, _, _ := procGetDeviceCaps.Call(hdc, uintptr(index))
	return int32(r)
}

// --- WebView2 loader ---

// noRuntime is what the loader of WebView2 returns when it finds no runtime.
const noRuntime HRESULT = -2147024894 // HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND)

func (s NativeSys) CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder *string, userDataFolder string, options EnvironmentOptions, completed EnvironmentCompleted) error {
	loader, err := webview2sys.LoadWebView2Loader()
	if err != nil {
		return WindowsError{Code: noRuntime, Message: err.Error()}
	}
	native := newEnvironmentOptions(options)
	defer win32.ComRelease(native)
	handler := completedHandler(webview2sys.IIDCoreWebView2CreateCoreWebView2EnvironmentCompletedHandler,
		func(code HRESULT, object unsafe.Pointer) HRESULT {
			if object == nil {
				return completed(code, nil)
			}
			return completed(code, environment{comObject{object}})
		})
	defer win32.ComRelease(handler)

	// The loader takes an empty string like a null pointer.
	folder := ""
	if browserExecutableFolder != nil {
		folder = *browserExecutableFolder
	}
	err = loader.CreateEnvironmentWithOptions(folder, userDataFolder, uintptr(native), uintptr(handler))
	var failed *webview2sys.HRESULTError
	if errors.As(err, &failed) {
		return s.check(HRESULT(failed.Code))
	}
	return err
}

// completedHandler makes the COM object of a completion handler, with one reference.
func completedHandler(iid win32.GUID, invoke func(HRESULT, unsafe.Pointer) HRESULT) unsafe.Pointer {
	return win32.PtrFromUintptr(webview2sys.NewCOMHandler(iid, func(code, object uintptr) (result uintptr) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("webview2: panic in a completion handler: %v", r)
				result = win32.HRESULT_E_FAIL
			}
		}()
		return uintptr(uint32(invoke(HRESULT(code), win32.PtrFromUintptr(object))))
	}))
}

func (s NativeSys) GetAvailableCoreWebView2BrowserVersionString(browserExecutableFolder *string) (string, error) {
	loader, err := webview2sys.LoadWebView2Loader()
	if err != nil {
		return "", WindowsError{Code: noRuntime, Message: err.Error()}
	}
	if loader.IsInternal {
		// Without WebView2Loader.dll, the runtime itself is loaded, from a directory
		// that has the version as its name.
		for dir := loader.DLLPath; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if version := filepath.Base(dir); webview2sys.IsFourPartVersion(version) {
				return version, nil
			}
		}
		return "", s.check(noRuntime)
	}
	proc, err := loader.FindProc("GetAvailableCoreWebView2BrowserVersionString")
	if err != nil {
		return "", s.lastError(err)
	}
	var folder, version *uint16
	if browserExecutableFolder != nil {
		folder = wide(*browserExecutableFolder)
	}
	r, _, _ := win32.ComSyscall(proc, uintptr(unsafe.Pointer(folder)), uintptr(unsafe.Pointer(&version)))
	if err := s.check(HRESULT(r)); err != nil {
		return "", err
	}
	return win32.TakeCOMString(version), nil
}

// check is HRESULT::ok.
func (s NativeSys) check(code HRESULT) error {
	if code < 0 {
		return windowsError(s, code)
	}
	return nil
}

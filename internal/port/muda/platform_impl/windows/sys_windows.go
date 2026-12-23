//go:build windows

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The real system calls. Not a translation, apart from the arguments that upstream passes in every
// call, and get_instance_handle of src/platform_impl/windows/util.rs.

package windows

import (
	"encoding/binary"
	"log/slog"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/port/muda"
)

// System is Windows.
var System Sys = system{}

type system struct{}

var (
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	uxtheme  = syscall.NewLazyDLL("uxtheme.dll")

	procDefSubclassProc      = comctl32.NewProc("DefSubclassProc")
	procRemoveWindowSubclass = comctl32.NewProc("RemoveWindowSubclass")
	procSetWindowSubclass    = comctl32.NewProc("SetWindowSubclass")
	procTaskDialogIndirect   = comctl32.NewProc("TaskDialogIndirect")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procGetDeviceCaps      = gdi32.NewProc("GetDeviceCaps")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")

	procFormatMessageW   = kernel32.NewProc("FormatMessageW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGetProcAddress   = kernel32.NewProc("GetProcAddress")

	procGetDpiForMonitor   = shcore.NewProc("GetDpiForMonitor")
	procSHGetStockIconInfo = shell32.NewProc("SHGetStockIconInfo")

	procAppendMenuW             = user32.NewProc("AppendMenuW")
	procCheckMenuItem           = user32.NewProc("CheckMenuItem")
	procClientToScreen          = user32.NewProc("ClientToScreen")
	procCreateAcceleratorTableW = user32.NewProc("CreateAcceleratorTableW")
	procCreateIcon              = user32.NewProc("CreateIcon")
	procCreateMenu              = user32.NewProc("CreateMenu")
	procCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	procDestroyAcceleratorTable = user32.NewProc("DestroyAcceleratorTable")
	procDestroyIcon             = user32.NewProc("DestroyIcon")
	procDestroyMenu             = user32.NewProc("DestroyMenu")
	procDrawIconEx              = user32.NewProc("DrawIconEx")
	procDrawMenuBar             = user32.NewProc("DrawMenuBar")
	procDrawTextW               = user32.NewProc("DrawTextW")
	procEnableMenuItem          = user32.NewProc("EnableMenuItem")
	procFillRect                = user32.NewProc("FillRect")
	procGetActiveWindow         = user32.NewProc("GetActiveWindow")
	procGetClientRect           = user32.NewProc("GetClientRect")
	procGetCursorPos            = user32.NewProc("GetCursorPos")
	procGetDC                   = user32.NewProc("GetDC")
	procGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	procGetMenu                 = user32.NewProc("GetMenu")
	procGetMenuBarInfo          = user32.NewProc("GetMenuBarInfo")
	procGetMenuInfo             = user32.NewProc("GetMenuInfo")
	procGetMenuItemCount        = user32.NewProc("GetMenuItemCount")
	procGetMenuItemInfoW        = user32.NewProc("GetMenuItemInfoW")
	procGetWindowDC             = user32.NewProc("GetWindowDC")
	procGetWindowRect           = user32.NewProc("GetWindowRect")
	procInsertMenuW             = user32.NewProc("InsertMenuW")
	procIsMenu                  = user32.NewProc("IsMenu")
	procIsProcessDPIAware       = user32.NewProc("IsProcessDPIAware")
	procLoadImageW              = user32.NewProc("LoadImageW")
	procMapWindowPoints         = user32.NewProc("MapWindowPoints")
	procMessageBoxW             = user32.NewProc("MessageBoxW")
	procMonitorFromWindow       = user32.NewProc("MonitorFromWindow")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procReleaseDC               = user32.NewProc("ReleaseDC")
	procRemoveMenu              = user32.NewProc("RemoveMenu")
	procSendInput               = user32.NewProc("SendInput")
	procSendMessageW            = user32.NewProc("SendMessageW")
	procSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	procSetMenu                 = user32.NewProc("SetMenu")
	procSetMenuInfo             = user32.NewProc("SetMenuInfo")
	procSetMenuItemInfoW        = user32.NewProc("SetMenuItemInfoW")
	procShowWindow              = user32.NewProc("ShowWindow")
	procSystemParametersInfoA   = user32.NewProc("SystemParametersInfoA")
	procTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	procVkKeyScanW              = user32.NewProc("VkKeyScanW")
)

// The native callbacks, one for each SubclassProc. Windows never gets another one.
var (
	nativeMenuSubclassProc  = syscall.NewCallback(subclassCallback(&menuSubclassProc))
	nativeWatchSubclassProc = syscall.NewCallback(subclassCallback(&watchSubclassProc))
)

func subclassCallback(proc *SubclassProc) func(hwnd, msg, wparam, lparam, id, data uintptr) uintptr {
	return func(hwnd, msg, wparam, lparam, id, data uintptr) (result uintptr) {
		defer func() {
			if reason := recover(); reason != nil {
				slog.Error("muda: panic while a window handled a message", "message", msg, "panic", reason)
				result = System.DefSubclassProc(hwnd, uint32(msg), wparam, lparam)
			}
		}()
		return proc.Fn(System, hwnd, uint32(msg), wparam, lparam, id, data)
	}
}

func nativeSubclassProc(proc *SubclassProc) uintptr {
	if proc == &menuSubclassProc {
		return nativeMenuSubclassProc
	}
	return nativeWatchSubclassProc
}

// call keeps what the arguments point to alive and in place, if they are converted in the argument list.
//
//go:uintptrescapes
func call(proc *syscall.LazyProc, args ...uintptr) uintptr {
	result, _, _ := proc.Call(args...)
	return result
}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func (system) CreateMenu() HMENU           { return call(procCreateMenu) }
func (system) CreatePopupMenu() HMENU      { return call(procCreatePopupMenu) }
func (system) DestroyMenu(menu HMENU) bool { return call(procDestroyMenu, menu) != 0 }
func (system) IsMenu(menu HMENU) bool      { return call(procIsMenu, menu) != 0 }

func (system) AppendMenuW(menu HMENU, flags uint32, id uintptr, text []uint16) bool {
	return call(procAppendMenuW, menu, uintptr(flags), id, uintptr(unsafe.Pointer(&text[0]))) != 0
}

func (system) InsertMenuW(menu HMENU, position, flags uint32, id uintptr, text []uint16) bool {
	return call(procInsertMenuW, menu, uintptr(position), uintptr(flags), id, uintptr(unsafe.Pointer(&text[0]))) != 0
}

func (system) RemoveMenu(menu HMENU, position, flags uint32) bool {
	return call(procRemoveMenu, menu, uintptr(position), uintptr(flags)) != 0
}

func (system) GetMenuItemCount(menu HMENU) int32 { return int32(call(procGetMenuItemCount, menu)) }

func (system) GetMenuInfo(menu HMENU, info *MENUINFO) bool {
	return call(procGetMenuInfo, menu, uintptr(unsafe.Pointer(info))) != 0
}

func (system) SetMenuInfo(menu HMENU, info *MENUINFO) bool {
	return call(procSetMenuInfo, menu, uintptr(unsafe.Pointer(info))) != 0
}

func (system) GetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool {
	return call(procGetMenuItemInfoW, menu, uintptr(item), boolArg(byPosition), uintptr(unsafe.Pointer(info))) != 0
}

func (system) SetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool {
	return call(procSetMenuItemInfoW, menu, uintptr(item), boolArg(byPosition), uintptr(unsafe.Pointer(info))) != 0
}

func (system) EnableMenuItem(menu HMENU, id, enable uint32) int32 {
	return int32(call(procEnableMenuItem, menu, uintptr(id), uintptr(enable)))
}

func (system) CheckMenuItem(menu HMENU, id, check uint32) uint32 {
	return uint32(call(procCheckMenuItem, menu, uintptr(id), uintptr(check)))
}

func (system) SetMenu(hwnd HWND, menu HMENU) bool { return call(procSetMenu, hwnd, menu) != 0 }
func (system) GetMenu(hwnd HWND) HMENU            { return call(procGetMenu, hwnd) }
func (system) DrawMenuBar(hwnd HWND) bool         { return call(procDrawMenuBar, hwnd) != 0 }

func (system) TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32 {
	return int32(call(procTrackPopupMenu, menu, uintptr(flags), uintptr(x), uintptr(y), 0, hwnd, 0))
}

func (system) CreateAcceleratorTableW(accels []ACCEL) HACCEL {
	return call(procCreateAcceleratorTableW, uintptr(unsafe.Pointer(&accels[0])), uintptr(len(accels)))
}

func (system) DestroyAcceleratorTable(table HACCEL) bool {
	return call(procDestroyAcceleratorTable, table) != 0
}

func (system) VkKeyScanW(ch uint16) int16 { return int16(call(procVkKeyScanW, uintptr(ch))) }

func (system) SetWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass, dwRefData uintptr) bool {
	return call(procSetWindowSubclass, hwnd, nativeSubclassProc(proc), uidSubclass, dwRefData) != 0
}

func (system) RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass uintptr) bool {
	return call(procRemoveWindowSubclass, hwnd, nativeSubclassProc(proc), uidSubclass) != 0
}

func (system) DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	return call(procDefSubclassProc, hwnd, uintptr(msg), wparam, lparam)
}

func (system) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	return call(procSendMessageW, hwnd, uintptr(msg), wparam, lparam)
}

func (system) PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	return call(procPostMessageW, hwnd, uintptr(msg), wparam, lparam) != 0
}

func (system) PostQuitMessage(code int32) { call(procPostQuitMessage, uintptr(code)) }
func (system) GetActiveWindow() HWND      { return call(procGetActiveWindow) }

func (system) SetForegroundWindow(hwnd HWND) bool { return call(procSetForegroundWindow, hwnd) != 0 }

func (system) ShowWindow(hwnd HWND, cmd int32) bool {
	return call(procShowWindow, hwnd, uintptr(cmd)) != 0
}

// input is INPUT with the KEYBDINPUT of the union. The largest member of the union has 8 bytes more.
type input struct {
	kind uint32
	ki   struct {
		vk, scan    uint16
		flags, time uint32
		extraInfo   uintptr
	}
	_ [8]byte
}

func (system) SendInput(inputs []KEYBDINPUT) uint32 {
	const inputKeyboard = 1
	native := make([]input, len(inputs))
	for i, in := range inputs {
		native[i].kind = inputKeyboard
		native[i].ki.vk, native[i].ki.flags = in.Vk, in.Flags
	}
	return uint32(call(procSendInput, uintptr(len(native)), uintptr(unsafe.Pointer(&native[0])), unsafe.Sizeof(input{})))
}

func (system) ClientToScreen(hwnd HWND, pt *POINT) bool {
	return call(procClientToScreen, hwnd, uintptr(unsafe.Pointer(pt))) != 0
}

func (system) GetCursorPos(pt *POINT) bool {
	return call(procGetCursorPos, uintptr(unsafe.Pointer(pt))) != 0
}

func (system) GetDpiForWindow(hwnd HWND) (uint32, bool) {
	if procGetDpiForWindow.Find() != nil {
		return 0, false
	}
	return uint32(call(procGetDpiForWindow, hwnd)), true
}

func (system) HasGetDpiForMonitor() bool { return procGetDpiForMonitor.Find() == nil }

func (system) GetDpiForMonitor(monitor HMONITOR, kind int32) (uint32, HRESULT) {
	var x, y uint32
	hr := call(procGetDpiForMonitor, monitor, uintptr(kind), uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	return x, HRESULT(hr)
}

func (system) MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR {
	return call(procMonitorFromWindow, hwnd, uintptr(flags))
}

func (system) IsProcessDPIAware() bool { return call(procIsProcessDPIAware) != 0 }

func (system) GetDeviceCaps(hdc HDC, index int32) int32 {
	return int32(call(procGetDeviceCaps, hdc, uintptr(index)))
}

func (system) GetDC(hwnd HWND) HDC                { return call(procGetDC, hwnd) }
func (system) GetWindowDC(hwnd HWND) HDC          { return call(procGetWindowDC, hwnd) }
func (system) ReleaseDC(hwnd HWND, hdc HDC) int32 { return int32(call(procReleaseDC, hwnd, hdc)) }
func (system) CreateCompatibleDC(hdc HDC) HDC     { return call(procCreateCompatibleDC, hdc) }
func (system) DeleteDC(hdc HDC) bool              { return call(procDeleteDC, hdc) != 0 }
func (system) DeleteObject(object HGDIOBJ) bool   { return call(procDeleteObject, object) != 0 }
func (system) CreateSolidBrush(color uint32) HBRUSH {
	return call(procCreateSolidBrush, uintptr(color))
}

func (system) CreateDIBSection(hdc HDC, info *BITMAPINFO, usage uint32) HBITMAP {
	var bits uintptr
	return call(procCreateDIBSection, hdc, uintptr(unsafe.Pointer(info)), uintptr(usage), uintptr(unsafe.Pointer(&bits)), 0, 0)
}

func (system) SelectObject(hdc HDC, object HGDIOBJ) HGDIOBJ {
	return call(procSelectObject, hdc, object)
}

func (system) DrawIconEx(hdc HDC, x, y int32, icon HICON, cx, cy int32, flags uint32) bool {
	return call(procDrawIconEx, hdc, uintptr(x), uintptr(y), icon, uintptr(cx), uintptr(cy), 0, 0, uintptr(flags)) != 0
}

func (system) FillRect(hdc HDC, rc *RECT, brush HBRUSH) int32 {
	return int32(call(procFillRect, hdc, uintptr(unsafe.Pointer(rc)), brush))
}

func (system) SetBkMode(hdc HDC, mode int32) int32 {
	return int32(call(procSetBkMode, hdc, uintptr(mode)))
}

func (system) SetTextColor(hdc HDC, color uint32) uint32 {
	return uint32(call(procSetTextColor, hdc, uintptr(color)))
}

func (system) DrawTextW(hdc HDC, text []uint16, count int32, rc *RECT, format uint32) int32 {
	return int32(call(procDrawTextW, hdc, uintptr(unsafe.Pointer(&text[0])), uintptr(count), uintptr(unsafe.Pointer(rc)), uintptr(format)))
}

func (system) GetMenuBarInfo(hwnd HWND, object, item int32, info *MENUBARINFO) bool {
	return call(procGetMenuBarInfo, hwnd, uintptr(object), uintptr(item), uintptr(unsafe.Pointer(info))) != 0
}

func (system) GetClientRect(hwnd HWND, rc *RECT) bool {
	return call(procGetClientRect, hwnd, uintptr(unsafe.Pointer(rc))) != 0
}

func (system) GetWindowRect(hwnd HWND, rc *RECT) bool {
	return call(procGetWindowRect, hwnd, uintptr(unsafe.Pointer(rc))) != 0
}

func (system) MapWindowPoints(from, to HWND, rc *RECT) int32 {
	return int32(call(procMapWindowPoints, from, to, uintptr(unsafe.Pointer(rc)), 2))
}

func (system) CreateIcon(width, height int32, planes, bitsPerPixel uint8, and, xor []byte) (HICON, muda.OsError) {
	icon, _, err := procCreateIcon.Call(0, uintptr(width), uintptr(height), uintptr(planes), uintptr(bitsPerPixel),
		uintptr(unsafe.Pointer(unsafe.SliceData(and))), uintptr(unsafe.Pointer(unsafe.SliceData(xor))))
	return icon, osError(icon, err)
}

func (system) LoadImageW(instance HINSTANCE, name ImageName, kind uint32, cx, cy int32, flags uint32) (HICON, muda.OsError) {
	var icon uintptr
	var err error
	if name.Path != nil {
		icon, _, err = procLoadImageW.Call(instance, uintptr(unsafe.Pointer(&name.Path[0])), uintptr(kind), uintptr(cx), uintptr(cy), uintptr(flags))
	} else {
		icon, _, err = procLoadImageW.Call(instance, uintptr(name.Ordinal), uintptr(kind), uintptr(cx), uintptr(cy), uintptr(flags))
	}
	return icon, osError(icon, err)
}

// LastOsError is osError for the tray icon.
func LastOsError(handle uintptr, err error) muda.OsError { return osError(handle, err) }

// osError is io::Error::last_os_error. err is what Call returned along with the handle.
func osError(handle uintptr, err error) muda.OsError {
	if handle != 0 {
		return muda.OsError{}
	}
	code, _ := err.(syscall.Errno)
	const (
		fromSystem    = 0x1000
		ignoreInserts = 0x0200
		langID        = 0x0800 // the default of the system, as in the Rust standard library
	)
	text := make([]uint16, 2048)
	n := call(procFormatMessageW, fromSystem|ignoreInserts, 0, uintptr(code), langID,
		uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), 0)
	return muda.NewWindowsOsError(int32(code), strings.TrimSpace(string(utf16.Decode(text[:n]))))
}

func (system) DestroyIcon(icon HICON) bool { return call(procDestroyIcon, icon) != 0 }

// shStockIconInfo is SHSTOCKICONINFO.
type shStockIconInfo struct {
	cbSize         uint32
	hIcon          HICON
	iSysImageIndex int32
	iIcon          int32
	szPath         [260]uint16
}

func (system) SHGetStockIconInfo(id int32, flags uint32) (HICON, HRESULT) {
	info := shStockIconInfo{cbSize: uint32(unsafe.Sizeof(shStockIconInfo{}))}
	hr := call(procSHGetStockIconInfo, uintptr(id), uintptr(flags), uintptr(unsafe.Pointer(&info)))
	return info.hIcon, HRESULT(hr)
}

// GetInstanceHandle is get_instance_handle. Upstream also works inside a DLL, which Go does not build
// without Cgo.
func (system) GetInstanceHandle() HINSTANCE { return call(procGetModuleHandleW, 0) }

// uxthemeOrdinal calls a function of uxtheme.dll that has a number only.
func uxthemeOrdinal(ordinal uintptr, args ...uintptr) bool {
	if uxtheme.Load() != nil {
		return false
	}
	function := call(procGetProcAddress, uxtheme.Handle(), ordinal)
	if function == 0 {
		return false
	}
	result, _, _ := syscall.SyscallN(function, args...)
	return uint8(result) != 0 // a C++ bool, so the other bits mean nothing
}

func (system) ShouldAppsUseDarkMode() bool { return uxthemeOrdinal(132) }

func (system) IsDarkModeAllowedForWindow(hwnd HWND) bool { return uxthemeOrdinal(137, hwnd) }

func (system) SystemParametersInfoA(uiParam uint32, hc *HIGHCONTRASTA) bool {
	const spiGetHighContrast = 0x0042
	return call(procSystemParametersInfoA, spiGetHighContrast, uintptr(uiParam), uintptr(unsafe.Pointer(hc)), 0) != 0
}

// taskDialogConfig returns a TASKDIALOGCONFIG. It has no padding, so Go cannot declare it.
func taskDialogConfig(parent HWND, title, content uintptr) []byte {
	const (
		allowDialogCancellation = 0x0008
		okButton                = 0x0001
		informationIcon         = 0xfffd // MAKEINTRESOURCE(-3)
	)
	var out []byte
	u32 := func(v uint32) { out = binary.LittleEndian.AppendUint32(out, v) }
	ptr := func(v uintptr) {
		if unsafe.Sizeof(v) == 8 {
			out = binary.LittleEndian.AppendUint64(out, uint64(v))
		} else {
			u32(uint32(v))
		}
	}
	u32(0)      // cbSize, set below
	ptr(parent) // hwndParent
	ptr(0)      // hInstance
	u32(allowDialogCancellation)
	u32(okButton)
	ptr(title)           // pszWindowTitle
	ptr(informationIcon) // pszMainIcon
	ptr(0)               // pszMainInstruction
	ptr(content)         // pszContent
	u32(0)               // cButtons
	ptr(0)               // pButtons
	u32(0)               // nDefaultButton
	u32(0)               // cRadioButtons
	ptr(0)               // pRadioButtons
	u32(0)               // nDefaultRadioButton
	ptr(0)               // pszVerificationText
	ptr(0)               // pszExpandedInformation
	ptr(0)               // pszExpandedControlText
	ptr(0)               // pszCollapsedControlText
	ptr(0)               // pszFooterIcon
	ptr(0)               // pszFooter
	ptr(0)               // pfCallback
	ptr(0)               // lpCallbackData
	u32(0)               // cxWidth
	binary.LittleEndian.PutUint32(out, uint32(len(out)))
	return out
}

func (system) TaskDialogIndirect(parent HWND, title, content []uint16) bool {
	if procTaskDialogIndirect.Find() != nil {
		return false
	}
	var pinner runtime.Pinner // the configuration has the addresses as numbers
	defer pinner.Unpin()
	pinner.Pin(&title[0])
	pinner.Pin(&content[0])
	config := taskDialogConfig(parent, uintptr(unsafe.Pointer(&title[0])), uintptr(unsafe.Pointer(&content[0])))
	var button, radioButton, checked int32
	call(procTaskDialogIndirect, uintptr(unsafe.Pointer(&config[0])), uintptr(unsafe.Pointer(&button)),
		uintptr(unsafe.Pointer(&radioButton)), uintptr(unsafe.Pointer(&checked)))
	return true
}

func (system) MessageBoxW(hwnd HWND, text, caption []uint16, flags uint32) int32 {
	return int32(call(procMessageBoxW, hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(unsafe.Pointer(&caption[0])), uintptr(flags)))
}

// SpawnThread gives fn a thread of its own, which ends with it.
func (system) SpawnThread(fn func()) {
	go func() {
		runtime.LockOSThread()
		fn()
	}()
}

//go:build windows

package windows

import (
	"runtime"
	"syscall"
	"unsafe"
)

func init() { kbdSys = keyboardUser32{} }

var (
	imm32DLL = syscall.NewLazyDLL("imm32.dll")

	procGetKeyboardLayout       = user32DLL.NewProc("GetKeyboardLayout")
	procGetKeyboardState        = user32DLL.NewProc("GetKeyboardState")
	procGetAsyncKeyState        = user32DLL.NewProc("GetAsyncKeyState")
	procGetKeyState             = user32DLL.NewProc("GetKeyState")
	procMapVirtualKeyExW        = user32DLL.NewProc("MapVirtualKeyExW")
	procToUnicodeEx             = user32DLL.NewProc("ToUnicodeEx")
	procImmGetContext           = imm32DLL.NewProc("ImmGetContext")
	procImmGetCompositionString = imm32DLL.NewProc("ImmGetCompositionStringW")
	procImmReleaseContext       = imm32DLL.NewProc("ImmReleaseContext")
)

type keyboardUser32 struct{}

func (keyboardUser32) GetKeyboardLayout(threadID uint32) HKL {
	r, _, _ := procGetKeyboardLayout.Call(uintptr(threadID))
	return r
}

func (keyboardUser32) GetKeyboardState(state *[256]byte) bool {
	r, _, _ := procGetKeyboardState.Call(uintptr(unsafe.Pointer(state)))
	return isTrue(r)
}

func (keyboardUser32) GetAsyncKeyState(vkey int32) int16 {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vkey))
	return int16(r)
}

func (keyboardUser32) GetKeyState(vkey int32) int16 {
	r, _, _ := procGetKeyState.Call(uintptr(vkey))
	return int16(r)
}

func (keyboardUser32) MapVirtualKeyEx(code, mapType uint32, hkl HKL) uint32 {
	r, _, _ := procMapVirtualKeyExW.Call(uintptr(code), uintptr(mapType), hkl)
	return uint32(r)
}

func (keyboardUser32) ToUnicodeEx(vkey, scancode uint32, keyState *[256]byte, buf []uint16, flags uint32, hkl HKL) int32 {
	var p *uint16
	if len(buf) > 0 {
		p = &buf[0]
	}
	r, _, _ := procToUnicodeEx.Call(
		uintptr(vkey),
		uintptr(scancode),
		uintptr(unsafe.Pointer(keyState)),
		uintptr(unsafe.Pointer(p)),
		uintptr(len(buf)),
		uintptr(flags),
		hkl,
	)
	runtime.KeepAlive(buf)
	return int32(r)
}

func (keyboardUser32) PeekKeyMessage(hwnd HWND, msgMin, msgMax, removeMsg uint32) (MSG, bool) {
	var msg MSG
	r, _, _ := procPeekMessageW.Call(
		uintptr(unsafe.Pointer(&msg)),
		hwnd,
		uintptr(msgMin),
		uintptr(msgMax),
		uintptr(removeMsg),
	)
	return msg, isTrue(r)
}

func (keyboardUser32) ImmGetContext(hwnd HWND) HIMC {
	r, _, _ := procImmGetContext.Call(hwnd)
	return r
}

func (keyboardUser32) ImmGetCompositionString(himc HIMC, index uint32, buf []byte) int32 {
	var p *byte
	if len(buf) > 0 {
		p = &buf[0]
	}
	r, _, _ := procImmGetCompositionString.Call(
		himc,
		uintptr(index),
		uintptr(unsafe.Pointer(p)),
		uintptr(len(buf)),
	)
	runtime.KeepAlive(buf)
	return int32(r)
}

func (keyboardUser32) ImmReleaseContext(hwnd HWND, himc HIMC) bool {
	r, _, _ := procImmReleaseContext.Call(hwnd, himc)
	return isTrue(r)
}

//go:build windows

package plugin

import (
	"context"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32Clipboard        = syscall.NewLazyDLL("user32.dll")
	procOpenClipboard         = modUser32Clipboard.NewProc("OpenClipboard")
	procCloseClipboard        = modUser32Clipboard.NewProc("CloseClipboard")
	procEmptyClipboard        = modUser32Clipboard.NewProc("EmptyClipboard")
	procGetClipboardData      = modUser32Clipboard.NewProc("GetClipboardData")
	procSetClipboardData      = modUser32Clipboard.NewProc("SetClipboardData")
	procIsClipboardFormatAvl  = modUser32Clipboard.NewProc("IsClipboardFormatAvailable")

	modKernel32Clipboard = syscall.NewLazyDLL("kernel32.dll")
	procGlobalAlloc      = modKernel32Clipboard.NewProc("GlobalAlloc")
	procGlobalLock       = modKernel32Clipboard.NewProc("GlobalLock")
	procGlobalUnlock     = modKernel32Clipboard.NewProc("GlobalUnlock")
	procGlobalFree       = modKernel32Clipboard.NewProc("GlobalFree")
)

const (
	cfUnicodeText = uintptr(13)
	gmemMoveable  = uintptr(0x0002)
)

type windowsClipboardBackend struct{}

func newDefaultClipboardBackend() ClipboardBackend {
	return &windowsClipboardBackend{}
}

func winPtrFromUintptr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func openWinClipboardWithRetry() error {
	var lastErr error
	for i := 0; i < 10; i++ {
		r1, _, err := procOpenClipboard.Call(0)
		if r1 != 0 {
			return nil
		}
		lastErr = err
		time.Sleep(2 * time.Millisecond)
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("OpenClipboard failed")
}

func (b *windowsClipboardBackend) WriteText(_ context.Context, text string) error {
	u16, err := syscall.UTF16FromString(text)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "clipboard writeText UTF-16 encode: %v", err)
	}
	byteLen := uintptr(len(u16) * 2)

	hMem, _, allocErr := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return codedErrf(ErrCodeInternal, "clipboard GlobalAlloc: %v", allocErr)
	}
	ownMem := true
	defer func() {
		if ownMem && hMem != 0 {
			_, _, _ = procGlobalFree.Call(hMem)
		}
	}()

	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return codedErrf(ErrCodeInternal, "clipboard GlobalLock: %v", lockErr)
	}
	dst := unsafe.Slice((*uint16)(winPtrFromUintptr(ptr)), len(u16))
	copy(dst, u16)
	_, _, _ = procGlobalUnlock.Call(hMem)

	if err := openWinClipboardWithRetry(); err != nil {
		return codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()

	if r1, _, empErr := procEmptyClipboard.Call(); r1 == 0 {
		return codedErrf(ErrCodeInternal, "clipboard EmptyClipboard: %v", empErr)
	}
	if r1, _, setErr := procSetClipboardData.Call(cfUnicodeText, hMem); r1 == 0 {
		return codedErrf(ErrCodeInternal, "clipboard SetClipboardData: %v", setErr)
	}
	ownMem = false // System now owns hMem until next EmptyClipboard.
	return nil
}

func (b *windowsClipboardBackend) ReadText(_ context.Context) (string, error) {
	avl, _, _ := procIsClipboardFormatAvl.Call(cfUnicodeText)
	if avl == 0 {
		return "", nil
	}
	if err := openWinClipboardWithRetry(); err != nil {
		return "", codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()

	hMem, _, getErr := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		if getErr != nil && getErr != syscall.Errno(0) {
			return "", codedErrf(ErrCodeInternal, "clipboard GetClipboardData: %v", getErr)
		}
		return "", nil
	}
	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", codedErrf(ErrCodeInternal, "clipboard GlobalLock: %v", lockErr)
	}
	defer func() { _, _, _ = procGlobalUnlock.Call(hMem) }()

	const maxUTF16Units = 16 << 20
	slice := unsafe.Slice((*uint16)(winPtrFromUintptr(ptr)), maxUTF16Units)
	n := 0
	for n < len(slice) && slice[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(slice[:n]), nil
}

//go:build windows

package plugin

import (
	"context"
	"fmt"
	"runtime"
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
	procRegisterClipboardFmtW = modUser32Clipboard.NewProc("RegisterClipboardFormatW")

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

// openWinClipboard opens the clipboard and returns the function that closes it.
//
// The clipboard belongs to the thread that opened it: on another one, EmptyClipboard and
// SetClipboardData fail, and CloseClipboard leaves it open, so that no program can use it.
// The goroutine therefore stays on its thread until the clipboard is closed.
func openWinClipboard() (closeClipboard func(), err error) {
	runtime.LockOSThread()
	if err := openWinClipboardWithRetry(); err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}
	return func() {
		_, _, _ = procCloseClipboard.Call()
		runtime.UnlockOSThread()
	}, nil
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
	return writeWinClipboardText(text, false)
}

// WriteSecret writes text and marks it with the registered
// ExcludeClipboardContentFromMonitorProcessing format, like arboard's
// set().exclude_from_monitoring().text(): clipboard history, cloud sync and
// monitoring apps skip it.
func (b *windowsClipboardBackend) WriteSecret(_ context.Context, text string) error {
	return writeWinClipboardText(text, true)
}

// Clear empties the clipboard (arboard clear: EmptyClipboard).
func (b *windowsClipboardBackend) Clear(_ context.Context) error {
	closeClipboard, err := openWinClipboard()
	if err != nil {
		return codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer closeClipboard()
	if r1, _, empErr := procEmptyClipboard.Call(); r1 == 0 {
		return codedErrf(ErrCodeInternal, "clipboard EmptyClipboard: %v", empErr)
	}
	return nil
}

// winGlobalBytes copies b into a movable global memory block for
// SetClipboardData.
func winGlobalBytes(b []byte) (uintptr, error) {
	hMem, _, allocErr := procGlobalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if hMem == 0 {
		return 0, codedErrf(ErrCodeInternal, "clipboard GlobalAlloc: %v", allocErr)
	}
	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return 0, codedErrf(ErrCodeInternal, "clipboard GlobalLock: %v", lockErr)
	}
	copy(unsafe.Slice((*byte)(winPtrFromUintptr(ptr)), len(b)), b)
	_, _, _ = procGlobalUnlock.Call(hMem)
	return hMem, nil
}

func writeWinClipboardText(text string, secret bool) error {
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

	closeClipboard, err := openWinClipboard()
	if err != nil {
		return codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer closeClipboard()

	if r1, _, empErr := procEmptyClipboard.Call(); r1 == 0 {
		return codedErrf(ErrCodeInternal, "clipboard EmptyClipboard: %v", empErr)
	}
	if r1, _, setErr := procSetClipboardData.Call(cfUnicodeText, hMem); r1 == 0 {
		return codedErrf(ErrCodeInternal, "clipboard SetClipboardData: %v", setErr)
	}
	ownMem = false // System now owns hMem until next EmptyClipboard.
	if secret {
		if err := markWinClipboardSecret(); err != nil {
			// The text is on the clipboard unmarked, where clipboard history
			// and monitors would record it: take it off again.
			_, _, _ = procEmptyClipboard.Call()
			return err
		}
	}
	return nil
}

// markWinClipboardSecret adds the ExcludeClipboardContentFromMonitorProcessing
// format to the open clipboard, as arboard's exclude_from_monitoring does.
func markWinClipboardSecret() error {
	name, _ := syscall.UTF16PtrFromString("ExcludeClipboardContentFromMonitorProcessing")
	format, _, regErr := procRegisterClipboardFmtW.Call(uintptr(unsafe.Pointer(name)))
	if format == 0 {
		return codedErrf(ErrCodeInternal, "clipboard RegisterClipboardFormatW: %v", regErr)
	}
	// arboard places a zero DWORD in the format; any data marks it.
	marker, err := winGlobalBytes(make([]byte, 4))
	if err != nil {
		return err
	}
	if r1, _, setErr := procSetClipboardData.Call(format, marker); r1 == 0 {
		_, _, _ = procGlobalFree.Call(marker)
		return codedErrf(ErrCodeInternal, "clipboard SetClipboardData (exclusion): %v", setErr)
	}
	return nil
}

func (b *windowsClipboardBackend) ReadText(_ context.Context) (string, error) {
	avl, _, _ := procIsClipboardFormatAvl.Call(cfUnicodeText)
	if avl == 0 {
		return "", nil
	}
	closeClipboard, err := openWinClipboard()
	if err != nil {
		return "", codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer closeClipboard()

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

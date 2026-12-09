//go:build windows

package plugin

import (
	"context"
	"syscall"
	"unsafe"
)

var (
	procRegisterClipboardFormatImage = modUser32Clipboard.NewProc("RegisterClipboardFormatW")
	procGlobalSizeClipboard          = modKernel32Clipboard.NewProc("GlobalSize")
)

const cfDIBV5 = uintptr(17)

// pngClipboardFormat is the registered "PNG" format arboard reads first and
// writes first (programs tend to take the first format they understand).
func pngClipboardFormat() (uintptr, error) {
	name, err := syscall.UTF16PtrFromString("PNG")
	if err != nil {
		return 0, err
	}
	id, _, callErr := procRegisterClipboardFormatImage.Call(uintptr(unsafe.Pointer(name)))
	if id == 0 {
		return 0, callErr
	}
	return id, nil
}

// ReadImage reads the clipboard image like arboard: the "PNG" format when
// present, else CF_DIBV5 (which Windows also synthesizes from CF_DIB and
// CF_BITMAP).
func (b *windowsClipboardBackend) ReadImage(_ context.Context) (*Image, error) {
	pngFmt, err := pngClipboardFormat()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "Cannot register PNG clipboard format: %v", err)
	}
	if err := openWinClipboardWithRetry(); err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()

	if avl, _, _ := procIsClipboardFormatAvl.Call(pngFmt); avl != 0 {
		data, err := winClipboardBytes(pngFmt)
		if err != nil {
			return nil, codedErrf(ErrCodeInternal, "failed to read clipboard PNG data: %v", err)
		}
		img, err := DecodeImage(data)
		if err != nil {
			return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
		}
		return img, nil
	}
	if avl, _, _ := procIsClipboardFormatAvl.Call(cfDIBV5); avl == 0 {
		return nil, errClipboardContentNotAvailable()
	}
	data, err := winClipboardBytes(cfDIBV5)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "failed to read clipboard image data: %v", err)
	}
	img, err := decodeDIB(data)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	return img, nil
}

// WriteImage empties the clipboard and puts img on it as "PNG" and then as a
// bottom-up CF_DIBV5 with alpha, in arboard's order.
func (b *windowsClipboardBackend) WriteImage(_ context.Context, img *Image) error {
	png, err := encodeImagePNG(img)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "clipboard image: %v", err)
	}
	dib := encodeDIBV5(img)
	pngFmt, err := pngClipboardFormat()
	if err != nil {
		return codedErrf(ErrCodeInternal, "Cannot register PNG clipboard format: %v", err)
	}
	if err := openWinClipboardWithRetry(); err != nil {
		return codedErrf(ErrCodeInternal, "clipboard OpenClipboard: %v", err)
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	if r1, _, empErr := procEmptyClipboard.Call(); r1 == 0 {
		return codedErrf(ErrCodeInternal, "Failed to empty the clipboard: %v", empErr)
	}
	for _, f := range []struct {
		format uintptr
		data   []byte
	}{{pngFmt, png}, {cfDIBV5, dib}} {
		if err := winSetClipboardBytes(f.format, f.data); err != nil {
			return codedErrf(ErrCodeInternal, "SetClipboardData failed with error: %v", err)
		}
	}
	return nil
}

// winClipboardBytes copies the HGLOBAL data of format. The clipboard must be
// open.
func winClipboardBytes(format uintptr) ([]byte, error) {
	hMem, _, err := procGetClipboardData.Call(format)
	if hMem == 0 {
		return nil, err
	}
	size, _, err := procGlobalSizeClipboard.Call(hMem)
	if size == 0 {
		return nil, err
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return nil, err
	}
	defer func() { _, _, _ = procGlobalUnlock.Call(hMem) }()
	return append([]byte(nil), unsafe.Slice((*byte)(winPtrFromUintptr(ptr)), int(size))...), nil
}

// winSetClipboardBytes hands a moveable HGLOBAL copy of data to the open
// clipboard, which owns it once SetClipboardData succeeds.
func winSetClipboardBytes(format uintptr, data []byte) error {
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return err
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return err
	}
	copy(unsafe.Slice((*byte)(winPtrFromUintptr(ptr)), len(data)), data)
	_, _, _ = procGlobalUnlock.Call(hMem)
	if r1, _, err := procSetClipboardData.Call(format, hMem); r1 == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return err
	}
	return nil
}

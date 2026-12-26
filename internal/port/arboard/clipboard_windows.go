// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/windows.rs, and from what it uses of clipboard-win 5.5.1 (BSL-1.0,
// Copyright Douman), src/raw.rs and src/utils.rs.

package arboard

import (
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procRegisterClipboardFormat    = user32.NewProc("RegisterClipboardFormatW")

	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalSize       = kernel32.NewProc("GlobalSize")
	procGetCurrentThread = kernel32.NewProc("GetCurrentThread")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")

	procImpersonateAnonymousToken = advapi32.NewProc("ImpersonateAnonymousToken")
	procRevertToSelf              = advapi32.NewProc("RevertToSelf")
)

const (
	cfUnicodeText = 13
	cfDIBV5       = 17
)

// Clipboard is not open itself: only one thread of the whole system can have the clipboard open. Each function opens it
// for as long as it needs it.
type Clipboard struct{}

// New always succeeds.
func New() (*Clipboard, error) { return &Clipboard{}, nil }

// Close does nothing: Windows keeps the content.
func (*Clipboard) Close() {}

// with opens the clipboard for f, and tries again for a moment if another program has it open, as Firefox and Chromium do.
func with(f func() error) error {
	runtime.LockOSThread() // The clipboard belongs to the thread that has opened it.
	defer runtime.UnlockOSThread()
	for attempt := 0; ; attempt++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			break
		}
		if attempt == 5 {
			return ErrClipboardOccupied
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer func() {
		// As in https://crbug.com/441834, the clipboard does not get the access token of the process.
		thread, _, _ := procGetCurrentThread.Call()
		if r, _, _ := procImpersonateAnonymousToken.Call(thread); r != 0 {
			defer procRevertToSelf.Call()
		}
		_, _, _ = procCloseClipboard.Call()
	}()
	return f()
}

func available(format uintptr) bool {
	r, _, _ := procIsClipboardFormatAvailable.Call(format)
	return r != 0
}

func register(name string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	id, _, err := procRegisterClipboardFormat.Call(uintptr(unsafe.Pointer(p)))
	if id == 0 {
		return 0, err
	}
	return id, nil
}

// data copies what the open clipboard has in a format.
func data(format uintptr) ([]byte, error) {
	h, _, err := procGetClipboardData.Call(format)
	if h == 0 {
		return nil, err
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		return nil, err
	}
	defer procGlobalUnlock.Call(h)
	size, _, _ := procGlobalSize.Call(h)
	b := make([]byte, size)
	if size > 0 {
		_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&b[0])), p, size)
	}
	return b, nil
}

// put gives b to the open clipboard.
func put(format uintptr, b []byte) error {
	const movable, zero = 0x2, 0x40
	h, _, err := procGlobalAlloc.Call(movable|zero, uintptr(max(len(b), 1)))
	if h == 0 {
		return err
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return err
	}
	if len(b) > 0 {
		_, _, _ = procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	}
	_, _, _ = procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboardData.Call(format, h); r == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return err
	}
	return nil // The clipboard owns the memory now.
}

func empty() error {
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return err
	}
	return nil
}

// putText is set_string: it empties the clipboard first.
func putText(text string) error {
	b := make([]byte, 0, 2*len(text)+2)
	for _, u := range utf16.Encode([]rune(text + "\x00")) {
		b = le.AppendUint16(b, u)
	}
	_ = empty()
	if put(cfUnicodeText, b) != nil {
		return unknown("Could not place the specified text to the clipboard")
	}
	return nil
}

// Clear empties the clipboard.
func (*Clipboard) Clear() error {
	return with(func() error {
		if empty() != nil {
			return unknown("failed to clear clipboard")
		}
		return nil
	})
}

// Text returns the text on the clipboard.
func (*Clipboard) Text() (text string, err error) {
	err = with(func() error {
		if !available(cfUnicodeText) {
			return ErrContentNotAvailable
		}
		b, err := data(cfUnicodeText)
		if err != nil || len(b) < 2 {
			return ErrContentNotAvailable
		}
		u := make([]uint16, 0, len(b)/2)
		for ; len(b) >= 2 && le.Uint16(b) != 0; b = b[2:] {
			u = append(u, le.Uint16(b))
		}
		text = string(utf16.Decode(u))
		return nil
	})
	return text, err
}

// SetText puts text on the clipboard.
func (*Clipboard) SetText(text string) error {
	return with(func() error { return putText(text) })
}

// SetSecret is SetText with exclude_from_monitoring: neither the history of Windows nor the clipboard in the cloud gets
// the text.
func (*Clipboard) SetSecret(text string) error {
	return with(func() error {
		if err := putText(text); err != nil {
			return err
		}
		format, err := register("ExcludeClipboardContentFromMonitorProcessing")
		if err != nil {
			return nil
		}
		if put(format, make([]byte, 4)) != nil { // Any data does.
			return unknown("Failed to exclude data from clipboard monitoring")
		}
		return nil
	})
}

// SetHTML puts a piece of a page on the clipboard, and alt for the programs that want only text.
func (*Clipboard) SetHTML(html string, alt *string) error {
	return with(func() error {
		text := ""
		if alt != nil {
			text = *alt
		}
		if err := putText(text); err != nil {
			return err
		}
		format, err := register("HTML Format")
		if err != nil {
			return nil
		}
		if err := put(format, []byte(wrapHTML(html))); err != nil {
			return unknown(err.Error())
		}
		return nil
	})
}

// Image returns the image on the clipboard.
func (*Clipboard) Image() (img ImageData, err error) {
	var b []byte
	png := false
	err = with(func() (err error) {
		if format, err := register("PNG"); err == nil && available(format) {
			png = true
			if b, err = data(format); err != nil {
				return unknown("failed to read clipboard PNG data")
			}
			return nil
		}
		// Windows makes it of the other kinds of bitmaps too.
		if !available(cfDIBV5) {
			return ErrContentNotAvailable
		}
		if b, err = data(cfDIBV5); err != nil {
			return unknown("failed to read clipboard image data")
		}
		return nil
	})
	switch {
	case err != nil:
		return ImageData{}, err
	case png:
		return decodePNG(b)
	}
	return decodeDIBV5(b)
}

// SetImage puts an image on the clipboard.
func (*Clipboard) SetImage(img ImageData) error {
	png, err := encodePNG(img)
	if err != nil {
		return err
	}
	dib := encodeDIBV5(img)
	return with(func() error {
		if err := empty(); err != nil {
			return unknown("Failed to empty the clipboard. Got error code: " + err.Error())
		}
		// Some programs take the first format. A PNG works better in most of them, so it comes first.
		format, err := register("PNG")
		if err != nil {
			return unknown("Cannot register PNG clipboard format.: " + err.Error())
		}
		for _, f := range []struct {
			format uintptr
			b      []byte
		}{{format, png}, {cfDIBV5, dib}} {
			if err := put(f.format, f.b); err != nil {
				return unknown("SetClipboardData failed with error: " + err.Error())
			}
		}
		return nil
	})
}

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/windows/util.rs.
//
// Left out: the Free trait, as HBITMAP is the only type that has it; get_function! and the statics it
// fills, which are the second results of Sys.GetDpiForWindow and HasGetDpiForMonitor; and cast_mut, whose
// place takes subclassTarget.

package windows

import (
	"slices"
	"unicode/utf16"
)

// ownedBitmap is Owned<HBITMAP>: a bitmap that is deleted once, by its only owner.
type ownedBitmap struct {
	sys    Sys
	handle HBITMAP
	// more counts the owners besides the first: menus with a row that shows it, but that could not be
	// removed.
	more int
}

// newOwnedBitmap takes over a bitmap. No bitmap is nil.
func newOwnedBitmap(sys Sys, handle HBITMAP) *ownedBitmap {
	if handle == 0 {
		return nil
	}
	return &ownedBitmap{sys: sys, handle: handle}
}

// retain returns b with one more owner.
func (b *ownedBitmap) retain() *ownedBitmap {
	if b != nil {
		b.more++
	}
	return b
}

// close is Drop, for one owner.
func (b *ownedBitmap) close() {
	if b == nil || b.handle == 0 {
		return
	}
	if b.more > 0 {
		b.more--
		return
	}
	handle := b.handle
	b.handle = 0
	b.sys.DeleteObject(handle)
}

// get returns the bitmap, or 0 if there is none.
func (b *ownedBitmap) get() HBITMAP {
	if b == nil {
		return 0
	}
	return b.handle
}

func encodeWide(s string) []uint16 { return append(utf16.Encode([]rune(s)), 0) }

func loword(dword uint32) uint16 { return uint16(dword) }

// decodeWide reads up to the first zero, as lstrlenW does.
func decodeWide(text []uint16) string {
	if i := slices.Index(text, 0); i >= 0 {
		text = text[:i]
	}
	return string(utf16.Decode(text))
}

const baseDPI = 96

func dpiToScaleFactor(dpi uint32) float64 { return float64(dpi) / baseDPI }

func hwndDPI(sys Sys, hwnd HWND) uint32 {
	// Windows 10 1607 or later.
	if dpi, ok := sys.GetDpiForWindow(hwnd); ok {
		if dpi == 0 { // hwnd is invalid
			return baseDPI
		}
		return dpi
	}
	// Windows 8.1 or later.
	if sys.HasGetDpiForMonitor() {
		monitor := sys.MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST)
		if monitor == 0 {
			return baseDPI
		}
		if dpiX, hr := sys.GetDpiForMonitor(monitor, MDT_EFFECTIVE_DPI); hr == S_OK {
			return dpiX
		}
		return baseDPI
	}
	// Upstream never releases this one.
	hdc := sys.GetDC(hwnd)
	if hdc == 0 {
		return baseDPI
	}
	if sys.IsProcessDPIAware() {
		return uint32(sys.GetDeviceCaps(hdc, LOGPIXELSX))
	}
	return baseDPI
}

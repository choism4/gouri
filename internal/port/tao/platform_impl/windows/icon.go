// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// From tao 0.37.3 src/platform_impl/windows/icon.rs.

package windows

import (
	"fmt"
	"sync/atomic"
	"syscall"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type iconAPI struct {
	create  func(uint32, uint32, []byte, []byte) (HICON, error)
	load    func(*string, uint16, int32, int32) (HICON, error)
	destroy func(HICON)
}

// IconBackend can be used on any goroutine. The window class keeps both
// HICON fields null. Each HWND owns the small and big icon slots separately.
type IconBackend struct{ api iconAPI }

func iconPixels(r tao.RgbaIcon) (mask, bgra []byte) {
	// CreateIcon reads WORD-aligned 1bpp rows. Pad tiny icons to prevent
	// reading past tao's one-byte-per-pixel mask, preserving every input byte.
	n := len(r.RGBA) / 4
	mask = make([]byte, max(n, int((uint64(r.Width)+15)/16*2*uint64(r.Height))))
	for i := 0; i < n; i++ {
		p := r.RGBA[i*4:]
		mask[i] = p[3] - 255 // wrapping_sub, deliberately not a bitwise complement
		p[0], p[2] = p[2], p[0]
	}
	return mask, r.RGBA
}

// WinIcon owns one non-shared HICON. tao.Icon supplies Arc-like references.
// Copies share the release flag. A raw handle is borrowed until the last Close.
type WinIcon struct {
	owner   *atomic.Uintptr
	destroy func(HICON)
}

func (i WinIcon) AsRawHandle() HICON {
	if i.owner == nil {
		return 0
	}
	return i.owner.Load()
}
func (b IconBackend) IconFromPath(path string, size *dpi.PhysicalSize) (tao.Icon, tao.BadIcon) {
	return b.load(&path, 0, size)
}
func (b IconBackend) IconFromResource(id uint16, size *dpi.PhysicalSize) (tao.Icon, tao.BadIcon) {
	return b.load(nil, id, size)
}
func (b IconBackend) load(path *string, id uint16, size *dpi.PhysicalSize) (tao.Icon, tao.BadIcon) {
	var w, h int32
	if size != nil {
		w, h = int32(size.Width), int32(size.Height)
	}
	icon, err := b.fromHandle(b.api.load(path, id, w, h))
	if err != nil {
		return tao.Icon{}, err
	}
	return tao.NewIcon(icon), nil
}
func (b IconBackend) IconFromRGBA(data []byte, w, h uint32) (tao.PlatformIcon, tao.BadIcon) {
	r, err := tao.NewRgbaIconFromRGBA(data, w, h)
	if err != nil {
		return nil, err
	}
	mask, bgra := iconPixels(r)
	return b.fromHandle(b.api.create(w, h, mask, bgra))
}

// Window.install implements set_for_window and unset_for_window. It pins old
// and new owners until the outermost synchronous WM_SETICON has returned.
func (b IconBackend) fromHandle(h HICON, err error) (tao.PlatformIcon, tao.BadIcon) {
	if h == 0 {
		if err == nil || err == syscall.Errno(0) {
			err = ErrInvalidIcon
		}
		return nil, tao.BadIconOsError{Err: err}
	}
	owner := new(atomic.Uintptr)
	owner.Store(h)
	return WinIcon{owner, b.api.destroy}, nil
}
func (i WinIcon) Close() {
	if i.owner != nil {
		if h := i.owner.Swap(0); h != 0 {
			i.destroy(h)
		}
	}
}
func (i WinIcon) String() string { return fmt.Sprintf("HICON(%#x)", i.AsRawHandle()) }

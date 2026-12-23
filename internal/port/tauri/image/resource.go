// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/mod.rs (IconResource,
// default_window_icon_from_app_icon_resource, read_bgra, resource_error,
// last_error_or, Image::from_app_icon_resource, Image::from_icon_resource).
//
// Every Win32 call goes through winIconSys so handle release (HICON, hbmMask,
// hbmColor, HDC) is tested on every path and on every OS.

package image

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"syscall"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tauri/taurierr"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

const (
	bytesPerPixel = 4

	winSMCXIcon = 11
	winSMCYIcon = 12

	winErrInvalidParameter uint32 = 87
	winErrNotSupported     uint32 = 50
	winEFail               uint32 = 0x80004005

	winImageIcon      uint32 = 1
	winLRDefaultColor uint32 = 0
	winDIBRGBColors   uint32 = 0
	winBIRGB          uint32 = 0
)

// IconResource mirrors tauri::image::IconResource<'a> (src/image/mod.rs:34).
type IconResource struct {
	isName bool
	id     uint16
	name   string
}

// IconResourceFromID mirrors <IconResource as From<u16>>::from (src/image/mod.rs:44).
func IconResourceFromID(id uint16) IconResource {
	return IconResource{id: id}
}

// IconResourceFromName mirrors <IconResource as From<&str>>::from (src/image/mod.rs:51).
func IconResourceFromName(name string) IconResource {
	return IconResource{isName: true, name: name}
}

type winIconInfo struct {
	hbmMask  uintptr
	hbmColor uintptr
}

// winIconSys isolates every Windows API call used by FromIconResource and
// DefaultWindowIconFromAppIconResource.
//
// GetDIBits returns the error from the third result of its own syscall.Call
// because Go resets GetLastError before every system call.
type winIconSys interface {
	GetSystemMetrics(index int32) int32
	GetModuleHandle() (uintptr, error)
	LoadImageIcon(module uintptr, resource IconResource, width, height int32, flags uint32) (uintptr, error)
	DestroyIcon(hicon uintptr)
	GetIconInfo(hicon uintptr) (winIconInfo, error)
	CreateCompatibleDC() uintptr
	GetDIBits(hdc, hbm uintptr, lines uint32, dst []byte, width, height int32) (uint32, error)
	DeleteDC(hdc uintptr)
	DeleteObject(obj uintptr)
}

// iconSys is installed by resource_windows.go on Windows and by fakes in tests.
var iconSys winIconSys

// ResourceError mirrors windows::core::Error as the cause inside
// taurierr.Error{Kind: taurierr.ErrKindImageFromResource}.
type ResourceError struct {
	Code    uint32
	Message string
	Err     error
}

func (e *ResourceError) Error() string {
	return fmt.Sprintf("%s (0x%08X)", e.Message, e.Code)
}

func (e *ResourceError) Unwrap() error { return e.Err }

func hresultFromWin32(code uint32) uint32 {
	if code == 0 {
		return 0
	}
	return (code & 0x0000FFFF) | (7 << 16) | 0x80000000
}

func wrapImageResourceCause(err error) error {
	var re *ResourceError
	if errors.As(err, &re) {
		return &taurierr.Error{Kind: taurierr.ErrKindImageFromResource, Cause: re}
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno != 0 {
		return &taurierr.Error{
			Kind: taurierr.ErrKindImageFromResource,
			Cause: &ResourceError{
				Code:    hresultFromWin32(uint32(errno)),
				Message: err.Error(),
				Err:     err,
			},
		}
	}
	return &taurierr.Error{
		Kind: taurierr.ErrKindImageFromResource,
		Cause: &ResourceError{
			Code:    winEFail,
			Message: err.Error(),
			Err:     err,
		},
	}
}

// resourceError mirrors resource_error (src/image/mod.rs:139).
func resourceError(code uint32, message string) error {
	return &taurierr.Error{
		Kind:  taurierr.ErrKindImageFromResource,
		Cause: &ResourceError{Code: hresultFromWin32(code), Message: message},
	}
}

// lastErrorOr mirrors last_error_or (src/image/mod.rs:146), using the error
// captured directly from the failing GDI Call rather than a separate GetLastError.
func lastErrorOr(lastErr error, message string) error {
	if lastErr != nil {
		if errno, ok := lastErr.(syscall.Errno); ok && errno == 0 {
			return &taurierr.Error{
				Kind:  taurierr.ErrKindImageFromResource,
				Cause: &ResourceError{Code: winEFail, Message: message},
			}
		}
		return wrapImageResourceCause(lastErr)
	}
	return &taurierr.Error{
		Kind:  taurierr.ErrKindImageFromResource,
		Cause: &ResourceError{Code: winEFail, Message: message},
	}
}

// encodeResourceName encodes a UTF-16 NUL-terminated resource name for LoadImageW.
func encodeResourceName(name string) []uint16 {
	return utf16.Encode([]rune(name + "\x00"))
}

// readBGRA mirrors read_bgra (src/image/mod.rs:96). It always releases hdc
// via DeleteDC and uses the error returned by GetDIBits itself.
func readBGRA(sys winIconSys, hbm uintptr, width, height int32) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, resourceError(winErrInvalidParameter, "image size overflows usize")
	}
	w, h := uint64(width), uint64(height)
	pixels := w * h
	if w != 0 && pixels/w != h || pixels > math.MaxUint64/bytesPerPixel {
		return nil, resourceError(winErrInvalidParameter, "image size overflows usize")
	}
	imageBytes := pixels * bytesPerPixel
	if imageBytes > uint64(math.MaxInt) {
		return nil, resourceError(winErrInvalidParameter, "image size overflows usize")
	}
	bgra := make([]byte, int(imageBytes))

	hdc := sys.CreateCompatibleDC()
	scanLines, lastErr := sys.GetDIBits(hdc, hbm, uint32(height), bgra, width, -height)
	sys.DeleteDC(hdc)
	if scanLines != uint32(height) {
		return nil, lastErrorOr(lastErr, fmt.Sprintf("GetDIBits copied %d of %d scan lines", scanLines, height))
	}
	return bgra, nil
}

// DefaultWindowIconFromAppIconResource mirrors
// default_window_icon_from_app_icon_resource (src/image/mod.rs:61).
func DefaultWindowIconFromAppIconResource() (Image, bool) {
	if iconSys == nil {
		return Image{}, false
	}
	metric := func(index int32) uint32 {
		if n := iconSys.GetSystemMetrics(index); n > 0 {
			return uint32(n)
		}
		return 32
	}
	width, height := metric(winSMCXIcon), metric(winSMCYIcon)
	icon, err := FromIconResource(IconResourceFromID(tauriutils.WindowsAppIconResourceID), width, height)
	if err != nil {
		slog.Warn("failed to load the default window icon from the application icon resource", "err", err)
		return Image{}, false
	}
	return icon, true
}

// FromAppIconResource mirrors Image::from_app_icon_resource (src/image/mod.rs:244).
func FromAppIconResource(size uint32) (Image, error) {
	return FromIconResource(IconResourceFromID(tauriutils.WindowsAppIconResourceID), size, size)
}

// FromIconResource mirrors Image::from_icon_resource (src/image/mod.rs:273).
// Every acquired HICON, hbmMask, hbmColor, and HDC is released on every path.
func FromIconResource(resource IconResource, width, height uint32) (Image, error) {
	if width == 0 || height == 0 || width > math.MaxInt32 || height > math.MaxInt32 {
		return Image{}, resourceError(winErrInvalidParameter, "width and height must be between 1 and i32::MAX")
	}
	if iconSys == nil {
		return Image{}, resourceError(winErrNotSupported, "Windows icon resources are not available on this platform")
	}
	return fromIconResourceWithSys(iconSys, resource, width, height)
}

func fromIconResourceWithSys(sys winIconSys, resource IconResource, width, height uint32) (Image, error) {
	widthI32, heightI32 := int32(width), int32(height)

	module, err := sys.GetModuleHandle()
	if err != nil {
		return Image{}, wrapImageResourceCause(err)
	}
	hicon, err := sys.LoadImageIcon(module, resource, widthI32, heightI32, winLRDefaultColor)
	if err != nil {
		return Image{}, wrapImageResourceCause(err)
	}
	defer sys.DestroyIcon(hicon)

	info, err := sys.GetIconInfo(hicon)
	if err != nil {
		return Image{}, wrapImageResourceCause(err)
	}
	if info.hbmMask != 0 {
		defer sys.DeleteObject(info.hbmMask)
	}
	if info.hbmColor != 0 {
		defer sys.DeleteObject(info.hbmColor)
	}

	// Monochrome icons only have a mask bitmap.
	if info.hbmColor == 0 {
		return Image{}, resourceError(winErrNotSupported, "monochrome icons are not supported")
	}

	bgra, err := readBGRA(sys, info.hbmColor, widthI32, heightI32)
	if err != nil {
		return Image{}, err
	}

	// Recover alpha from the AND mask when the color bitmap has alpha = 0 on every pixel.
	allZeroAlpha := true
	for i := 3; i < len(bgra); i += bytesPerPixel {
		if bgra[i] != 0 {
			allZeroAlpha = false
			break
		}
	}
	if allZeroAlpha {
		mask, err := readBGRA(sys, info.hbmMask, widthI32, heightI32)
		if err != nil {
			return Image{}, err
		}
		for i := 0; i < len(bgra); i += bytesPerPixel {
			if mask[i] == 0 {
				bgra[i+3] = 0xFF
			} else {
				bgra[i+3] = 0
			}
		}
	}

	// Swap Blue and Red channels (BGRA -> RGBA).
	for i := 0; i < len(bgra); i += bytesPerPixel {
		bgra[i], bgra[i+2] = bgra[i+2], bgra[i]
	}

	return NewOwned(bgra, width, height), nil
}

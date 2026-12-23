// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/icon.rs.
//
// Upstream took this file from winit
// (https://github.com/rust-windowing/winit/blob/92fdf5ba85f920262a61cee4590f4a11ad5738d1/src/icon.rs).
//
// Left out: Icon::from_path and Icon::from_resource, which only exist on Windows. That backend can
// build them from NewIcon(inner, nil).
//
// Error::source of BadIcon returns the error itself. Unwrap cannot: errors.Is would not end.

package muda

import (
	"fmt"
	"unsafe"
)

// Pixel is the 32bpp RGBA pixel layout used by Icon validation.
type Pixel struct {
	R, G, B, A uint8
}

// PixelSize is mem::size_of::<Pixel>() (4 bytes).
const PixelSize = int(unsafe.Sizeof(Pixel{}))

// BadIcon is an error produced when using IconFromRGBA with invalid arguments.
type BadIcon interface {
	error
	isBadIcon()
}

// BadIconByteCountNotDivisibleBy4 is BadIcon::ByteCountNotDivisibleBy4.
type BadIconByteCountNotDivisibleBy4 struct {
	ByteCount int
}

func (BadIconByteCountNotDivisibleBy4) isBadIcon() {}
func (e BadIconByteCountNotDivisibleBy4) Error() string {
	return fmt.Sprintf(
		"The length of the `rgba` argument (%d) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels.",
		e.ByteCount,
	)
}

// BadIconDimensionsVsPixelCount is BadIcon::DimensionsVsPixelCount.
type BadIconDimensionsVsPixelCount struct {
	Width        uint32
	Height       uint32
	WidthXHeight uint64
	PixelCount   uint64
}

func (BadIconDimensionsVsPixelCount) isBadIcon() {}
func (e BadIconDimensionsVsPixelCount) Error() string {
	return fmt.Sprintf(
		"The specified dimensions (%dx%d) don't match the number of pixels supplied by the `rgba` argument (%d). For those dimensions, the expected pixel count is %d.",
		e.Width, e.Height, e.PixelCount, e.WidthXHeight,
	)
}

// BadIconOsError is BadIcon::OsError.
type BadIconOsError struct {
	Err OsError
}

func (BadIconOsError) isBadIcon() {}
func (e BadIconOsError) Error() string {
	return "OS error when instantiating the icon: " + e.Err.debug()
}

// Unwrap returns the system error.
func (e BadIconOsError) Unwrap() error { return e.Err }

// RgbaIcon holds validated, owned 32bpp RGBA pixel data.
type RgbaIcon struct {
	RGBA   []byte
	Width  uint32
	Height uint32
}

// Clone returns a deep copy of r.
func (r RgbaIcon) Clone() RgbaIcon {
	var cp []byte
	if r.RGBA != nil {
		cp = make([]byte, len(r.RGBA))
		copy(cp, r.RGBA)
	}
	return RgbaIcon{RGBA: cp, Width: r.Width, Height: r.Height}
}

// NoIcon is for platforms which don't have menu icons.
type NoIcon struct{}

// NewRgbaIconFromRGBA validates 32bpp RGBA data matching muda 0.20.0
// RgbaIcon::from_rgba and copies rgba. Upstream multiplies in 32 bits, which panics in a debug build and
// wraps in a release build. Here a size that does not fit is refused, because Windows would read past
// the pixels.
func NewRgbaIconFromRGBA(rgba []byte, width, height uint32) (RgbaIcon, BadIcon) {
	if len(rgba)%PixelSize != 0 {
		return RgbaIcon{}, BadIconByteCountNotDivisibleBy4{ByteCount: len(rgba)}
	}
	pixelCount := uint64(len(rgba)) / uint64(PixelSize)
	expected := uint64(width) * uint64(height)
	if pixelCount != expected {
		return RgbaIcon{}, BadIconDimensionsVsPixelCount{
			Width:        width,
			Height:       height,
			WidthXHeight: expected,
			PixelCount:   pixelCount,
		}
	}
	owned := make([]byte, len(rgba))
	copy(owned, rgba)
	return RgbaIcon{RGBA: owned, Width: width, Height: height}, nil
}

// NewNoIconFromRGBA validates RGBA input without retaining pixel data.
func NewNoIconFromRGBA(rgba []byte, width, height uint32) (NoIcon, BadIcon) {
	if _, err := NewRgbaIconFromRGBA(rgba, width, height); err != nil {
		return NoIcon{}, err
	}
	return NoIcon{}, nil
}

// PlatformIcon is the platform_impl::PlatformIcon interface consumed by Icon.
type PlatformIcon interface {
	fmt.Stringer
	Close()
}

// IconBackend creates a platform icon from RGBA bytes.
type IconBackend interface {
	IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon)
}

// Icon is an owner of a platform icon. A plain Go copy is the same owner; Clone makes another. The
// platform icon is closed when its last owner is. A closed or zero Icon counts as no icon wherever
// one is passed in.
type Icon struct {
	ref *owner[iconValue]
}

type iconValue struct {
	inner PlatformIcon
	rgba  *RgbaIcon
}

// NewIcon takes ownership of a platform icon. rgba, which may be nil, is copied for snapshots.
func NewIcon(inner PlatformIcon, rgba *RgbaIcon) Icon {
	if inner == nil {
		return Icon{}
	}
	value := iconValue{inner: inner}
	if rgba != nil {
		cp := rgba.Clone()
		value.rgba = &cp
	}
	return Icon{ref: newOwner(value, func(v *iconValue) { v.inner.Close() })}
}

// Clone returns another owner, or a zero Icon if this one is closed.
func (i Icon) Clone() Icon { return Icon{ref: i.ref.clone()} }

// Close gives up this owner. Further calls, also on plain copies, do nothing.
func (i Icon) Close() { i.ref.close() }

// Inner returns the platform icon, or nil if this owner is closed. It is valid until then.
func (i Icon) Inner() PlatformIcon {
	var inner PlatformIcon
	i.ref.with(func(v *iconValue) { inner = v.inner })
	return inner
}

// RGBA returns a copy of the pixels the icon was made from, if it was.
func (i Icon) RGBA() (RgbaIcon, bool) {
	var rgba *RgbaIcon
	i.ref.with(func(v *iconValue) { rgba = v.rgba })
	if rgba == nil {
		return RgbaIcon{}, false
	}
	return rgba.Clone(), true
}

// String is fmt::Debug.
func (i Icon) String() string {
	out := "<closed>"
	i.ref.with(func(v *iconValue) { out = v.inner.String() })
	return out
}

// IconFromRGBA validates rgba, passes a fresh copy to backend, and retains a
// separate RGBA copy for snapshot reads.
func IconFromRGBA(backend IconBackend, rgba []byte, width, height uint32) (Icon, BadIcon) {
	validated, err := NewRgbaIconFromRGBA(rgba, width, height)
	if err != nil {
		return Icon{}, err
	}
	backendCopy := validated.Clone()
	inner, err := backend.IconFromRGBA(backendCopy.RGBA, width, height)
	if err != nil {
		return Icon{}, err
	}
	return NewIcon(inner, &validated), nil
}

// NativeIcon identifies a platform-native menu icon.
type NativeIcon int

// NativeIcon variants in exact upstream order (src/icon.rs:206).
const (
	NativeIconAdd NativeIcon = iota
	NativeIconAdvanced
	NativeIconBluetooth
	NativeIconBookmarks
	NativeIconCaution
	NativeIconColorPanel
	NativeIconColumnView
	NativeIconComputer
	NativeIconEnterFullScreen
	NativeIconEveryone
	NativeIconExitFullScreen
	NativeIconFlowView
	NativeIconFolder
	NativeIconFolderBurnable
	NativeIconFolderSmart
	NativeIconFollowLinkFreestanding
	NativeIconFontPanel
	NativeIconGoLeft
	NativeIconGoRight
	NativeIconHome
	NativeIconIChatTheater
	NativeIconIconView
	NativeIconInfo
	NativeIconInvalidDataFreestanding
	NativeIconLeftFacingTriangle
	NativeIconListView
	NativeIconLockLocked
	NativeIconLockUnlocked
	NativeIconMenuMixedState
	NativeIconMenuOnState
	NativeIconMobileMe
	NativeIconMultipleDocuments
	NativeIconNetwork
	NativeIconPath
	NativeIconPreferencesGeneral
	NativeIconQuickLook
	NativeIconRefreshFreestanding
	NativeIconRefresh
	NativeIconRemove
	NativeIconRevealFreestanding
	NativeIconRightFacingTriangle
	NativeIconShare
	NativeIconSlideshow
	NativeIconSmartBadge
	NativeIconStatusAvailable
	NativeIconStatusNone
	NativeIconStatusPartiallyAvailable
	NativeIconStatusUnavailable
	NativeIconStopProgressFreestanding
	NativeIconStopProgress
	NativeIconTrashEmpty
	NativeIconTrashFull
	NativeIconUser
	NativeIconUserAccounts
	NativeIconUserGroup
	NativeIconUserGuest
	NativeIconRaw
)

// NativeIconValue represents either a known NativeIcon variant or a raw
// platform-specific value (SHSTOCKICONID on Windows, icon name string on
// macOS/GTK).
type NativeIconValue struct {
	Kind  NativeIcon
	RawID int32
	Raw   string
}

// NativeIconFromKind wraps a known NativeIcon variant.
func NativeIconFromKind(kind NativeIcon) NativeIconValue {
	return NativeIconValue{Kind: kind}
}

// NativeIconFromID creates NativeIcon::Raw(id) for Windows SHSTOCKICONID.
func NativeIconFromID(id int32) NativeIconValue {
	return NativeIconValue{Kind: NativeIconRaw, RawID: id}
}

// NativeIconFromName creates NativeIcon::Raw(name) for macOS/GTK.
func NativeIconFromName(name string) NativeIconValue {
	return NativeIconValue{Kind: NativeIconRaw, Raw: name}
}

// FreedesktopName returns the freedesktop icon name matching
// NativeIcon::freedesktop_name (src/icon.rs:365). On Windows, Raw returns
// "unknown"; pass osIsWindows=true to match that branch.
func (n NativeIconValue) FreedesktopName(osIsWindows bool) string {
	switch n.Kind {
	case NativeIconAdd:
		return "list-add-symbolic"
	case NativeIconAdvanced:
		return "preferences-system-symbolic"
	case NativeIconBluetooth:
		return "bluetooth-symbolic"
	case NativeIconBookmarks:
		return "user-bookmarks-symbolic"
	case NativeIconCaution:
		return "dialog-warning-symbolic"
	case NativeIconColorPanel:
		return "applications-graphics-symbolic"
	case NativeIconColumnView:
		return "view-list-symbolic"
	case NativeIconComputer:
		return "computer-symbolic"
	case NativeIconEnterFullScreen:
		return "view-fullscreen-symbolic"
	case NativeIconEveryone:
		return "system-users-symbolic"
	case NativeIconExitFullScreen:
		return "view-restore-symbolic"
	case NativeIconFlowView:
		return "view-grid-symbolic"
	case NativeIconFolder:
		return "folder-symbolic"
	case NativeIconFolderBurnable:
		return "media-optical-symbolic"
	case NativeIconFolderSmart:
		return "folder-saved-search-symbolic"
	case NativeIconFollowLinkFreestanding:
		return "insert-link-symbolic"
	case NativeIconFontPanel:
		return "preferences-desktop-font-symbolic"
	case NativeIconGoLeft:
		return "go-previous-symbolic"
	case NativeIconGoRight:
		return "go-next-symbolic"
	case NativeIconHome:
		return "user-home-symbolic"
	case NativeIconIChatTheater:
		return "camera-video-symbolic"
	case NativeIconIconView:
		return "view-grid-symbolic"
	case NativeIconInfo:
		return "dialog-information-symbolic"
	case NativeIconInvalidDataFreestanding:
		return "dialog-error-symbolic"
	case NativeIconLeftFacingTriangle:
		return "pan-start-symbolic"
	case NativeIconListView:
		return "view-list-symbolic"
	case NativeIconLockLocked:
		return "changes-prevent-symbolic"
	case NativeIconLockUnlocked:
		return "changes-allow-symbolic"
	case NativeIconMenuMixedState:
		return "list-remove-symbolic"
	case NativeIconMenuOnState:
		return "object-select-symbolic"
	case NativeIconMobileMe:
		return "network-server-symbolic"
	case NativeIconMultipleDocuments:
		return "edit-copy-symbolic"
	case NativeIconNetwork:
		return "network-workgroup-symbolic"
	case NativeIconPath:
		return "document-open-recent-symbolic"
	case NativeIconPreferencesGeneral:
		return "preferences-system-symbolic"
	case NativeIconQuickLook:
		return "document-preview-symbolic"
	case NativeIconRefreshFreestanding, NativeIconRefresh:
		return "view-refresh-symbolic"
	case NativeIconRemove:
		return "list-remove-symbolic"
	case NativeIconRevealFreestanding:
		return "folder-open-symbolic"
	case NativeIconRightFacingTriangle:
		return "pan-end-symbolic"
	case NativeIconShare:
		return "emblem-shared-symbolic"
	case NativeIconSlideshow:
		return "view-presentation-symbolic"
	case NativeIconSmartBadge:
		return "emblem-favorite-symbolic"
	case NativeIconStatusAvailable:
		return "user-available-symbolic"
	case NativeIconStatusNone:
		return "user-offline-symbolic"
	case NativeIconStatusPartiallyAvailable:
		return "user-idle-symbolic"
	case NativeIconStatusUnavailable:
		return "user-busy-symbolic"
	case NativeIconStopProgressFreestanding, NativeIconStopProgress:
		return "process-stop-symbolic"
	case NativeIconTrashEmpty:
		return "user-trash-symbolic"
	case NativeIconTrashFull:
		return "user-trash-full-symbolic"
	case NativeIconUser:
		return "avatar-default-symbolic"
	case NativeIconUserAccounts, NativeIconUserGroup:
		return "system-users-symbolic"
	case NativeIconUserGuest:
		return "avatar-default-symbolic"
	case NativeIconRaw:
		if osIsWindows {
			return "unknown"
		}
		return n.Raw
	default:
		return "unknown"
	}
}

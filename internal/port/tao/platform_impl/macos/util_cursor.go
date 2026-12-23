// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/util/cursor.rs.

package macos

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/tao"
)

type cursorKind int

const (
	cursorDefault      cursorKind = iota
	cursorNative                  // a class method of NSCursor
	cursorUndocumented            // the same, but it may be missing
	cursorWebKit                  // a folder with an image
)

// Cursor is util::Cursor. The zero value is the default cursor.
type Cursor struct {
	kind cursorKind
	name string
}

// cursorFrom is From<CursorIcon>.
// See native cursors at https://developer.apple.com/documentation/appkit/nscursor?language=objc.
func cursorFrom(icon tao.CursorIcon) Cursor {
	switch icon {
	case tao.CursorIconDefault:
		return Cursor{}
	case tao.CursorIconArrow:
		return Cursor{cursorNative, "arrowCursor"}
	case tao.CursorIconHand:
		return Cursor{cursorNative, "pointingHandCursor"}
	case tao.CursorIconGrab:
		return Cursor{cursorNative, "openHandCursor"}
	case tao.CursorIconGrabbing:
		return Cursor{cursorNative, "closedHandCursor"}
	case tao.CursorIconText:
		return Cursor{cursorNative, "IBeamCursor"}
	case tao.CursorIconVerticalText:
		return Cursor{cursorNative, "IBeamCursorForVerticalLayout"}
	case tao.CursorIconCopy:
		return Cursor{cursorNative, "dragCopyCursor"}
	case tao.CursorIconAlias:
		return Cursor{cursorNative, "dragLinkCursor"}
	case tao.CursorIconNotAllowed, tao.CursorIconNoDrop:
		return Cursor{cursorNative, "operationNotAllowedCursor"}
	case tao.CursorIconContextMenu:
		return Cursor{cursorNative, "contextualMenuCursor"}
	case tao.CursorIconCrosshair:
		return Cursor{cursorNative, "crosshairCursor"}
	case tao.CursorIconEResize:
		return Cursor{cursorNative, "resizeRightCursor"}
	case tao.CursorIconNResize:
		return Cursor{cursorNative, "resizeUpCursor"}
	case tao.CursorIconWResize:
		return Cursor{cursorNative, "resizeLeftCursor"}
	case tao.CursorIconSResize:
		return Cursor{cursorNative, "resizeDownCursor"}
	case tao.CursorIconEwResize, tao.CursorIconColResize:
		return Cursor{cursorNative, "resizeLeftRightCursor"}
	case tao.CursorIconNsResize, tao.CursorIconRowResize:
		return Cursor{cursorNative, "resizeUpDownCursor"}

	// Undocumented cursors: https://stackoverflow.com/a/46635398/5435443
	case tao.CursorIconHelp:
		return Cursor{cursorUndocumented, "_helpCursor"}
	case tao.CursorIconZoomIn:
		return Cursor{cursorUndocumented, "_zoomInCursor"}
	case tao.CursorIconZoomOut:
		return Cursor{cursorUndocumented, "_zoomOutCursor"}
	case tao.CursorIconNeResize:
		return Cursor{cursorUndocumented, "_windowResizeNorthEastCursor"}
	case tao.CursorIconNwResize:
		return Cursor{cursorUndocumented, "_windowResizeNorthWestCursor"}
	case tao.CursorIconSeResize:
		return Cursor{cursorUndocumented, "_windowResizeSouthEastCursor"}
	case tao.CursorIconSwResize:
		return Cursor{cursorUndocumented, "_windowResizeSouthWestCursor"}
	case tao.CursorIconNeswResize:
		return Cursor{cursorUndocumented, "_windowResizeNorthEastSouthWestCursor"}
	case tao.CursorIconNwseResize:
		return Cursor{cursorUndocumented, "_windowResizeNorthWestSouthEastCursor"}

	// An even more undocumented cursor...
	// https://bugs.eclipse.org/bugs/show_bug.cgi?id=522349
	// This is the wrong semantics for `Wait`, but it's the same as
	// what's used in Safari and Chrome.
	case tao.CursorIconWait, tao.CursorIconProgress:
		return Cursor{cursorUndocumented, "busyButClickableCursor"}

	// For the rest, we can just snatch the cursors from WebKit...
	// They fit the style of the native cursors, and will seem
	// completely standard to macOS users.
	// https://stackoverflow.com/a/21786835/5435443
	case tao.CursorIconMove, tao.CursorIconAllScroll:
		return Cursor{cursorWebKit, "move"}
	case tao.CursorIconCell:
		return Cursor{cursorWebKit, "cell"}
	default:
		slog.Error("tao: unknown cursor icon", "icon", int(icon))
		return Cursor{}
	}
}

// load returns the native cursor, owned by the caller, or 0 for the default one.
func (c Cursor) load() ID {
	switch c.kind {
	case cursorNative:
		return sys.CursorNamed(c.name)
	case cursorUndocumented:
		if !sys.CursorRespondsTo(c.name) {
			slog.Warn("tao: Cursor appears to be invalid", "cursor", c.name)
			return sys.CursorNamed("arrowCursor")
		}
		return sys.CursorNamed(c.name)
	case cursorWebKit:
		return loadWebKitCursor(c.name)
	default:
		return 0
	}
}

// loadWebKitCursor reads one of WebKit's cursors. Note that loading `busybutclickable` with
// this code won't animate the frames; instead you'll just get them all in a column. Upstream
// panics if the files are missing; here the result is the arrow.
//
// https://stackoverflow.com/a/21786835/5435443
func loadWebKitCursor(name string) ID {
	const root = "/System/Library/Frameworks/ApplicationServices.framework/Versions/A/Frameworks/" +
		"HIServices.framework/Versions/A/Resources/cursors"
	image := sys.ImageByReferencingFile(root + "/" + name + "/cursor.pdf")
	if image == 0 {
		slog.Error("tao: no image for cursor", "cursor", name)
		return sys.CursorNamed("arrowCursor")
	}
	defer sys.Release(image)

	hot, ok := sys.PlistNumbers(root+"/"+name+"/info.plist", "hotx", "hoty")
	if !ok {
		slog.Error("tao: no hot spot for cursor", "cursor", name)
		return sys.CursorNamed("arrowCursor")
	}
	return sys.CursorWithImage(image, NSPoint{X: hot[0], Y: hot[1]})
}

// 16x16 GIF data for invisible cursor
// You can reproduce this via ImageMagick.
// $ convert -size 16x16 xc:none cursor.gif
var invisibleCursorBytes = []byte{
	0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x10, 0x00, 0x10, 0x00, 0xf0, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x21, 0xf9, 0x04, 0x01, 0x00, 0x00, 0x00, 0x00, 0x2c, 0x00, 0x00, 0x00, 0x00,
	0x10, 0x00, 0x10, 0x00, 0x00, 0x02, 0x0e, 0x84, 0x8f, 0xa9, 0xcb, 0xed, 0x0f, 0xa3, 0x9c, 0xb4,
	0xda, 0x8b, 0xb3, 0x3e, 0x05, 0x00, 0x3b,
}

// cachedInvisibleCursor is kept until the end of the process, as upstream's OnceLock. Main
// thread only.
var cachedInvisibleCursor ID

// invisibleCursor returns a cursor without a visible pixel, owned by the caller.
func invisibleCursor() ID {
	if cachedInvisibleCursor == 0 {
		image := sys.ImageWithData(invisibleCursorBytes)
		if image == 0 {
			slog.Error("tao: no image for the invisible cursor")
			return 0
		}
		cachedInvisibleCursor = sys.CursorWithImage(image, NSPoint{})
		sys.Release(image)
	}
	return sys.Retain(cachedInvisibleCursor)
}

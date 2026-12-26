// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/drag_drop.rs. macOS only.

package wkwebview

import (
	"math"

	"github.com/choism4/gouri/internal/port/wry"
)

func collectPaths(dragInfo ID) []string {
	// readObjectsForClasses:options: covers both sources publishing per-item
	// public.file-url types and the legacy NSFilenamesPboardType payload,
	// which propertyListForType: can fail to materialize even when
	// availableTypeFromArray: advertises it.
	if paths := mac.DraggingFileURLPaths(dragInfo); len(paths) != 0 {
		return paths
	}
	return mac.DraggingFilenames(dragInfo)
}

// dragPosition is where the pointer is.
//
// Upstream quirk: the location is that of the window, so it is off by the place of the web view if that
// does not fill the window, and it is cut to whole points.
func dragPosition(this, dragInfo ID) [2]int32 {
	dl := mac.DraggingLocation(dragInfo)
	frame := sys.ViewFrame(this)
	return [2]int32{asI32(dl.X), asI32(frame.Size.Height - dl.Y)}
}

// asI32 is the cast of Rust: it cuts the fraction off and stops at the limits.
func asI32(v float64) int32 {
	switch {
	case v != v:
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return int32(v)
}

func draggingEntered(this ID, ivars *wryWebViewIvars, dragInfo ID) uint {
	paths := collectPaths(dragInfo)
	if ivars.pageDrag = ivars.pageDrags && len(paths) == 0; ivars.pageDrag {
		return mac.WebViewSuperDraggingEntered(this, dragInfo)
	}
	position := dragPosition(this, dragInfo)
	if !ivars.dragDropHandler(wry.DragDropEnter{Paths: paths, Position: position}) {
		// Reject the Wry file drop (invoke the OS default behaviour)
		return mac.WebViewSuperDraggingEntered(this, dragInfo)
	}
	return nsDragOperationCopy
}

func draggingUpdated(this ID, ivars *wryWebViewIvars, dragInfo ID) uint {
	if ivars.pageDrag {
		return mac.WebViewSuperDraggingUpdated(this, dragInfo)
	}
	position := dragPosition(this, dragInfo)
	if !ivars.dragDropHandler(wry.DragDropOver{Position: position}) {
		osOperation := mac.WebViewSuperDraggingUpdated(this, dragInfo)
		if osOperation == nsDragOperationNone {
			// 0 will be returned for a drop on any arbitrary location on the webview.
			// We'll override that with NSDragOperationCopy.
			return nsDragOperationCopy
		}
		// A different NSDragOperation is returned when a file is hovered over something like
		// a <input type="file">, so we'll make sure to preserve that behaviour.
		return osOperation
	}
	return nsDragOperationCopy
}

func performDragOperation(this ID, ivars *wryWebViewIvars, dragInfo ID) bool {
	if ivars.pageDrag {
		return mac.WebViewSuperPerformDragOperation(this, dragInfo)
	}
	paths := collectPaths(dragInfo)
	position := dragPosition(this, dragInfo)
	if !ivars.dragDropHandler(wry.DragDropDrop{Paths: paths, Position: position}) {
		// Reject the Wry drop (invoke the OS default behaviour)
		return mac.WebViewSuperPerformDragOperation(this, dragInfo)
	}
	return true
}

func draggingExited(this ID, ivars *wryWebViewIvars, dragInfo ID) {
	if ivars.pageDrag || !ivars.dragDropHandler(wry.DragDropLeave{}) {
		// Reject the Wry drop (invoke the OS default behaviour)
		mac.WebViewSuperDraggingExited(this, dragInfo)
	}
}

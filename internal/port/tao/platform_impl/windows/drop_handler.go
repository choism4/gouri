// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/drop_handler.rs. The COM object
// around it is in procedure_win32_windows.go.
//
// Ownership: OLE has a reference to the COM object from RegisterDragDrop to
// RevokeDragDrop, windowData has one until it is dropped, and the object has the
// FileDropHandler. All of it belongs to the thread of the window.
//
// Each window with drag and drop calls OleInitialize. EventLoop.Close undoes these calls, which
// upstream never does. If the thread of the loop ends with OLE open, Windows closes it while the
// thread ends, and releases a drop target that OLE still holds. Rust can run there. Go cannot,
// and the process crashes without a message. What web views need when their thread ends is in the
// package comment of wry/webview2.
//
// Departures from upstream:
// - A null data object counts as something that is not a file. Upstream panics in a COM
//   method, which ends the process.
// - The medium with the names is released once with ReleaseStgMedium, after its names were
//   read, by whoever its pUnkForRelease names. Upstream keeps it for ever when files are
//   dragged into the window. After a drop it frees the memory with DragFinish, also when
//   that belongs to the source, and does not release pUnkForRelease.
// - A window that is gone gets no more events, also not for the rest of the files. Upstream
//   sends them with a handle that can belong to another window.

package windows

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/tao"
)

// FileDropHandler is FileDropHandler: the methods of the IDropTarget of a window.
type FileDropHandler struct {
	window       HWND
	open         func() bool // whether the window still exists
	sendEvent    func(tao.Event)
	cursorEffect uint32
	// If the currently hovered item is not valid there must not be any
	// HoveredFileCancelled emitted.
	hoveredIsValid bool

	native uintptr // the COM object while windowData has a reference
}

// NewFileDropHandler is FileDropHandler::new. open reports whether window still is the
// window it was: a source can use the drop target after that.
func NewFileDropHandler(window HWND, open func() bool, sendEvent func(tao.Event)) *FileDropHandler {
	return &FileDropHandler{window: window, open: open, sendEvent: sendEvent, cursorEffect: DROPEFFECT_NONE}
}

// iterateFilenames returns false if dataObj, an IDataObject, has no files.
func (h *FileDropHandler) iterateFilenames(dataObj uintptr, callback func(path string)) (ok bool) {
	if dataObj == 0 {
		return false
	}
	medium, hr := sys.GetHDrop(dataObj)
	if int32(hr) < 0 {
		if hr == DV_E_FORMATETC {
			// If the dropped item is not a file this error will occur.
			// In this case it is OK to return without taking further action.
			slog.Debug("Error occured while processing dropped/hovered item: item is not a file.")
		} else {
			slog.Debug("Unexpected error occured while processing dropped/hovered item.")
		}
		return false
	}
	defer sys.ReleaseStgMedium(&medium)
	hdrop := medium.HGlobal

	// The second parameter (0xFFFFFFFF) instructs the function to return the item count
	itemCount := sys.DragQueryFile(hdrop, 0xFFFFFFFF, nil)
	for i := range itemCount {
		if !h.open() {
			break
		}
		// Get the length of the path string NOT including the terminating null character.
		characterCount := sys.DragQueryFile(hdrop, i, nil)
		// Fill pathBuf with the null-terminated file name
		pathBuf := make([]uint16, characterCount+1)
		sys.DragQueryFile(hdrop, i, pathBuf)
		callback(osStringFromWide(pathBuf[:characterCount]))
	}
	return true
}

func (h *FileDropHandler) send(event tao.WindowEvent) {
	if !h.open() {
		return
	}
	h.sendEvent(tao.EventWindow{WindowId: rootWindowID(h.window), Event: event})
}

// DragEnter is IDropTarget::DragEnter. It returns the effect.
func (h *FileDropHandler) DragEnter(dataObj uintptr) uint32 {
	ok := h.iterateFilenames(dataObj, func(path string) { h.send(tao.WindowEventHoveredFile{Path: path}) })
	h.hoveredIsValid = ok
	h.cursorEffect = DROPEFFECT_NONE
	if ok {
		h.cursorEffect = DROPEFFECT_COPY
	}
	return h.cursorEffect
}

// DragOver is IDropTarget::DragOver. It returns the effect.
func (h *FileDropHandler) DragOver() uint32 { return h.cursorEffect }

// DragLeave is IDropTarget::DragLeave.
func (h *FileDropHandler) DragLeave() {
	if h.hoveredIsValid {
		h.send(tao.WindowEventHoveredFileCancelled{})
	}
}

// Drop is IDropTarget::Drop. As upstream, it leaves the effect alone.
func (h *FileDropHandler) Drop(dataObj uintptr) {
	h.iterateFilenames(dataObj, func(path string) { h.send(tao.WindowEventDroppedFile{Path: path}) })
}

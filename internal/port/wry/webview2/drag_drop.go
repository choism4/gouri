// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/drag_drop.rs.

package webview2

import "github.com/choism4/gouri/internal/port/wry"

// dragDropController is DragDropController.
type dragDropController struct {
	// The webview container window. Its descendants are the windows the drop targets are
	// registered on.
	window *windowLife
	// The windows we registered a drop target on, and their targets.
	targets []registeredTarget
	// The only strong reference to the handler. OLE can keep a target alive forever, so a
	// target goes through this.
	listener *dragDropListener
}

type registeredTarget struct {
	hwnd   HWND
	target Owned[COMObject]
}

// dragDropListener is the Rc with the handler: nil once the controller is dropped.
type dragDropListener struct {
	handler func(wry.DragDropEvent) bool
}

// attachDragDropController is DragDropController::new (56) with the cell it goes into.
//
// Upstream fills the cell afterwards. Here the dispatcher has it before the first target is
// registered, so that a window which ends in between takes its targets back too.
func attachDragDropController(dispatcher *dispatcher, handler func(wry.DragDropEvent) bool) *DragDropCell {
	window := dispatcher.life
	c := &dragDropController{window: window, listener: &dragDropListener{handler}}
	cell := NewDragDropCell(c.drop)
	dispatcher.attach(cell)
	// Enumerate child windows to find the WebView2 "window" and override!
	if !window.gone {
		window.sys.EnumChildWindows(window.hwnd, c.injectInHWND)
	}
	return cell
}

// injectInHWND is inject_in_hwnd (85).
func (c *dragDropController) injectInHWND(hwnd HWND) {
	sys := c.window.sys
	if c.listener.handler == nil { // not upstream: the window ended in one of these calls
		return
	}
	target := Own(sys.NewDropTarget(&dragDropTarget{sys: sys, hwnd: hwnd, listener: c.listener}))
	revoked := sys.RevokeDragDrop(hwnd)
	native, ok := revoked.(WindowsError)
	// The container can end inside either call, and hwnd go on, if somebody has moved it to
	// another window. Then nobody drains the list anymore.
	if ok && native.Code == DRAGDROP_E_INVALIDHWND || c.listener.handler == nil ||
		sys.RegisterDragDrop(hwnd, target.Get()) != nil {
		target.Release()
		return
	}
	registered := registeredTarget{hwnd, target}
	if c.listener.handler == nil {
		c.giveBack(registered)
		return
	}
	c.targets = append(c.targets, registered)
}

// drop is Drop (100). It revokes every drop target registered on a window that is still a
// descendant of the container.
//
// A registered window must be revoked before it is destroyed, otherwise OLE keeps its
// reference to the target forever. So this must run while the descendants of the container
// still exist: at the latest from the WM_DESTROY of the container.
func (c *dragDropController) drop() {
	for _, registered := range c.targets {
		c.giveBack(registered)
	}
	c.listener.handler = nil
}

// giveBack is the body of the loop in Drop.
func (c *dragDropController) giveBack(registered registeredTarget) {
	// A window WebView2 has already destroyed cannot be revoked anymore, and its handle may
	// have been reused by an unrelated window.
	if !c.window.gone && c.window.sys.IsChild(c.window.hwnd, registered.hwnd) {
		_ = c.window.sys.RevokeDragDrop(registered.hwnd)
	}
	registered.target.Release()
}

// dragDropTarget is DragDropTarget.
type dragDropTarget struct {
	sys          Sys
	hwnd         HWND
	listener     *dragDropListener
	cursorEffect uint32
	// If the currently hovered item is not valid there must not be any
	// `HoveredFileCancelled` emitted
	enterIsValid bool
}

// emit calls the handler, unless its webview is already gone. What it returns is ignored.
func (t *dragDropTarget) emit(event wry.DragDropEvent) {
	if handler := t.listener.handler; handler != nil {
		handler(event)
	}
}

func (t *dragDropTarget) position(pt POINT) [2]int32 {
	t.sys.ScreenToClient(t.hwnd, &pt)
	return [2]int32{pt.X, pt.Y}
}

// filenames is iterate_filenames (163). drop is the source HDrop, 0 for the other one.
//
// Not upstream: a null data object holds no files. Upstream panics.
func (t *dragDropTarget) filenames(data DataObject) (paths []string, drop HDROP, ok bool) {
	if data == nil {
		return nil, 0, false
	}
	drop, err := data.GetHDrop()
	if err != nil {
		// File Explorer cannot build CF_HDROP when any dragged path is
		// MAX_PATH (260) characters or longer: GetData fails with
		// ERROR_INSUFFICIENT_BUFFER (0x8007007A), even with long paths
		// enabled. The shell item array has no such limit.
		paths = t.shellItems(data)
		return paths, 0, len(paths) != 0
	}
	count := t.sys.DragQueryFileCount(drop)
	for i := range count {
		paths = append(paths, t.sys.DragQueryFile(drop, i))
	}
	return paths, drop, true
}

// shellItems is iterate_shell_items (238).
func (t *dragDropTarget) shellItems(data DataObject) (paths []string) {
	items, err := t.sys.SHCreateShellItemArrayFromDataObject(data)
	if err != nil {
		return nil
	}
	defer items.Release()
	count, err := items.GetCount()
	if err != nil {
		return nil
	}
	for i := range count {
		item, err := items.GetItemAt(i)
		if err != nil {
			continue
		}
		// Fails for items with no file-system path (virtual or device items).
		if path, err := item.FileSystemPath(); err == nil {
			paths = append(paths, path)
		}
		item.Release()
	}
	return paths
}

// DragEnter is IDropTarget::DragEnter (283).
//
// Upstream quirk: the memory of the HDROP is not freed here, only by Drop.
func (t *dragDropTarget) DragEnter(data DataObject, pt POINT, effect *uint32) error {
	position := t.position(pt)

	// Reset the state left by the previous drag. Otherwise a drag with no
	// file paths that follows an accepted one keeps `enter_is_valid` set and
	// still emits `Over` and a `Drop` with no paths.
	t.enterIsValid = false
	t.cursorEffect = DROPEFFECT_NONE

	paths, _, ok := t.filenames(data)
	if !ok {
		setEffect(effect, DROPEFFECT_NONE)
		return nil
	}
	t.enterIsValid = true
	t.emit(wry.DragDropEnter{Paths: paths, Position: position})
	setEffect(effect, DROPEFFECT_COPY)
	t.cursorEffect = DROPEFFECT_COPY
	return nil
}

func setEffect(effect *uint32, value uint32) {
	if effect != nil {
		*effect = value
	}
}

// DragOver is IDropTarget::DragOver (336).
func (t *dragDropTarget) DragOver(pt POINT, effect *uint32) error {
	if t.enterIsValid {
		t.emit(wry.DragDropOver{Position: t.position(pt)})
	}
	setEffect(effect, t.cursorEffect)
	return nil
}

// DragLeave is IDropTarget::DragLeave (354).
func (t *dragDropTarget) DragLeave() error {
	if t.enterIsValid {
		t.emit(wry.DragDropLeave{})
	}
	return nil
}

// Drop is IDropTarget::Drop (361). It does not set an effect.
func (t *dragDropTarget) Drop(data DataObject, pt POINT) error {
	if !t.enterIsValid {
		return nil
	}
	position := t.position(pt)
	paths, drop, _ := t.filenames(data)
	if drop != 0 {
		defer t.sys.DragFinish(drop)
	}
	t.emit(wry.DragDropDrop{Paths: paths, Position: position})
	return nil
}

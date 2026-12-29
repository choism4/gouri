// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/undecorated_resizing.rs.
//
// Windows: all of it. The system calls are in undecorated_resizing_windows_impl.go.
// GTK: the signals below borrow event data only until the callback returns.
//
// # Who owns what (Windows)
//
// The drag window is a child of the application's window, made by AttachResizeHandler. It
// is destroyed by DetachResizeHandler, or by the system together with its parent.
//
// There are two boxes of data. Upstream gives their addresses to the system; here the
// system gets a number, and resizingBoxes has the box for it. A message with a number that
// has no box anymore is only forwarded.
//
//	box             given to the system as             dropped at
//	of the child    GWLP_USERDATA, from WM_CREATE      WM_NCDESTROY of the child; or after
//	                                                   CreateWindowExW when it failed earlier
//	of the parent   reference data of the subclass     WM_NCDESTROY of the parent; or when a
//	                                                   later attach replaces it (upstream
//	                                                   leaks it); or when the system refuses
//	                                                   the subclass (upstream leaks it)
//
// A region belongs to the system once SetWindowRgn has taken it. Otherwise, and for the
// second region always, it is deleted here.
//
// # Reentrancy and threads
//
// CreateWindowExW and DestroyWindow of the child send WM_PARENTNOTIFY to the parent, so
// code of the application runs in there and can detach, or destroy the parent. The parent
// box outlives the drag window. Upstream then goes on to use the number of the dead window,
// which Windows can have given to another window by then: that one would be resized and cut.
// So the parent box knows the box of its child, and a child whose box is gone is left alone.
// This is a departure for safety. For a number nobody has it makes no difference.
//
// All functions belong on the thread of the window, as upstream. From another thread
// detach does nothing, since Windows refuses to destroy the child; attach makes a drag
// window that does not follow its parent, since Windows refuses the subclass. The boxes are
// behind a mutex, which is never held during a system call.

package tauriruntimewry

import (
	"errors"
	"math"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

const (
	hitClient      = 0b0000
	hitLeft        = 0b0001
	hitRight       = 0b0010
	hitTop         = 0b0100
	hitBottom      = 0b1000
	hitTopLeft     = hitTop | hitLeft
	hitTopRight    = hitTop | hitRight
	hitBottomLeft  = hitBottom | hitLeft
	hitBottomRight = hitBottom | hitRight
)

// hitTestResult is HitTestResult.
type hitTestResult uint8

const (
	hitTestClient hitTestResult = iota
	hitTestLeft
	hitTestRight
	hitTestTop
	hitTestBottom
	hitTestTopLeft
	hitTestTopRight
	hitTestBottomLeft
	hitTestBottomRight
	hitTestNoWhere
)

// hitTest is hit_test. The position type is i32 on Windows, where a sum wraps around, and
// f64 with GTK.
func hitTest[T int32 | float64](left, top, right, bottom, cx, cy, borderX, borderY T) hitTestResult {
	result := 0
	if cx < left+borderX {
		result |= hitLeft
	}
	if cx >= right-borderX {
		result |= hitRight
	}
	if cy < top+borderY {
		result |= hitTop
	}
	if cy >= bottom-borderY {
		result |= hitBottom
	}

	switch result {
	case hitClient:
		return hitTestClient
	case hitLeft:
		return hitTestLeft
	case hitRight:
		return hitTestRight
	case hitTop:
		return hitTestTop
	case hitBottom:
		return hitTestBottom
	case hitTopLeft:
		return hitTestTopLeft
	case hitTopRight:
		return hitTestTopRight
	case hitBottomLeft:
		return hitTestBottomLeft
	case hitBottomRight:
		return hitTestBottomRight
	default:
		return hitTestNoWhere
	}
}

// mod windows

const (
	htTransparent int32 = -1
	htLeft        int32 = 10
	htRight       int32 = 11
	htTop         int32 = 12
	htTopLeft     int32 = 13
	htTopRight    int32 = 14
	htBottom      int32 = 15
	htBottomLeft  int32 = 16
	htBottomRight int32 = 17
)

// toWin32 is HitTestResult::to_win32.
func (r hitTestResult) toWin32() int32 {
	switch r {
	case hitTestLeft:
		return htLeft
	case hitTestRight:
		return htRight
	case hitTestTop:
		return htTop
	case hitTestBottom:
		return htBottom
	case hitTestTopLeft:
		return htTopLeft
	case hitTestTopRight:
		return htTopRight
	case hitTestBottomLeft:
		return htBottomLeft
	case hitTestBottomRight:
		return htBottomRight
	default:
		return htTransparent
	}
}

const (
	dragClassName  = "TAURI_DRAG_RESIZE_BORDERS"
	dragWindowName = "TAURI_DRAG_RESIZE_WINDOW"

	wmCreate        uint32 = 0x0001
	wmSize          uint32 = 0x0005
	wmNCDestroy     uint32 = 0x0082
	wmNCHitTest     uint32 = 0x0084
	wmNCLButtonDown uint32 = 0x00A1
	wmUser          uint32 = 0x0400

	wmUpdateUndecoratedShadows = wmUser + 100
	dragSubclassID             = uintptr(wmUser + 1)

	wsChild        uint32 = 0x40000000
	wsVisible      uint32 = 0x10000000
	wsClipSiblings uint32 = 0x04000000
	wsSizeBox      uint32 = 0x00040000

	swpNoSize         uint32 = 0x0001
	swpNoMove         uint32 = 0x0002
	swpNoActivate     uint32 = 0x0010
	swpNoOwnerZOrder  uint32 = 0x0200
	swpAsyncWindowPos uint32 = 0x4000

	smCXFrame int32 = 32
	smCYFrame int32 = 33

	swMaximize uint32 = 3
)

// ResizeRect is RECT.
type ResizeRect struct{ Left, Top, Right, Bottom int32 }

// ResizeSys is what the Windows half needs from the system. A handle of 0 and a false are
// the failures, as in the windows crate. SetWindowPos always gets HWND_TOP and the position
// 0, 0.
type ResizeSys interface {
	FindWindowEx(parent uintptr, class, name string) uintptr
	GetModuleHandle() uintptr
	// RegisterDragClass is RegisterClassExW with DragResizeWindowProc as the procedure and
	// nothing else but the name and the instance. A second one fails, which is ignored.
	RegisterDragClass(instance uintptr, class string)
	GetClientRect(hwnd uintptr) (ResizeRect, bool)
	GetWindowRect(hwnd uintptr) (ResizeRect, bool)
	CreateWindowEx(class, name string, style uint32, width, height int32, parent, instance, param uintptr) uintptr
	// CreateParams reads lpCreateParams of the CREATESTRUCTW that WM_CREATE comes with.
	CreateParams(lparam uintptr) uintptr
	DestroyWindow(hwnd uintptr)
	SetWindowPos(hwnd uintptr, width, height int32, flags uint32)
	// SetParentSubclass is SetWindowSubclass with SubclassParent as the procedure.
	SetParentSubclass(parent, id, data uintptr) bool
	DefSubclassProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr
	DefWindowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr
	// The two halves of GWLP_USERDATA.
	SetUserData(hwnd, data uintptr)
	UserData(hwnd uintptr) uintptr
	WindowStyle(hwnd uintptr) uint32
	GetParent(hwnd uintptr) uintptr
	// ShowCmd is showCmd of GetWindowPlacement.
	ShowCmd(hwnd uintptr) (uint32, bool)
	PostMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr)
	SendMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr)
	CreateRectRgn(x1, y1, x2, y2 int32) uintptr
	// CombineRgnDiff takes b out of a: CombineRgn(a, a, b, RGN_DIFF).
	CombineRgnDiff(a, b uintptr)
	SetWindowRgn(hwnd, rgn uintptr) bool
	DeleteObject(object uintptr)
	// WindowDPI and SystemMetricsForDPI are hwnd_dpi and get_system_metrics_for_dpi of
	// src/util.rs.
	WindowDPI(hwnd uintptr) uint32
	SystemMetricsForDPI(index int32, dpi uint32) int32
}

// undecoratedResizingData is UndecoratedResizingData.
type undecoratedResizingData struct {
	child                 uintptr
	hasUndecoratedShadows bool

	// childBox is not in upstream: in the box of the parent, the number of the child's own.
	childBox uintptr
}

type resizingParent struct {
	sys  ResizeSys
	hwnd uintptr
}

var (
	resizingMu    sync.Mutex
	resizingLast  uintptr
	resizingBoxes = map[uintptr]*undecoratedResizingData{}
	// The box that the subclass of a parent has now.
	resizingParents = map[resizingParent]uintptr{}
)

// newResizingBox is Box::into_raw(Box::new(data)).
func newResizingBox(data undecoratedResizingData) uintptr {
	resizingMu.Lock()
	defer resizingMu.Unlock()
	resizingLast++
	resizingBoxes[resizingLast] = &data
	return resizingLast
}

// resizingBox returns a copy of the box, or false if there is none.
func resizingBox(box uintptr) (undecoratedResizingData, bool) {
	resizingMu.Lock()
	defer resizingMu.Unlock()
	if data := resizingBoxes[box]; data != nil {
		return *data, true
	}
	return undecoratedResizingData{}, false
}

// resizingBoxOpen says whether the window with this box is still there.
func resizingBoxOpen(box uintptr) bool {
	_, open := resizingBox(box)
	return open
}

func changeResizingBox(box uintptr, change func(*undecoratedResizingData)) {
	resizingMu.Lock()
	defer resizingMu.Unlock()
	if data := resizingBoxes[box]; data != nil {
		change(data)
	}
}

// dropResizingBox is drop(Box::from_raw(data)). Dropping twice does nothing.
func dropResizingBox(box uintptr) {
	resizingMu.Lock()
	defer resizingMu.Unlock()
	delete(resizingBoxes, box)
}

// boxOfChild returns the number of the box of a drag window, or 0.
func boxOfChild(child uintptr) uintptr {
	resizingMu.Lock()
	defer resizingMu.Unlock()
	for box, data := range resizingBoxes {
		if data.child == child && data.childBox == 0 {
			return box
		}
	}
	return 0
}

// ErrClientRect is returned by AttachResizeHandler where upstream panics.
var ErrClientRect = errors.New("tauri-runtime-wry: GetClientRect failed")

// AttachResizeHandler is attach_resize_handler. Like upstream it says nothing when the drag
// window cannot be made.
func AttachResizeHandler(sys ResizeSys, parent uintptr, hasUndecoratedShadows bool) error {
	// return early if we already attached
	if sys.FindWindowEx(parent, dragClassName, dragWindowName) != 0 {
		return nil
	}

	sys.RegisterDragClass(sys.GetModuleHandle(), dragClassName)

	rect, ok := sys.GetClientRect(parent)
	if !ok {
		return ErrClientRect
	}
	width := rect.Right - rect.Left
	height := rect.Bottom - rect.Top

	box := newResizingBox(undecoratedResizingData{hasUndecoratedShadows: hasUndecoratedShadows})
	dragWindow := sys.CreateWindowEx(
		dragClassName,
		dragWindowName,
		wsChild|wsVisible|wsClipSiblings,
		width,
		height,
		parent,
		sys.GetModuleHandle(),
		box,
	)
	if dragWindow == 0 {
		dropResizingBox(box)
		return nil
	}
	if !resizingBoxOpen(box) {
		// Destroyed while it was made, perhaps with its parent. Upstream subclasses the
		// parent all the same, whose number can be that of another window now.
		return nil
	}

	setDragHwndRgn(sys, dragWindow, box, width, height, hasUndecoratedShadows)

	if !resizingBoxOpen(box) {
		return nil
	}
	sys.SetWindowPos(
		dragWindow,
		0,
		0,
		swpAsyncWindowPos|swpNoActivate|swpNoMove|swpNoOwnerZOrder|swpNoSize,
	)
	if !resizingBoxOpen(box) {
		return nil
	}

	parentBox := newResizingBox(undecoratedResizingData{
		child:                 dragWindow,
		hasUndecoratedShadows: hasUndecoratedShadows,
		childBox:              box,
	})
	if !sys.SetParentSubclass(parent, dragSubclassID, parentBox) {
		dropResizingBox(parentBox)
		return nil
	}
	resizingMu.Lock()
	defer resizingMu.Unlock()
	key := resizingParent{sys, parent}
	delete(resizingBoxes, resizingParents[key])
	resizingParents[key] = parentBox
	return nil
}

// SubclassParent is subclass_parent.
func SubclassParent(sys ResizeSys, parent uintptr, msg uint32, wparam, lparam, box uintptr) uintptr {
	switch msg {
	case wmSize:
		data, ok := resizingBox(box)
		if !ok {
			break
		}
		if !resizingBoxOpen(data.childBox) {
			break // detached
		}

		// when parent is maximized, remove the undecorated window drag resize region
		if isMaximized(sys, parent) {
			if !resizingBoxOpen(data.childBox) {
				break
			}
			sys.SetWindowPos(data.child, 0, 0,
				swpAsyncWindowPos|swpNoActivate|swpNoOwnerZOrder|swpNoMove)
		} else if rect, ok := sys.GetClientRect(parent); ok && resizingBoxOpen(data.childBox) {
			// otherwise update the cutout region
			width := rect.Right - rect.Left
			height := rect.Bottom - rect.Top

			sys.SetWindowPos(data.child, width, height,
				swpAsyncWindowPos|swpNoActivate|swpNoOwnerZOrder|swpNoMove)

			setDragHwndRgn(sys, data.child, data.childBox, width, height, data.hasUndecoratedShadows)
		}

	case wmUpdateUndecoratedShadows:
		changeResizingBox(box, func(data *undecoratedResizingData) {
			data.hasUndecoratedShadows = wparam != 0
		})

	case wmNCDestroy:
		dropResizingBox(box)
		resizingMu.Lock()
		if key := (resizingParent{sys, parent}); resizingParents[key] == box {
			delete(resizingParents, key)
		}
		resizingMu.Unlock()
	}

	return sys.DefSubclassProc(parent, msg, wparam, lparam)
}

// DragResizeWindowProc is drag_resize_window_proc.
func DragResizeWindowProc(sys ResizeSys, child uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmCreate:
		// The system sends this once, before the window has data. Later nobody promises
		// that lparam is an address, so it is not read.
		if lparam == 0 || sys.UserData(child) != 0 {
			break
		}
		box := sys.CreateParams(lparam)
		changeResizingBox(box, func(data *undecoratedResizingData) { data.child = child })
		sys.SetUserData(child, box)

	case wmNCHitTest:
		data, ok := resizingBox(sys.UserData(child))
		if !ok {
			break
		}

		parent := sys.GetParent(child)
		if parent == 0 {
			break
		}
		if sys.WindowStyle(parent)&wsSizeBox == 0 {
			break // not resizable
		}

		rect, ok := sys.GetWindowRect(child)
		if !ok {
			break
		}

		cx, cy := getXLParam(lparam), getYLParam(lparam)

		dpi := sys.WindowDPI(child)
		borderY := sys.SystemMetricsForDPI(smCYFrame, dpi)

		if data.hasUndecoratedShadows {
			// Accessibility hit tests can query points outside the window region.
			// Only the top strip participates in resizing when shadows are enabled.
			if cx >= rect.Left && cx < rect.Right && cy >= rect.Top && cy < rect.Top+borderY {
				return lresult(htTop)
			}
			return lresult(htTransparent)
		}

		borderX := sys.SystemMetricsForDPI(smCXFrame, dpi)

		return lresult(hitTest(
			rect.Left, rect.Top, rect.Right, rect.Bottom, cx, cy, borderX, borderY).toWin32())

	case wmNCLButtonDown:
		data, ok := resizingBox(sys.UserData(child))
		if !ok {
			break
		}

		parent := sys.GetParent(child)
		if parent == 0 {
			break
		}
		if sys.WindowStyle(parent)&wsSizeBox == 0 {
			break // not resizable
		}

		cx, cy := getXLParam(lparam), getYLParam(lparam)

		// if the window has undecorated shadows,
		// it should always be the top border,
		// ensured by the cutout drag window
		res := hitTestTop
		if !data.hasUndecoratedShadows {
			rect, ok := sys.GetWindowRect(child)
			if !ok {
				break
			}

			dpi := sys.WindowDPI(child)
			borderX := sys.SystemMetricsForDPI(smCXFrame, dpi)
			borderY := sys.SystemMetricsForDPI(smCYFrame, dpi)

			res = hitTest(rect.Left, rect.Top, rect.Right, rect.Bottom, cx, cy, borderX, borderY)
		}

		if res != hitTestNoWhere {
			// Upstream posts the address of a POINTS on its stack, which is gone when the
			// message arrives. The message is defined to carry the coordinates themselves.
			// A departure for memory safety: no address leaves this function.
			sys.PostMessage(parent, wmNCLButtonDown, lresult(res.toWin32()), makeLParam(cx, cy))
		}

		return 0

	case wmUpdateUndecoratedShadows:
		changeResizingBox(sys.UserData(child), func(data *undecoratedResizingData) {
			data.hasUndecoratedShadows = wparam != 0
		})

	case wmNCDestroy:
		dropResizingBox(sys.UserData(child))
	}

	return sys.DefWindowProc(child, msg, wparam, lparam)
}

// DetachResizeHandler is detach_resize_handler. The subclass of the parent stays, as
// upstream, and does nothing until the next attach gives it another box.
func DetachResizeHandler(sys ResizeSys, hwnd uintptr) {
	child := sys.FindWindowEx(hwnd, dragClassName, dragWindowName)
	if child == 0 {
		return
	}
	sys.DestroyWindow(child)
}

// setDragHwndRgn is set_drag_hwnd_rgn. box is that of the drag window; nothing happens if that is gone.
func setDragHwndRgn(sys ResizeSys, hwnd, box uintptr, width, height int32, onlyTop bool) {
	// The window used for drag resizing an undecorated window
	// is a child HWND that covers the whole window
	// and so we need create a cut out in the middle for the parent and other child
	// windows like the webview can receive mouse events.

	if !resizingBoxOpen(box) {
		return
	}

	dpi := sys.WindowDPI(hwnd)
	borderX := sys.SystemMetricsForDPI(smCXFrame, dpi)
	borderY := sys.SystemMetricsForDPI(smCYFrame, dpi)

	hrgn1 := sys.CreateRectRgn(0, 0, width, height)

	x1, y1, x2, y2 := borderX, borderY, width-borderX, height-borderY
	if onlyTop {
		x1, x2, y2 = 0, width, height
	}

	hrgn2 := sys.CreateRectRgn(x1, y1, x2, y2)
	defer deleteRgn(sys, hrgn2)

	sys.CombineRgnDiff(hrgn1, hrgn2)

	// Try to set the window region. Once it is set it belongs to the system.
	if !resizingBoxOpen(box) || !sys.SetWindowRgn(hwnd, hrgn1) {
		// If it fails, we must free hrgn1 manually
		deleteRgn(sys, hrgn1)
	}
}

// deleteRgn is HRGN::free, which does nothing for a region that was never made.
func deleteRgn(sys ResizeSys, rgn uintptr) {
	if rgn != 0 {
		sys.DeleteObject(rgn)
	}
}

// UpdateDragHwndRgnForUndecorated is update_drag_hwnd_rgn_for_undecorated.
//
// The message carries the new value in lparam, but both procedures read wparam. So each call
// also turns the shadows off for them, whatever the value was, and with the next change of
// size all four edges are cut out again. That is upstream's behaviour and is kept; see
// Upstream quirks in port/ARCHITECTURE.md.
func UpdateDragHwndRgnForUndecorated(sys ResizeSys, hwnd uintptr, hasUndecoratedShadows bool) {
	rect, ok := sys.GetClientRect(hwnd)
	if !ok {
		return
	}

	width := rect.Right - rect.Left
	height := rect.Bottom - rect.Top

	child := sys.FindWindowEx(hwnd, dragClassName, dragWindowName)
	if child == 0 {
		return
	}
	box := boxOfChild(child)

	setDragHwndRgn(sys, child, box, width, height, hasUndecoratedShadows)

	var lparam uintptr
	if hasUndecoratedShadows {
		lparam = 1
	}
	sys.SendMessage(hwnd, wmUpdateUndecoratedShadows, 0, lparam)
	if resizingBoxOpen(box) {
		sys.SendMessage(child, wmUpdateUndecoratedShadows, 0, lparam)
	}
}

// isMaximized is is_maximized with the unwrap_or(false) of its only caller.
func isMaximized(sys ResizeSys, window uintptr) bool {
	showCmd, ok := sys.ShowCmd(window)
	return ok && showCmd == swMaximize
}

// lresult is the sign extension of an i32 to LRESULT or WPARAM.
func lresult(v int32) uintptr { return uintptr(int(v)) }

// getXLParam is GET_X_LPARAM and its cast to i32.
func getXLParam(lparam uintptr) int32 { return int32(int16(uint16(lparam))) }

// getYLParam is GET_Y_LPARAM and its cast to i32.
func getYLParam(lparam uintptr) int32 { return int32(int16(uint16(lparam >> 16))) }

func makeLParam(x, y int32) uintptr {
	return uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16)
}

// mod gtk

const borderlessResizeInset int32 = 5

// gdkWindowEdge has the values of GdkWindowEdge.
type gdkWindowEdge int32

const (
	gdkEdgeNorthWest gdkWindowEdge = iota
	gdkEdgeNorth
	gdkEdgeNorthEast
	gdkEdgeWest
	gdkEdgeEast
	gdkEdgeSouthWest
	gdkEdgeSouth
	gdkEdgeSouthEast
)

// toGtkEdge is HitTestResult::to_gtk_edge. It returns false for upstream's
// WindowEdge::__Unknown(0).
func (r hitTestResult) toGtkEdge() (gdkWindowEdge, bool) {
	switch r {
	case hitTestLeft:
		return gdkEdgeWest, true
	case hitTestRight:
		return gdkEdgeEast, true
	case hitTestTop:
		return gdkEdgeNorth, true
	case hitTestBottom:
		return gdkEdgeSouth, true
	case hitTestTopLeft:
		return gdkEdgeNorthWest, true
	case hitTestTopRight:
		return gdkEdgeNorthEast, true
	case hitTestBottomLeft:
		return gdkEdgeSouthWest, true
	case hitTestBottomRight:
		return gdkEdgeSouthEast, true
	default:
		return 0, false
	}
}

// gdkCursorType has the values of GdkCursorType.
type gdkCursorType int32

const (
	gdkBottomLeftCorner  gdkCursorType = 12
	gdkBottomRightCorner gdkCursorType = 14
	gdkBottomSide        gdkCursorType = 16
	gdkLeftSide          gdkCursorType = 70
	gdkRightSide         gdkCursorType = 96
	gdkTopLeftCorner     gdkCursorType = 134
	gdkTopRightCorner    gdkCursorType = 136
	gdkTopSide           gdkCursorType = 138
)

// toCursor is HitTestResult::to_cursor without its last step, which makes the cursor for a
// display.
func (r hitTestResult) toCursor() (gdkCursorType, bool) {
	switch r {
	case hitTestLeft:
		return gdkLeftSide, true
	case hitTestRight:
		return gdkRightSide, true
	case hitTestTop:
		return gdkTopSide, true
	case hitTestBottom:
		return gdkBottomSide, true
	case hitTestTopLeft:
		return gdkTopLeftCorner, true
	case hitTestTopRight:
		return gdkTopRightCorner, true
	case hitTestBottomLeft:
		return gdkBottomLeftCorner, true
	case hitTestBottomRight:
		return gdkBottomRightCorner, true
	default:
		return 0, false
	}
}

// gtkToplevel is what upstream asks the toplevel window of the web view and its GDK window.
type gtkToplevel struct {
	decorated, resizable, maximized bool
	scaleFactor                     int32
	x, y, width, height             int32
}

// resizableWindow is the condition in resizable_window.
func (w gtkToplevel) resizableWindow() bool {
	return !w.decorated && w.resizable && !w.maximized
}

// hitTestWindow is hit_test_window. The size is in logical pixels, but the border is
// multiplied with the scale factor all the same.
func (w gtkToplevel) hitTestWindow(x, y float64) hitTestResult {
	border := float64(w.scaleFactor * borderlessResizeInset)
	return hitTest(0, 0, float64(w.width), float64(w.height), x, y, border, border)
}

// hitTestWindowRoot is hit_test_window_root.
func (w gtkToplevel) hitTestWindowRoot(rootX, rootY float64) hitTestResult {
	return w.hitTestWindow(rootX-float64(w.x), rootY-float64(w.y))
}

// gtkMotion is the decision of the motion-notify-event handler: the cursor to set, and
// whether the event stops there.
func gtkMotion(w gtkToplevel, rootX, rootY float64) (gdkCursorType, bool) {
	if !w.resizableWindow() {
		return 0, false
	}
	return w.hitTestWindowRoot(rootX, rootY).toCursor()
}

// gtkButtonPress is the decision of the button-press-event handler: the edge a drag begins
// at. The event stops if there is one.
func gtkButtonPress(w gtkToplevel, button uint32, rootX, rootY float64) (gdkWindowEdge, bool) {
	if button != 1 || !w.resizableWindow() {
		return 0, false
	}
	return w.hitTestWindowRoot(rootX, rootY).toGtkEdge()
}

// gtkTouch is the decision of the touch-event handler: the edge a drag begins at. The event
// goes on in any case.
//
// Start the resize drag once per touch sequence. Issuing it for every touch event re-sends
// xdg_toplevel.resize with a serial the compositor already consumed, which can crash the
// session (e.g. gnome-shell).
func gtkTouch(w gtkToplevel, begin bool, rootX, rootY float64) (gdkWindowEdge, bool) {
	if !begin || !w.resizableWindow() {
		return 0, false
	}
	return w.hitTestWindowRoot(rootX, rootY).toGtkEdge()
}

// GTK 3. GObject holds a signal token until its closure notifier runs.
// Never capture the widget here. The signal supplies it, even after reparent.
type gtkRuntime struct {
	layout                          gtkWebviewLayout
	ref                             func(uintptr) uintptr
	unref                           func(uintptr)
	connect                         func(uintptr, string, func(uintptr, unsafe.Pointer) int32) uintptr
	workarea                        func(uintptr, *GdkWorkarea)
	setSensitive                    func(uintptr, int32)
	isSensitive                     func(uintptr) int32
	addEvents                       func(uintptr, int32)
	toplevel                        func(uintptr) uintptr
	windowType                      func() uintptr
	isA                             func(uintptr, uintptr) int32
	decorated, resizable, maximized func(uintptr) int32
	window, display                 func(uintptr) uintptr
	position                        func(uintptr, *int32, *int32)
	scale, width, height            func(uintptr) int32
	root                            func(unsafe.Pointer, *float64, *float64) int32
	cursor                          func(uintptr, gdkCursorType) uintptr
	setCursor                       func(uintptr, uintptr)
	button                          func(unsafe.Pointer, *uint32) int32
	eventType                       func(unsafe.Pointer) int32
	device                          func(unsafe.Pointer) uintptr
	time                            func(unsafe.Pointer) uint32
	drag                            func(uintptr, gdkWindowEdge, int32, int32, int32, uint32)
	dragDevice                      func(uintptr, gdkWindowEdge, uintptr, int32, int32, int32, uint32)
}

func (*gtkRuntime) AttachWindow(*tao.Window)           {}
func (*gtkRuntime) DetachWindow(*tao.Window)           {}
func (*gtkRuntime) UpdateDragRegion(*tao.Window, bool) {}

func (g *gtkRuntime) AttachWebview(w *wry.WebView) {
	view := w.RawWebView().(ownedWebkit)
	defer view.Release()
	v := view.Get()
	if v == 0 {
		return
	}
	const motion, button1Motion, press, touch = 1 << 2, 1 << 5, 1 << 8, 1 << 22
	g.addEvents(v, motion|button1Motion|press|touch)
	g.connect(v, "motion-notify-event", g.motion)
	g.connect(v, "button-press-event", g.press)
	g.connect(v, "touch-event", g.touch)
}

func (g *gtkRuntime) resizableWindow(v uintptr) uintptr {
	top := g.toplevel(v)
	if top == 0 || g.isA(top, g.windowType()) == 0 || g.decorated(top) != 0 || g.resizable(top) == 0 || g.maximized(top) != 0 {
		return 0
	}
	return g.window(top)
}

func (g *gtkRuntime) geometry(win uintptr) (t gtkToplevel) {
	t.resizable = true
	g.position(win, &t.x, &t.y)
	t.scaleFactor = g.scale(win)
	t.width = g.width(win)
	t.height = g.height(win)
	return
}

func (g *gtkRuntime) motion(v uintptr, event unsafe.Pointer) int32 {
	win := g.resizableWindow(v)
	if win == 0 {
		return 0
	}
	view := g.window(v)
	if view == 0 {
		return 0
	}
	var x, y float64
	if g.root(event, &x, &y) == 0 {
		return 0
	}
	kind, ok := gtkMotion(g.geometry(win), x, y)
	if !ok {
		return 0
	}
	c := g.cursor(g.display(view), kind)
	if c != 0 {
		defer g.unref(c)
	}
	g.setCursor(view, c)
	return 1
}

func (g *gtkRuntime) press(v uintptr, event unsafe.Pointer) int32 {
	var button uint32
	if g.button(event, &button) == 0 || button != 1 {
		return 0
	}
	win := g.resizableWindow(v)
	if win == 0 {
		return 0
	}
	var x, y float64
	if g.root(event, &x, &y) == 0 {
		return 0
	}
	edge, ok := gtkButtonPress(g.geometry(win), button, x, y)
	if !ok {
		return 0
	}
	g.drag(win, edge, 1, dpi.PixelI32(math.Trunc(x)), dpi.PixelI32(math.Trunc(y)), g.time(event))
	return 1
}

func (g *gtkRuntime) touch(v uintptr, event unsafe.Pointer) int32 {
	const touchBegin = 37
	if g.eventType(event) != touchBegin {
		return 0
	}
	win := g.resizableWindow(v)
	if win == 0 {
		return 0
	}
	var x, y float64
	if g.root(event, &x, &y) == 0 {
		return 0
	}
	d := g.device(event)
	if d == 0 {
		return 0
	}
	if edge, ok := gtkTouch(g.geometry(win), true, x, y); ok {
		g.dragDevice(win, edge, d, 0, dpi.PixelI32(math.Trunc(x)), dpi.PixelI32(math.Trunc(y)), g.time(event))
	}
	return 0
}

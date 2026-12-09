//go:build linux

package linux

import (
	"errors"
	"fmt"
	"sync"
)

// GdkWindowEdge values.
const (
	gdkEdgeNorthWest = 0
	gdkEdgeNorth     = 1
	gdkEdgeNorthEast = 2
	gdkEdgeWest      = 3
	gdkEdgeEast      = 4
	gdkEdgeSouthWest = 5
	gdkEdgeSouth     = 6
	gdkEdgeSouthEast = 7
)

var (
	resizeDragOnce           sync.Once
	gtkWindowBeginResizeDrag func(window uintptr, edge, button, rootX, rootY int32, ts uint32)
)

// gdkEdgeFor maps a Tauri ResizeDirection to tao's GdkWindowEdge
// (ResizeDirection::to_gtk_edge).
func gdkEdgeFor(direction string) (int32, bool) {
	switch direction {
	case "East":
		return gdkEdgeEast, true
	case "North":
		return gdkEdgeNorth, true
	case "NorthEast":
		return gdkEdgeNorthEast, true
	case "NorthWest":
		return gdkEdgeNorthWest, true
	case "South":
		return gdkEdgeSouth, true
	case "SouthEast":
		return gdkEdgeSouthEast, true
	case "SouthWest":
		return gdkEdgeSouthWest, true
	case "West":
		return gdkEdgeWest, true
	}
	return 0, false
}

// StartResizeDragging hands the resize to the window manager with
// gtk_window_begin_resize_drag at the pointer, button 1, like tao.
func (a *App) StartResizeDragging(label, direction string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	edge, ok := gdkEdgeFor(direction)
	if !ok {
		return fmt.Errorf("linux: unknown resize direction %q", direction)
	}
	l := w.libs
	resizeDragOnce.Do(func() {
		if l.resolved != nil {
			bindOptional(&gtkWindowBeginResizeDrag, l.resolved.GTK, "gtk_window_begin_resize_drag")
		}
	})
	if gtkWindowBeginResizeDrag == nil || l.gdkDisplayGetDefault == nil || l.gdkDisplayGetDefaultSeat == nil ||
		l.gdkSeatGetPointer == nil || l.gdkDeviceGetPosition == nil {
		return errors.New("linux: gtk_window_begin_resize_drag or the GDK pointer API is unavailable")
	}
	err := ErrWindowClosed
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		disp := l.gdkDisplayGetDefault()
		var seat, ptr uintptr
		if disp != 0 {
			seat = l.gdkDisplayGetDefaultSeat(disp)
		}
		if seat != 0 {
			ptr = l.gdkSeatGetPointer(seat)
		}
		if ptr == 0 {
			err = errors.New("linux: no GDK pointer device")
			return
		}
		var screen uintptr
		var rootX, rootY int32
		l.gdkDeviceGetPosition(ptr, &screen, &rootX, &rootY)
		var ts uint32
		if l.gtkGetCurrentEventTime != nil {
			ts = l.gtkGetCurrentEventTime()
		}
		gtkWindowBeginResizeDrag(gtkWin, edge, 1, rootX, rootY, ts)
		err = nil
	})
	return err
}

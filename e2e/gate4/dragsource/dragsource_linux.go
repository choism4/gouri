//go:build linux

package main

import (
	"fmt"
	"net/url"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

type gtkTargetEntry struct {
	target *byte
	flags  uint32
	info   uint32
}

const (
	gdkButton1Mask = 1 << 8
	gdkActionCopy  = 1 << 1
	srcSize        = 140
)

func cstr(s string) *byte {
	b := append([]byte(s), 0)
	return &b[0]
}

// keep holds memory handed to GTK for the life of the process.
var keep []any

// run shows a GTK window in the bottom-left corner of the screen that is a
// GTK drag source offering the file as text/uri-list.
func run(path string) error {
	runtime.LockOSThread()
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	var (
		gtkInitCheck       func(argc, argv unsafe.Pointer) bool
		gtkWindowNew       func(typ int32) uintptr
		gtkWindowSetTitle  func(w uintptr, t *byte)
		gtkWindowSetSize   func(w uintptr, width, height int32)
		gtkWindowMove      func(w uintptr, x, y int32)
		gtkWindowKeepAbove func(w uintptr, on bool)
		gtkWidgetShowAll   func(w uintptr)
		gtkWidgetGetWindow func(w uintptr) uintptr
		gtkWidgetAllocW    func(w uintptr) int32
		gtkWidgetAllocH    func(w uintptr) int32
		gtkDragSourceSet   func(w uintptr, mask uint32, targets *gtkTargetEntry, n int32, actions uint32)
		gtkSelSetURIs      func(sel uintptr, uris **byte) bool
		gtkMain            func()
		gdkWindowGetOrigin func(w uintptr, x, y *int32) int32
		gdkScreenHeight    func() int32
		gSignalConnectData func(inst uintptr, sig *byte, cb uintptr, data uintptr, destroy uintptr, flags uint32) uint64
		gTimeoutAdd        func(ms uint32, cb uintptr, data uintptr) uint32
	)
	purego.RegisterLibFunc(&gtkInitCheck, gtk, "gtk_init_check")
	purego.RegisterLibFunc(&gtkWindowNew, gtk, "gtk_window_new")
	purego.RegisterLibFunc(&gtkWindowSetTitle, gtk, "gtk_window_set_title")
	purego.RegisterLibFunc(&gtkWindowSetSize, gtk, "gtk_window_set_default_size")
	purego.RegisterLibFunc(&gtkWindowMove, gtk, "gtk_window_move")
	purego.RegisterLibFunc(&gtkWindowKeepAbove, gtk, "gtk_window_set_keep_above")
	purego.RegisterLibFunc(&gtkWidgetShowAll, gtk, "gtk_widget_show_all")
	purego.RegisterLibFunc(&gtkWidgetGetWindow, gtk, "gtk_widget_get_window")
	purego.RegisterLibFunc(&gtkWidgetAllocW, gtk, "gtk_widget_get_allocated_width")
	purego.RegisterLibFunc(&gtkWidgetAllocH, gtk, "gtk_widget_get_allocated_height")
	purego.RegisterLibFunc(&gtkDragSourceSet, gtk, "gtk_drag_source_set")
	purego.RegisterLibFunc(&gtkSelSetURIs, gtk, "gtk_selection_data_set_uris")
	purego.RegisterLibFunc(&gtkMain, gtk, "gtk_main")
	purego.RegisterLibFunc(&gdkWindowGetOrigin, gtk, "gdk_window_get_origin")
	purego.RegisterLibFunc(&gdkScreenHeight, gtk, "gdk_screen_height")
	purego.RegisterLibFunc(&gSignalConnectData, gobj, "g_signal_connect_data")
	purego.RegisterLibFunc(&gTimeoutAdd, glib, "g_timeout_add")

	if !gtkInitCheck(nil, nil) {
		return fmt.Errorf("gtk_init_check failed (no display?)")
	}
	win := gtkWindowNew(0)
	gtkWindowSetTitle(win, cstr("drag source"))
	gtkWindowSetSize(win, srcSize, srcSize)
	gtkWindowMove(win, 10, gdkScreenHeight()-srcSize-60)
	gtkWindowKeepAbove(win, true)

	targets := []gtkTargetEntry{{target: cstr("text/uri-list")}}
	keep = append(keep, targets)
	gtkDragSourceSet(win, gdkButton1Mask, &targets[0], 1, gdkActionCopy)

	uris := []*byte{cstr((&url.URL{Scheme: "file", Path: path}).String()), nil}
	keep = append(keep, uris)
	dataGet := purego.NewCallback(func(_ uintptr, _ uintptr, sel uintptr, _ uint32, _ uint32, _ uintptr) uintptr {
		emit(map[string]any{"dataGet": gtkSelSetURIs(sel, &uris[0])})
		return 0
	})
	dragBegin := purego.NewCallback(func(_ uintptr, _ uintptr, _ uintptr) uintptr {
		emit(map[string]any{"began": true})
		return 0
	})
	dragEnd := purego.NewCallback(func(_ uintptr, _ uintptr, _ uintptr) uintptr {
		emit(map[string]any{"ended": true})
		return 0
	})
	gSignalConnectData(win, cstr("drag-data-get"), dataGet, 0, 0, 0)
	gSignalConnectData(win, cstr("drag-begin"), dragBegin, 0, 0, 0)
	gSignalConnectData(win, cstr("drag-end"), dragEnd, 0, 0, 0)
	gtkWidgetShowAll(win)

	reported := false
	report := purego.NewCallback(func(_ uintptr) uintptr {
		gw := gtkWidgetGetWindow(win)
		if gw == 0 || reported {
			return 1
		}
		var x, y int32
		gdkWindowGetOrigin(gw, &x, &y)
		w, h := gtkWidgetAllocW(win), gtkWidgetAllocH(win)
		emit(map[string]any{"x": float64(x) + float64(w)/2, "y": float64(y) + float64(h)/2})
		reported = true
		return 0 // G_SOURCE_REMOVE
	})
	gTimeoutAdd(500, report, 0)
	gtkMain()
	return nil
}

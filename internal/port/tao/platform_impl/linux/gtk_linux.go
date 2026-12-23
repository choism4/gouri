//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"reflect"
	"sync"

	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/ebitengine/purego"
)

type gList struct {
	data       uintptr
	next, prev *gList
}

type gtkSymbols struct {
	windows       func(uintptr) *gList
	appWindowType func() uintptr
	eventType     func(signalPtr) int32
	time          func(signalPtr) uint32
	device        func(signalPtr) uintptr
	coords        func(signalPtr, *float64, *float64) int32
	button        func(signalPtr, *uint32) int32
	keyval        func(signalPtr, *uint32) int32
	keycode       func(signalPtr, *uint16) int32

	deltas func(signalPtr, *float64, *float64) int32
}

func (f *gtkSymbols) decode(name string, p signalPtr) (e signalEvent) {
	// GdkEventConfigure and GdkEventWindowState have the GdkEventAny
	// prefix. Keep its trailing padding out of the Go layout.
	switch name {
	case "configure-event":
		e.rect = (*struct {
			kind   int32
			window uintptr
			send   int8
			rect   GdkRectangle
		})(p).rect
	case "window-state-event":
		v := (*struct {
			kind           int32
			window         uintptr
			send           int8
			changed, state uint32
		})(p)
		e.changed, e.state = v.changed, v.state
	case "scroll-event":
		// GDK returns true from get_scroll_deltas only for smooth scrolling.
		e.smooth = f.deltas(p, &e.x, &e.y) != 0
	case "key-press-event", "key-release-event":
		f.keyval(p, &e.key)
		f.keycode(p, &e.hardware)
	case "motion-notify-event", "button-press-event", "button-release-event", "touch-event":
		e.time = f.time(p)
		e.device = f.device(p)
		e.rootOK = f.coords(p, &e.x, &e.y) != 0
		e.touchBegin = f.eventType(p) == 37
		if name == "button-press-event" || name == "button-release-event" {
			f.button(p, &e.button)
		}
	}
	return
}

var loadGTK = sync.OnceValues(func() (*gtkAPI, error) {
	const lib = "libgtk-3.so.0"
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	// Keep GTK and its dependency graph loaded for the lifetime of GTypes.
	g := &gtkAPI{thread: syscall.Gettid, unity: PuregoUnityLoader}
	g.monitors, err = PuregoGDKDisplaySys()
	if err != nil {
		return nil, err
	}
	fields := reflect.ValueOf(g).Elem()
	for i := 0; i < fields.NumField(); i++ {
		if name := fields.Type().Field(i).Tag.Get("sym"); name != "" {
			if err := registerSym(fields.Field(i).Addr().Interface(), h, lib, name); err != nil {
				return nil, err
			}
		}
	}
	f := new(gtkSymbols)
	for name, dest := range map[string]any{

		"gtk_application_get_windows": &f.windows, "gtk_application_window_get_type": &f.appWindowType,
		"gdk_event_get_event_type": &f.eventType, "gdk_event_get_time": &f.time, "gdk_event_get_device": &f.device,
		"gdk_event_get_root_coords": &f.coords, "gdk_event_get_button": &f.button, "gdk_event_get_keyval": &f.keyval,
		"gdk_event_get_keycode": &f.keycode, "gdk_event_get_scroll_deltas": &f.deltas,
	} {
		if err := registerSym(dest, h, lib, name); err != nil {
			return nil, fmt.Errorf("GTK: %w", err)
		}
	}
	// Backends can be compiled out independently.
	_ = registerSym(&g.waylandSurface, h, lib, "gdk_wayland_window_get_wl_surface")
	_ = registerSym(&g.waylandDisplay, h, lib, "gdk_wayland_display_get_wl_display")
	_ = registerSym(&g.xid, h, lib, "gdk_x11_window_get_xid")
	g.openX = openXDisplay
	bus := loadPortal(h)
	g.sources = func(g *gtkAPI) { initSources(g, bus) }
	g.decode = f.decode
	g.text = func(p signalPtr) string {
		if p == nil {
			return ""
		}
		n := 0
		for *(*byte)(unsafe.Add(p, n)) != 0 {
			n++
		}
		return string(unsafe.Slice((*byte)(p), n))
	}
	g.windows = func(app uintptr) (ids []WindowId) {
		for node := f.windows(app); node != nil; node = node.next {
			if g.GTypeCheckInstanceIsA(node.data, f.appWindowType()) != 0 {
				ids = append(ids, WindowId(g.GtkApplicationWindowGetId(node.data)))
			}
		}
		return
	}
	objects, err := gobject.Load()
	if err != nil {
		return nil, err
	}
	g.GObjectRef, g.GObjectRefSink, g.GObjectUnref = objects.Ref, objects.RefSink, objects.Unref
	g.GSourceRemove = func(id uint32) int32 { return flag(objects.RemoveSource(id)) }
	g.GSignalHandlerDisconnect = objects.Disconnect
	g.idle = objects.IdleFull
	// GLib owns the integer token until its destroy notifier runs. Each
	// callback signature has a single trampoline shared with the menu backend.
	g.connect = func(obj uintptr, name string, fn func(signalPtr) bool) uintptr {
		switch name {
		case "activate", "destroy":
			return objects.Connect(obj, name, func(uintptr) { fn(nil) })
		case "commit", "notify::scale-factor":
			return objects.ConnectPointer(obj, name, func(_ uintptr, p signalPtr) { fn(p) })
		default:
			return objects.ConnectEvent(obj, name, func(_ uintptr, p signalPtr) int32 { return flag(fn(p)) })
		}
	}
	return g, nil
})

type xDisplayAPI struct {
	open   func(uintptr) uintptr
	screen func(uintptr) int32
	close  func(uintptr) int32
}

var displayAPI = sync.OnceValue(func() *xDisplayAPI {
	const lib = "libX11.so.6"
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	x := new(xDisplayAPI)
	for name, p := range map[string]any{"XOpenDisplay": &x.open, "XDefaultScreen": &x.screen, "XCloseDisplay": &x.close} {
		if registerSym(p, h, lib, name) != nil {
			_ = purego.Dlclose(h)
			return nil
		}
	}
	return x
})

func openXDisplay() (uintptr, int32, func()) {
	if x := displayAPI(); x != nil {
		if d := x.open(0); d != 0 {
			return d, x.screen(d), sync.OnceFunc(func() { x.close(d) })
		}
	}
	return 0, 0, nil
}

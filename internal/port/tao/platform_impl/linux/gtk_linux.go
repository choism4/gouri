//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Each ABI uses a permanent trampoline. GLib owns only an integer token,
// retired by its destroy notifier even if a handler disconnects itself.
var closures sync.Map
var nextToken atomic.Uintptr

func registerClosure(fn func(signalPtr) bool) uintptr {
	id := nextToken.Add(1)
	closures.Store(id, fn)
	return id
}

func invokeSignal(arg signalPtr, id uintptr) (result int32) {
	defer func() {
		if r := recover(); r != nil {
			result = 0
		}
	}()
	if f, ok := closures.Load(id); ok {
		return flag(f.(func(signalPtr) bool)(arg))
	}
	return 0
}

type gList struct {
	data       uintptr
	next, prev *gList
}

type gtkSymbols struct {
	connect       func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	idle          func(int32, uintptr, uintptr, uintptr) uint32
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
		"g_signal_connect_data": &f.connect, "g_idle_add_full": &f.idle,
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
	event := purego.NewCallback(func(_ uintptr, p signalPtr, id uintptr) int32 { return invokeSignal(p, id) })
	notify := purego.NewCallback(func(_ uintptr, p signalPtr, id uintptr) { invokeSignal(p, id) })
	simple := purego.NewCallback(func(_ uintptr, id uintptr) { invokeSignal(nil, id) })
	disconnect := purego.NewCallback(func(id, _ uintptr) { closures.Delete(id) })
	source := purego.NewCallback(func(id uintptr) int32 { return invokeSignal(nil, id) })
	remove := purego.NewCallback(func(id uintptr) { closures.Delete(id) })
	g.connect = func(obj uintptr, name string, fn func(signalPtr) bool) uintptr {
		trampoline := event
		switch name {
		case "activate", "destroy":
			trampoline = simple
		case "commit", "notify::scale-factor":
			trampoline = notify
		}
		token := registerClosure(fn)
		id := f.connect(obj, name, trampoline, token, disconnect, 0)
		if id == 0 {
			closures.Delete(token)
		}
		return id
	}
	g.idle = func(priority int32, fn func() bool) uint32 {
		token := registerClosure(func(signalPtr) bool { return fn() })
		id := f.idle(priority, source, token, remove)
		if id == 0 {
			closures.Delete(token)
		}
		return id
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

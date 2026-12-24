//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"runtime"
	"sort"
	"sync"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
)

// What the program itself needs of GTK, which the port does not.
var gtk struct {
	initCheck                         func(argc, argv uintptr) int32
	iteration                         func(block int32) int32
	appNew                            func(id uintptr, flags uint32) uintptr
	appRegister                       func(app, cancellable, err uintptr) int32
	appWindows                        func(app uintptr) *list
	appWindowNew                      func(uintptr) uintptr
	plainWindow                       func(kind int32) uintptr
	boxNew                            func(orientation, spacing int32) uintptr
	fixedNew                          func() uintptr
	pack                              func(box, child uintptr, expand, fill int32, padding uint32)
	add                               func(container, child uintptr)
	children                          func(container uintptr) *list
	child, gdkWindow, parent, context func(uintptr) uintptr
	showAll, windowClose              func(uintptr)
	defaultSize, move                 func(window uintptr, a, b int32)
	title                             func(uintptr) *byte
	typeName                          func(uintptr) *byte
	listFree                          func(*list)
	addEvents                         func(widget uintptr, mask int32)
	visible, hasFocus                 func(uintptr) int32
	allocation                        func(widget uintptr, a *[4]int32)
	event                             func(widget uintptr, event unsafe.Pointer) int32
	eventNew                          func(kind int32) unsafe.Pointer
	eventFree                         func(unsafe.Pointer)
	origin                            func(window uintptr, x, y *int32) int32
	xid                               func(window uintptr) uintptr
	dragSource                        func(widget uintptr, buttons uint32, targets unsafe.Pointer, n, actions int32)
	setURIs                           func(data uintptr, uris **byte) int32
	signal                            func(obj uintptr, name string, callback, data, destroy uintptr, flags uint32) uintptr
}

type list struct {
	data       uintptr
	next, prev *list
}

func (l *list) all() (items []uintptr) {
	for i := l; i != nil; i = i.next {
		items = append(items, i.data)
	}
	gtk.listFree(l)
	return items
}

func text(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func initGTK() {
	runtime.LockOSThread()
	must(gobject.Bind("libgtk-3.so.0", map[string]any{
		"gtk_init_check": &gtk.initCheck, "gtk_main_iteration_do": &gtk.iteration, "gtk_application_new": &gtk.appNew,
		"gtk_application_get_windows": &gtk.appWindows, "gtk_application_window_new": &gtk.appWindowNew,
		"gtk_window_new": &gtk.plainWindow, "gtk_box_new": &gtk.boxNew, "gtk_fixed_new": &gtk.fixedNew,
		"gtk_box_pack_start": &gtk.pack, "gtk_container_add": &gtk.add, "gtk_container_get_children": &gtk.children,
		"gtk_bin_get_child": &gtk.child, "gtk_widget_get_window": &gtk.gdkWindow, "gtk_widget_get_parent": &gtk.parent,
		"gtk_widget_show_all": &gtk.showAll, "gtk_window_close": &gtk.windowClose,
		"gtk_window_set_default_size": &gtk.defaultSize, "gtk_window_move": &gtk.move, "gtk_window_get_title": &gtk.title,
		"gtk_widget_add_events": &gtk.addEvents, "gtk_widget_get_visible": &gtk.visible, "gtk_widget_has_focus": &gtk.hasFocus,
		"gtk_widget_get_allocation": &gtk.allocation, "gtk_widget_event": &gtk.event,
		"gtk_drag_source_set": &gtk.dragSource, "gtk_selection_data_set_uris": &gtk.setURIs,
	}))
	must(gobject.Bind("libgdk-3.so.0", map[string]any{
		"gdk_event_new": &gtk.eventNew, "gdk_event_free": &gtk.eventFree, "gdk_window_get_origin": &gtk.origin,
		"gdk_x11_window_get_xid": &gtk.xid,
	}))
	must(gobject.Bind("libgio-2.0.so.0", map[string]any{"g_application_register": &gtk.appRegister}))
	must(gobject.Bind("libwebkit2gtk-4.1.so.0", map[string]any{"webkit_web_view_get_context": &gtk.context}))
	must(gobject.Bind("libglib-2.0.so.0", map[string]any{"g_list_free": &gtk.listFree}))
	must(gobject.Bind("libgobject-2.0.so.0", map[string]any{
		"g_type_name_from_instance": &gtk.typeName, "g_signal_connect_data": &gtk.signal,
	}))
	if gtk.initCheck(0, 0) == 0 {
		panic("no display")
	}
}

func step() {
	if gtk.iteration(0) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
}

func settle(ms int) {
	for end := time.Now().Add(time.Duration(ms) * time.Millisecond); time.Now().Before(end); {
		step()
	}
}

// until runs the loop until done says so, at most ten seconds.
func until(what string, done func() bool) {
	for end := time.Now().Add(10 * time.Second); !done(); step() {
		if time.Now().After(end) {
			log("timeout", what)
			return
		}
	}
}

type place struct{ app, window, area uintptr }

// newApp makes the application. There can be one of each process.
var newApp = sync.OnceValue(func() uintptr {
	app := gtk.appNew(0, 1<<5) // G_APPLICATION_NON_UNIQUE
	if gtk.appRegister(app, 0, 0) == 0 {
		panic("the application is not registered")
	}
	return app
})

func newPlace() place {
	p := place{app: newApp()}
	p.window = gtk.appWindowNew(p.app)
	gtk.defaultSize(p.window, 400, 300)
	p.area = gtk.boxNew(1, 0)
	gtk.add(p.window, p.area)
	gtk.showAll(p.window)
	return p
}

// windows are the titles of the windows, and how many web views each has.
func windows(app uintptr) (all []string) {
	for _, w := range gtk.appWindows(app).borrowed() {
		all = append(all, quote(text(gtk.title(w)))+":"+itoa(len(gtk.children(gtk.child(w)).all())))
	}
	sort.Strings(all)
	return all
}

// borrowed is all for a list that belongs to GTK.
func (l *list) borrowed() (items []uintptr) {
	for i := l; i != nil; i = i.next {
		items = append(items, i.data)
	}
	return items
}

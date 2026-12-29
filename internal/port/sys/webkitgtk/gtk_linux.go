//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
)

func strPtr(p *byte) *string {
	if s, ok := str(p); ok {
		return &s
	}
	return nil
}

// owned is str for a string that the caller has to free.
func (a *API) owned(p *byte) (string, bool) {
	s, ok := str(p)
	if ok {
		a.free(unsafe.Pointer(p))
	}
	return s, ok
}

// Ref adds a reference and returns obj. 0 stays 0.
func (a *API) Ref(obj ID) ID {
	if obj == 0 {
		return 0
	}
	return a.g.Ref(obj)
}

// Unref does nothing for 0.
func (a *API) Unref(obj ID) {
	if obj != 0 {
		a.g.Unref(obj)
	}
}

// IsMainThread says whether this is the thread that called Load. Any thread may ask.
func (a *API) IsMainThread() bool { return syscall.Gettid() == a.thread }

// Idle runs fn once on the thread of GTK, when its loop has nothing more urgent. Any thread may call it.
func (a *API) Idle(fn func()) error {
	if a.g.Idle(func() bool { fn(); return false }) == 0 {
		return errors.New("GLib refused an idle source")
	}
	return nil
}

// MainIteration runs one step of the main loop, and waits for it.
func (a *API) MainIteration() { a.mainIteration() }

// OnDisposed runs fn once, when obj is destroyed or its last reference goes.
func (a *API) OnDisposed(obj ID, fn func()) {
	a.weakRef(obj, a.trampolines.disposed, slots.add(disposedFunc(fn)))
}

// connect gives fn to a signal for as long as obj has it. fn is dropped with the handler.
func (a *API) connect(obj ID, signal string, trampoline uintptr, fn any) {
	key := slots.add(fn)
	if a.signalConnect(obj, signal, trampoline, key, a.trampolines.dropped, 0) == 0 {
		slots.drop(key)
	}
}

// TypeName is the name of the class of obj.
func (a *API) TypeName(obj ID) string {
	name, _ := str(a.typeName(obj))
	return name
}

func (a *API) IsContainer(obj ID) bool { return obj != 0 && a.isA(obj, a.containerType()) != 0 }

func (a *API) IsApplicationWindow(obj ID) bool { return obj != 0 && a.isA(obj, a.appWindowType()) != 0 }

// property is one construct property.
type property struct {
	name string
	kind uintptr
	set  func(*gValue)
}

const typeBoolean, typeString = 5 << 2, 16 << 2 // G_TYPE_BOOLEAN, G_TYPE_STRING

// construct is g_object_new. The caller owns the reference; that of a widget is floating.
func (a *API) construct(kind uintptr, properties ...property) ID {
	names := make([]*byte, len(properties)+1)
	values := make([]gValue, len(properties)+1)
	for i, p := range properties {
		name := append([]byte(p.name), 0)
		names[i] = &name[0]
		a.valueInit(&values[i], p.kind)
		p.set(&values[i])
	}
	obj := a.newObject(kind, uint32(len(properties)), &names[0], &values[0])
	runtime.KeepAlive(names)
	for i := range properties {
		a.valueUnset(&values[i])
	}
	return obj
}

func (a *API) object(name string, kind uintptr, obj ID) property {
	return property{name, kind, func(v *gValue) { a.valueObject(v, obj) }}
}

// Widgets.

func (a *API) WidgetDestroy(w ID)           { a.destroy(w) }
func (a *API) WidgetShowAll(w ID)           { a.showAll(w) }
func (a *API) WidgetHide(w ID)              { a.hide(w) }
func (a *API) WidgetGrabFocus(w ID)         { a.grabFocus(w) }
func (a *API) WidgetScaleFactor(w ID) int32 { return a.scaleFactor(w) }
func (a *API) WidgetParent(w ID) ID         { return a.parent(w) }
func (a *API) WidgetToplevel(w ID) ID       { return a.toplevel(w) }
func (a *API) WidgetAddEvents(w ID, mask uint32) {
	a.addEvents(w, int32(mask))
}
func (a *API) WidgetSetSizeRequest(w ID, width, height int32) { a.setSizeRequest(w, width, height) }

func (a *API) WidgetSizeAllocate(w ID, x, y, width, height int32) {
	a.sizeAllocate(w, &gtkAllocation{x, y, width, height})
}

func (a *API) WidgetAllocatedSize(w ID) (width, height int32) {
	var allocation gtkAllocation
	var baseline int32
	a.allocatedSize(w, &allocation, &baseline)
	return allocation.width, allocation.height
}

// ParentWindowFocus gives the focus to the GdkWindow around w, if there is one.
func (a *API) ParentWindowFocus(w ID) {
	if window := a.parentWindow(w); window != 0 {
		a.focusWindow(window, 0) // GDK_CURRENT_TIME
	}
}

// OnDestroy is the signal destroy.
func (a *API) OnDestroy(w ID, fn func()) { a.g.Connect(w, "destroy", func(uintptr) { fn() }) }

func (a *API) BoxPackStart(box, child ID)           { a.packStart(box, child, 1, 1, 0) }
func (a *API) FixedPut(fixed, child ID, x, y int32) { a.fixedPut(fixed, child, x, y) }

func (a *API) FixedMove(fixed, child ID, x, y int32) { a.fixedMove(fixed, child, x, y) }

// FixedBounds reads the child properties, which are current even before the next GTK allocation.
func (a *API) FixedBounds(fixed, child ID) (x, y, width, height int32) {
	const typeInt = 6 << 2 // G_TYPE_INT
	var v gValue
	a.valueInit(&v, typeInt)
	defer a.valueUnset(&v)
	a.childProperty(fixed, child, "x", &v)
	x = a.valueInt(&v)
	a.childProperty(fixed, child, "y", &v)
	y = a.valueInt(&v)
	a.getSizeRequest(child, &width, &height)
	if width < 0 || height < 0 {
		w, h := a.WidgetAllocatedSize(child)
		if width < 0 {
			width = w
		}
		if height < 0 {
			height = h
		}
	}
	return
}

func (a *API) ContainerAdd(container, child ID)    { a.add(container, child) }
func (a *API) ContainerRemove(container, child ID) { a.remove(container, child) }

// NewVerticalBox makes a GtkBox without spacing.
func (a *API) NewVerticalBox() ID { return a.g.RefSink(a.boxNew(1, 0)) }

// NewApplicationWindow makes a window. GTK holds a reference too, until the window is destroyed.
func (a *API) NewApplicationWindow(app ID, title string) ID {
	window := a.Ref(a.appWindowNew(app))
	a.windowTitle(window, title)
	return window
}

func (a *API) ApplicationWindowID(window ID) uint32 { return a.appWindowID(window) }
func (a *API) WindowApplication(window ID) ID       { return a.windowApplication(window) }

// OnButton is button-press-event or button-release-event. fn says whether GTK stops there.
func (a *API) OnButton(w ID, pressed bool, fn func(ButtonEvent) bool) {
	signal := "button-release-event"
	if pressed {
		signal = "button-press-event"
	}
	a.g.ConnectEvent(w, signal, func(_ uintptr, p unsafe.Pointer) int32 {
		event := uintptr(p)
		var e ButtonEvent
		a.eventButton(event, &e.Button)
		a.eventCoords(event, &e.X, &e.Y)
		a.eventState(event, &e.State)
		var count uint32
		if a.eventClickCount(event, &count) != 0 {
			e.ClickCount = &count
		}
		return gboolean(fn(e))
	})
}

// OnDragDataReceived calls fn with the data, borrowed, and the number of the target.
func (a *API) OnDragDataReceived(w ID, fn func(data ID, info uint32)) {
	a.connect(w, "drag-data-received", a.trampolines.dragData, dragDataFunc(fn))
}

func (a *API) OnDragMotion(w ID, fn func(x, y int32) bool) {
	a.connect(w, "drag-motion", a.trampolines.dragMotion, dragMotionFunc(fn))
}

func (a *API) OnDragDrop(w ID, fn func(context ID, x, y int32, time uint32) bool) {
	a.connect(w, "drag-drop", a.trampolines.dragDrop, dragDropFunc(fn))
}

func (a *API) OnDragLeave(w ID, fn func()) {
	a.connect(w, "drag-leave", a.trampolines.dragLeave, dragLeaveFunc(fn))
}

// DropFinish is gdk_drop_finish.
func (a *API) DropFinish(context ID, success bool, time uint32) {
	a.dropFinish(context, gboolean(success), time)
}

// SelectionURIs are the addresses in the data of a drag.
func (a *API) SelectionURIs(data ID) []string {
	list := a.selectionURIs(data)
	if list == nil {
		return nil
	}
	defer a.strfreev(list)
	var uris []string
	for i := 0; ; i++ {
		uri, ok := str(*(**byte)(unsafe.Add(unsafe.Pointer(list), uintptr(i)*unsafe.Sizeof(list))))
		if !ok {
			return uris
		}
		uris = append(uris, uri)
	}
}

// X11.

type x11Functions struct {
	displayType   func() uintptr
	xDisplay      func(display ID) uintptr
	foreignWindow func(display ID, window uintptr) ID
	attributes    func(display, window uintptr, attributes *xWindowAttributes) int32
	createWindow  func(display, parent uintptr, x, y int32, width, height, border uint32, borderPixel, background uintptr) uintptr
	mapWindow     func(display, window uintptr) int32
	unmapWindow   func(display, window uintptr) int32
	destroyWindow func(display, window uintptr) int32
}

type xWindowAttributes struct {
	x, y, width, height, borderWidth, depth          int32
	visual, root                                     uintptr
	class, bitGravity, winGravity, backingStore      int32
	backingPlanes, backingPixel                      uintptr
	saveUnder                                        int32
	colormap                                         uintptr
	mapInstalled, mapState                           int32
	allEventMasks, yourEventMask, doNotPropagateMask uintptr
	overrideRedirect                                 int32
	screen                                           *xScreen
}

type xScreen struct {
	extData, display, root         uintptr
	width, height, mwidth, mheight int32
	// The rest is not read.
}

var loadX11 = sync.OnceValues(func() (x11Functions, error) {
	var f x11Functions
	if err := gobject.Bind("libgdk-3.so.0", map[string]any{
		"gdk_x11_display_get_type":               &f.displayType,
		"gdk_x11_display_get_xdisplay":           &f.xDisplay,
		"gdk_x11_window_foreign_new_for_display": &f.foreignWindow,
	}); err != nil {
		return f, fmt.Errorf("the web view needs GDK with X11: %w", err)
	}
	symbols := map[string]any{
		"XGetWindowAttributes": &f.attributes,
		"XCreateSimpleWindow":  &f.createWindow,
		"XMapWindow":           &f.mapWindow,
		"XUnmapWindow":         &f.unmapWindow,
		"XDestroyWindow":       &f.destroyWindow,
	}
	err := gobject.Bind("libX11.so.6", symbols)
	if err != nil && gobject.Bind("libX11.so", symbols) != nil {
		return f, fmt.Errorf("the web view needs Xlib: %w", err)
	}
	return f, nil
})

// X11Open loads Xlib. No other X11 method may be called before it has succeeded.
func (a *API) X11Open() (err error) {
	a.x11, err = loadX11()
	return err
}

// X11Display returns the default GdkDisplay and its Xlib display, or false if there is none or it is not one
// of X11.
func (a *API) X11Display() (display ID, xdisplay uintptr, ok bool) {
	display = a.displayDefault()
	if display == 0 || a.isA(display, a.x11.displayType()) == 0 {
		return 0, 0, false
	}
	return display, a.x11.xDisplay(display), true
}

// X11WindowGeometry is XGetWindowAttributes.
func (a *API) X11WindowGeometry(xdisplay, window uintptr) (WindowGeometry, bool) {
	var w xWindowAttributes
	if a.x11.attributes(xdisplay, window, &w) == 0 {
		return WindowGeometry{}, false
	}
	g := WindowGeometry{X: w.x, Y: w.y, Width: w.width, Height: w.height}
	if w.screen != nil {
		g.ScreenWidth, g.ScreenMillis = w.screen.width, w.screen.mwidth
	}
	return g, true
}

func (a *API) X11CreateWindow(xdisplay, parent uintptr, x, y int32, width, height uint32) uintptr {
	return a.x11.createWindow(xdisplay, parent, x, y, width, height, 0, 0, 0)
}
func (a *API) X11MapWindow(xdisplay, window uintptr)     { a.x11.mapWindow(xdisplay, window) }
func (a *API) X11UnmapWindow(xdisplay, window uintptr)   { a.x11.unmapWindow(xdisplay, window) }
func (a *API) X11DestroyWindow(xdisplay, window uintptr) { a.x11.destroyWindow(xdisplay, window) }

// NewX11ForeignWindow wraps a window in a GdkWindow, or returns 0 if there is no such window.
func (a *API) NewX11ForeignWindow(display ID, window uintptr) ID {
	return a.x11.foreignWindow(display, window)
}

// NewToplevel makes a GtkWindow. GTK holds a reference too, until the window is destroyed.
func (a *API) NewToplevel() ID { return a.Ref(a.windowNew(0)) }

// OnRealize is the signal realize.
func (a *API) OnRealize(w ID, fn func()) { a.g.Connect(w, "realize", func(uintptr) { fn() }) }

// WidgetSetWindow takes over a reference to window.
func (a *API) WidgetSetWindow(w, window ID)     { a.setWindow(w, window) }
func (a *API) WidgetSetHasWindow(w ID, on bool) { a.setHasWindow(w, gboolean(on)) }
func (a *API) WidgetRealize(w ID)               { a.realize(w) }
func (a *API) WindowClose(window ID)            { a.windowClose(window) }
func (a *API) WindowMove(window ID, x, y int32) { a.windowMove(window, x, y) }

// WindowResize resizes the GdkWindow of a window, if it has one.
func (a *API) WindowResize(window ID, width, height int32) {
	if w := a.gdkWindow(window); w != 0 {
		a.resizeWindow(w, width, height)
	}
}

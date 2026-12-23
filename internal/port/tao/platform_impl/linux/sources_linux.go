//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux/x11"
	"github.com/ebitengine/purego"
)

// The X device stream has a private Display and a single reader. The
// XGenericEventCookie occupies the head of the 24-long XEvent union.
// Only XI_RawKeyPress/Release carry the raw event layout used below.
type rawInput struct {
	kind                 int32
	serial               uintptr
	send                 int32
	display              uintptr
	extension, eventType int32
	time                 uintptr
	device, source       int32
	detail               uint32
}

type cookie struct {
	kind                 int32
	serial               uintptr
	send                 int32
	display              uintptr
	extension, eventType int32
	number               uint32
	data                 *rawInput
}

// Other union variants contain arbitrary scalar data at the offset
// of cookie.data. Never let the garbage collector scan that word.
type xEvent [24]uintptr

func (e *xEvent) header() *cookie { return (*cookie)(unsafe.Pointer(e)) }

type xiMask struct {
	device, length int32
	bits           *byte
}

type pollFD struct {
	fd              int32
	events, revents int16
}

type deviceAPI struct {
	x11.Xlib
	event        xEvent
	opcode       int32
	query        func(uintptr, string, *int32, *int32, *int32) int32
	version      func(uintptr, *int32, *int32) int32
	pending      func(uintptr) int32
	poll         func(*pollFD, uintptr, int32) int32
	next         func(uintptr, *xEvent) int32
	filter       func(*xEvent, uintptr) int32
	get          func(uintptr, *cookie) int32
	free         func(uintptr, *cookie)
	selectEvents func(uintptr, uintptr, *xiMask, int32) int32
	stopped      <-chan struct{}
}

func (d *deviceAPI) OpenXlib() error         { return nil }
func (d *deviceAPI) OpenXInput2() error      { return nil }
func (d *deviceAPI) XCloseDisplay(p uintptr) { d.Xlib.XCloseDisplay(p) }
func (d *deviceAPI) XISelectEvents(display uintptr, root uint64, id int32, mask uint32) error {
	var event, failure int32
	major, minor := int32(2), int32(0)
	if d.query(display, "XInputExtension", &d.opcode, &event, &failure) == 0 || d.version(display, &major, &minor) != 0 || major < 2 {
		return errors.New("XInput2 unavailable")
	}
	bits := [4]byte{byte(mask), byte(mask >> 8), byte(mask >> 16), byte(mask >> 24)}
	if d.selectEvents(display, uintptr(root), &xiMask{id, 4, &bits[0]}, 1) != 0 {
		return errors.New("XISelectEvents failed")
	}
	return nil
}

func (d *deviceAPI) XNextEvent(p uintptr) (RawXEvent, bool) {
	// A bounded poll keeps shutdown on the reader. Never close a display
	// from a different goroutine while XNextEvent is blocked.
	fd := pollFD{fd: d.XConnectionNumber(p), events: 1}
	for {
		select {
		case <-d.stopped:
			return RawXEvent{}, false
		default:
		}
		if d.pending(p) > 0 {
			break
		}
		if d.poll(&fd, 1, 100) > 0 && fd.revents&0x38 != 0 {
			return RawXEvent{}, false
		}
	}
	d.next(p, &d.event)
	return RawXEvent{Type: d.event.header().kind, Window: uint64(*(*uintptr)(unsafe.Pointer(&d.event.header().extension))), EvType: d.event.header().eventType}, true
}

func (d *deviceAPI) XFilterEvent(_ RawXEvent, w uint64) bool {
	return d.filter(&d.event, uintptr(w)) != 0
}

func (d *deviceAPI) XGetEventData(p uintptr, e *RawXEvent) bool {
	if d.event.header().extension != d.opcode || d.get(p, d.event.header()) == 0 {
		return false
	}
	if e.EvType == x11.XIRawKeyPress || e.EvType == x11.XIRawKeyRelease {
		if d.event.header().data == nil {
			d.free(p, d.event.header())
			return false
		}
		e.Detail = d.event.header().data.detail
	}
	return true
}

func (d *deviceAPI) XFreeEventData(p uintptr, _ *RawXEvent) { d.free(p, d.event.header()) }

var loadDevice = sync.OnceValue(func() *deviceAPI {
	x, err := x11.DefaultLoader().OpenXlib()
	if err != nil {
		return nil
	}
	d := &deviceAPI{Xlib: x}
	const lib = "libXi.so.6"
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	for name, out := range map[string]any{"XQueryExtension": &d.query, "XIQueryVersion": &d.version, "XPending": &d.pending, "poll": &d.poll, "XNextEvent": &d.next, "XFilterEvent": &d.filter, "XGetEventData": &d.get, "XFreeEventData": &d.free, "XISelectEvents": &d.selectEvents} {
		if registerSym(out, h, lib, name) != nil {
			_ = purego.Dlclose(h)
			return nil
		}
	}
	return d
})

// GIO dispatches subscriptions on the thread-default context of the
// subscribing thread. Only copied values cross into the request FIFO.
type busAPI struct {
	get            func(int32, uintptr, *uintptr) uintptr
	cancellable    func() uintptr
	cancel         func(uintptr)
	closed         func(uintptr) int32
	call           func(uintptr, string, string, string, string, uintptr, uintptr, int32, int32, uintptr, *uintptr) uintptr
	subscribe      func(uintptr, string, string, string, string, uintptr, int32, uintptr, uintptr, uintptr) uint32
	unsubscribe    func(uintptr, uint32)
	tuple          func(*uintptr, uintptr) uintptr
	str            func(string) uintptr
	sink           func(uintptr) uintptr
	child          func(uintptr, uintptr) uintptr
	kind           func(uintptr) string
	value          func(uintptr) uint32
	text           func(uintptr, uintptr) string
	release        func(uintptr)
	signal, remove uintptr
}

type busSession struct {
	api     *busAPI
	g       *gtkAPI
	conn    uintptr
	sub     uint32
	stopped <-chan struct{}
	once    sync.Once
}

var subscriptions sync.Map
var nextSubscription atomic.Uintptr

func (b *busAPI) number(v uintptr) (uint32, error) {
	for depth := 0; depth < 4; depth++ {
		switch b.kind(v) {
		case "u":
			return b.value(v), nil
		case "v", "(v)":
			v = b.child(v, 0)
			defer b.release(v)
		default:
			return 0, errors.New("invalid portal color scheme")
		}
	}
	return 0, errors.New("nested portal variants")
}

func (b *busAPI) changed(_, _, _, _, _, params, token uintptr) {
	defer func() { _ = recover() }()
	fn, ok := subscriptions.Load(token)
	if !ok || b.kind(params) != "(ssv)" {
		return
	}
	ns, key, val := b.child(params, 0), b.child(params, 1), b.child(params, 2)
	defer b.release(ns)
	defer b.release(key)
	defer b.release(val)
	if n, err := b.number(val); err == nil {
		fn.(func(DBusSettingChanged))(DBusSettingChanged{Namespace: b.text(ns, 0), Key: b.text(key, 0), Value: n})
	}
}

func (s *busSession) CallRead(dest, path, iface, method, ns, key string, timeout time.Duration) (uint32, error) {
	b := s.api
	args := [2]uintptr{b.str(ns), b.str(key)}
	params := b.sink(b.tuple(&args[0], 2))
	defer b.release(params)
	var fail uintptr
	answer := b.call(s.conn, dest, path, iface, method, params, 0, 0, int32(timeout.Milliseconds()), 0, &fail)
	if fail != 0 {
		s.g.GErrorFree(fail)
	}
	if answer == 0 {
		return 0, errors.New("portal read failed")
	}
	defer b.release(answer)
	return b.number(answer)
}

func (s *busSession) AddSignalMatch(iface, name string, handler func(DBusSettingChanged)) error {
	id := nextSubscription.Add(1)
	subscriptions.Store(id, handler)
	s.sub = s.api.subscribe(s.conn, PortalBusName, iface, name, PortalObjectPath, 0, 0, s.api.signal, id, s.api.remove)
	if s.sub == 0 {
		subscriptions.Delete(id)
		return errors.New("portal subscription failed")
	}
	return nil
}

func (s *busSession) Process(timeout time.Duration) error {
	select {
	case <-s.stopped:
		return errors.New("GTK loop closed")
	case <-time.After(timeout):
	}
	if s.api.closed(s.conn) != 0 {
		return errors.New("session bus closed")
	}
	return nil
}

func (s *busSession) Close() error {
	s.once.Do(func() {
		if s.sub != 0 {
			s.api.unsubscribe(s.conn, s.sub)
		}
		s.g.GObjectUnref(s.conn)
	})
	return nil
}

func loadPortal(h uintptr) *busAPI {
	b := new(busAPI)
	for name, out := range map[string]any{
		"g_bus_get_sync": &b.get, "g_cancellable_new": &b.cancellable, "g_cancellable_cancel": &b.cancel,
		"g_dbus_connection_call_sync": &b.call, "g_dbus_connection_signal_subscribe": &b.subscribe,
		"g_dbus_connection_signal_unsubscribe": &b.unsubscribe, "g_dbus_connection_is_closed": &b.closed,
		"g_variant_new_tuple": &b.tuple, "g_variant_new_string": &b.str, "g_variant_ref_sink": &b.sink,
		"g_variant_get_type_string": &b.kind, "g_variant_get_child_value": &b.child,
		"g_variant_get_uint32": &b.value, "g_variant_get_string": &b.text, "g_variant_unref": &b.release,
	} {
		if registerSym(out, h, "libgio-2.0", name) != nil {
			return nil
		}
	}
	b.signal = purego.NewCallback(b.changed)
	b.remove = purego.NewCallback(func(id uintptr) { subscriptions.Delete(id) })
	return b
}

func initSources(g *gtkAPI, b *busAPI) {
	stop := make(chan struct{})
	g.stop = func() { close(stop) }
	if b != nil {
		g.portal = func() (DBusSessionConn, error) {
			c := b.cancellable()
			done := make(chan struct{})
			timer := time.AfterFunc(PortalCallTimeout, func() { b.cancel(c); close(done) })
			var fail uintptr
			conn := b.get(2, c, &fail)
			if !timer.Stop() {
				<-done
			}
			g.GObjectUnref(c)
			if fail != 0 {
				g.GErrorFree(fail)
			}
			if conn == 0 {
				return nil, ErrNoDBusSession
			}
			return &busSession{api: b, g: g, conn: conn, stopped: stop}, nil
		}
	}
	g.deviceFactory = func() XInputDeviceSys {
		if api := loadDevice(); api != nil {
			d := *api
			d.stopped = stop
			return &d
		}
		return nil
	}
}

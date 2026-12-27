// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package gobject binds GObject references and GLib sources for GTK owners.
// Widgets are used on GTK's thread. IdleFull may be posted from any thread.
// Native code retains integer tokens only, never Go pointers.
package gobject

import (
	"log/slog"
	"runtime/debug"
	"sync"
	"unsafe"
)

type API struct {
	Ref, RefSink                                                 func(uintptr) uintptr
	Unref                                                        func(uintptr)
	Disconnect                                                   func(uintptr, uintptr)
	connect                                                      func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	idle                                                         func(int32, uintptr, uintptr, uintptr) uint32
	remove                                                       func(uint32) int32
	simple, pointer, event, childEvent, source, destroy, closure uintptr
}

type table struct {
	sync.Mutex
	next    uintptr
	entries map[uintptr]any
}

func (t *table) add(fn any) uintptr {
	t.Lock()
	defer t.Unlock()
	if t.entries == nil {
		t.entries = make(map[uintptr]any)
	}
	for {
		t.next++
		if _, ok := t.entries[t.next]; t.next != 0 && !ok {
			break
		}
	}
	t.entries[t.next] = fn
	return t.next
}
func (t *table) get(k uintptr) any { t.Lock(); defer t.Unlock(); return t.entries[k] }
func (t *table) drop(k uintptr)    { t.Lock(); delete(t.entries, k); t.Unlock() }

var slots table

func guard() {
	if v := recover(); v != nil {
		slog.Error("GTK callback panicked", "panic", v, "stack", string(debug.Stack()))
	}
}
func simple(obj, key uintptr) {
	defer guard()
	if f, ok := slots.get(key).(func(uintptr)); ok {
		f(obj)
	}
}
func pointer(obj uintptr, p unsafe.Pointer, key uintptr) {
	defer guard()
	if f, ok := slots.get(key).(func(uintptr, unsafe.Pointer)); ok {
		f(obj, p)
	}
}
func event(obj uintptr, p unsafe.Pointer, key uintptr) int32 {
	defer guard()
	if f, ok := slots.get(key).(func(uintptr, unsafe.Pointer) int32); ok {
		return f(obj, p)
	}
	return 0
}
func childEvent(obj, child uintptr, p unsafe.Pointer, key uintptr) int32 {
	defer guard()
	if f, ok := slots.get(key).(func(uintptr, uintptr, unsafe.Pointer) int32); ok {
		return f(obj, child, p)
	}
	return 0
}

func source(key uintptr) int32 {
	defer guard()
	if f, ok := slots.get(key).(func() bool); ok && f() {
		return 1
	}
	return 0
}
func destroy(key uintptr)    { defer guard(); slots.drop(key) }
func closure(key, _ uintptr) { defer guard(); slots.drop(key) }
func (a *API) signal(obj uintptr, name string, trampoline uintptr, fn any) uintptr {
	key := slots.add(fn)
	id := a.connect(obj, name, trampoline, key, a.closure, 0)
	if id == 0 {
		slots.drop(key)
	}
	return id
}
func (a *API) Connect(obj uintptr, name string, fn func(uintptr)) uintptr {
	return a.signal(obj, name, a.simple, fn)
}
func (a *API) ConnectPointer(obj uintptr, name string, fn func(uintptr, unsafe.Pointer)) uintptr {
	return a.signal(obj, name, a.pointer, fn)
}
func (a *API) ConnectEvent(obj uintptr, name string, fn func(uintptr, unsafe.Pointer) int32) uintptr {
	return a.signal(obj, name, a.event, fn)
}

// ConnectChildEvent handles GtkOverlay::get-child-position. The rectangle is borrowed during fn.
func (a *API) ConnectChildEvent(obj uintptr, name string, fn func(uintptr, uintptr, unsafe.Pointer) int32) uintptr {
	return a.signal(obj, name, a.childEvent, fn)
}
func (a *API) Idle(fn func() bool) uint32 { return a.IdleFull(200, fn) }
func (a *API) IdleFull(priority int32, fn func() bool) uint32 {
	key := slots.add(fn)
	id := a.idle(priority, a.source, key, a.destroy)
	if id == 0 {
		slots.drop(key)
	}
	return id
}
func (a *API) RemoveSource(id uint32) bool { return a.remove(id) != 0 }

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"log/slog"
	"runtime/debug"
	"sync"
)

// table holds the Go side of what native code keeps, under a number that is never 0.
type table struct {
	sync.Mutex
	next    uintptr
	entries map[uintptr]any
}

func (t *table) add(fn any) uintptr {
	t.Lock()
	defer t.Unlock()
	if t.entries == nil {
		t.entries = map[uintptr]any{}
	}
	for {
		t.next++
		if _, taken := t.entries[t.next]; t.next != 0 && !taken {
			break
		}
	}
	t.entries[t.next] = fn
	return t.next
}

func (t *table) get(key uintptr) any {
	t.Lock()
	defer t.Unlock()
	return t.entries[key]
}

func (t *table) drop(key uintptr) {
	t.Lock()
	defer t.Unlock()
	delete(t.entries, key)
}

// take is get and drop, for what is called once.
func (t *table) take(key uintptr) any {
	t.Lock()
	defer t.Unlock()
	fn := t.entries[key]
	delete(t.entries, key)
	return fn
}

var slots table

func guard(name string) {
	if r := recover(); r != nil {
		slog.Error("wry: panic in a callback of WebKitGTK", "callback", name, "panic", r, "stack", string(debug.Stack()))
	}
}

func gboolean(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// The trampolines, one per signature that package gobject does not have. The last argument of a signal is
// the key of its slot.

type (
	loadChangedFunc  func(event int)
	loadFailedFunc   func(uri string, e *Error)
	createFunc       func(action ID) ID
	decidePolicyFunc func(decision ID, kind int) bool
	createViewFunc   func() ID
	inspectorFunc    func() bool
	dragDataFunc     func(data ID, info uint32)
	dragMotionFunc   func(x, y int32) bool
	dragDropFunc     func(context ID, x, y int32, time uint32) bool
	dragLeaveFunc    func()
	schemeFunc       func(request ID)
	disposedFunc     func()
	asyncFunc        func(source, result ID)
)

func onLoadChanged(_ uintptr, event int32, key uintptr) {
	defer guard("load-changed")
	if fn, ok := slots.get(key).(loadChangedFunc); ok {
		fn(int(event))
	}
}

// onLoadFailed is never "handled", so WebKitGTK shows its own page about the error, as in Tauri.
func onLoadFailed(_ uintptr, _ int32, uri *byte, e *gError, key uintptr) int32 {
	defer guard("load-failed")
	if fn, ok := slots.get(key).(loadFailedFunc); ok {
		address, _ := str(uri)
		fn(address, readError(e))
	}
	return 0
}

func onCreate(_, action, key uintptr) (view uintptr) {
	defer guard("create")
	if fn, ok := slots.get(key).(createFunc); ok {
		return fn(action)
	}
	return 0
}

func onDecidePolicy(_, decision uintptr, kind int32, key uintptr) int32 {
	defer guard("decide-policy")
	if fn, ok := slots.get(key).(decidePolicyFunc); ok {
		return gboolean(fn(decision, int(kind)))
	}
	return 0
}

func onCreateWebView(_, key uintptr) uintptr {
	defer guard("create-web-view")
	if fn, ok := slots.get(key).(createViewFunc); ok {
		return fn()
	}
	return 0
}

func onBringToFront(_, key uintptr) int32 {
	defer guard("bring-to-front")
	if fn, ok := slots.get(key).(inspectorFunc); ok {
		return gboolean(fn())
	}
	return 0
}

func onDragDataReceived(_, _ uintptr, _, _ int32, data uintptr, info, _ uint32, key uintptr) {
	defer guard("drag-data-received")
	if fn, ok := slots.get(key).(dragDataFunc); ok {
		fn(data, info)
	}
}

func onDragMotion(_, _ uintptr, x, y int32, _ uint32, key uintptr) int32 {
	defer guard("drag-motion")
	if fn, ok := slots.get(key).(dragMotionFunc); ok {
		return gboolean(fn(x, y))
	}
	return 0
}

func onDragDrop(_, context uintptr, x, y int32, time uint32, key uintptr) int32 {
	defer guard("drag-drop")
	if fn, ok := slots.get(key).(dragDropFunc); ok {
		return gboolean(fn(context, x, y, time))
	}
	return 0
}

func onDragLeave(_, _ uintptr, _ uint32, key uintptr) {
	defer guard("drag-leave")
	if fn, ok := slots.get(key).(dragLeaveFunc); ok {
		fn()
	}
}

func onScheme(request, key uintptr) {
	defer guard("custom protocol")
	if fn, ok := slots.get(key).(schemeFunc); ok {
		fn(request)
	}
}

// onDisposed is a GWeakNotify, which comes once.
func onDisposed(key, _ uintptr) {
	defer guard("disposed")
	if fn, ok := slots.take(key).(disposedFunc); ok {
		fn()
	}
}

// onAsync is a GAsyncReadyCallback, which comes once.
func onAsync(source, result, key uintptr) {
	defer guard("asynchronous result")
	if fn, ok := slots.take(key).(asyncFunc); ok {
		fn(source, result)
	}
}

// onDropped is a GClosureNotify, and a GDestroyNotify, which passes one argument less.
func onDropped(key, _ uintptr) {
	defer guard("destroy notify")
	slots.drop(key)
}

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"log/slog"
	"testing"
)

func TestTable(t *testing.T) {
	var s table
	s.next = ^uintptr(0) - 1
	first, second := s.add("a"), s.add("b") // over the end, never 0
	if first == 0 || second == 0 || first == second {
		t.Fatal(first, second)
	}
	s.next = first - 1
	if third := s.add("c"); third == first || third == second || third == 0 {
		t.Errorf("%d is taken", third)
	}
	if s.get(first) != "a" || s.take(first) != "a" || s.get(first) != nil || s.take(first) != nil {
		t.Error("an entry is there once")
	}
	s.drop(second)
	if s.get(second) != nil {
		t.Error("dropped")
	}
}

// Every trampoline passes its arguments on, answers "not handled" for a key that has gone, and keeps a panic
// inside.
func TestTrampolines(t *testing.T) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	defer slog.SetDefault(old)

	calls := 0
	check := func(ok bool) {
		calls++
		if !ok {
			t.Error("wrong arguments")
		}
	}
	for name, c := range map[string]struct {
		fn, panics any
		call       func(key uintptr) uintptr
	}{
		"load-changed": {loadChangedFunc(func(e int) { check(e == 2) }), loadChangedFunc(func(int) { panic(1) }),
			func(k uintptr) uintptr { onLoadChanged(1, 2, k); return 0 }},
		"load-failed": {loadFailedFunc(func(uri string, e *Error) { check(uri == "u" && *e == Error{Domain: 1, Code: 2, Message: "m"}) }), loadFailedFunc(func(string, *Error) { panic(1) }),
			func(k uintptr) uintptr {
				return uintptr(onLoadFailed(1, 2, &[]byte("u\x00")[0], &gError{1, 2, &[]byte("m\x00")[0]}, k))
			}},
		"create": {createFunc(func(a ID) ID { check(a == 2); return 1 }), createFunc(func(ID) ID { panic(1) }),
			func(k uintptr) uintptr { return onCreate(1, 2, k) }},
		"decide-policy": {decidePolicyFunc(func(d ID, kind int) bool { check(d == 2 && kind == 3); return true }), decidePolicyFunc(func(ID, int) bool { panic(1) }),
			func(k uintptr) uintptr { return uintptr(onDecidePolicy(1, 2, 3, k)) }},
		"create-web-view": {createViewFunc(func() ID { check(true); return 1 }), createViewFunc(func() ID { panic(1) }),
			func(k uintptr) uintptr { return onCreateWebView(1, k) }},
		"bring-to-front": {inspectorFunc(func() bool { check(true); return true }), inspectorFunc(func() bool { panic(1) }),
			func(k uintptr) uintptr { return uintptr(onBringToFront(1, k)) }},
		"drag-data-received": {dragDataFunc(func(d ID, info uint32) { check(d == 5 && info == 6) }), dragDataFunc(func(ID, uint32) { panic(1) }),
			func(k uintptr) uintptr { onDragDataReceived(1, 2, 3, 4, 5, 6, 7, k); return 0 }},
		"drag-motion": {dragMotionFunc(func(x, y int32) bool { check(x == 3 && y == -4); return true }), dragMotionFunc(func(_, _ int32) bool { panic(1) }),
			func(k uintptr) uintptr { return uintptr(onDragMotion(1, 2, 3, -4, 5, k)) }},
		"drag-drop": {dragDropFunc(func(c ID, x, y int32, time uint32) bool { check(c == 2 && x == 3 && y == 4 && time == 5); return true }), dragDropFunc(func(ID, int32, int32, uint32) bool { panic(1) }),
			func(k uintptr) uintptr { return uintptr(onDragDrop(1, 2, 3, 4, 5, k)) }},
		"drag-leave": {dragLeaveFunc(func() { check(true) }), dragLeaveFunc(func() { panic(1) }),
			func(k uintptr) uintptr { onDragLeave(1, 2, 3, k); return 0 }},
		"scheme": {schemeFunc(func(r ID) { check(r == 1) }), schemeFunc(func(ID) { panic(1) }),
			func(k uintptr) uintptr { onScheme(1, k); return 0 }},
		"disposed": {disposedFunc(func() { check(true) }), disposedFunc(func() { panic(1) }),
			func(k uintptr) uintptr { onDisposed(k, 1); return 0 }},
		"async": {asyncFunc(func(s, r ID) { check(s == 1 && r == 2) }), asyncFunc(func(_, _ ID) { panic(1) }),
			func(k uintptr) uintptr { onAsync(1, 2, k); return 0 }},
	} {
		calls = 0
		key := slots.add(c.fn)
		c.call(key)
		if calls != 1 {
			t.Errorf("%s: %d calls", name, calls)
		}
		once := slots.get(key) == nil
		if want := name == "disposed" || name == "async"; once != want {
			t.Errorf("%s: gone after the call: %v", name, once)
		}
		onDropped(key, 0)
		if got := c.call(key); got != 0 || calls != 1 {
			t.Errorf("%s: a dropped slot answers %d", name, got)
		}
		key = slots.add(c.panics)
		if got := c.call(key); got != 0 {
			t.Errorf("%s: a panic answers %d", name, got)
		}
		onDropped(key, 0)
	}
	if len(slots.entries) != 0 {
		t.Error(slots.entries)
	}
}

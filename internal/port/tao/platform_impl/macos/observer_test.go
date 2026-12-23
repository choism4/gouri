// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package macos

import (
	"math"
	"slices"
	"testing"
)

// Exercise the actual CF call sites with no framework, run loop or application.
func TestLoopRegistration(t *testing.T) {
	var calls []int
	a := &cfAPI{main: func() uintptr { return 8 }, common: 9, observer: 10, timer: 11, source: 12}
	a.createObserver = func(alloc, flags uintptr, repeat uint8, priority int, callback uintptr, ctx *[5]uintptr) uintptr {
		if alloc != 0 || repeat != 1 || callback != 10 || *ctx != [5]uintptr{} {
			t.Fatal("observer context")
		}
		if flags == 64 && priority == math.MinInt {
			return 1
		}
		if flags == 160 && priority == math.MaxInt {
			return 2
		}
		t.Fatal(flags, priority)
		return 0
	}
	a.createTimer = func(alloc uintptr, fire, interval float64, flags uintptr, order int, callback, info uintptr) uintptr {
		if alloc != 0 || fire != math.MaxFloat64 || interval != 1e-7 || flags != 0 || order != 0 || callback != 11 || info != 0 {
			t.Fatal("timer arguments")
		}
		return 3
	}
	a.createSource = func(alloc uintptr, order int, ctx *[10]uintptr) uintptr {
		if alloc != 0 || order != math.MaxInt-1 || *ctx != [10]uintptr{9: 12} {
			t.Fatal("source context")
		}
		return 4
	}
	add := func(loop, ref, mode uintptr) {
		if loop != 8 || mode != 9 {
			t.Fatal(loop, mode)
		}
		calls = append(calls, int(ref))
	}
	a.addTimer = add
	a.addObserver = add
	a.addSource = add
	invalidate := func(ref uintptr) { calls = append(calls, -int(ref)) }
	a.invalidateTimer = invalidate
	a.invalidateObserver = invalidate
	a.invalidateSource = invalidate
	a.release = func(ref uintptr) { calls = append(calls, 10+int(ref)) }
	n := &runLoop{cfAPI: a}
	if err := n.setupObservers(); err != nil {
		t.Fatal(err)
	}
	if err := n.setupTimer(); err != nil {
		t.Fatal(err)
	}
	n.releaseSource(n.newSource())
	n.disposeCF()
	if !slices.Equal(calls, []int{1, 2, 3, 4, -4, 14, -3, 13, -1, 11, -2, 12}) {
		t.Fatal(calls)
	}
	calls = nil
	a.createObserver = func(_, _ uintptr, _ uint8, order int, _ uintptr, _ *[5]uintptr) uintptr {
		if order == math.MinInt {
			return 1
		}
		return 0
	}
	n = &runLoop{cfAPI: a}
	if n.setupObservers() == nil {
		t.Fatal("failed observer ignored")
	}
	n.disposeCF()
	if !slices.Equal(calls, []int{1, -1, 11}) {
		t.Fatal(calls)
	}
}

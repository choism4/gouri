// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation. Upstream gives Windows the address of the tray data and of what an update brings,
// and trusts every message that has one. Here Windows gets numbers.

package windows

import "sync"

// given has everything that a window or a message under way knows by number. No number is used twice, so
// one that comes late or from someone else leads nowhere. The lock is never held during a system call.
var given struct {
	sync.Mutex
	last   uintptr
	values map[uintptr]any
}

func give(value any) uintptr {
	given.Lock()
	defer given.Unlock()
	if given.values == nil {
		given.values = map[uintptr]any{}
	}
	given.last++
	given.values[given.last] = value
	return given.last
}

// look returns what number stands for, if it is a T.
func look[T any](number uintptr) (T, bool) {
	given.Lock()
	defer given.Unlock()
	value, ok := given.values[number].(T)
	return value, ok
}

// take is look, and ends the number.
func take[T any](number uintptr) (T, bool) {
	given.Lock()
	defer given.Unlock()
	value, ok := given.values[number].(T)
	if ok {
		delete(given.values, number)
	}
	return value, ok
}

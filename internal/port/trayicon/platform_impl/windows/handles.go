// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation. Upstream gives Windows the address of the tray data and of what an update brings,
// and trusts every message that has one. Here Windows gets numbers.

package windows

import (
	"slices"
	"sync"
)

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

// threadKey is a thread of one Sys.
type threadKey struct {
	sys    Sys
	thread uint32
}

func thisThread(sys Sys) threadKey { return threadKey{sys, sys.GetCurrentThreadId()} }

// creations has, for each thread, the numbers whose window is being made and has not got them yet, the
// last one at the end. The lock is never held during a system call.
var creations creationList

type creationList struct {
	sync.Mutex
	numbers map[threadKey][]uintptr
}

func (c *creationList) set(key threadKey, numbers []uintptr) {
	if len(numbers) == 0 {
		delete(c.numbers, key)
		return
	}
	c.numbers[key] = numbers
}

func beginCreation(sys Sys, number uintptr) {
	key := thisThread(sys)
	creations.Lock()
	defer creations.Unlock()
	if creations.numbers == nil {
		creations.numbers = map[threadKey][]uintptr{}
	}
	creations.numbers[key] = append(creations.numbers[key], number)
}

// takeCreation returns the number of the window that this thread is making, once, or 0.
func takeCreation(sys Sys) uintptr {
	key := thisThread(sys)
	creations.Lock()
	defer creations.Unlock()
	numbers := creations.numbers[key]
	if len(numbers) == 0 {
		return 0
	}
	number := numbers[len(numbers)-1]
	creations.set(key, numbers[:len(numbers)-1])
	return number
}

// endCreation forgets number if no window has taken it.
func endCreation(sys Sys, number uintptr) {
	key := thisThread(sys)
	creations.Lock()
	defer creations.Unlock()
	creations.set(key, slices.DeleteFunc(creations.numbers[key], func(n uintptr) bool { return n == number }))
}

// waiting has the icons that were closed on another thread while Windows took no message for their window.
// The next message for any tray icon of their own thread, or the next icon that is made there, ends them.
var waiting struct {
	sync.Mutex
	icons map[threadKey][]*TrayIcon
}

func wait(t *TrayIcon) {
	waiting.Lock()
	defer waiting.Unlock()
	if waiting.icons == nil {
		waiting.icons = map[threadKey][]*TrayIcon{}
	}
	key := threadKey{t.sys, t.thread}
	waiting.icons[key] = append(waiting.icons[key], t)
}

func settleWaiting(sys Sys) {
	key := thisThread(sys)
	waiting.Lock()
	icons := waiting.icons[key]
	delete(waiting.icons, key)
	waiting.Unlock()
	for _, t := range icons {
		t.lost() // if this thread has the number of one that ended
		t.userData.settle()
	}
}

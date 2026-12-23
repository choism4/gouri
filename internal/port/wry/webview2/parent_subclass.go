// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: the Box<ICoreWebView2Controller> whose address upstream gives to
// SetWindowSubclass as reference data. Here the data is a number, and this table has
// the controller for it.

package webview2

import "sync"

// subclassEntry is one box.
type subclassEntry struct {
	parent     *windowLife // watched, for the slot
	container  *windowLife // the window that follows the size of the parent
	controller Owned[Controller]
	sizes      uint // counts WM_SIZE, to notice a nested one
	// Boxes this one has replaced on the same parent. Upstream leaks them. They matter
	// when creation failed after the subclass was attached: such a web view has no
	// other owner and stays on its parent. So they are kept, with their controllers,
	// until the slot is emptied, and released together with the last one.
	replaced []*subclassEntry
}

var (
	subclassMu      sync.Mutex
	subclassLast    uintptr
	subclassEntries = map[uintptr]*subclassEntry{} // by reference data
)

// newSubclassEntry makes the box and its reference data.
func newSubclassEntry(parent, container *windowLife, controller Controller) uintptr {
	entry := &subclassEntry{
		parent:     parent.retain(),
		container:  container.retain(),
		controller: Retain(controller),
	}
	subclassMu.Lock()
	defer subclassMu.Unlock()
	subclassLast++
	subclassEntries[subclassLast] = entry
	return subclassLast
}

// installSubclassEntry records that the slot of the parent now has this data.
func installSubclassEntry(data uintptr) {
	subclassMu.Lock()
	defer subclassMu.Unlock()
	entry := subclassEntries[data]
	if entry == nil {
		return
	}
	if previous := entry.parent.slot; previous != 0 {
		entry.replaced = append(entry.replaced, subclassEntries[previous])
		delete(subclassEntries, previous)
	}
	entry.parent.slot = data
}

func lookupSubclassEntry(data uintptr) *subclassEntry {
	subclassMu.Lock()
	defer subclassMu.Unlock()
	return subclassEntries[data]
}

// dropSubclassEntry drops the box, if it still exists. Messages that still come with
// this data are only forwarded from now on.
func dropSubclassEntry(data uintptr) {
	subclassMu.Lock()
	entry := subclassEntries[data]
	if entry != nil {
		delete(subclassEntries, data)
		if entry.parent.slot == data {
			entry.parent.slot = 0
		}
	}
	subclassMu.Unlock()
	if entry != nil {
		entry.release()
	}
}

func (e *subclassEntry) release() {
	e.controller.Release()
	e.container.unwatch()
	e.parent.unwatch()
	for _, replaced := range e.replaced {
		replaced.release()
	}
}

// Copyright 2018-2023 the Deno authors. All rights reserved. MIT license.
// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/resources/mod.rs.

// Package resources implements Tauri's concurrent resource table and plugin close logic.
package resources

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"sync"
)

// ResourceId mirrors tauri::resources::ResourceId (u32).
type ResourceId = uint32

// Resource mirrors tauri::resources::Resource.
//
// Ownership and closing contract (Go has no Arc::drop destructor):
//   - A Resource stored in a ResourceTable is owned by the table until removed.
//   - ResourceTable.Close(rid) removes the entry and invokes Close() once on
//     that resource (outside the table lock so Close() may touch the table).
//   - ResourceTable.CloseAll() releases each entry with DropResource or Close.
//   - ResourceTable.Take / TakeAny remove and return the resource WITHOUT
//     calling Close(); the caller becomes responsible for calling Close().
//   - ResourceTable.Clear() removes all entries WITHOUT calling Close()
//     (matching upstream ResourceTable::clear).
//   - Callers holding a value returned by Get / GetAny must not close it unless
//     they also removed it via Take / TakeAny or own the lifetime externally.
type Resource interface {
	// ResourceName returns a string representation of the resource (defaulting
	// to the Go type name when empty).
	ResourceName() string
	// Close performs resource-specific cleanup after removal from the table.
	Close()
}

// BadResourceIdError mirrors tauri::Error::BadResourceId.
type BadResourceIdError struct {
	ID ResourceId
}

func (e *BadResourceIdError) Error() string {
	return fmt.Sprintf("The resource id %d is invalid.", e.ID)
}

// ResourceEntry is an (id, name) snapshot entry returned by ResourceTable.Names.
type ResourceEntry struct {
	ID   ResourceId
	Name string
}

// ResourceTable mirrors tauri::resources::ResourceTable.
//
// Unlike Rust's single-threaded `&mut self` methods (which Tauri wraps in a
// Mutex per app/window/webview), ResourceTable guards its map with a
// sync.RWMutex so concurrent Add/Get/Take/Close/CloseAll calls are race-free.
type ResourceTable struct {
	mu    sync.RWMutex
	index map[ResourceId]Resource
}

// NewTable returns an initialized empty ResourceTable.
func NewTable() *ResourceTable {
	return &ResourceTable{index: make(map[ResourceId]Resource)}
}

func (t *ResourceTable) ensureInitLocked() {
	if t.index == nil {
		t.index = make(map[ResourceId]Resource)
	}
}

func newRandomRID() ResourceId {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic(fmt.Sprintf("failed to get random bytes: %v", err))
	}
	return binary.NativeEndian.Uint32(buf[:])
}

func resourceDisplayName(r Resource) string {
	if r == nil {
		return ""
	}
	if n := r.ResourceName(); n != "" {
		return n
	}
	return reflect.TypeOf(r).String()
}

// Add inserts resource into the table under a fresh random ResourceId,
// matching ResourceTable::add / add_arc / add_arc_dyn.
func (t *ResourceTable) Add(resource Resource) ResourceId {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureInitLocked()
	rid := newRandomRID()
	for _, exists := t.index[rid]; exists; _, exists = t.index[rid] {
		rid = newRandomRID()
	}
	t.index[rid] = resource
	return rid
}

// Has reports whether any resource with rid exists in the table.
func (t *ResourceTable) Has(rid ResourceId) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.index[rid]
	return ok
}

// Get retrieves the resource with rid, checking that its dynamic type matches T.
// Returns *BadResourceIdError if rid is missing or holds a different type.
func Get[T Resource](t *ResourceTable, rid ResourceId) (T, error) {
	var zero T
	t.mu.RLock()
	res, ok := t.index[rid]
	t.mu.RUnlock()
	if !ok {
		return zero, &BadResourceIdError{ID: rid}
	}
	typed, ok := res.(T)
	if !ok {
		return zero, &BadResourceIdError{ID: rid}
	}
	return typed, nil
}

// GetAny retrieves the resource with rid without narrowing its type.
// Returns *BadResourceIdError if rid is missing.
func (t *ResourceTable) GetAny(rid ResourceId) (Resource, error) {
	t.mu.RLock()
	res, ok := t.index[rid]
	t.mu.RUnlock()
	if !ok {
		return nil, &BadResourceIdError{ID: rid}
	}
	return res, nil
}

// Replace replaces the resource at rid with a new resource.
//
// Departure from upstream: Rust panics (`assert!(result.is_some())`) if rid is
// missing; Go returns *BadResourceIdError instead (per port panic rule).
func (t *ResourceTable) Replace(rid ResourceId, resource Resource) error {
	_, err := t.Exchange(rid, resource)
	return err
}

// Exchange is Replace with ownership of the old entry returned to the
// caller. Native handles must be released after unlocking the table.
func (t *ResourceTable) Exchange(rid ResourceId, resource Resource) (Resource, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	old, ok := t.index[rid]
	if !ok {
		return nil, &BadResourceIdError{ID: rid}
	}
	t.index[rid] = resource
	return old, nil
}

// SwapIf applies a replacement only if the resource returned by an earlier
// Get is still at rid. A nil replacement removes it. As with Replace and Take,
// the caller is responsible for cleanup. This mirrors a comparison and change
// made under a single resources_table() guard in Rust.
func SwapIf[T interface {
	Resource
	comparable
}](t *ResourceTable, rid ResourceId, old T, replacement Resource) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	current, ok := t.index[rid].(T)
	if !ok || current != old {
		return false
	}
	if replacement == nil {
		delete(t.index, rid)
	} else {
		t.index[rid] = replacement
	}
	return true
}

// Take removes and returns the resource of type T at rid WITHOUT calling Close().
// If rid exists with a different type, it is NOT removed from the table and
// *BadResourceIdError is returned (matching ResourceTable::take).
func Take[T Resource](t *ResourceTable, rid ResourceId) (T, error) {
	var zero T
	t.mu.Lock()
	res, ok := t.index[rid]
	if !ok {
		t.mu.Unlock()
		return zero, &BadResourceIdError{ID: rid}
	}
	typed, ok := res.(T)
	if !ok {
		t.mu.Unlock()
		return zero, &BadResourceIdError{ID: rid}
	}
	delete(t.index, rid)
	t.mu.Unlock()
	return typed, nil
}

// TakeAny removes and returns the resource at rid WITHOUT calling Close().
// Returns *BadResourceIdError if rid is missing.
func (t *ResourceTable) TakeAny(rid ResourceId) (Resource, error) {
	t.mu.Lock()
	res, ok := t.index[rid]
	if !ok {
		t.mu.Unlock()
		return nil, &BadResourceIdError{ID: rid}
	}
	delete(t.index, rid)
	t.mu.Unlock()
	return res, nil
}

// Names returns a snapshot of (id, name) pairs sorted by ID ascending, matching
// Rust ResourceTable::names order.
func (t *ResourceTable) Names() []ResourceEntry {
	t.mu.RLock()
	entries := make([]ResourceEntry, 0, len(t.index))
	for id, res := range t.index {
		entries = append(entries, ResourceEntry{ID: id, Name: resourceDisplayName(res)})
	}
	t.mu.RUnlock()
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].ID < entries[j].ID
	})
	return entries
}

// Close removes rid from the table and calls Close() on the resource outside
// the table lock. Returns *BadResourceIdError if rid is missing.
func (t *ResourceTable) Close(rid ResourceId) error {
	t.mu.Lock()
	res, ok := t.index[rid]
	if !ok {
		t.mu.Unlock()
		return &BadResourceIdError{ID: rid}
	}
	delete(t.index, rid)
	t.mu.Unlock()
	if res != nil {
		res.Close()
	}
	return nil
}

// CloseAll detaches every entry and releases it outside the table lock.
// Resources that distinguish owner teardown from an explicit close can
// implement DropResource(). Existing native resources use Close for both.
func (t *ResourceTable) CloseAll() {
	CloseResources(t.TakeAll())
}

// TakeAll transfers ownership of all entries to the caller. A callback
// can acquire this or any other resource table, so never call it with
// a table lock held. Rust drops the detached BTreeMap in ID order.
func (t *ResourceTable) TakeAll() []Resource {
	t.mu.Lock()
	entries := t.index
	t.index = nil
	t.mu.Unlock()
	if len(entries) == 0 {
		return nil
	}
	items := make([]Resource, 0, len(entries))
	for _, id := range slices.Sorted(maps.Keys(entries)) {
		items = append(items, entries[id])
	}
	return items
}

// CloseResources releases a batch acquired by TakeAll. Preserve the first
// panic until every item in the batch has had a chance to close.
func CloseResources(items []Resource) {
	var (
		hasPanic   bool
		firstPanic any
	)
	for _, res := range items {
		if res == nil {
			continue
		}
		func() {
			defer func() {
				if r := recover(); r != nil && !hasPanic {
					hasPanic = true
					firstPanic = r
				}
			}()
			if drop, ok := res.(interface{ DropResource() }); ok {
				drop.DropResource()
			} else {
				res.Close()
			}
		}()
	}
	if hasPanic {
		panic(firstPanic)
	}
}

// Clear removes all stored resources WITHOUT calling Close(), matching upstream
// ResourceTable::clear.
func (t *ResourceTable) Clear() {
	t.mu.Lock()
	clear(t.index)
	t.mu.Unlock()
}

// ScopeTables holds the three per-object resource tables owned by an app,
// a window, and a webview.
type ScopeTables struct {
	App     *ResourceTable
	Window  *ResourceTable
	Webview *ResourceTable
}

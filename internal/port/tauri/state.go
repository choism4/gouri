// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/state.rs.
//
// Lifetime / safety note:
// - In Rust, StateManager::unmanage is `unsafe` because moving out the boxed value
//   dangles previously returned State<'r, T> references. In Go, managed values are
//   garbage-collected: callers holding a previously retrieved State[T] continue to
//   see the old value safely after Unmanage[T] without dangling memory.
// - Set[T] refuses a second value of the same type (returns false) and leaves the
//   existing value untouched (no replacement, no drop of the stored value).

package tauri

import (
	"fmt"
	"reflect"
	"sync"
)

// State mirrors tauri::State<'r, T>.
type State[T any] struct {
	value T
}

// Inner returns the managed value.
func (s State[T]) Inner() T {
	return s.value
}

// Deref returns the managed value (Go equivalent of std::ops::Deref).
func (s State[T]) Deref() T {
	return s.value
}

// Clone returns a copy of the State handle.
func (s State[T]) Clone() State[T] {
	return State[T]{value: s.value}
}

// StateManager mirrors tauri::StateManager.
type StateManager struct {
	mu   sync.Mutex
	map_ map[reflect.Type]any
}

// NewStateManager constructs an empty StateManager.
func NewStateManager() *StateManager {
	return &StateManager{
		map_: make(map[reflect.Type]any),
	}
}

func typeKey[T any]() reflect.Type {
	return reflect.TypeOf((*T)(nil)).Elem()
}

// SetState mirrors StateManager::set: stores state if no value of type T is
// already managed. Returns true if inserted, false if T was already set
// (the existing value is neither replaced nor dropped).
func SetState[T any](sm *StateManager, state T) bool {
	k := typeKey[T]()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if _, exists := sm.map_[k]; exists {
		return false
	}
	sm.map_[k] = state
	return true
}

// UnmanageState mirrors StateManager::unmanage: removes and returns the managed
// value of type T, or (zero, false) if none is stored. Previously returned
// State[T] values remain memory-safe in Go.
func UnmanageState[T any](sm *StateManager) (T, bool) {
	k := typeKey[T]()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	raw, exists := sm.map_[k]
	if !exists {
		var zero T
		return zero, false
	}
	delete(sm.map_, k)
	return raw.(T), true
}

// TryGetState mirrors StateManager::try_get.
func TryGetState[T any](sm *StateManager) (State[T], bool) {
	k := typeKey[T]()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	raw, exists := sm.map_[k]
	if !exists {
		return State[T]{}, false
	}
	return State[T]{value: raw.(T)}, true
}

// GetState mirrors StateManager::get (panics if T is not managed).
func GetState[T any](sm *StateManager) State[T] {
	s, ok := TryGetState[T](sm)
	if !ok {
		panic(fmt.Sprintf("state not found for type %s", typeKey[T]().String()))
	}
	return s
}

// StateFromCommandError matches State::from_command's InvokeError message when
// state for a command argument is not managed.
func StateFromCommandError(key, commandName string) error {
	return fmt.Errorf("state not found for field `%s` on command `%s`. You must call `.manage()` before using this command", key, commandName)
}

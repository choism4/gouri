// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/state.rs.
//
// Lifetime / safety / shared-cell contract:
// - One shared heap-allocated *stateCell[T] is stored per reflect.Type.
// - State[T] holds a pointer to that cell, so Inner(), Deref(), and Get()
//   always return *T referring to the managed value itself — never a copy.
//   Mutations to *s.Get() (including mutex-guarded structs) persist across
//   GetState, TryGetState, and Clone calls.
// - Boxing inside *stateCell[T] keeps the map entry non-nil even when T is an
//   interface type and the stored value is nil (e.g. SetState[any](sm, nil)),
//   so TryGetState and UnmanageState never panic on nil interface values.
// - In Rust, StateManager::unmanage is `unsafe` because moving out the boxed
//   value dangles previously returned State<'r, T> references. In Go, callers
//   holding a previously retrieved State[T] safely retain access to that cell
//   via GC after UnmanageState[T].
// - SetState[T] refuses a second value of the same type (returns false) and
//   leaves the existing cell untouched.

package tauri

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

type stateCell[T any] struct {
	value T
}

// State mirrors tauri::State<'r, T>, sharing one heap cell per managed type.
type State[T any] struct {
	cell *stateCell[T]
}

// Get returns a pointer to the managed value (nil if State is zero).
func (s State[T]) Get() *T {
	if s.cell == nil {
		return nil
	}
	return &s.cell.value
}

// Inner returns a pointer to the managed value (never copies T).
func (s State[T]) Inner() *T {
	return s.Get()
}

// Deref returns a pointer to the managed value (Go equivalent of std::ops::Deref).
func (s State[T]) Deref() *T {
	return s.Get()
}

// Clone returns another State handle pointing to the same shared cell.
func (s State[T]) Clone() State[T] {
	return State[T]{cell: s.cell}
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

// SetState mirrors StateManager::set: stores state inside a non-nil cell if no
// value of type T is already managed. Returns true if inserted, false if T was
// already set (existing value is neither replaced nor dropped).
func SetState[T any](sm *StateManager, state T) bool {
	k := typeKey[T]()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if _, exists := sm.map_[k]; exists {
		return false
	}
	sm.map_[k] = &stateCell[T]{value: state}
	return true
}

// UnmanageState detaches the cell and returns its original address. Existing
// handles share this storage even if another T is registered later. Copying
// the value here would also copy any active synchronization primitives.
func UnmanageState[T any](sm *StateManager) (*T, bool) {
	k := typeKey[T]()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	raw, exists := sm.map_[k]
	if !exists {
		return nil, false
	}
	delete(sm.map_, k)
	return &raw.(*stateCell[T]).value, true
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
	return State[T]{cell: raw.(*stateCell[T])}, true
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
// state for a command argument is not managed (src/state.rs:64).
func StateFromCommandError(key, commandName string) error {
	return fmt.Errorf("state not managed for field `%s` on command `%s`. You must call `.manage()` before using this command", key, commandName)
}

// StateFromCommand mirrors <State<'r, T> as CommandArg<'de, R>>::from_command
// (src/state.rs:59-67). It looks up T in the invoking webview's StateManager
// and returns the exact InvokeError message when absent.
func StateFromCommand[T any](command ipc.CommandItem) (State[T], *ipc.InvokeError) {
	if command.Message != nil {
		wv := command.Message.Webview()
		if m, ok := wv.(Manager); ok {
			if s, ok := TryState[T](m); ok {
				return s, nil
			}
		} else if p, ok := wv.(interface{ StateManager() any }); ok {
			if sm, ok := p.StateManager().(*StateManager); ok && sm != nil {
				if s, ok := TryGetState[T](sm); ok {
					return s, nil
				}
			}
		}
	}
	invErr := ipc.InvokeErrorFromString(StateFromCommandError(command.Key, command.Name).Error())
	return State[T]{}, &invErr
}

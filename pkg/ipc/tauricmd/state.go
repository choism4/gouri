package tauricmd

import (
	"context"
	"sync"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc"
)

// Env is the launch state registered by the desktop runtime. A command
// receives the shared state through State[Env]. Use Inner().Clone() before
// modifying the arguments, just as with Manager::env.
type Env = tauriutils.Env

// StaticStr distinguishes &'static str from String in Tauri's type-indexed
// state registry. Both hold immutable strings in Go.
type StaticStr string

// Arc is a shared handle to a Rust Arc<T> in command state. Copies
// point to the same value. Go manages its lifetime. Use Mutex or RwLock
// inside the Arc when sharing mutable data between goroutines.
type Arc[T any] struct{ value *T }

// NewArc takes a fresh value, before first use of any locks in it.
func NewArc[T any](value T) Arc[T] { return Arc[T]{value: &value} }

// ArcFrom shares an existing value without copying it.
func ArcFrom[T any](value *T) Arc[T] { return Arc[T]{value: value} }

// AsRef returns the shared pointer, or nil for a zero Arc.
func (a Arc[T]) AsRef() *T { return a.value }

// Clone returns another handle to the same allocation.
func (a Arc[T]) Clone() Arc[T] { return a }

// Mutex is a std::sync::Mutex<T> command state. Lock the pointer returned
// by State.Inner before using Value. Never copy an initialized mutex.
type Mutex[T any] struct {
	sync.Mutex
	Value T
}

// RwLock is a std::sync::RwLock<T> command state. Use RLock for readers.
type RwLock[T any] struct {
	sync.RWMutex
	Value T
}

// AsyncMutex is command state for Tokio's Mutex, also exported by
// tauri::async_runtime. It has a separate registration from Mutex[T].
// Lock the pointer from State.Inner and never copy a used lock.
type AsyncMutex[T any] Mutex[T]

// AsyncRwLock is the separate Tokio reader/writer lock state. Use RLock
// for readers. Locking uses Go synchronization and goroutine scheduling.
type AsyncRwLock[T any] RwLock[T]

// State holds a reference to the application's managed value. It is never
// decoded from a frontend payload.
type State[T any] = tauri.State[T]

// StateFromContext extracts one Tauri State argument using the invoking
// document. Pass the argument key and command name as Tauri reports them
// in errors. Register T with runtime.WithState or runtime.Manage.
func StateFromContext[T any](ctx context.Context, key, command string) (State[T], error) {
	if err := ctx.Err(); err != nil {
		return State[T]{}, err
	}
	if doc, ok := ipc.ChannelSenderFromContext(ctx).(interface {
		CommandWebview() (*tauri.Webview, error)
	}); ok {
		view, err := doc.CommandWebview()
		if err != nil {
			return State[T]{}, err
		}
		if view != nil {
			if s, ok := tauri.TryState[T](view); ok {
				return s, nil
			}
		}
	}
	return State[T]{}, tauri.StateFromCommandError(key, command)
}

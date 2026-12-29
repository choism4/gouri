package tauricmd

import (
	"context"
	"sync"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
)

// StaticStr distinguishes &'static str from String in Tauri's type-indexed
// state registry. Both hold immutable strings in Go.
type StaticStr string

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

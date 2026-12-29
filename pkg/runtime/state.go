//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"reflect"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/tauri"
)

// State is a reference to a value owned by one application. All windows,
// commands and plugin callbacks see the same value. Synchronize mutable
// contents in the value itself.
type State[T any] = tauri.State[T]

// StateRegistration is a single typed registration made by WithState.
type StateRegistration struct{ option desktopapp.Option }

// WithState registers one value by its Go type before setup, like
// Builder::manage. Registering the same type twice fails startup. Use
// distinct named types for different values of the same underlying type.
func WithState[T any](value T) AppOption {
	return func(o *AppOptions) {
		o.States = append(o.States, StateRegistration{desktopapp.WithState(value)})
	}
}

func missingDesktopSource(source any) bool {
	v := reflect.ValueOf(source)
	return source == nil || v.Kind() == reflect.Pointer && v.IsNil()
}

func desktopManager(source any) tauri.Manager {
	if missingDesktopSource(source) {
		return nil
	}
	if app, ok := source.(interface{ TauriHandle() any }); ok {
		h, _ := app.TauriHandle().(*tauri.AppHandle)
		if h == nil {
			return nil
		}
		return h
	}
	m, _ := source.(tauri.Manager)
	return m
}

// Manage registers a value on a running app or a native window or webview
// handle. It returns false for a missing handle or an already managed type.
func Manage[T any](source any, value T) bool {
	m := desktopManager(source)
	return m != nil && tauri.Manage(m, value)
}

// TryState returns the same reference as a command's State argument.
func TryState[T any](source any) (State[T], bool) {
	if m := desktopManager(source); m != nil {
		return tauri.TryState[T](m)
	}
	return State[T]{}, false
}

// Unmanage removes a registration. Existing State handles still refer to
// the old value, including if the application later registers a new one.
func Unmanage[T any](source any) (*T, bool) {
	if m := desktopManager(source); m != nil {
		return tauri.Unmanage[T](m)
	}
	return nil, false
}

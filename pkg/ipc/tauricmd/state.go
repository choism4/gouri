package tauricmd

import (
	"context"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
)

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

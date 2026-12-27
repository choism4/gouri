package portcommand

import (
	"bytes"
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// Rejection keeps a command's JSON error value separate from the text
// used by the Go router. Even a string that looks like JSON stays a string.
type Rejection struct {
	json.RawMessage
	Message string
}

func (r Rejection) Error() string { return r.Message }

type argumentsKey struct{}

// Arguments keeps the protocol's private snapshot for one Tauri command.
// A router may pass different arguments or invoke a different command.
type Arguments struct {
	command  string
	original json.RawMessage
	object   *serdejson.Object
}

func WithArguments(ctx context.Context, command string, original json.RawMessage, object *serdejson.Object) context.Context {
	// A command may keep its context for a long-lived channel. Transfer
	// the parsed object to the first matching binding instead of retaining
	// the full IPC body in every descendant of that context.
	slot := new(atomic.Pointer[Arguments])
	slot.Store(&Arguments{command, original, object})
	return context.WithValue(ctx, argumentsKey{}, slot)
}

func TakeArguments(ctx context.Context, command string) *Arguments {
	if ctx == nil {
		return nil
	}
	slot, _ := ctx.Value(argumentsKey{}).(*atomic.Pointer[Arguments])
	if slot != nil {
		if a := slot.Load(); a != nil && a.command == command && slot.CompareAndSwap(a, nil) {
			return a
		}
	}
	return nil
}

func (a *Arguments) Object(payload json.RawMessage) *serdejson.Object {
	if a == nil || !bytes.Equal(a.original, payload) {
		return nil
	}
	return a.object
}

type rawKey struct{}
type rawRequest struct {
	command string
	encoded json.RawMessage
	data    []byte
}

// WithRawRequest records the body kind before a raw Tauri message goes
// through the application's JSON router. encoded is the adapter's private
// copy, or nil for a direct request binding that needs no JSON. The
// router may change its own copy before the command runs.
func WithRawRequest(ctx context.Context, command string, encoded json.RawMessage, data []byte) context.Context {
	return context.WithValue(ctx, rawKey{}, rawRequest{command, encoded, bytes.Clone(data)})
}

// RawRequest recovers the original bytes only for the unmodified message.
// A handler may call another command or replace the arguments on the way.
func RawRequest(ctx context.Context, command string, args json.RawMessage) ([]byte, bool) {
	if ctx == nil {
		return nil, false
	}
	r, ok := ctx.Value(rawKey{}).(rawRequest)
	if !ok || r.command != command || !bytes.Equal(r.encoded, args) {
		return nil, false
	}
	return bytes.Clone(r.data), true
}

package tauricmd

import (
	"context"
	"encoding/json"

	"github.com/choism4/gouri/internal/portcommand"
)

// Request is the body of a tauri::ipc::Request. When Raw is false Body
// contains JSON. When Raw is true it holds the original bytes, which may
// be empty. Read headers with ipc.HeaderFromContext or ipc.HeadersFromContext.
type Request struct {
	Body      []byte
	Raw       bool
	arguments *portcommand.Arguments
}

type requestKey struct{}

// NewRequest restores the Tauri body kind for a generated binding. A JSON
// array alone does not tell us whether the page sent raw bytes.
func NewRequest(ctx context.Context, command string, payload json.RawMessage) Request {
	if data, ok := portcommand.RawRequest(ctx, command, payload); ok {
		return Request{Body: data, Raw: true}
	}
	return Request{Body: payload, arguments: portcommand.TakeArguments(ctx, command)}
}

// Context makes the request available to a migrated handler.
func (r Request) Context(ctx context.Context) context.Context {
	// The backend can hold this context beyond the lifetime of the
	// generated argument decoder. Keep just the original request.
	r.arguments = nil
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFromContext reads the request supplied to a command that took a
// tauri::ipc::Request argument in Rust.
func RequestFromContext(ctx context.Context) (Request, bool) {
	if ctx == nil {
		return Request{}, false
	}
	r, ok := ctx.Value(requestKey{}).(Request)
	return r, ok
}

// Args returns the named arguments exposed by this request. A raw IPC body
// cannot supply named arguments, including optional ones.
func (r Request) Args(name string) Args {
	if r.Raw {
		return Args{name: name, raw: true}
	}
	if obj := r.arguments.Object(r.Body); obj != nil {
		return objectArgs(name, obj)
	}
	return NewArgs(name, r.Body)
}

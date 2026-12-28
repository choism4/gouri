package tauricmd

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/ipc"
)

// RequireWebviewWindow checks a tauri::WebviewWindow parameter at its
// position in the command signature. Desktop documents can inspect sibling
// views. Standalone routers only have the native window and view labels.
func RequireWebviewWindow(ctx context.Context) error {
	if doc, ok := ipc.ChannelSenderFromContext(ctx).(interface{ CheckWebviewWindow() error }); ok {
		return doc.CheckWebviewWindow()
	}
	if ipc.NativeWebviewLabelFromContext(ctx) != ipc.NativeWindowLabelFromContext(ctx) {
		return errors.New("current webview is not a WebviewWindow")
	}
	return nil
}

// Request is the body of a tauri::ipc::Request. When Raw is false Body
// contains JSON. When Raw is true it holds the original bytes, which may
// be empty. Read headers with ipc.HeaderFromContext or ipc.HeadersFromContext.
type Request struct {
	Body          []byte
	Raw           bool
	arguments     *portcommand.Arguments
	preserveOrder bool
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

// WithPreserveOrder selects the Cargo feature for both the injected
// Request and its named arguments.
func (r Request) WithPreserveOrder(enabled bool) Request {
	r.preserveOrder = enabled
	return r
}

// JSONValue builds the equivalent of a serde_json::Value, including the
// project's map ordering. Use ipc.TauriObject for ordered input members.
func (r Request) JSONValue(value any) (json.RawMessage, error) {
	raw, err := ipc.MarshalTauriJSON(value)
	if err != nil {
		return nil, err
	}
	return r.valueBytes(raw)
}

func (r Request) valueBytes(raw []byte) (json.RawMessage, error) {
	var parsed any
	if obj := r.arguments.Object(raw); obj != nil {
		parsed = obj
	} else {
		var err error
		parsed, err = serdejson.Parse(raw)
		if err != nil {
			return nil, err
		}
	}
	value, changed := argumentValue(parsed, r.preserveOrder)
	if !changed {
		return raw, nil
	}
	text, err := serdejson.Marshal(value)
	return json.RawMessage(text), err
}

// Context makes the request available to a migrated handler.
func (r Request) Context(ctx context.Context) context.Context {
	// The backend can hold this context beyond the lifetime of the
	// generated argument decoder. Keep just the original request.
	if !r.Raw {
		if body, err := r.valueBytes(r.Body); err == nil {
			r.Body = body
		}
	}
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
		return objectArgs(name, obj).WithPreserveOrder(r.preserveOrder)
	}
	return NewArgs(name, r.Body).WithPreserveOrder(r.preserveOrder)
}

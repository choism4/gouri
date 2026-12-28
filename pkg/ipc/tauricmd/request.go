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
	Body           []byte
	Raw            bool
	arguments      *portcommand.Arguments
	preserveOrder  bool
	floatRoundtrip bool
	ryu            bool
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

// WithFloatRoundtrip selects the application's serde_json feature.
// A predecoded object reflects serde_json's default converter. Only the
// opt-in converter needs the original decimal tokens again.
func (r Request) WithFloatRoundtrip(enabled bool) Request {
	r.floatRoundtrip = enabled
	return r
}

// WithRyu selects serde_json's exponent spelling before 1.0.147.
func (r Request) WithRyu() Request {
	r.ryu = true
	return r
}

func parseInput(raw []byte, roundtrip bool) (any, error) {
	if roundtrip {
		return serdejson.Parse(raw)
	}
	return serdejson.ParseCommand(raw)
}

func (r Request) prepared(raw []byte) *serdejson.Object {
	if r.floatRoundtrip {
		return nil
	}
	return r.arguments.Object(raw)
}

// JSONValue builds the equivalent of a serde_json::Value, including the
// project's map ordering. Use ipc.TauriObject for ordered input members.
func (r Request) JSONValue(value any) (json.RawMessage, error) {
	// Keep float tokens (such as 1.0 and 1e19) distinct from integers.
	// encoding/json emits both as integers before a Value round trip.
	text, err := serdejson.MarshalWithRyu(ipc.NormalizeTauriCollections(value), r.ryu)
	if err != nil {
		return nil, err
	}
	return r.valueBytes([]byte(text), false)
}

func (r Request) valueBytes(raw []byte, input bool) (json.RawMessage, error) {
	var parsed any
	if obj := r.prepared(raw); input && obj != nil {
		parsed = obj
	} else {
		var err error
		// Outgoing f64 values already have their final precision.
		parsed, err = parseInput(raw, !input || r.floatRoundtrip)
		if err != nil {
			return nil, err
		}
	}
	value, changed := serdejson.NormalizeValue(parsed, r.preserveOrder)
	if !changed && !input {
		return raw, nil
	}
	text, err := serdejson.MarshalWithRyu(value, r.ryu)
	return json.RawMessage(text), err
}

// Context makes the request available to a migrated handler.
func (r Request) Context(ctx context.Context) context.Context {
	// The backend can hold this context beyond the lifetime of the
	// generated argument decoder. Keep just the original request.
	if !r.Raw {
		if body, err := r.valueBytes(r.Body, true); err == nil {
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
	var a Args
	if obj := r.prepared(r.Body); obj != nil {
		a = objectArgs(name, obj)
	} else {
		a = newArgs(name, r.Body, r.floatRoundtrip)
	}
	a.ryu = r.ryu
	return a.WithPreserveOrder(r.preserveOrder)
}

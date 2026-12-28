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
	Body      []byte
	Raw       bool
	arguments *portcommand.Arguments
	features  serdejson.Features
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
	r.features.PreserveOrder = enabled
	return r
}

// WithFloatRoundtrip selects the application's serde_json feature.
func (r Request) WithFloatRoundtrip(enabled bool) Request {
	r.features.FloatRoundtrip = enabled
	return r
}

// WithRyu selects serde_json's exponent spelling before 1.0.147.
func (r Request) WithRyu() Request {
	r.features.Ryu = true
	return r
}

// WithArbitraryPrecision selects serde_json's arbitrary_precision feature.
// Before 1.0.149 unsigned exponents did not acquire an explicit plus sign.
func (r Request) WithArbitraryPrecision(enabled bool, version string) Request {
	r.features = r.features.WithPrecision(enabled, version)
	return r
}

func (r Request) prepared(raw []byte) *serdejson.Object {
	return r.arguments.Object(raw, r.features)
}

// JSONValue builds the equivalent of a serde_json::Value, including the
// project's map ordering. Use ipc.TauriObject for ordered input members.
func (r Request) JSONValue(value any) (json.RawMessage, error) {
	// Keep float tokens (such as 1.0 and 1e19) distinct from integers.
	// encoding/json emits both as integers before a Value round trip.
	text, err := r.features.Marshal(ipc.NormalizeTauriCollections(value))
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
		features := r.features
		if !input {
			features.FloatRoundtrip = true
		}
		parsed, err = features.Parse(raw)
		if err != nil {
			return nil, err
		}
	}
	value, changed := serdejson.NormalizeValue(parsed, r.features.PreserveOrder)
	if !changed && !input {
		return raw, nil
	}
	text, err := serdejson.MarshalWithRyu(value, r.features.Ryu)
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
		a = newArgs(name, r.Body, r.features)
	}
	a.ryu = r.features.Ryu
	return a.WithPreserveOrder(r.features.PreserveOrder)
}

package portcommand

import (
	"bytes"
	"context"
	"encoding/json"
)

// Rejection keeps a command's JSON error value separate from the text
// used by the Go router. Even a string that looks like JSON stays a string.
type Rejection struct {
	json.RawMessage
	Message string
}

func (r Rejection) Error() string { return r.Message }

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

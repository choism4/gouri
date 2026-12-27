package tauricmd

import (
	"encoding/json"
	"errors"

	"github.com/choism4/gouri/pkg/ipc"
)

// EncodeResponse prepares a migrated tauri::ipc::Response. Rust's
// InvokeResponseBody accepts bytes as a raw body and a String as serialized
// JSON. A command returning Vec<u8> directly still uses the JSON array
// representation of Bytes and never calls this function.
func EncodeResponse(value any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	switch body := value.(type) {
	case []byte:
		return ipc.NewRawBinary(body, ""), nil
	case Bytes:
		return ipc.NewRawBinary(body, ""), nil
	case string:
		data := json.RawMessage(body)
		if !json.Valid(data) {
			return nil, errors.New("invalid IPC response JSON")
		}
		return data, nil
	default:
		// Explicit ipc.RawBinary and json.RawMessage retain their wire types.
		return value, nil
	}
}

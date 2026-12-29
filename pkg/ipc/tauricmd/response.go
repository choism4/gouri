package tauricmd

import (
	"encoding/json"
	"errors"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/ipc"
)

// Reject returns a command error that rejects the frontend promise with the
// supplied JSON value, as in a Tauri Result<T, E> with a serializable E.
// Ordinary Go errors still reject with their message string.
func Reject(value any) error {
	if _, isError := value.(error); !isError {
		value = ipc.NormalizeTauriCollections(value)
	}
	e := port.InvokeErrorFromValue(value)
	return portcommand.Rejection{RawMessage: e.Value, Message: e.Error()}
}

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

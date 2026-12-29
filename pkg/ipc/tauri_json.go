package ipc

import (
	"encoding/json"
	"reflect"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// MarshalTauriJSON serializes an application command result or a generated
// struct field. Rust collections are empty unless an Option is absent.
func MarshalTauriJSON(value any) ([]byte, error) {
	if s, ok := value.(string); ok {
		return serdejson.QuoteBytes(s), nil
	}
	value = NormalizeTauriCollections(value)
	raw, err := json.Marshal(value)
	// Only retry values that serde_json accepts and encoding/json rejects.
	// In particular, do not rerun a failed custom marshaler or retry cycles.
	switch e := err.(type) {
	case *json.UnsupportedValueError:
		if k := e.Value.Kind(); k != reflect.Float32 && k != reflect.Float64 {
			return nil, err
		}
	case *json.UnsupportedTypeError:
		if e.Type.Kind() != reflect.Map || e.Type.Key().Kind() != reflect.Bool {
			return nil, err
		}
	default:
		return raw, err
	}
	text, err := serdejson.Marshal(value)
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

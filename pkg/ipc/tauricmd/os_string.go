package tauricmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
)

// CString represents std::ffi::CString without its terminator. Serde
// accepts a UTF-8 string or bytes, and serializes an array of bytes.
type CString []byte

func (s *CString) UnmarshalJSON(data []byte) error { return Unmarshal(data, s) }

func (s *CString) UnmarshalTauriValue(input Value) error {
	var next []byte
	switch v := input.Value.(type) {
	case string:
		next = []byte(v)
	case []any:
		if err := port.DecodeValue(v, &next); err != nil {
			return err
		}
	default:
		return port.InvalidType(v, "byte array")
	}
	if err := checkCString(next); err != nil {
		return err
	}
	*s = next
	return nil
}

func checkCString(data []byte) error {
	if pos := bytes.IndexByte(data, 0); pos >= 0 {
		return fmt.Errorf("nul byte found in provided data at position: %d", pos)
	}
	return nil
}

func (s CString) MarshalJSON() ([]byte, error) {
	if err := checkCString(s); err != nil {
		return nil, err
	}
	return Bytes(s).MarshalJSON()
}

// OSString represents std::ffi::OsString. Preserve non-UTF-8 Unix names
// as bytes and unpaired Windows surrogates as UTF-16 code units.
type OSString []osUnit

func (s *OSString) UnmarshalJSON(data []byte) error { return Unmarshal(data, s) }

func (s *OSString) UnmarshalTauriValue(input Value) error {
	var next []osUnit
	if err := decodeOSString(input, osFamily, &next); err != nil {
		return err
	}
	*s = next
	return nil
}

func decodeOSString(input Value, platform string, dst any) error {
	v, err := (Enum{Name: "OsString"}).DecodeValue(input, Variant{Name: "Unix"}, Variant{Name: "Windows"})
	if err != nil {
		return err
	}
	if v.Name != platform {
		return fmt.Errorf("cannot deserialize %s OS string on %s", v.Name, platform)
	}
	return v.Newtype(Field{Dest: dst})
}

func (s OSString) MarshalJSON() ([]byte, error) {
	out := []byte(`{"` + osFamily + `":[`)
	for i, unit := range s {
		if i > 0 {
			out = append(out, ',')
		}
		out = strconv.AppendUint(out, uint64(unit), 10)
	}
	return append(out, ']', '}'), nil
}

// ByteStringMap uses a comparable representation for object keys. Serde
// visits a JSON member name as a string on input. On output a CString
// serializes as bytes and an OsString as an enum, neither a valid key.
type ByteStringMap[K CString | OSString, V any] map[string]V

func (ByteStringMap[K, V]) ValidateTauriKey(key string) error {
	var name K
	return port.DecodeValue(key, &name)
}

func (m ByteStringMap[K, V]) MarshalJSON() ([]byte, error) {
	if len(m) != 0 {
		return nil, &taurierr.Error{Kind: taurierr.ErrKindJson, Cause: errors.New("key must be a string")}
	}
	return []byte("{}"), nil
}

// ByteStringSet preserves the native ordering of a Rust BTreeSet.
type ByteStringSet[T CString | OSString] []T

func (s *ByteStringSet[T]) UnmarshalTauriValue(input Value) error {
	var values []T
	if err := port.DecodeValue(input.Value, &values); err != nil {
		return err
	}
	*s = orderedByteStrings(values)
	return nil
}

func (s *ByteStringSet[T]) UnmarshalJSON(data []byte) error { return Unmarshal(data, s) }

func (s ByteStringSet[T]) MarshalJSON() ([]byte, error) {
	if len(s) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(orderedByteStrings(slices.Clone([]T(s))))
}

func orderedByteStrings[T CString | OSString](values []T) []T {
	var n int
	switch list := any(values).(type) {
	case []CString:
		slices.SortFunc(list, func(a, b CString) int { return bytes.Compare(a, b) })
		n = len(slices.CompactFunc(list, func(a, b CString) bool { return bytes.Equal(a, b) }))
	case []OSString:
		slices.SortFunc(list, compareOSStrings)
		n = len(slices.CompactFunc(list, func(a, b OSString) bool { return slices.Equal(a, b) }))
	}
	return values[:n]
}

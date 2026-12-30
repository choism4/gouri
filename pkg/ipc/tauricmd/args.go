// Package tauricmd decodes arguments for migrated application commands using
// Tauri's CommandItem rules. Native Go bindings keep their own JSON contract.
package tauricmd

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"strconv"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
)

// Int128 and Uint128 are the exact decimal types for Rust i128 and u128.
// Their zero values denote 0. They marshal as JSON numbers and may be
// used as map keys. String returns the original integer in base ten.
type Int128 = serdejson.Int128
type Uint128 = serdejson.Uint128

// ParseInt128 checks a signed decimal integer in JSON notation.
func ParseInt128(text string) (Int128, error) { return serdejson.ParseInt128(text) }

// ParseUint128 checks an unsigned decimal integer in JSON notation.
func ParseUint128(text string) (Uint128, error) { return serdejson.ParseUint128(text) }

// BTreeSet carries ordered, unique scalar values in migrated app commands.
type BTreeSet[T port.SetScalar] = port.BTreeSet[T]

// HashSet deduplicates scalar command values. Its order is unspecified
// in Rust, so Go retains the order first seen.
type HashSet[T port.SetScalar] = port.HashSet[T]

// IndexSet preserves the insertion order of unique scalar values.
type IndexSet[T port.SetScalar] = port.IndexSet[T]

// PathBuf compares by Rust path components in scalar collection bindings.
// The first spelling is preserved when equal paths are supplied.
type PathBuf = port.PathBuf

// IPAddress and SocketAddress retain native equality for set elements.
type IPAddress = netip.Addr
type SocketAddress = netip.AddrPort

// IPSet and SocketSet sort addresses in Rust Ord order, including when
// the Go command builds a result from a new, unsorted slice.
type IPSet = BTreeSet[netip.Addr]
type SocketSet = BTreeSet[netip.AddrPort]

// Args holds the original JSON message for one call. The diagnostic name
// comes from the command macro and can include a quoted rename literal.
type Args struct {
	name          string
	preserveOrder bool
	ryu           bool
	raw           bool
	fields        map[string]any
	channels      *pendingChannels
	err           error
}

// NewArgs reads the message once, using exact keys as in serde_json::Value.
// These application arguments have no competing case-insensitive Go binding.
func NewArgs(name string, payload json.RawMessage) Args {
	return newArgs(name, payload, serdejson.Features{})
}

func newArgs(name string, payload json.RawMessage, features serdejson.Features) Args {
	a := Args{name: name}
	if len(payload) == 0 {
		return a
	}
	value, err := features.Parse(payload)
	if obj, ok := value.(*serdejson.Object); ok && err == nil {
		return objectArgs(name, obj)
	}
	a.err = err
	return a
}

func objectArgs(name string, obj *serdejson.Object) Args {
	a := Args{name: name, fields: make(map[string]any, len(obj.Pairs))}
	for _, pair := range obj.Pairs {
		a.fields[pair.Key] = pair.Val
	}
	return a
}

// Decode reads one named argument, preserving the distinction between a
// required value and a missing or null Option. The generated code calls it
// in source order, so a bad call reports the same first error as Rust.
// integer names the Rust scalar visitor (including collection values),
// or is empty when the Go type already has the required semantics.
// Maps can prefix a key width and a colon, e.g. "i8:u16" for map[int]uint.
func (a *Args) Decode(key, integer string, dst any) error {
	invalid := func(err error) error {
		return &taurierr.Error{Kind: taurierr.ErrKindInvalidArgs, Arg0: a.name, Arg1: key, Cause: err}
	}
	if err := port.CommandArgTypeError(dst); err != nil {
		return invalid(err)
	}
	if a.raw {
		return invalid(fmt.Errorf("command %s expected a value for key %s but the IPC call used a bytes payload", a.name, key))
	}
	if a.err != nil {
		return invalid(a.err)
	}
	out := reflect.ValueOf(dst)
	if out.Kind() != reflect.Pointer || out.IsNil() {
		return invalid(fmt.Errorf("expected a destination pointer"))
	}
	field := out.Elem()
	value, ok := a.fields[key]
	if !ok && field.Kind() != reflect.Pointer {
		return invalid(fmt.Errorf("command %s missing required key %s", a.name, key))
	}
	value, _ = serdejson.NormalizeValue(value, a.preserveOrder)
	tmp := reflect.New(field.Type())
	if err := port.DecodeValueWithInteger(value, tmp.Interface(), integer); err != nil {
		if a.ryu {
			err = port.RyuFloatDiagnostic(err)
		}
		return invalid(err)
	}
	field.Set(tmp.Elem())
	return nil
}

// ParseChannelID matches the JavaScriptChannelId used by a Tauri command.
func ParseChannelID(token string) (uint32, error) {
	id, err := port.ParseJavaScriptChannelID(token)
	if err != nil {
		return 0, fmt.Errorf("invalid channel value `%s`, expected a string in the `%sID` format", token, port.IPCPayloadPrefix)
	}
	return uint32(id.Callback), nil
}

// DecodeChannel validates the token in parameter order, even if the command
// never sends a message. Tauri reports an invalid token without an args prefix.
func (a *Args) DecodeChannel(key string, dst *string) error {
	var token string
	if err := a.Decode(key, "", &token); err != nil {
		return err
	}
	id, err := ParseChannelID(token)
	if err != nil {
		return err
	}
	if a.channels != nil {
		a.channels.mu.Lock()
		a.channels.ids = append(a.channels.ids, id)
		a.channels.mu.Unlock()
	}
	*dst = token
	return nil
}

// Bytes is a serialized Vec<u8>, including inside options, maps and structs.
// Its JSON representation is an array of numbers, even when the slice is nil.
// A raw IPC response is a different Rust return type.
type Bytes []byte

func (data Bytes) MarshalJSON() ([]byte, error) {
	b := make([]byte, 1, 2+len(data)*4)
	b[0] = '['
	for i, n := range data {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(n), 10)
	}
	return append(b, ']'), nil
}

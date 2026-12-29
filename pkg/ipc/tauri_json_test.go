package ipc_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestTauriCommandJSON(t *testing.T) {
	type switchKey bool
	type reading struct {
		Data  map[switchKey][]float32 `json:"data"`
		Notes map[string]string       `json:"notes"`
	}
	var empty map[string]bool
	for _, tt := range []struct {
		value any
		want  string
	}{
		{map[string]string{ipc.BinaryResponseKey: "AQID"}, `{"__gouri_binary_b64__":"AQID"}`},
		{map[string]any{ipc.BinaryResponseKey: ""}, `{"__gouri_binary_b64__":""}`},
		{math.NaN(), "null"},
		{math.Inf(-1), "null"},
		{&empty, "{}"},
		{(*map[string]string)(nil), "null"},
		{[]map[string]bool{nil}, "[{}]"},
		{reading{Data: map[switchKey][]float32{true: {1.25, float32(math.Inf(1))}, false: nil}}, `{"data":{"false":[],"true":[1.25,null]},"notes":{}}`},
		{json.RawMessage(`{"x":1}`), `{"x":1}`},
	} {
		entry, err := ipc.EncodeTauriResponseEntry(core.NewInvokeResponse("1", tt.value))
		if err != nil || !entry.OK || entry.IsBinary || string(entry.Data) != tt.want {
			t.Errorf("%T: %q, %v, want %s", tt.value, entry.Data, err, tt.want)
		}
	}
	raw, err := ipc.EncodeTauriResponseEntry(core.NewInvokeResponse("1", ipc.NewRawBinary([]byte{1, 2}, "")))
	if err != nil || !raw.IsBinary || string(raw.Data) != "\x01\x02" {
		t.Fatal(raw, err)
	}
	for _, v := range []any{ipc.BinaryResponse([]byte{1, 2, 3}), map[string]any{ipc.BinaryResponseKey: "AQID"}} {
		entry, err := ipc.EncodeDirectResponseEntry(core.NewInvokeResponse("1", v))
		if err != nil || !entry.OK || !entry.IsBinary || string(entry.Data) != "\x01\x02\x03" {
			t.Fatal(entry, err)
		}
	}
	// The ordinary Gouri bridge still uses encoding/json.
	legacy, err := ipc.EncodeDirectResponseEntry(core.NewInvokeResponse("1", empty))
	if err != nil || string(legacy.Data) != "null" {
		t.Fatal(legacy, err)
	}
	if _, err = ipc.EncodeDirectResponseEntry(core.NewInvokeResponse("1", math.NaN())); err == nil {
		t.Fatal("legacy NaN succeeded")
	}
}

type rejectMarshal struct{ calls int }

func (r *rejectMarshal) MarshalJSON() ([]byte, error) {
	r.calls++
	return nil, errors.New("cannot serialize this")
}

func TestTauriCommandJSONErrors(t *testing.T) {
	var r rejectMarshal
	if _, err := ipc.MarshalTauriJSON(&r); err == nil || !strings.Contains(err.Error(), "cannot serialize this") || r.calls != 1 {
		t.Fatal(err, r.calls)
	}
	cycle := map[string]any{}
	cycle["cycle"] = cycle
	for _, v := range []any{cycle, func() {}, map[struct{}]int{}, map[bool]any{true: func() {}}} {
		if _, err := ipc.MarshalTauriJSON(v); err == nil {
			t.Errorf("accepted %T", v)
		}
	}
}

func BenchmarkTauriStringReply(b *testing.B) {
	for _, tc := range []struct{ name, value string }{
		{"short", "hello"},
		{"plain", strings.Repeat("a", 1<<20)},
		{"unicode", strings.Repeat("한글🍎", 100000)},
		{"escaped", strings.Repeat("test\n", 200000)},
		{"mixed", strings.Repeat("경로/ab\\c\"", 83333)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			v := core.NewInvokeResponse("23", tc.value)
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.value)))
			for b.Loop() {
				if _, err := ipc.EncodeTauriResponseEntry(v); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

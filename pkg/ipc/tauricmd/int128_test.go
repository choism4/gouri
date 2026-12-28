package tauricmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestInteger128CommandBoundary(t *testing.T) {
	// CommandItem has no deserialize_i128 or deserialize_u128. This takes
	// precedence over both a missing key and a raw request body.
	for _, tc := range []struct {
		dest any
		kind string
	}{{new(Int128), "i128"}, {new(Uint128), "u128"}} {
		for _, a := range []Args{NewArgs("echo", []byte(`{"id":0}`)), NewArgs("echo", []byte(`{}`)), {name: "echo", raw: true}} {
			want := "invalid args `id` for command `echo`: " + tc.kind + " is not supported"
			if err := a.Decode("id", "", tc.dest); err == nil || err.Error() != want {
				t.Errorf("got %v, want %s", err, want)
			}
		}
	}
}

func TestInteger128Values(t *testing.T) {
	const min = "-170141183460469231731687303715884105728"
	const max = "340282366920938463463374607431768211455"
	payload := json.RawMessage(`{"stamp":` + max + `,"offset":` + min + `,"rows":[{"id":` + max + `,"n":` + min + `}],"set":[10,-1,-12,0,2,10,` + min + `],"bad":"2","zero":[0],"fraction":[1.5],"neg":-1}`)
	req := NewRequest(context.Background(), "echo", payload)
	normal := req.Args("echo")
	precise := req.WithArbitraryPrecision(true, "1.0.157").Args("echo")
	var stamp *Uint128
	if err := normal.Decode("stamp", "", &stamp); err == nil || !strings.HasSuffix(err.Error(), "expected u128") || stamp != nil {
		t.Fatal(stamp, err)
	}
	if err := precise.Decode("stamp", "", &stamp); err != nil || stamp == nil || stamp.String() != max {
		t.Fatal(stamp, err)
	}
	var rows []struct {
		ID Uint128 `json:"id"`
		N  Int128  `json:"n"`
	}
	if err := precise.Decode("rows", "", &rows); err != nil || len(rows) != 1 || rows[0].ID != *stamp || rows[0].N.String() != min {
		t.Fatal(rows, err)
	}
	var set BTreeSet[Int128]
	if err := precise.Decode("set", "", &set); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value any
		want  string
	}{{stamp, max}, {rows, `[{"id":` + max + `,"n":` + min + `}]`}, {set, "[" + min + ",-12,-1,0,2,10]"}} {
		if raw, err := ipc.MarshalTauriJSON(tc.value); err != nil || string(raw) != tc.want {
			t.Errorf("got %s (%v), want %s", raw, err, tc.want)
		}
	}
	for _, tc := range []struct {
		a         Args
		key, hint string
		dst       any
		want      string
	}{
		{normal, "bad", "", new(*Uint128), `invalid type: string "2", expected u128`},
		{normal, "neg", "", new(*Uint128), "invalid value: integer `-1`, expected u128"},
		{precise, "neg", "", new(*Uint128), "invalid number"},
		{precise, "fraction", "", new([]Int128), "invalid number"},
		{precise, "zero", "NonZeroU128", new([]Uint128), "invalid value: integer `0`, expected a nonzero u128"},
	} {
		if err := tc.a.Decode(tc.key, tc.hint, tc.dst); err == nil || !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %s", tc.key, err, tc.want)
		}
	}
}

func TestInteger128Keys(t *testing.T) {
	const min = "-170141183460469231731687303715884105728"
	const max = "340282366920938463463374607431768211455"
	// Decimal object keys retain all digits without arbitrary_precision.
	a := NewArgs("echo", []byte(`{"input":{"`+min+`":{"`+max+`":true}}}`))
	var dst map[Int128]map[Uint128]bool
	left, err := ParseInt128(min)
	if err != nil {
		t.Fatal(err)
	}
	right, err := ParseUint128(max)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Decode("input", "", &dst); err != nil || !dst[left][right] {
		t.Fatal(dst, err)
	}
	for _, tc := range []struct {
		key  string
		out  any
		want string
	}{
		{"-0", new(map[Int128]bool), ""},
		{"-0", new(map[Uint128]bool), "number out of range at line 1 column 1"},
		{"1e2", new(map[Int128]bool), "invalid value: expected key to be a number in quotes"},
		{"00", new(map[Uint128]bool), "invalid number at line 1 column 2"},
		{"-01", new(map[Int128]bool), "invalid number at line 1 column 3"},
		{"-", new(map[Int128]bool), "invalid number at line 1 column 1"},
		{"--1", new(map[Int128]bool), "invalid number at line 1 column 2"},
		{"340282366920938463463374607431768211456", new(map[Uint128]bool), "number out of range at line 1 column 39"},
		{"-170141183460469231731687303715884105729", new(map[Int128]bool), "number out of range at line 1 column 40"},
	} {
		a := NewArgs("echo", []byte(`{"input":{"`+tc.key+`":true}}`))
		err := a.Decode("input", "", tc.out)
		if (err == nil) != (tc.want == "") || err != nil && !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %s", tc.key, err, tc.want)
		}
	}
}

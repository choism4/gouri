package tauricmd

import (
	"encoding/json"
	"math"
	"runtime"
	"testing"
)

func TestDuration(t *testing.T) {
	var d Duration
	for _, input := range []string{`{"nanos":4294967295,"secs":10}`, `[10,4294967295]`} {
		if err := json.Unmarshal([]byte(input), &d); err != nil {
			t.Fatal(err)
		}
		if b, err := json.Marshal(d); err != nil || string(b) != `{"secs":14,"nanos":294967295}` {
			t.Fatalf("%s: %s %v", input, b, err)
		}
	}
	if err := json.Unmarshal([]byte(`[18446744073709551615,999999999]`), &d); err != nil || d.Secs != math.MaxUint64 {
		t.Fatal(d, err)
	}
	before := d
	for input, want := range map[string]string{
		`null`:                              "invalid type: null, expected struct Duration",
		`[-1]`:                              "invalid value: integer `-1`, expected u64",
		`[0]`:                               "invalid length 1, expected struct Duration",
		`[1,2,3]`:                           "invalid length 3, expected fewer elements in array",
		`[4,4294967296]`:                    "invalid value: integer `4294967296`, expected u32",
		`{"nanos":1}`:                       "missing field `secs`",
		`{"x":1}`:                           "unknown field `x`, expected `secs` or `nanos`",
		`[18446744073709551615,1000000000]`: "overflow deserializing Duration",
	} {
		if err := json.Unmarshal([]byte(input), &d); err == nil || err.Error() != want || d != before {
			t.Errorf("%s: %+v %v", input, d, err)
		}
	}
}

func TestSystemTime(t *testing.T) {
	var v SystemTime
	want := uint32(345)
	if runtime.GOOS == "windows" {
		want = 300
	}
	args := NewArgs("set", json.RawMessage(`{"clock":{"secs_since_epoch":12,"nanos_since_epoch":1000000345}}`))
	if err := args.Decode("clock", "", &v); err != nil || v.SecsSinceEpoch != 13 || v.NanosSinceEpoch != want {
		t.Fatal(v, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]uint64
	if err := json.Unmarshal(b, &fields); err != nil || len(fields) != 2 || fields["secs_since_epoch"] != 13 || fields["nanos_since_epoch"] != uint64(want) {
		t.Fatal(fields, err)
	}
	before := v
	for input, want := range map[string]string{
		`[]`:                                "invalid length 0, expected struct SystemTime",
		`{"secs_since_epoch":0}`:            "missing field `nanos_since_epoch`",
		`[9223372036854775807,1000000000]`:  "overflow deserializing SystemTime",
		`[18446744073709551615,1000000000]`: "overflow deserializing SystemTime epoch offset",
	} {
		if err := json.Unmarshal([]byte(input), &v); err == nil || err.Error() != want || v != before {
			t.Errorf("%s: %+v %v", input, v, err)
		}
	}
	if runtime.GOOS == "windows" {
		if err := json.Unmarshal([]byte(`[910692730085,477580799]`), &v); err != nil || v.NanosSinceEpoch != 477580700 {
			t.Fatal(v, err)
		}
		if err := json.Unmarshal([]byte(`[910692730085,477580800]`), &v); err == nil {
			t.Fatal("accepted time past Windows limit")
		}
	}
}

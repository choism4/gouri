package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMapKeysAndValues(t *testing.T) {
	for _, tt := range []struct{ key, value, want string }{
		{"-128", "65535", ""},
		{"127", "0", ""},
		{"128", "1", "invalid value: integer `128`, expected i8 at line 1 column 3"},
		{"-0", "1", "invalid type: floating point `-0.0`, expected i8 at line 1 column 2"},
		{"2e0", "1", "invalid type: floating point `2.0`, expected i8 at line 1 column 3"},
		{"01", "1", "invalid number at line 1 column 2"},
		{" 2", "1", "invalid value: expected key to be a number in quotes"},
		{"2 ", "1", "invalid value: expected key to be a number in quotes"},
		{"2", "65536", "invalid value: integer `65536`, expected u16"},
	} {
		in := NewArgs("write", json.RawMessage(`{"groups":{"a":[{"`+tt.key+`":`+tt.value+`}]}}`))
		var dst map[string][]map[int]uint
		err := in.Decode("groups", ":i8:u16", &dst)
		if tt.want == "" {
			if err != nil || len(dst["a"]) != 1 || len(dst["a"][0]) != 1 {
				t.Error(dst, err)
			}
		} else if err == nil || !strings.HasSuffix(err.Error(), tt.want) || dst != nil {
			t.Errorf("%s/%s: %v, want %s", tt.key, tt.value, err, tt.want)
		}
	}
	in := NewArgs("write", json.RawMessage(`{"switches":{"true":1,"false":2},"bad":{"TRUE":1}}`))
	var switches map[bool]uint
	if err := in.Decode("switches", "u32", &switches); err != nil || switches[true] != 1 || switches[false] != 2 {
		t.Fatal(switches, err)
	}
	if err := in.Decode("bad", "u32", &switches); err == nil || !strings.HasSuffix(err.Error(), `invalid type: string "TRUE", expected a boolean`) {
		t.Fatal(err)
	}
}

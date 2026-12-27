package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	args := NewArgs("save", json.RawMessage(`{"ItemID":4,"itemId":2,"value":null,"no":false,"id":3,"id":7,"any":null}`))
	var n uint
	if err := args.Decode("itemId", "u32", &n); err != nil || n != 2 {
		t.Fatalf("itemId: %d %v", n, err)
	}
	if err := args.Decode("id", "u32", &n); err != nil || n != 7 {
		t.Fatalf("id: %d %v", n, err)
	}
	if err := args.Decode("itemID", "u32", &n); err == nil || !strings.Contains(err.Error(), "missing required key itemID") || n != 7 {
		t.Fatalf("case: %d %v", n, err)
	}
	var no *bool
	if err := args.Decode("no", "Option<bool>", &no); err != nil || no == nil || *no {
		t.Fatalf("false: %v %v", no, err)
	}
	for _, key := range []string{"value", "absent"} {
		optional := &n
		if err := args.Decode(key, "Option<u16>", &optional); err != nil || optional != nil {
			t.Fatalf("optional %s: %v %v", key, optional, err)
		}
	}
	var anyValue any = "original"
	if err := args.Decode("any", "serde_json::Value", &anyValue); err != nil || anyValue != nil {
		t.Fatalf("any: %v %v", anyValue, err)
	}
	if err := args.Decode("value", "u32", &n); err == nil || err.Error() != "invalid args `value` for command `save`: invalid type: null, expected u32" || n != 7 {
		t.Fatalf("null: %d %v", n, err)
	}
}

func TestIntegerWidth(t *testing.T) {
	for _, tc := range []struct{ kind, valid, invalid string }{
		{"i8", "-128", "128"}, {"i16", "32767", "-32769"}, {"i32", "-2147483648", "2147483648"},
		{"u8", "255", "-1"}, {"u16", "65535", "65536"}, {"u32", "4294967295", "4294967296"},
	} {
		args := NewArgs("cmd", json.RawMessage(`{"v":`+tc.valid+`,"invalid":`+tc.invalid+`}`))
		var out any
		if tc.kind[0] == 'i' {
			out = new(*int)
		} else {
			out = new(*uint)
		}
		check := func() {
			t.Helper()
			b, _ := json.Marshal(out)
			if string(b) != tc.valid {
				t.Errorf("%s: got %s, want %s", tc.kind, b, tc.valid)
			}
		}
		if err := args.Decode("v", "Option<"+tc.kind+">", out); err != nil {
			t.Fatal(err)
		}
		check()
		if err := args.Decode("invalid", "Option<"+tc.kind+">", out); err == nil || !strings.Contains(err.Error(), "expected "+tc.kind) {
			t.Errorf("%s: %v", tc.kind, err)
		}
		check()
	}
}

func TestByteVector(t *testing.T) {
	if string(ByteVector(nil)) != "[]" || string(ByteVector([]byte{0, 128, 255})) != "[0,128,255]" {
		t.Fatal("expected a JSON byte sequence")
	}
}

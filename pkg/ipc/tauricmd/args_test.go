package tauricmd

import (
	"encoding/json"
	"slices"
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
	if err := args.Decode("no", "", &no); err != nil || no == nil || *no {
		t.Fatalf("false: %v %v", no, err)
	}
	for _, key := range []string{"value", "absent"} {
		optional := &n
		if err := args.Decode(key, "u16", &optional); err != nil || optional != nil {
			t.Fatalf("optional %s: %v %v", key, optional, err)
		}
	}
	var anyValue any = "original"
	if err := args.Decode("any", "", &anyValue); err != nil || anyValue != nil {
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
		if err := args.Decode("v", tc.kind, out); err != nil {
			t.Fatal(err)
		}
		check()
		if err := args.Decode("invalid", tc.kind, out); err == nil || !strings.Contains(err.Error(), "expected "+tc.kind) {
			t.Errorf("%s: %v", tc.kind, err)
		}
		check()
	}
}

func TestBTreeSet(t *testing.T) {
	args := NewArgs("update", json.RawMessage(`{"items":[3,-1,3,10,-1],"bad":[1,128],"tags":["가","z","a","가"],"plain":[3,3,1],"flags":[true,true,false]}`))
	var items BTreeSet[int]
	if err := args.Decode("items", "i8", &items); err != nil || !slices.Equal(items, []int{-1, 3, 10}) {
		t.Fatal(items, err)
	}
	if err := args.Decode("bad", "i8", &items); err == nil || !strings.HasSuffix(err.Error(), "expected i8") || !slices.Equal(items, []int{-1, 3, 10}) {
		t.Fatal(items, err)
	}
	var tags BTreeSet[string]
	if err := args.Decode("tags", "char", &tags); err != nil || !slices.Equal(tags, []string{"a", "z", "가"}) {
		t.Fatal(tags, err)
	}
	var flags BTreeSet[bool]
	if err := args.Decode("flags", "", &flags); err != nil || !slices.Equal(flags, []bool{false, true}) {
		t.Fatal(flags, err)
	}
	var plain []int
	if err := args.Decode("plain", "i8", &plain); err != nil || !slices.Equal(plain, []int{3, 3, 1}) {
		t.Fatal(plain, err)
	}
}

func TestBTreeSetReply(t *testing.T) {
	data := BTreeSet[byte]{255, 1, 255, 3}
	for _, tc := range []struct {
		value any
		want  string
	}{
		{data, "[1,3,255]"},
		{BTreeSet[uint](nil), "[]"},
		{BTreeSet[uint]{8, 8, 1}, "[1,8]"},
		{BTreeSet[int64]{3, -1, 3}, "[-1,3]"},
		{BTreeSet[uint64]{10, 1, 7, 10}, "[1,7,10]"},
		{BTreeSet[bool]{true, true}, "[true]"},
		{BTreeSet[bool]{false, false}, "[false]"},
	} {
		if b, err := json.Marshal(tc.value); err != nil || string(b) != tc.want {
			t.Errorf("%T: %s, want %s: %v", tc.value, b, tc.want, err)
		}
	}
	if !slices.Equal(data, []byte{255, 1, 255, 3}) {
		t.Errorf("mutated reply: %v", data)
	}
}

func TestNonZeroIntegers(t *testing.T) {
	args := NewArgs("save", json.RawMessage(`{"ok":{"255":[-128,null,127]},"key":{"0":[]},"nested":{"1":[1,0]},"wide":{"256":[]},"float":{"1":[1.5]},"zero":0,"negative":-1}`))
	var out map[uint][]*int
	const hint = "NonZeroU8:NonZeroI8"
	if err := args.Decode("ok", hint, &out); err != nil || len(out[255]) != 3 || *out[255][0] != -128 || out[255][1] != nil || *out[255][2] != 127 {
		t.Fatalf("ok: %#v %v", out, err)
	}
	for key, want := range map[string]string{
		"key":    "invalid value: integer `0`, expected a nonzero u8 at line 1 column 1",
		"nested": "invalid value: integer `0`, expected a nonzero i8",
		"wide":   "invalid value: integer `256`, expected a nonzero u8 at line 1 column 3",
		"float":  "invalid type: floating point `1.5`, expected a nonzero i8",
	} {
		if err := args.Decode(key, hint, &out); err == nil || !strings.HasSuffix(err.Error(), want) || len(out[255]) != 3 {
			t.Errorf("%s: %#v %v", key, out, err)
		}
	}
	var signed int64
	if err := args.Decode("negative", "NonZeroI64", &signed); err != nil || signed != -1 {
		t.Fatal(signed, err)
	}
	if err := args.Decode("zero", "NonZeroI64", &signed); err == nil || !strings.HasSuffix(err.Error(), "expected a nonzero i64") || signed != -1 {
		t.Fatal(signed, err)
	}
}

func TestNestedIntegers(t *testing.T) {
	type Record struct {
		Score *int              `json:"score" tauriInt:"i32"`
		Sizes map[string][]uint `json:"sizes" tauriInt:"u16"`
	}
	var record Record
	args := NewArgs("save", json.RawMessage(`{"ok":{"score":-2147483648,"sizes":{"a":[0,65535]}},"big":{"score":2147483648,"sizes":{}},"nested":{"sizes":{"a":[65536]}},"list":[null,4294967296]}`))
	if err := args.Decode("ok", "", &record); err != nil || record.Score == nil || *record.Score != -2147483648 || len(record.Sizes["a"]) != 2 || record.Sizes["a"][1] != 65535 {
		t.Fatalf("record: %#v %v", record, err)
	}
	for key, want := range map[string]string{"big": "expected i32", "nested": "expected u16"} {
		if err := args.Decode(key, "", &record); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", key, err)
		}
	}
	if record.Score == nil || *record.Score != -2147483648 {
		t.Fatal("bad argument changed destination")
	}
	var numbers []*uint
	if err := args.Decode("list", "u32", &numbers); err == nil || !strings.Contains(err.Error(), "expected u32") {
		t.Errorf("list: %v", err)
	}
}

func TestByteVector(t *testing.T) {
	data := Bytes{0, 128, 255}
	var empty Bytes
	raw, err := json.Marshal([]*Bytes{nil, &empty, &data})
	if err != nil || string(raw) != "[null,[],[0,128,255]]" {
		t.Fatalf("byte arrays: %s %v", raw, err)
	}
}

func TestDecodeChannelToken(t *testing.T) {
	for token, want := range map[string]uint32{"__CHANNEL__:0": 0, "__CHANNEL__:+57": 57, "__CHANNEL__:007": 7, "__CHANNEL__:4294967295": 4294967295} {
		id, err := ParseChannelID(token)
		if err != nil || id != want {
			t.Fatalf("%q: %d %v", token, id, err)
		}
	}
	for _, token := range []string{"__CHANNEL__:-1", "__CHANNEL__:4294967296", "__CHANNEL__:", "__CHANNEL__:1 ", " __CHANNEL__:1", "__CHANNEL__:1.2", "other", ""} {
		body, _ := json.Marshal(map[string]string{"onEvent": token})
		args := NewArgs("accept", body)
		dst := "unchanged"
		err := args.DecodeChannel("onEvent", &dst)
		want := "invalid channel value `" + token + "`, expected a string in the `__CHANNEL__:ID` format"
		if err == nil || err.Error() != want || dst != "unchanged" {
			t.Fatalf("%q: %q %v", token, dst, err)
		}
	}
	for _, body := range []string{`{}`, `{"onEvent":null}`, `{"onEvent":42}`} {
		args := NewArgs("accept", json.RawMessage(body))
		var token string
		if err := args.DecodeChannel("onEvent", &token); err == nil || !strings.HasPrefix(err.Error(), "invalid args `onEvent` for command `accept`: ") {
			t.Fatalf("%s: %v", body, err)
		}
	}
}

func TestDecodeFixedArray(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{`[0,255]`, ""},
		{`"AA=="`, `invalid type: string "AA==", expected an array of length 2`},
		{`[1]`, "invalid length 1, expected an array of length 2"},
		{`[1,2,3,4]`, "invalid length 4, expected fewer elements in array"},
		{`[256]`, "invalid value: integer `256`, expected u8"},
		{`[0,-1,2]`, "invalid value: integer `-1`, expected u8"},
	} {
		args := NewArgs("save", json.RawMessage(`{"data":`+tc.value+`}`))
		var data [2]byte
		err := args.Decode("data", "u8", &data)
		if tc.want == "" {
			if err != nil || data != [2]byte{0, 255} {
				t.Errorf("%s: data=%v, err=%v", tc.value, data, err)
			}
		} else if err == nil || err.Error() != "invalid args `data` for command `save`: "+tc.want {
			t.Errorf("%s: got %v, want %s", tc.value, err, tc.want)
		}
	}
}

func TestRustChar(t *testing.T) {
	type Glyph string
	a := NewArgs("label", json.RawMessage(`{"single":"💡","seq":[null,"한"],"empty":"","multi":"a\u0301","control":"x\u0000","num":1,"keys":{"ab":"x"},"words":{"name":"y"}}`))
	var value Glyph
	if err := a.Decode("single", "char", &value); err != nil || value != "💡" {
		t.Fatalf("%q %v", value, err)
	}
	var seq []*Glyph
	if err := a.Decode("seq", "char", &seq); err != nil || len(seq) != 2 || seq[0] != nil || seq[1] == nil || *seq[1] != "한" {
		t.Fatalf("%+v %v", seq, err)
	}
	for key, want := range map[string]string{
		"empty":   `invalid value: string "", expected a character`,
		"multi":   `invalid value: string "a\u{301}", expected a character`,
		"control": `invalid value: string "x\0", expected a character`,
		"num":     "invalid type: integer `1`, expected a character",
	} {
		err := a.Decode(key, "char", &value)
		if err == nil || !strings.HasSuffix(err.Error(), want) || value != "💡" {
			t.Errorf("%s: %q %v", key, value, err)
		}
	}
	var m map[Glyph]string
	if err := a.Decode("keys", "char:", &m); err == nil || !strings.HasSuffix(err.Error(), `invalid value: string "ab", expected a character`) {
		t.Fatalf("key: %v", err)
	}
	if err := a.Decode("words", "char", &m); err != nil || m["name"] != "y" {
		t.Fatalf("key without hint: %v %v", m, err)
	}
	var marker Glyph
	if err := DecodeStruct([]byte("{}"), "Letter", false, Field{Name: "marker", Dest: &marker, Integer: "char", Default: true}); err != nil || marker != "\x00" {
		t.Errorf("default: %q %v", marker, err)
	}
}

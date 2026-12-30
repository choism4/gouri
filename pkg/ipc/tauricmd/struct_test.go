package tauricmd

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStructDefaultAndAlias(t *testing.T) {
	for _, tc := range []struct {
		data    string
		value   int
		failure string
	}{
		{`{"label":"abc"}`, 30, ""}, {`["a"]`, 30, ""},
		{`{"label":"abc","days":0}`, 0, ""}, {`{"label":"abc","count":5}`, 5, ""},
		{`{"label":"abc","days":null}`, 0, "invalid type: null, expected i8"},
		{`{"label":"abc","days":128}`, 0, "invalid value: integer `128`, expected i8"},
		{`{"label":"abc","days":1,"count":1}`, 0, "duplicate field `days`"},
		{`{"x":true}`, 0, "unknown field `x`, expected one of `label`, `count`, `days`"},
		{`[]`, 0, "invalid length 0, expected struct Example with 2 elements"},
		{`["label",0,3]`, 0, "invalid length 3, expected fewer elements in array"},
	} {
		var s string
		var n int
		err := DecodeStruct([]byte(tc.data), "Example", true, Field{Name: "label", Dest: &s}, Field{Name: "days", Aliases: []string{"count"}, Dest: &n, Integer: "i8", Default: true, DefaultJSON: "30"})
		if tc.failure != "" {
			if err == nil || err.Error() != tc.failure {
				t.Errorf("%s: got %v, want %s", tc.data, err, tc.failure)
			}
		} else if err != nil || s == "" || n != tc.value {
			t.Errorf("%s: %s %d %v", tc.data, s, n, err)
		}
	}
}

func TestFlattenedStructConsumesKeys(t *testing.T) {
	var user struct {
		Name string `json:"name"`
	}
	var other map[string]bool
	var empty []int
	var labels map[string]string
	data := []byte(`{"name":"abc","online":true}`)
	err := DecodeStruct(data, "State", false,
		Field{Name: "empty", Dest: &empty, Default: true},
		Field{Name: "labels", Dest: &labels, Default: true},
		Field{Dest: &user, Flatten: true, Keys: []string{"name"}},
		Field{Dest: &other, Flatten: true})
	if err != nil || user.Name != "abc" || !reflect.DeepEqual(other, map[string]bool{"online": true}) || empty == nil || labels == nil {
		t.Fatalf("%v %v %v %v %v", user, other, empty, labels, err)
	}
	if err := DecodeStruct(data, "Invalid", false, Field{Name: "nil"}); err == nil || !strings.Contains(err.Error(), "pointer") {
		t.Fatalf("bad target %v", err)
	}
}

func TestDecodeTuple(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`["blue",null]`, ""},
		{`["blue",32768]`, "invalid value: integer `32768`, expected i16"},
		{`["blue"]`, "invalid length 1, expected a tuple of size 2"},
		{`["blue",1,0]`, "invalid length 3, expected fewer elements in array"},
		{`[false]`, "invalid type: boolean `false`, expected a string"},
		{`{}`, "invalid type: map, expected a tuple of size 2"},
	} {
		var label string
		var count *int
		err := DecodeTuple([]byte(tc.data), Field{Dest: &label}, Field{Dest: &count, Integer: "i16"})
		if tc.want == "" {
			if err != nil || label != "blue" || count != nil {
				t.Errorf("%s: %s %v %v", tc.data, label, count, err)
			}
		} else if err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.data, err, tc.want)
		}
	}
	if DecodeTuple([]byte("[1]"), Field{}) == nil {
		t.Error("accepted missing destination")
	}
}

func TestPositionalStructs(t *testing.T) {
	if err := DecodeUnitStruct([]byte("null"), "Marker"); err != nil {
		t.Fatal(err)
	}
	if err := DecodeUnitStruct([]byte("[]"), "Marker"); err == nil || err.Error() != "invalid type: sequence, expected unit struct Marker" {
		t.Errorf("unit struct: %v", err)
	}
	if err := DecodeTupleStruct([]byte("[]"), "Empty"); err != nil {
		t.Fatal(err)
	}
	if err := DecodeTupleStruct([]byte("null"), "Empty"); err == nil || err.Error() != "invalid type: null, expected tuple struct Empty" {
		t.Errorf("empty tuple: %v", err)
	}
	var id uint
	if err := DecodeNewtype([]byte("65535"), Field{Dest: &id, Integer: "u16"}); err != nil || id != 65535 {
		t.Errorf("id = %d, err = %v", id, err)
	}
	if err := DecodeNewtype([]byte("65536"), Field{Dest: &id, Integer: "u16"}); err == nil || err.Error() != "invalid value: integer `65536`, expected u16" {
		t.Errorf("overflow: %v", err)
	}
	if DecodeNewtype([]byte("1"), Field{}) == nil || DecodeUnitStruct(nil, "Unit") == nil || DecodeNewtype(nil, Field{Dest: &id}) == nil {
		t.Error("invalid newtype or unit input accepted")
	}
	for _, tc := range []struct{ data, failure string }{
		{`[1,null]`, ""}, {`[1,2,true]`, ""},
		{`[1]`, "invalid length 1, expected tuple struct MapPoint with 3 elements"},
		{`[128]`, "invalid value: integer `128`, expected i8"},
		{`[1,null,null]`, "invalid type: null, expected a boolean"},
		{`[1,null,true,1]`, "invalid length 4, expected fewer elements in array"},
	} {
		var n int
		var value *uint16
		var enabled bool
		err := DecodeTupleStruct([]byte(tc.data), "MapPoint", Field{Dest: &n, Integer: "i8"}, Field{Dest: &value}, Field{Dest: &enabled, Default: true, DefaultJSON: "true"})
		if tc.failure == "" {
			if err != nil || n != 1 || !enabled {
				t.Errorf("%s: %d %v %v", tc.data, n, enabled, err)
			}
		} else if err == nil || err.Error() != tc.failure {
			t.Errorf("%s: %v, want %s", tc.data, err, tc.failure)
		}
	}
}

func TestOptionWithCustomDeserializer(t *testing.T) {
	for _, tc := range []struct {
		input         string
		required, def bool
		want          string
	}{
		{`{}`, false, false, "nil"},
		{`{}`, true, false, "missing field `at`"},
		{`{}`, true, true, "nil"},
		{`{"at":null}`, true, false, "nil"},
		{`{"at":0}`, true, false, "0"},
		{`{"at":-123}`, true, false, "-123"},
		{`{"at":"0"}`, true, false, `invalid type: string "0", expected a unix timestamp in milliseconds`},
	} {
		var at *int64
		err := DecodeStruct([]byte(tc.input), "Packet", false, Field{Name: "at", Dest: &at, Integer: "ts_milliseconds", Required: tc.required, Default: tc.def})
		result := "nil"
		if err != nil {
			result = err.Error()
		} else if at != nil {
			result = strconv.FormatInt(*at, 10)
		}
		if result != tc.want {
			t.Errorf("%+v got %q", tc, result)
		}
	}
}

func TestStructChronoDefaults(t *testing.T) {
	for hint, want := range map[string]string{
		"NaiveDate": "1970-01-01", "NaiveTime": "00:00:00", "NaiveDateTime": "1970-01-01T00:00:00",
		"DateTimeUtc": "1970-01-01T00:00:00Z", "DateTimeFixedOffset": "1970-01-01T00:00:00Z",
		"DateTimeLocal": time.Unix(0, 0).Local().Format(time.RFC3339),
		"char":          "\x00", "": "",
	} {
		for _, data := range []string{"{}", "[]"} {
			var got string
			var ptr *string
			err := DecodeStruct([]byte(data), "Packet", false, Field{Name: "at", Dest: &got, Default: true, Integer: hint}, Field{Name: "maybe", Dest: &ptr, Default: true, Integer: hint})
			if err != nil || got != want || ptr != nil {
				t.Errorf("%s %s: %q %v %v, want %q and nil", hint, data, got, ptr, err, want)
			}
		}
	}
}

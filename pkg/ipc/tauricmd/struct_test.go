package tauricmd

import (
	"reflect"
	"strings"
	"testing"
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

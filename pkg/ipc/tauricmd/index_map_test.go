package tauricmd

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestIndexMapOrder(t *testing.T) {
	payload := json.RawMessage(`{"items":{"z":1,"a":2,"z":3,"b":5},"empty":{},"invalid":[]}`)
	for _, ordered := range []bool{false, true} {
		a := NewArgs("inspect", payload).WithPreserveOrder(ordered)
		var values IndexMap[string, uint]
		if err := a.Decode("items", "u8", &values); err != nil {
			t.Fatal(err)
		}
		want := `{"a":2,"b":5,"z":3}`
		if ordered {
			want = `{"z":3,"a":2,"b":5}`
		}
		if b, err := json.Marshal(values); err != nil || string(b) != want {
			t.Fatalf("order=%v got %s %v", ordered, b, err)
		}
		if err := a.Decode("invalid", "u8", &values); err == nil || !strings.HasSuffix(err.Error(), "expected a map") || values.Len() != 3 {
			t.Fatal(values.Keys(), err)
		}
		if err := a.Decode("empty", "u8", &values); err != nil || values.Len() != 0 {
			t.Fatal(values.Keys(), err)
		}
	}
}

func TestIndexMapUpdate(t *testing.T) {
	var m IndexMap[string, []string]
	if m.Len() != 0 || len(m.Keys()) != 0 {
		t.Fatal("nonempty zero value")
	}
	if data, err := json.Marshal(m); err != nil || string(data) != "{}" {
		t.Fatal(string(data), err)
	}
	if _, ok := m.Get("beta"); ok {
		t.Fatal("ghost key")
	}
	if _, ok := m.Insert("beta", []string{"first"}); ok {
		t.Fatal("ghost value")
	}
	m.Insert("alpha", nil)
	if old, ok := m.Insert("beta", []string{"second"}); !ok || old[0] != "first" {
		t.Fatal(old, ok)
	}
	a := m.Keys()
	a[0] = "untouched"
	if !slices.Equal(m.Keys(), []string{"beta", "alpha"}) {
		t.Fatal(m.Keys())
	}
	data, err := json.Marshal(m)
	if err != nil || string(data) != `{"beta":["second"],"alpha":[]}` {
		t.Fatal(string(data), err)
	}
	other := m
	if _, ok := other.ShiftRemove("absent"); ok {
		t.Fatal("removed missing key")
	}
	if old, ok := other.ShiftRemove("beta"); !ok || old[0] != "second" {
		t.Fatal(old, ok)
	}
	other.Insert("beta", []string{"third"})
	if !slices.Equal(m.Keys(), []string{"alpha", "beta"}) {
		t.Fatal(m.Keys())
	}
	for k := range m.All() {
		if k != "alpha" {
			t.Fatal(k)
		}
		break
	}
}

func TestIndexMapNested(t *testing.T) {
	args := NewArgs("inspect", json.RawMessage(`{"entries":{"-3":{"z":[0,255],"a":[42]},"-4":{"a":[]}},"badKey":{"-129":{}},"badChar":{"5":{"word":[]}},"badValue":{"5":{"x":[256]}}}`)).WithPreserveOrder(true)
	var value IndexMap[int, IndexMap[string, Bytes]]
	const hint = "i8:char:"
	if err := args.Decode("entries", hint, &value); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, expected string }{{"badKey", "i8"}, {"badChar", "character"}, {"badValue", "u8"}} {
		if err := args.Decode(tc.name, hint, &value); err == nil || !strings.Contains(err.Error(), tc.expected) {
			t.Errorf("%s %v", tc.name, err)
		}
	}
	b, err := json.Marshal(value)
	if err != nil || string(b) != `{"-3":{"z":[0,255],"a":[42]},"-4":{"a":[]}}` {
		t.Fatal(string(b), err)
	}
	var bools IndexMap[bool, string]
	if err := json.Unmarshal([]byte(`{"true":"A","false":"B"}`), &bools); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(bools); err != nil || string(got) != `{"true":"A","false":"B"}` {
		t.Fatal(string(got), err)
	}
}

func TestIndexMapPathKeys(t *testing.T) {
	const payload = `{"paths":{"dir//file":1,"./dir/file":2,"dir/./file":3,"dir/sub/../file":4}}`
	a := NewArgs("inspect", json.RawMessage(payload)).WithPreserveOrder(true)
	var paths IndexMap[PathBuf, uint]
	if err := a.Decode("paths", "PathBuf:u16", &paths); err != nil {
		t.Fatal(err)
	}
	want := `{"dir//file":3,"./dir/file":2,"dir/sub/../file":4}`
	if data, err := json.Marshal(paths); err != nil || string(data) != want {
		t.Fatal(string(data), err)
	}
	var plain map[string]uint
	if err := a.Decode("paths", "PathBuf:u16", &plain); err != nil || len(plain) != 3 || plain["dir//file"] != 3 {
		t.Fatal(plain, err)
	}
	if old, ok := paths.Insert("dir/file/", 5); !ok || old != 3 {
		t.Fatal(old, ok)
	}
	if got, ok := paths.Get("dir/file"); !ok || got != 5 {
		t.Fatal(got, ok)
	}
	if old, ok := paths.ShiftRemove("dir/file/."); !ok || old != 5 || !slices.Equal(paths.Keys(), []PathBuf{"./dir/file", "dir/sub/../file"}) {
		t.Fatal(paths.Keys(), old, ok)
	}
	if old, ok := paths.Insert("dir/file", 6); ok || old != 0 || paths.Keys()[2] != "dir/file" {
		t.Fatal(paths.Keys(), old, ok)
	}
	if err := a.Decode("paths", "u16", &plain); err != nil || len(plain) != 4 {
		t.Fatal(plain, err)
	}
}

package ipc_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestTauriObjectOrder(t *testing.T) {
	var obj, child ipc.TauriObject
	child.Field("width", 800)
	child.Field("active", true)
	obj.Field("title", "화면")
	obj.Flatten(child)
	obj.Flatten(map[string]string{})
	obj.Flatten((*int)(nil))
	obj.Field("rows", []int(nil))
	obj.Field("labels", map[string]bool(nil))
	obj.Field("a,\"b", math.Inf(1))
	obj.Field("", nil)
	raw, err := ipc.MarshalTauriJSON(obj)
	if want := `{"title":"화면","width":800,"active":true,"rows":[],"labels":{},"a,\"b":null,"":null}`; err != nil || string(raw) != want {
		t.Fatalf("got %s, %v", raw, err)
	}
	var collision ipc.TauriObject
	collision.Field("x", 2)
	collision.Flatten(map[string]int{"x": 3})
	raw, err = json.Marshal(collision)
	var got map[string]int
	if err != nil || json.Unmarshal(raw, &got) != nil || got["x"] != 3 {
		t.Fatalf("got %s, %v", raw, err)
	}
}

func TestTauriObjectFirstFailure(t *testing.T) {
	var obj ipc.TauriObject
	obj.Flatten(2)
	obj.Field("bad", make(chan int))
	if raw, err := json.Marshal(obj); err == nil || !strings.Contains(err.Error(), "cannot flatten") || raw != nil {
		t.Fatalf("%q, %v", raw, err)
	}
}

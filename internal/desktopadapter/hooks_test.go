package desktopadapter

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// Every callback can be replaced alone, and a nil one leaves the last.
func TestSetWindowLifecycleHooks(t *testing.T) {
	kind := reflect.TypeFor[core.WindowLifecycleHooks]()
	calls := map[string]int{}
	fill := func(n core.WindowLifecycleHooks, i int, by string) core.WindowLifecycleHooks {
		f := reflect.ValueOf(&n).Elem().Field(i)
		f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) []reflect.Value {
			calls[by]++
			out := make([]reflect.Value, f.Type().NumOut())
			for j := range out {
				out[j] = reflect.Zero(f.Type().Out(j))
			}
			return out
		}))
		return n
	}
	for changed := range kind.NumField() {
		h := NewHooks(Callbacks{})
		var all core.WindowLifecycleHooks
		for i := range kind.NumField() {
			all = fill(all, i, "old")
		}
		h.SetWindowLifecycleHooks(all)
		h.SetWindowLifecycleHooks(fill(core.WindowLifecycleHooks{}, changed, "new"))
		now := reflect.ValueOf(h.get().WindowLifecycleHooks)
		for i := range kind.NumField() {
			clear(calls)
			f := now.Field(i)
			if f.IsNil() {
				t.Errorf("%s is lost when %s changes", kind.Field(i).Name, kind.Field(changed).Name)
				continue
			}
			in := make([]reflect.Value, f.Type().NumIn())
			for j := range in {
				in[j] = reflect.Zero(f.Type().In(j))
			}
			f.Call(in)
			if (calls["new"] == 1) != (i == changed) || calls["new"]+calls["old"] != 1 {
				t.Errorf("%s after %s has changed: %v", kind.Field(i).Name, kind.Field(changed).Name, calls)
			}
		}
	}
	if (*Hooks)(nil).get().OnNavigation != nil {
		t.Error("callbacks out of nothing")
	}
}

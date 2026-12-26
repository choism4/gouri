package desktopadapter

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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

// A window that was made without the bridge stays without, also while its last event is on the way.
func TestIPCDisabled(t *testing.T) {
	a := &App{}
	with, without, leaving := &NativeWindow{label: "with"}, &NativeWindow{label: "without", disableIPC: true}, &NativeWindow{label: "leaving", disableIPC: true}
	a.windows, a.leaving = []*NativeWindow{with, without}, []*NativeWindow{leaving}
	for label, want := range map[string]bool{"with": false, "without": true, "leaving": true, "other": false} {
		if a.IPCDisabled(label) != want {
			t.Errorf("%s is disabled: %v", label, !want)
		}
	}
	var log strings.Builder
	o := IPCOptions{Policy: ipc.AllowAll(), Disabled: a.IPCDisabled, Logger: slog.New(slog.NewTextHandler(&log, nil))}
	if refused := callOver(t, o, "gouri://localhost/?token=secret", "greet"); refused != "" || log.Len() != 0 {
		t.Errorf("refused %q, log %q", refused, &log)
	}
	with.disableIPC, with.label = true, "main"
	refused := callOver(t, o, "gouri://localhost/?token=secret", "greet")
	if !strings.Contains(refused, "ipc disabled") {
		t.Errorf("refused %q", refused)
	}
	for _, want := range []string{"ipc_permission_denied", "window=main", "cmd=greet", "origin=gouri://localhost", "ipc disabled"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("%q is missing in %q", want, &log)
		}
	}
	if strings.Contains(log.String(), "secret") {
		t.Errorf("the log has the query: %q", &log)
	}
}

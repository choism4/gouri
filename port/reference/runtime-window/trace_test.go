// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func recorded(size int) *recorder {
	r := newRecorder()
	r.event("Ready", nil)
	r.event("WindowEvent", map[string]any{"label": "main", "event": "Resized", "value": []int{size, 2}})
	r.fact("title", "x", nil)
	r.fact("gone", "x", os.ErrClosed)
	r.cut("exit")
	r.fact("exit code", int32(7), nil)
	r.cut("")
	return r
}

func write(t *testing.T, name string, r *recorder, run int, complete bool) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "1.json")
	r.save(file, run, complete)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `"runtime": "gouri"`, `"runtime": "`+name+`"`, 1))
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCompare(t *testing.T) {
	tauri := write(t, "tauri", recorded(1), 1, true)
	for name, c := range map[string]struct {
		dir  string
		code int
	}{
		"equal":           {write(t, "gouri", recorded(1), 1, true), 0},
		"another value":   {write(t, "gouri", recorded(3), 1, true), 1},
		"cut off":         {write(t, "gouri", recorded(1), 1, false), 2},
		"not Gouri":       {tauri, 2},
		"nothing to read": {t.TempDir(), 2},
	} {
		if code := compareDirs(tauri, c.dir); code != c.code {
			t.Errorf("%s: %d", name, code)
		}
	}
}

func TestDifferences(t *testing.T) {
	load := func(dir, name string) trace {
		all, err := loadTraces(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		return all[0]
	}
	a, b := recorded(1), recorded(1)
	b.steps[0].Streams["host"][0], b.steps[0].Streams["host"][1] = b.steps[0].Streams["host"][1], b.steps[0].Streams["host"][0]
	b.steps[1].Facts["exit code"] = 0
	got := strings.Join(differences(load(write(t, "tauri", a, 1, true), "tauri"), load(write(t, "gouri", b, 1, true), "gouri")), "\n")
	want := `tauri  00 launch: event 00 Ready null
tauri  00 launch: event 01 WindowEvent {"event":"Resized","label":"main","value":[1,2]}
gouri  00 launch: event 00 WindowEvent {"event":"Resized","label":"main","value":[1,2]}
gouri  00 launch: event 01 Ready null
tauri  01 exit: exit code = 7
gouri  01 exit: exit code = 0`
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

func TestOrdered(t *testing.T) {
	focused := event{"WindowEvent", map[string]any{"event": "Focused", "value": true}}
	lost := event{"WindowEvent", map[string]any{"event": "Focused", "value": false}}
	resized := event{"WindowEvent", map[string]any{"event": "Resized"}}
	protocol, ipc, result := event{"protocol", 1}, event{"ipc", 2}, event{"result", 3}
	for _, c := range []struct{ in, want []event }{
		{[]event{protocol, focused}, []event{focused, protocol}},
		{[]event{focused, protocol}, []event{focused, protocol}},
		{[]event{protocol, ipc, focused, lost}, []event{focused, lost, protocol, ipc}},
		{[]event{ipc, result}, []event{result, ipc}},
		{[]event{result, ipc}, []event{result, ipc}},
		// These orders count.
		{[]event{lost, focused}, []event{lost, focused}},
		{[]event{resized, focused}, []event{resized, focused}},
		{[]event{protocol, resized, focused}, []event{protocol, resized, focused}},
		{[]event{ipc, protocol}, []event{ipc, protocol}},
		{[]event{protocol, result}, []event{protocol, result}},
	} {
		if got := ordered(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSettle(t *testing.T) {
	r := newRecorder()
	begin := time.Now()
	time.AfterFunc(50*time.Millisecond, func() { r.event("a", []int{1}) })
	r.settle(event{"a", []int32{1}})
	if waited := time.Since(begin); waited < quiet || len(r.events) != 1 {
		t.Errorf("after %v: %v", waited, r.events)
	}
}

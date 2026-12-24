// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// recorded is a run that has just what the scenario needs, written by the recorder itself.
func recorded(scenario, system string, size int) *recorder {
	r := newRecorder()
	r.scenario = scenario
	steps := scenarios[scenario](system)
	r.event("Ready", nil)
	for i, s := range steps {
		if i > 0 {
			r.cut(s.name)
		}
		for _, e := range s.events {
			if e.Data == nil {
				e.Data = size // any data will do
			}
			r.event(e.Name, e.Data)
		}
		for _, name := range s.values {
			r.fact(name, []int{size, 2}, nil)
		}
		for _, name := range s.nulls {
			r.fact(name, nil, nil)
		}
		for _, name := range s.calls {
			r.fact(name, "ok", nil)
		}
		for _, name := range s.errors {
			r.fact(name, nil, os.ErrClosed)
		}
		for name, value := range s.exact {
			r.fact(name, value, nil)
		}
		for name, d := range s.departs {
			r.fact(name, d.tauri, nil)
		}
	}
	r.event("Exit", nil)
	r.cut("")
	return r
}

// put writes the trace as a run of the side, and changes it first.
func put(t *testing.T, dir, side, scenario, system string, r *recorder, run int, change func(*trace)) {
	t.Helper()
	file := filepath.Join(dir, fmt.Sprintf("%d.json", run))
	r.save(file, run, true)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var all trace
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	all.Runtime, all.Scenario, all.OS = side, scenario, system
	for i, s := range scenarios[scenario](system) {
		for name, d := range s.departs {
			all.Steps[i].Facts[name] = d.of(side)
		}
	}
	if change != nil {
		change(&all)
	}
	if data, err = json.Marshal(all); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// three writes three runs. The change is made to the second one.
func three(t *testing.T, side, scenario, system string, size int, change func(*trace)) string {
	t.Helper()
	dir := t.TempDir()
	for run := 1; run <= 3; run++ {
		c := change
		if run != 2 {
			c = nil
		}
		put(t, dir, side, scenario, system, recorded(scenario, system, size), run, c)
	}
	return dir
}

func forEach(t *testing.T, f func(t *testing.T, scenario, system string)) {
	for scenario := range scenarios {
		for _, system := range []string{"windows", "darwin", "linux"} {
			if scenario == "runtime-window-webkitgtk" && system != "linux" {
				continue
			}
			if strings.HasSuffix(scenario, "-macos") && system != "darwin" {
				continue
			}
			t.Run(scenario+" "+system, func(t *testing.T) { t.Parallel(); f(t, scenario, system) })
		}
	}
}

func TestCompare(t *testing.T) {
	forEach(t, func(t *testing.T, scenario, system string) {
		tauri := three(t, "tauri", scenario, system, 1, nil)
		for name, c := range map[string]struct {
			dir  string
			code int
		}{
			"equal":           {three(t, "gouri", scenario, system, 1, nil), 0},
			"another value":   {three(t, "gouri", scenario, system, 3, nil), 1},
			"not Gouri":       {tauri, 2},
			"nothing to read": {t.TempDir(), 2},
		} {
			if code := compareDirs(scenario, tauri, c.dir); code != c.code {
				t.Errorf("%s: %d", name, code)
			}
		}
	})
	other := three(t, "gouri", "runtime-window", "darwin", 1, nil)
	if code := compareDirs("runtime-window", three(t, "tauri", "runtime-window", "windows", 1, nil), other); code != 2 {
		t.Errorf("two systems: %d", code)
	}
}

// Both sides have the same fault, so a comparison alone would call them equal.
func TestCompareRefusesEqualFaults(t *testing.T) {
	last := func(t *trace) *step { return &t.Steps[len(t.Steps)-1] }
	host := func(s *step, change func([]event) []event) { s.Streams["host"] = change(s.Streams["host"]) }
	faults := map[string]func(*trace){
		"only one timeout": func(t *trace) {
			t.Steps = []step{{Name: "launch", Streams: map[string][]event{"host": {{gaveUp, nil}}}}}
		},
		"a timeout in a whole run": func(t *trace) {
			host(&t.Steps[2], func(e []event) []event { return append(e, event{gaveUp, nil}) })
		},
		"the run took too long": func(t *trace) { last(t).Name = tooLong },
		"cut off":               func(t *trace) { t.Complete = false },
		"another scenario":      func(t *trace) { t.Scenario = "launch" },
		"the same run twice":    func(t *trace) { t.Run = 1 },
		"a copied recording":    func(t *trace) { t.RunID = strings.TrimSuffix(t.RunID, "2") + "1" },
		"no recording":          func(t *trace) { t.RunID = "" },
		"a step is missing":     func(t *trace) { t.Steps = slices.Delete(t.Steps, 1, 2) },
		"the end is missing":    func(t *trace) { t.Steps = t.Steps[:len(t.Steps)-1] },
		"one step more":         func(t *trace) { t.Steps = append(t.Steps, step{Name: "more"}) },
		"no Ready":              func(t *trace) { host(&t.Steps[0], func(e []event) []event { return e[1:] }) },
		"Ready twice":           func(t *trace) { host(&t.Steps[0], func(e []event) []event { return append(e, e[0]) }) },
		"a late Ready": func(t *trace) {
			host(&t.Steps[0], func(e []event) []event { return e[1:] })
			host(&t.Steps[1], func(e []event) []event { return append(e, event{"Ready", nil}) })
		},
		"no Exit":     func(t *trace) { host(last(t), func(e []event) []event { return e[:len(e)-1] }) },
		"Exit twice":  func(t *trace) { host(last(t), func(e []event) []event { return append(e, event{"Exit", nil}) }) },
		"after Exit":  func(t *trace) { host(last(t), func(e []event) []event { return append(e, event{"title", nil}) }) },
		"other code":  func(t *trace) { last(t).Facts["exit code"] = 0 },
		"extra error": func(t *trace) { t.Steps[1].Facts["more"] = "(error)" },
		"extra null":  func(t *trace) { t.Steps[1].Facts["more"] = nil },
	}
	forEach(t, func(t *testing.T, scenario, system string) {
		refused := func(name string, change func(*trace)) {
			t.Helper()
			a, b := three(t, "tauri", scenario, system, 1, change), three(t, "gouri", scenario, system, 1, change)
			if code := compareDirs(scenario, a, b); code != 2 {
				t.Errorf("%s: %d", name, code)
			}
		}
		for name, change := range faults {
			refused(name, change)
		}
		whole := three(t, "tauri", scenario, system, 1, nil)
		if err := os.Remove(filepath.Join(whole, "3.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := loadTraces(whole, "tauri", scenario); err == nil {
			t.Error("two runs are accepted")
		}
		// Every single thing that the scenario needs.
		r := recorded(scenario, system, 1)
		all := trace{Runtime: "tauri", OS: system, Scenario: scenario, Complete: true, Steps: r.steps}
		if err := all.check(scenario); err != nil {
			t.Fatal(err)
		}
		want := scenarios[scenario](system)
		for i, s := range all.Steps {
			for name, value := range s.Facts {
				delete(s.Facts, name)
				if s.check(want[i], all.Runtime) == nil {
					t.Errorf("step %q is accepted without the fact %q", s.Name, name)
				}
				s.Facts[name] = "(error)"
				if s.check(want[i], all.Runtime) == nil && value != "(error)" {
					t.Errorf("step %q is accepted with an error as %q", s.Name, name)
				}
				s.Facts[name] = value
			}
			events := s.Streams["host"]
			for j := range events {
				s.Streams["host"] = slices.Delete(slices.Clone(events), j, j+1)
				if all.check(scenario) == nil {
					t.Errorf("step %d %q is accepted without the event %v", i, s.Name, events[j])
				}
			}
			s.Streams["host"] = events
		}
	})
}

// The steps that both programs make are the steps that a trace needs.
func TestStepsOfThePrograms(t *testing.T) {
	want := []string{}
	for _, s := range commonSteps("darwin")[1:] {
		want = append(want, s.name)
	}
	for _, file := range []string{"run.go", "probe/src/main.rs"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range regexp.MustCompile(`rec\.cut\("([^"]+)"\)`).FindAllStringSubmatch(string(data), -1) {
			if m[1] != tooLong {
				got = append(got, m[1])
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s has the steps %q, not %q", file, got, want)
		}
	}
	// Only Windows has one step more, before the end.
	var windows []string
	for _, s := range commonSteps("windows")[1:] {
		windows = append(windows, s.name)
	}
	if !slices.Equal(windows, slices.Insert(slices.Clone(want), len(want)-1, "Windows graphics")) {
		t.Errorf("Windows has the steps %q", windows)
	}
	for _, file := range []string{"graphics_windows.go", "probe/src/graphics.rs"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(data), "rec.cut("); n != 1 || !strings.Contains(string(data), `rec.cut("Windows graphics")`) {
			t.Errorf("%s has %d steps", file, n)
		}
	}
	var webkit []string
	for _, step := range scenarios["runtime-window-webkitgtk"]("linux")[1:] {
		webkit = append(webkit, step.name)
	}
	if !slices.Equal(webkit, want) {
		t.Fatalf("Linux with WebKitGTK has steps %q, want %q", webkit, want)
	}
	linux := slices.DeleteFunc(want, func(name string) bool {
		return slices.Contains([]string{"scripts", "navigation", "child web view", "reparent"}, name)
	})
	for i, s := range commonSteps("linux")[1:] {
		if i >= len(linux) || s.name != linux[i] {
			t.Errorf("step %d of Linux is %q", i+1, s.name)
		}
	}
}

// The same for the scenario "macos", whose steps are in a list.
func TestStepsOfTheMacOSPrograms(t *testing.T) {
	var changes, windows []string
	for _, s := range macosSteps("darwin")[1:] {
		if label, ok := strings.CutPrefix(s.name, "window "); !ok {
			changes = append(changes, s.name)
		} else if !strings.HasSuffix(label, " ends") {
			windows = append(windows, label)
		}
	}
	native := append(append(nativeValues("a"), buttonValues("a")...), "a.badge")
	slices.Sort(native)
	for file, find := range map[string][3]string{
		"run_macos.go":       {`\{"([^"]+)", \d+, func|rec\.cut\("([^"]+)"\)`, `\{"([^"]+)", \d+, builder`, `out\["([^"]+)"\]|"([a-z]+ button)"`},
		"probe/src/macos.rs": {`\("([^"]+)", \d+, Box|rec\.cut\("([^"]+)"\)`, `\("([^"]+)", \d+, new`, `out\.push\(\("([^"]+)"|"([a-z]+ button)"`},
	} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		all := func(pattern string) (out []string) {
			for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(data), -1) {
				if name := strings.Join(m[1:], ""); name != "" {
					out = append(out, name)
				}
			}
			return
		}
		// The red button is after the windows, and is written with its own cut.
		if got := all(find[0]); !slices.Equal(got, changes) {
			t.Errorf("%s has the steps %q, not %q", file, got, changes)
		}
		if got := all(find[1]); !slices.Equal(got, windows) {
			t.Errorf("%s has the windows %q, not %q", file, got, windows)
		}
		var asked []string
		for _, name := range all(find[2]) {
			if !slices.Contains(asked, "a."+name) {
				asked = append(asked, "a."+name)
			}
		}
		slices.Sort(asked)
		if !slices.Equal(asked, native) {
			t.Errorf("%s asks AppKit for %q, not %q", file, asked, native)
		}
	}
}

// The scenario "states" is a table on both sides.
func TestStatesOfThePrograms(t *testing.T) {
	want := slices.Concat(stateNames, systemStateNames)
	for expression, files := range map[string][]string{
		`\{("[^"]+"), func\(\) error`: {"states.go", "states_windows.go"},
		`\(("[^"]+"), Box::new\(`:     {"probe/src/states.rs"},
	} {
		var got []string
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range regexp.MustCompile(expression).FindAllStringSubmatch(string(data), -1) {
				got = append(got, strings.Trim(m[1], `"`))
			}
			for _, name := range []string{"two windows", "close is refused", "close is accepted", "exit"} {
				if file != "states_windows.go" && strings.Count(string(data), `rec.cut("`+name+`")`) != 1 {
					t.Errorf("%s: %q", file, name)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q", files, got)
		}
	}
}

// A departure is accepted only in its direction: a port that answers what it must refuse is no whole run, and
// neither is a Tauri that refuses.
func TestDepartures(t *testing.T) {
	const scenario = "runtime-window-document-macos"
	count := 0
	for i, s := range documentSteps("darwin") {
		for name, d := range s.departs {
			count++
			for side, wrong := range map[string]any{"tauri": d.gouri, "gouri": d.tauri} {
				dir := three(t, side, scenario, "darwin", 1, func(t *trace) { t.Steps[i].Facts[name] = wrong })
				if _, err := loadTraces(dir, side, scenario); err == nil {
					t.Errorf("%s: %q of %q can be %v", side, name, s.name, wrong)
				}
			}
		}
	}
	if count != 9 {
		t.Errorf("%d departures", count)
	}
}
func TestDifferences(t *testing.T) {
	made := func(first, second event, code int) trace {
		return trace{Steps: []step{
			{Name: "launch", Streams: map[string][]event{"host": {first, second}}},
			{Name: "exit", Facts: map[string]any{"exit code": code}},
		}}
	}
	ready, resized := event{"Ready", nil}, event{"WindowEvent", object{"event": "Resized", "label": "main", "value": []int{1, 2}}}
	got := strings.Join(differences(made(ready, resized, 7), made(resized, ready, 0)), "\n")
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
	of := func(kind, label string, value any) event {
		return event{"WindowEvent", map[string]any{"event": kind, "label": label, "value": value}}
	}
	for _, c := range []struct{ in, want []event }{
		{[]event{of("Focused", "b", false), of("Focused", "a", true)}, []event{of("Focused", "a", true), of("Focused", "b", false)}},
		{[]event{of("ThemeChanged", "b", "dark"), of("ThemeChanged", "a", "dark")}, []event{of("ThemeChanged", "a", "dark"), of("ThemeChanged", "b", "dark")}},
		{[]event{protocol, focused}, []event{focused, protocol}},
		{[]event{focused, protocol}, []event{focused, protocol}},
		{[]event{protocol, ipc, focused, lost}, []event{focused, lost, protocol, ipc}},
		{[]event{ipc, result}, []event{result, ipc}},
		{[]event{result, ipc}, []event{result, ipc}},
		// These orders count.
		{[]event{lost, focused}, []event{lost, focused}},
		{[]event{resized, focused}, []event{resized, focused}},
		{[]event{of("Focused", "a", true), of("Focused", "a", false)}, []event{of("Focused", "a", true), of("Focused", "a", false)}},
		{[]event{of("Resized", "b", 1), of("Resized", "a", 1)}, []event{of("Resized", "b", 1), of("Resized", "a", 1)}},
		{[]event{of("ThemeChanged", "b", "dark"), of("Focused", "a", true)}, []event{of("ThemeChanged", "b", "dark"), of("Focused", "a", true)}},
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

// The time of an event, and that of an answer that until waited for, are written down and printed but not compared.
func TestTimes(t *testing.T) {
	record := func(asks int) trace {
		r := newRecorder()
		r.event("a", 1)
		r.until("ready", func() (bool, error) { asks--; return asks < 0, nil })
		r.event("b", 2)
		r.cut("next")
		return trace{Runtime: "tauri", Run: 1, Steps: r.steps}
	}
	fast, slow := record(0), record(3)
	if s := slow.Steps[0]; s.Waited["ready"] < 60 || len(s.At) != 2 || s.At[1] < s.Waited["ready"] || s.Millis < s.At[1] {
		t.Errorf("%+v", s)
	}
	if d := differences(fast, slow); len(d) != 0 {
		t.Error(d)
	}
	if all := times([]trace{slow}); len(all) != 1 || !strings.HasPrefix(all[0], "times of tauri 1, 00 launch: map[ready:") || !strings.HasSuffix(all[0], " ms b 2") {
		t.Errorf("%q", all)
	}
}

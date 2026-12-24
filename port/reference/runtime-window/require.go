// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// Two traces can be equal because both programs did nothing. So before anything is compared, each trace has to
// show that its run went through the scenario: what is listed here must be in it, for every system.

const (
	gaveUp  = "the probe gave up waiting"
	tooLong = "the run took too long"
	runs    = 3
)

// needed is what the trace of one step has to contain.
type needed struct {
	name   string
	events []event        // with at least these fields in their data. Data nil stands for any data
	calls  []string       // facts that must be "ok"
	values []string       // facts that must be there, and not be an error or null
	exact  map[string]any // facts with this value
	errors []string       // facts that must be there and may be an error, as the window is gone
	nulls  []string       // facts that must be there and may be null

	departs map[string]departure // facts that differ on purpose. They are not compared, but each side needs its own
}

// departure is what a request that the port refuses, and Tauri does not, gives on each side.
type departure struct{ tauri, gouri any }

func (d departure) of(runtimeName string) any {
	if runtimeName == "tauri" {
		return d.tauri
	}
	return d.gouri
}

// scenarios gives the steps of a scenario on a system, by the name that the traces carry.
var scenarios = map[string]func(system string) []needed{
	"runtime-window": commonSteps,
	"runtime-window-webkitgtk": func(system string) []needed {
		if system != "linux" {
			return nil
		}
		return windowSteps(system, false)
	},
}

func windowValues(label string) []string {
	var out []string
	for _, name := range []string{"title", "scale", "inner size", "outer size", "inner position", "outer position",
		"fullscreen", "minimized", "maximized", "decorated", "resizable", "maximizable", "minimizable", "closable",
		"visible", "enabled", "always on top", "theme", "monitor"} {
		out = append(out, label+"."+name)
	}
	return out
}

func pageValues(name string) []string {
	return []string{name + ".url", name + ".position", name + ".size"}
}

func listener(label, name string) event {
	return event{"listener", object{"label": label, "event": name}}
}

func message(label, body string) event { return event{"ipc", object{"label": label, "body": body}} }

// commonSteps are those of script in run.go, and of graphicsWindows. The default Linux scenario uses bare windows.
func commonSteps(system string) []needed { return windowSteps(system, system == "linux") }

func windowSteps(system string, bare bool) []needed {
	setters := []string{"set title", "set size", "set position", "set min size", "set maximizable", "set minimizable", "set always on top"}
	tasks := []event{{"task 1 begins", nil}, {"task 1 ends", true}, {"task 2", nil}, {"task 3", nil}, {"UserEvent", "hello"}}
	made := []event{{"create returned", true}}
	closed := []event{listener("other", "CloseRequested"), listener("other", "Destroyed")}
	inside := []event{{"title inside", "Second"}, {"close returned", true}, listener("main", "Destroyed"), {"ExitRequested", nil}}
	late := []event{listener("late", "Destroyed"), {"ExitRequested", nil}}
	exit := needed{name: "exit", calls: []string{"exit"}, events: []event{{"ExitRequested", 7}}, exact: object{"exit code": 7}}
	if bare {
		return []needed{
			{name: "launch", values: windowValues("main"), exact: object{"main.title": "First", "GTK window": true, "default box": true}},
			{name: "setters", calls: append(setters, "disable", "enable", "center"), values: append(windowValues("main"), "centered"),
				exact: object{"main.title": "Second", "enabled after disable": false}},
			{name: "main thread", calls: []string{"run", "run again", "user event"}, events: tasks},
			{name: "window from the main thread", calls: []string{"run"}, events: made, values: windowValues("other")},
			{name: "close other", calls: []string{"close", "close again"}, events: closed, values: []string{"other.title"}, errors: []string{"other.title after"}},
			{name: "close inside a callback", calls: []string{"post"}, events: inside, errors: []string{"main.title after"}},
			{name: "destroy a late window", calls: []string{"destroy"}, events: late, values: []string{"late.visible"}},
			exit,
		}
	}
	steps := []needed{
		{name: "launch", events: []event{message("main", "loaded first")}, values: append(windowValues("main"), pageValues("main page")...),
			exact: object{"main.title": "First"}},
		{name: "setters", calls: setters, values: append(windowValues("main"), pageValues("main page")...), exact: object{"main.title": "Second"}},
		{name: "main thread", calls: []string{"run", "run again", "user event"}, events: tasks},
		{name: "scripts", calls: []string{"eval", "post"}, events: []event{message("main", "evaluated"), {"result", `[2,"first"]`}}},
		{name: "navigation", calls: []string{"forbidden", "navigate"}, events: []event{message("main", "loaded second")}, values: pageValues("main page")},
		{name: "window from the main thread", calls: []string{"run"}, events: made, values: windowValues("other")},
		{name: "child web view", calls: []string{"resize"}, events: []event{message("child", "loaded child")},
			values: append(pageValues("child"), "child.position after", "child.size after")},
		{name: "reparent", calls: []string{"bounds", "hide", "show", "reparent", "post", "close child"},
			events: []event{message("child", "still here")}, errors: pageValues("child")},
		{name: "close other", calls: []string{"close", "close again"}, events: closed, values: []string{"other.title"}, errors: []string{"other.title after"}},
		{name: "close inside a callback", calls: []string{"post"}, events: append(inside, message("main", "close me")),
			errors: []string{"main.title after", "main page.url after"}},
		{name: "destroy a late window", calls: []string{"destroy"}, events: append(late, message("late", "loaded late")), values: []string{"late.visible"}},
	}
	if system == "linux" {
		steps[0].exact["GTK window"] = true
		steps[0].exact["default box"] = true
		steps[1].calls = append(steps[1].calls, "disable", "enable", "center")
		steps[1].values = append(steps[1].values, "centered")
		steps[1].exact["enabled after disable"] = false
	}
	if system == "windows" {
		steps = append(steps, needed{
			name:   "Windows graphics",
			calls:  []string{"replace", "resize", "clear progress", "clear overlay", "destroy paint"},
			exact:  object{"small": true, "replaced": true},
			values: []string{"big", "overlay accepted", "progress accepted", "pixel"},
			events: []event{{"ExitRequested", nil}},
		})
	}
	return append(steps, exit)
}

// contains says whether data has all that wanted has. Objects may have more.
func contains(data, wanted any) bool {
	fields, ok := wanted.(map[string]any)
	if !ok {
		return reflect.DeepEqual(data, wanted)
	}
	all, ok := data.(map[string]any)
	for name, value := range fields {
		ok = ok && reflect.DeepEqual(all[name], value)
	}
	return ok
}

// check says why the trace is not one whole run of the scenario, or nil.
func (t trace) check(scenario string) error {
	steps, known := scenarios[scenario]
	if !known {
		return fmt.Errorf("there is no scenario %q", scenario)
	}
	if t.Scenario != scenario {
		return fmt.Errorf("the scenario is %q, not %q", t.Scenario, scenario)
	}
	var ready, exits int
	for i, s := range t.Steps {
		if s.Name == tooLong {
			return errors.New(tooLong)
		}
		for _, e := range s.Streams["host"] {
			switch e.Name {
			case gaveUp:
				return fmt.Errorf("step %q: %s", s.Name, gaveUp)
			case "Ready":
				ready++
				if i != 0 {
					return fmt.Errorf("Ready came in the step %q", s.Name)
				}
			case "Exit":
				exits++
			}
		}
	}
	if !t.Complete {
		return fmt.Errorf("it was cut off in the step %q", t.Steps[len(t.Steps)-1].Name)
	}
	want := steps(t.OS)
	if len(want) == 0 {
		return fmt.Errorf("unsupported platform %q for %q", t.OS, scenario)
	}
	for i, w := range want {
		if i >= len(t.Steps) || t.Steps[i].Name != w.name {
			return fmt.Errorf("step %d is not %q", i, w.name)
		}
		if err := t.Steps[i].check(w, t.Runtime); err != nil {
			return fmt.Errorf("step %q: %w", w.name, err)
		}
	}
	if len(t.Steps) != len(want) {
		return fmt.Errorf("the step %q does not belong to the scenario", t.Steps[len(want)].Name)
	}
	last := t.Steps[len(t.Steps)-1].Streams["host"]
	if ready != 1 || exits != 1 || last[len(last)-1].Name != "Exit" {
		return fmt.Errorf("it must have Ready once and end with one Exit: Ready %d times, Exit %d times", ready, exits)
	}
	return nil
}

func (s step) check(w needed, runtimeName string) error {
	for _, e := range w.events {
		wanted := plain(e.Data)
		if !slices.ContainsFunc(s.Streams["host"], func(got event) bool {
			return got.Name == e.Name && (wanted == nil || contains(got.Data, wanted))
		}) {
			return fmt.Errorf("the event %q with %v is missing", e.Name, wanted)
		}
	}
	exact := map[string]any{}
	for _, name := range w.calls {
		exact[name] = "ok"
	}
	for name, value := range w.exact {
		exact[name] = plain(value)
	}
	for name, d := range w.departs {
		exact[name] = plain(d.of(runtimeName))
	}
	for name, value := range exact {
		if got, there := s.Facts[name]; !there || !reflect.DeepEqual(got, value) {
			return fmt.Errorf("%q is %v, not %v", name, got, value)
		}
	}
	for _, name := range slices.Concat(w.values, w.errors, w.nulls) {
		if _, there := s.Facts[name]; !there {
			return fmt.Errorf("%q is missing", name)
		}
	}
	for name, value := range s.Facts {
		if value == "(error)" && !slices.Contains(w.errors, name) {
			return fmt.Errorf("%q is an error", name)
		}
		if value == nil && !slices.Contains(w.nulls, name) {
			return fmt.Errorf("%q has no value", name)
		}
	}
	return nil
}

// checkRuns looks at all traces of one side.
func checkRuns(all []trace) error {
	numbers, ids := map[int]bool{}, map[string]bool{}
	for _, t := range all {
		numbers[t.Run], ids[t.RunID] = true, true
	}
	if len(all) != runs || len(numbers) != runs || len(ids) != runs || ids[""] {
		return fmt.Errorf("%d different runs are needed: there are %d traces with %d run numbers and %d recordings", runs, len(all), len(numbers), len(ids))
	}
	return nil
}

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"time"
)

// The trace has the format of the comparison harness, version 2.
type trace struct {
	Format    int    `json:"format"`
	Runtime   string `json:"runtime"`
	OS        string `json:"os"`
	Scenario  string `json:"scenario"`
	Run       int    `json:"run"`
	RunID     string `json:"runId"`
	Recording string `json:"recording"`
	Build     string `json:"build"`
	Steps     []step `json:"steps"`
	Complete  bool   `json:"complete"`
}

type step struct {
	Name    string             `json:"name"`
	Streams map[string][]event `json:"streams"`
	Facts   map[string]any     `json:"facts"`
	Millis  int64              `json:"millis"`

	// The rest says when, in milliseconds after the step began, and is not compared: At has one number for
	// each event, and Waited what until waited for.
	At     []int64          `json:"at"`
	Waited map[string]int64 `json:"waited"`
}

type event struct {
	Name string `json:"name"`
	Data any    `json:"data,omitempty"`
}

type object map[string]any

// How long nothing may happen before a step is over, and how long to wait at most.
const (
	quiet    = 500 * time.Millisecond
	patience = 20 * time.Second
	wholeRun = 180 * time.Second
)

type recorder struct {
	mu     sync.Mutex
	steps  []step
	name   string
	events []event
	last   time.Time
	facts  map[string]any

	began  time.Time
	at     []int64
	waited map[string]int64

	scenario string
}

func newRecorder() *recorder {
	now := time.Now()
	return &recorder{name: "launch", last: now, events: []event{}, facts: map[string]any{},
		began: now, at: []int64{}, waited: map[string]int64{}}
}

// plain makes of a value what reading it from JSON gives.
func plain(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

func (r *recorder) event(name string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = time.Now()
	r.events = append(r.events, event{name, plain(data)})
	r.at = append(r.at, r.last.Sub(r.began).Milliseconds())
}

func (r *recorder) fact(name string, value any, err error) {
	if err != nil {
		value = "(error)"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.facts[name] = plain(value)
}

// cut ends the step and begins the next.
func (r *recorder) cut(next string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.steps = append(r.steps, step{Name: r.name, Streams: map[string][]event{"host": r.events}, Facts: r.facts,
		Millis: now.Sub(r.began).Milliseconds(), At: r.at, Waited: r.waited})
	r.name, r.events, r.facts, r.last = next, []event{}, map[string]any{}, now
	r.began, r.at, r.waited = now, []int64{}, map[string]int64{}
}

// until asks until the answer is yes, and writes down when that was. An animation of AppKit has no fixed
// length: on a hosted runner minimizing took more than two seconds in most recordings of Tauri.
func (r *recorder) until(name string, asked func() (bool, error)) {
	for begin := time.Now(); time.Since(begin) < patience; time.Sleep(20 * time.Millisecond) {
		if yes, err := asked(); err == nil && yes {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.waited[name] = time.Since(r.began).Milliseconds()
			return
		}
	}
	r.event(gaveUp, nil)
}

// settle waits for the event, unless it has no name, and then until nothing more happens. Data nil stands
// for any data.
func (r *recorder) settle(wanted event) {
	wanted.Data = plain(wanted.Data)
	seen := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		there := wanted.Name == "" || slices.ContainsFunc(r.events, func(e event) bool {
			return e.Name == wanted.Name && (wanted.Data == nil || reflect.DeepEqual(e.Data, wanted.Data))
		})
		return there && time.Since(r.last) > quiet
	}
	for begin := time.Now(); time.Since(begin) < patience; {
		time.Sleep(20 * time.Millisecond)
		if seen() {
			return
		}
	}
	r.event(gaveUp, nil)
}

func (r *recorder) save(file string, run int, complete bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := fmt.Sprintf("gouri-%d-%d", os.Getpid(), run)
	data, err := json.MarshalIndent(trace{
		Format: 2, Runtime: "gouri", OS: runtime.GOOS, Scenario: r.scenario, Run: run,
		RunID: id, Recording: id, Build: "gouri", Steps: r.steps, Complete: complete,
	}, "", "  ")
	if err == nil {
		err = os.WriteFile(file, append(data, '\n'), 0o644)
	}
	if err != nil {
		panic(err)
	}
}

// loadTraces reads the runs of one side, and refuses them if one is not a whole run of the scenario.
func loadTraces(dir, runtimeName, scenario string) ([]trace, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var out []trace
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var t trace
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if t.Format != 2 || t.Runtime != runtimeName || len(t.Steps) == 0 {
			return nil, fmt.Errorf("%s is not a trace of %s", file, runtimeName)
		}
		if err := t.check(scenario); err != nil {
			return nil, fmt.Errorf("%s is not a whole run: %w", file, err)
		}
		out = append(out, t)
	}
	if err := checkRuns(out); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return out, nil
}

// ordered brings neighbouring events that have no order of their own into one: Focused, which the system or
// the focus listener of a web view reports, comes before what a page does, the result of a script before a
// message of a page, and Focused or ThemeChanged of two windows go by their labels. Tauri itself has both
// orders; see the README. Any other order counts.
func ordered(events []event) []event {
	page := func(e event) bool {
		return e.Name == "protocol" || e.Name == "page load" || e.Name == "title" || e.Name == "ipc"
	}
	window := func(e event) (kind, label string) {
		if data, _ := e.Data.(map[string]any); e.Name == "WindowEvent" {
			kind, _ = data["event"].(string)
			label, _ = data["label"].(string)
		}
		return kind, label
	}
	before := func(b, a event) bool {
		kindA, labelA := window(a)
		kindB, labelB := window(b)
		return kindB == "Focused" && page(a) || b.Name == "result" && a.Name == "ipc" ||
			kindA == kindB && (kindB == "Focused" || kindB == "ThemeChanged") && labelB < labelA
	}
	out := slices.Clone(events)
	for i := range out {
		for j := i; j > 0; j-- {
			if !before(out[j], out[j-1]) {
				break
			}
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

// lines describes a trace, each value with its step and place.
func lines(t trace) []string {
	var out []string
	text := func(v any) string { data, _ := json.Marshal(v); return string(data) }
	var wanted []needed
	if steps := scenarios[t.Scenario]; steps != nil {
		wanted = steps(t.OS)
	}
	for i, s := range t.Steps {
		out = append(out, fmt.Sprintf("%02d %s", i, s.Name))
		for j, e := range ordered(s.Streams["host"]) {
			out = append(out, fmt.Sprintf("%02d %s: event %02d %s %s", i, s.Name, j, e.Name, text(e.Data)))
		}
		names := make([]string, 0, len(s.Facts))
		for name := range s.Facts {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if i < len(wanted) {
				if d, ok := wanted[i].departs[name]; ok { // check has seen that it is the value of this side
					out = append(out, fmt.Sprintf("%02d %s: %s = departs %s from %s", i, s.Name, name, text(d.gouri), text(d.tauri)))
					continue
				}
			}
			out = append(out, fmt.Sprintf("%02d %s: %s = %s", i, s.Name, name, text(s.Facts[name])))
		}
	}
	return out
}

// differences lists what only one of the two traces has.
func differences(tauri, gouri trace) []string {
	a, b := lines(tauri), lines(gouri)
	var out []string
	for _, line := range a {
		if !slices.Contains(b, line) {
			out = append(out, "tauri  "+line)
		}
	}
	for _, line := range b {
		if !slices.Contains(a, line) {
			out = append(out, "gouri  "+line)
		}
	}
	slices.SortStableFunc(out, func(x, y string) int { // by step
		return slices.Compare([]byte(x[7:9]), []byte(y[7:9]))
	})
	return out
}

// times lists when a step that waited for something got it, and when its events came. Nothing is compared
// here: this shows a difference in time that the comparison leaves out.
func times(all []trace) []string {
	var out []string
	for _, t := range all {
		for i, s := range t.Steps {
			if len(s.Waited) == 0 {
				continue
			}
			line := fmt.Sprintf("times of %s %d, %02d %s: %v", t.Runtime, t.Run, i, s.Name, s.Waited)
			for j, e := range s.Streams["host"] {
				if data, _ := json.Marshal(e.Data); j < len(s.At) {
					line += fmt.Sprintf("; %d ms %s %s", s.At[j], e.Name, data)
				}
			}
			out = append(out, line)
		}
	}
	slices.Sort(out)
	return out
}

// compareDirs says whether each run of Gouri equals one whole run of Tauri. It returns the exit code: 1 for a
// difference, 2 if there is something that cannot be compared.
func compareDirs(scenario, tauriDir, gouriDir string) int {
	tauri, err := loadTraces(tauriDir, "tauri", scenario)
	if err != nil {
		fmt.Println(err)
		return 2
	}
	gouri, err := loadTraces(gouriDir, "gouri", scenario)
	if err != nil {
		fmt.Println(err)
		return 2
	}
	for _, t := range slices.Concat(tauri, gouri) {
		if t.OS != tauri[0].OS {
			fmt.Printf("the traces are of %s and %s\n", tauri[0].OS, t.OS)
			return 2
		}
	}
	code := 0
	for _, g := range gouri {
		var nearest []string
		for i, t := range tauri {
			if d := differences(t, g); i == 0 || len(d) < len(nearest) {
				nearest = d
			}
		}
		if len(nearest) == 0 {
			fmt.Printf("run %d of Gouri equals a run of Tauri: %d steps, %d values\n", g.Run, len(g.Steps), len(lines(g))-len(g.Steps))
			continue
		}
		code = 1
		fmt.Printf("run %d of Gouri differs from the nearest run of Tauri in %d lines:\n", g.Run, len(nearest))
		for _, line := range nearest {
			fmt.Println("  " + line)
		}
	}
	for _, line := range times(slices.Concat(tauri, gouri)) {
		fmt.Println(line)
	}
	for i := 1; i < len(tauri); i++ {
		if d := differences(tauri[0], tauri[i]); len(d) > 0 {
			fmt.Printf("for comparison, the runs %d and %d of Tauri differ in %d lines\n", tauri[0].Run, tauri[i].Run, len(d))
		}
	}
	return code
}

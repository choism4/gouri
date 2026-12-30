// Package oracle defines the parity trace and compares two sets of them: the
// reference runs (Tauri) against the subject runs (Gouri, or Tauri again to
// measure natural variance). It has no OS dependencies and is unit tested
// everywhere; the runner that records traces is in ../runner.
package oracle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FormatVersion changes whenever older traces can no longer be compared.
const FormatVersion = 2

// The first and the last step of every recording. The last one has no action:
// it holds what arrived after the last action was already recorded.
const (
	LaunchStep = "launch"
	EndStep    = "end"
)

// Trace is one run of one scenario against one app.
type Trace struct {
	Format   int    `json:"format"`
	Runtime  string `json:"runtime"` // "tauri" or "gouri"
	OS       string `json:"os"`
	Scenario string `json:"scenario"`
	Run      int    `json:"run"`
	// RunID is unique to this run and Recording to the runner process that made
	// it, so neither a copied trace nor one of another recording passes as a run.
	RunID     string `json:"runId"`
	Recording string `json:"recording"`
	// Build is the hash of the app binary: all runs of a runtime must share it,
	// and the two runtimes must not.
	Build string `json:"build"`
	// Image is the version of the machine image, if the runner has one.
	Image string `json:"image,omitempty"`
	// Blocked says why this machine cannot perform the scenario (for example a
	// single display). It is about the machine, never about the app.
	Blocked string `json:"blocked,omitempty"`
	Steps   []Step `json:"steps"`
	// Stopped is the step action the app did not answer to, so that the later
	// steps could not follow. In the subject that is a difference.
	Stopped string `json:"stopped,omitempty"`
	// Complete is written after the last step. A trace with neither Stopped nor
	// Complete was cut off by the harness and proves nothing.
	Complete bool `json:"complete"`
}

// Step is one gesture or call and everything observed until the app was quiet.
// Every event of a run is in exactly one step: a step starts where the one
// before it ended.
type Step struct {
	Name string `json:"name"`
	// Streams maps an observer ("dom:main", "host", "native") to its events in
	// the order that observer saw them. Order between observers is not recorded:
	// they reach the runner over independent channels.
	Streams map[string][]Event `json:"streams"`
	// Order lists the events of each page across its streams, as that page
	// numbered them. It is evidence for a reader and is not compared.
	Order map[string][]string `json:"order,omitempty"`
	// OtherWindows describes the macOS windows counted in native.otherWindows.
	// Only the fact participates in comparison.
	OtherWindows []map[string]any `json:"otherWindows,omitempty"`
	// Facts is the state after the step, flattened to typed scalars.
	Facts map[string]any `json:"facts"`
	// Silent marks a step in which a native loop (an open menu) keeps the page
	// from answering, also on Tauri.
	Silent bool `json:"silent,omitempty"`
	// Problem says why this step is no evidence: the app did not come to rest,
	// a screen or native reading failed, or page messages were lost.
	Problem string `json:"problem,omitempty"`
	// Inputs is what was injected, with milliseconds since the step began.
	Inputs []string `json:"inputs,omitempty"`
	Millis int64    `json:"millis"`
	// Screenshot is a file name next to the trace.
	Screenshot string `json:"screenshot,omitempty"`
}

// Event is one observed event with its payload flattened to typed scalars.
type Event struct {
	Name string         `json:"name"`
	Data map[string]any `json:"data,omitempty"`
}

// word is a statement of the harness, not a value of an app: "(absent)". It
// renders without quotes, so no string an app sends can equal it.
type word string

// Absent stands for a fact, field, event or step that one side does not have.
const Absent word = "(absent)"

const reached word = "(reached)"

// Flatten turns decoded JSON into typed scalars below prefix: "a.b" for a
// member, "a[0]" for an element. Two different JSON values never give the same
// result: empty containers stay containers, and a member name that contains a
// separator is quoted.
func Flatten(prefix string, v any, out map[string]any) {
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			out[prefix] = map[string]any{}
		}
		for k, e := range t {
			if k == "" || strings.ContainsAny(k, `.[]":`) {
				k = strconv.Quote(k)
			}
			if prefix != "" {
				k = prefix + "." + k
			}
			Flatten(k, e, out)
		}
	case []any:
		if len(t) == 0 {
			out[prefix] = []any{}
		}
		for i, e := range t {
			Flatten(prefix+"["+strconv.Itoa(i)+"]", e, out)
		}
	case float64:
		// The notes of a page go through serde_json in the Tauri app, which without its feature float_roundtrip reads
		// a number of 16 or 17 digits as the double next to it. 15 digits are the same on both sides.
		out[prefix], _ = strconv.ParseFloat(strconv.FormatFloat(t, 'g', 15, 64), 64)
	default:
		out[prefix] = v
	}
}

// ScreenshotName is the file of the screenshot of step i. It names the run, so
// that the image of another run is not taken for it.
func (t *Trace) ScreenshotName(i int, step string) string {
	return fmt.Sprintf("%s.%s.%d.%02d-%s.png", t.Scenario, t.Runtime, t.Run, i, step)
}

// Path is the file a trace is stored in below dir.
func (t *Trace) Path(dir string) string {
	return filepath.Join(dir, fmt.Sprintf("%s.%s.%d.json", t.Scenario, t.Runtime, t.Run))
}

// Save writes the trace below dir.
func (t *Trace) Save(dir string) error {
	data, err := json.MarshalIndent(t, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(t.Path(dir), append(data, '\n'), 0o644)
}

// LoadTraces reads every trace below dir, grouped by scenario and runtime and
// ordered by run. A JSON file that is no trace is an error: a damaged trace
// must not look like one that was never recorded.
func LoadTraces(dir string) (map[string]map[string][]*Trace, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string][]*Trace{}
	for _, f := range files {
		if filepath.Base(f) == "report.json" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var t Trace
		if err := Decode(data, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
		for i := range t.Steps {
			numbers(t.Steps[i].Facts)
			for _, events := range t.Steps[i].Streams {
				for _, e := range events {
					numbers(e.Data)
				}
			}
		}
		if t.Format != FormatVersion || t.Scenario == "" || (t.Runtime != "tauri" && t.Runtime != "gouri") {
			return nil, fmt.Errorf("%s is not a trace of format %d", filepath.Base(f), FormatVersion)
		}
		if out[t.Scenario] == nil {
			out[t.Scenario] = map[string][]*Trace{}
		}
		out[t.Scenario][t.Runtime] = append(out[t.Scenario][t.Runtime], &t)
	}
	for _, byRuntime := range out {
		for _, runs := range byRuntime {
			sort.Slice(runs, func(i, j int) bool { return runs[i].Run < runs[j].Run })
		}
	}
	return out, nil
}

// Decode is json.Unmarshal without loss: numbers stay as written until numbers
// has looked at them, which it already did if v is an *any.
func Decode(data []byte, v any) error {
	return decode(data, v, false)
}

func decode(data []byte, v any, strict bool) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("something follows the JSON value")
	}
	if p, ok := v.(*any); ok {
		*p = numbers(*p)
	}
	return nil
}

// numbers replaces, below v and in place, each number by a float64 if that is
// exact enough to compare. A larger one stays the text it was written as: a
// float64 cannot tell 2^53 from 2^53+1.
func numbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if f, err := t.Float64(); err == nil && math.Abs(f) < 1<<53 {
			return f
		}
	case map[string]any:
		for k := range t {
			t[k] = numbers(t[k])
		}
	case []any:
		for i := range t {
			t[i] = numbers(t[i])
		}
	}
	return v
}

// render writes a value so that equal text means equal type and equal value:
// true, "true", null, "null", {} and (absent) are all different.
func render(v any) string {
	if w, ok := v.(word); ok {
		return string(w)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("(unrenderable %T)", v)
	}
	return strings.TrimSpace(b.String())
}

// lookup returns m[k] or Absent.
func lookup(m map[string]any, k string) any {
	if v, ok := m[k]; ok {
		return v
	}
	return Absent
}

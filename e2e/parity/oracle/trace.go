// Package oracle defines the parity trace and compares two sets of them: the
// reference runs (Tauri) against the subject runs (Gouri, or Tauri again to
// measure natural variance). It has no OS dependencies and is unit tested
// everywhere; the runner that records traces is in ../runner.
package oracle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Trace is one run of one scenario against one app.
type Trace struct {
	Runtime  string `json:"runtime"` // "tauri" or "gouri"
	OS       string `json:"os"`
	Scenario string `json:"scenario"`
	Run      int    `json:"run"`
	// CouldNotRun says why the runner could not perform the scenario (for
	// example no tray area). It is about the machine, never about the app.
	CouldNotRun string `json:"couldNotRun,omitempty"`
	Steps       []Step `json:"steps"`
}

// Step is one gesture or call and everything observed until the app was quiet.
type Step struct {
	Name string `json:"name"`
	// Streams maps an observer ("page:main", "host", "native") to its events in
	// the order that observer saw them. Order between observers is not recorded:
	// they reach the runner over independent channels.
	Streams map[string][]Event `json:"streams"`
	// Facts is the state after the step, flattened to scalars.
	Facts map[string]any `json:"facts"`
	// Screenshot is a file name next to the trace.
	Screenshot string `json:"screenshot,omitempty"`
}

// Event is one observed event with its payload flattened to scalars.
type Event struct {
	Name string         `json:"name"`
	Data map[string]any `json:"data,omitempty"`
}

// Flatten turns decoded JSON into dotted scalar keys below prefix. Empty
// objects and arrays are kept as "{}" and "[]" so their presence is compared.
func Flatten(prefix string, v any, out map[string]any) {
	join := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "." + k
	}
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			out[prefix] = "{}"
		}
		for k, e := range t {
			Flatten(join(k), e, out)
		}
	case []any:
		if len(t) == 0 {
			out[prefix] = "[]"
		}
		for i, e := range t {
			Flatten(join(strconv.Itoa(i)), e, out)
		}
	default:
		out[prefix] = v
	}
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
// ordered by run.
func LoadTraces(dir string) (map[string]map[string][]*Trace, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string][]*Trace{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var t Trace
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
		if t.Scenario == "" || t.Runtime == "" {
			continue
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

// text renders a scalar for reports and equality.
func text(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return strings.TrimSpace(string(data))
	}
}

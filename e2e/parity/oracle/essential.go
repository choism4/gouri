package oracle

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Essential says for each scenario what it does and what that does to Tauri
// (essential.json). It is written by hand beside the scenarios and not derived
// from them: a gesture that is lost from a scenario would otherwise be missing
// from the plan and from both recordings alike, and nobody would see it.
type Essential map[string]Effects

// Effects are the steps of a scenario in order, without the first and the last.
type Effects []Effect

// Effect is what a step injects, and what must be true of Tauri after it.
type Effect struct {
	Step string
	// Facts are exact values, "(absent)" for a fact that is not there. Events are
	// "<stream>.<event>". Inputs are all gestures of the step in order, on both
	// sides; a step without any must not have injected one.
	Facts  map[string]any
	Events []string
	Inputs []string
}

type condition struct {
	Facts  map[string]any `json:"facts"`
	Events []string       `json:"events"`
	Inputs []string       `json:"inputs"`
}

// ParseEssential reads essential.json for goos.
func ParseEssential(data []byte, goos string) (Essential, error) {
	type entry struct {
		Step string `json:"step"`
		condition
		// What holds on one system only.
		Darwin  *condition `json:"darwin"`
		Windows *condition `json:"windows"`
		// OS restricts the whole step.
		OS string `json:"os"`
		// None says why nothing can be seen of the step.
		None string `json:"none"`
	}
	var file struct {
		// Common are steps that many scenarios begin with.
		Common    []entry            `json:"common"`
		Scenarios map[string][]entry `json:"scenarios"`
	}
	if err := decode(data, &file, true); err != nil {
		return nil, fmt.Errorf("essential steps: %w", err)
	}
	out := Essential{}
	for name, entries := range file.Scenarios {
		out[name] = Effects{}
		for _, e := range entries {
			if e.OS != "" && e.OS != goos {
				continue
			}
			if at := slices.IndexFunc(file.Common, func(c entry) bool { return c.Step == e.Step }); at >= 0 {
				e = file.Common[at]
			}
			effect := Effect{Step: e.Step, Facts: map[string]any{}}
			of := map[string]*condition{"darwin": e.Darwin, "windows": e.Windows}[goos]
			for _, c := range []*condition{&e.condition, of} {
				if c == nil {
					continue
				}
				numbers(c.Facts)
				for k, v := range c.Facts {
					effect.Facts[k] = literal(v)
				}
				effect.Events = append(effect.Events, c.Events...)
				effect.Inputs = append(effect.Inputs, c.Inputs...)
			}
			for _, input := range effect.Inputs {
				if !pointer.MatchString(input) && !keyboard.MatchString(input) {
					return nil, fmt.Errorf("essential steps: %s/%s: %q is no complete gesture", name, e.Step, input)
				}
			}
			seen := len(effect.Facts)+len(effect.Events)+len(effect.Inputs) > 0
			if e.Step == "" || seen == (len(e.None) >= 20) {
				return nil, fmt.Errorf("essential steps: %s/%s needs either something to see on %s or a reason why there is nothing", name, e.Step, goos)
			}
			out[name] = append(out[name], effect)
		}
	}
	return out, nil
}

// differ says how the plan is not the listed one.
func (e Effects) differ(plan []Planned) string {
	if e == nil {
		return "essential.json does not know the scenario"
	}
	if len(plan) < 2 {
		return "the scenario has no plan"
	}
	var listed []string
	for i := range e {
		listed = append(listed, e[i].Step)
	}
	want, got := strings.Join(listed, " "), planned(plan[1:len(plan)-1])
	if want != got {
		return fmt.Sprintf("the scenario has the steps [%s], essential are [%s]", got, want)
	}
	return ""
}

func (e Effects) of(step string) Effect {
	for i := range e {
		if e[i].Step == step {
			return e[i]
		}
	}
	return Effect{}
}

// missing says what the step did not do to Tauri.
func (e Effect) missing(s *Step) (out []string) {
	for _, k := range slices.Sorted(maps.Keys(e.Facts)) {
		if v := lookup(s.Facts, k); render(v) != render(e.Facts[k]) {
			out = append(out, fmt.Sprintf("the step had no effect: %s is %.60s, not %s", k, render(v), render(e.Facts[k])))
		}
	}
	for _, event := range e.Events {
		if !s.fired(event) {
			out = append(out, "the step had no effect: no event "+event)
		}
	}
	return out
}

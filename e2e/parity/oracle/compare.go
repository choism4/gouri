package oracle

import (
	"fmt"
	"sort"
	"strings"
)

// Absent is the value reported for a fact, event or step one side does not have.
const Absent = "(absent)"

// Diff is one observation of the subject that no reference run made.
type Diff struct {
	Scenario string `json:"scenario"`
	Step     string `json:"step"`
	Key      string `json:"key"`
	Tauri    string `json:"tauri"` // every distinct reference value, joined with " | "
	Gouri    string `json:"gouri"`
	Seen     int    `json:"seen"` // subject runs that show it
	Runs     int    `json:"runs"`
	Known    string `json:"known,omitempty"`
}

func (d Diff) String() string {
	return fmt.Sprintf("%s/%s %s: tauri=%s gouri=%s (%d/%d runs)", d.Scenario, d.Step, d.Key, d.Tauri, d.Gouri, d.Seen, d.Runs)
}

// Compare reports what the subject runs observed that no reference run did.
// Taking the reference as a set of runs means natural variance that Tauri
// itself shows is never reported against Gouri.
func Compare(rules *Rules, reference, subject []*Trace) []Diff {
	type key struct{ step, key, tauri, gouri string }
	seen := map[key]int{}
	var order []key
	scenario := ""
	for _, s := range subject {
		scenario = s.Scenario
		inRun := map[key]bool{}
		for _, d := range compareRun(rules, reference, s) {
			k := key{d.Step, d.Key, d.Tauri, d.Gouri}
			if inRun[k] {
				continue
			}
			inRun[k] = true
			if seen[k] == 0 {
				order = append(order, k)
			}
			seen[k]++
		}
	}
	out := make([]Diff, 0, len(order))
	for _, k := range order {
		out = append(out, Diff{Scenario: scenario, Step: k.step, Key: k.key, Tauri: k.tauri, Gouri: k.gouri, Seen: seen[k], Runs: len(subject)})
	}
	return out
}

// Variance compares every reference run against the others. A non-empty result
// means Tauri does not reproduce its own trace under the allowed differences.
func Variance(rules *Rules, runs []*Trace) []Diff {
	var out []Diff
	for i, r := range runs {
		others := append(append([]*Trace{}, runs[:i]...), runs[i+1:]...)
		if len(others) == 0 {
			continue
		}
		for _, d := range compareRun(rules, others, r) {
			d.Scenario, d.Seen, d.Runs = r.Scenario, 1, len(runs)
			d.Gouri = fmt.Sprintf("%s (tauri run %d)", d.Gouri, r.Run)
			out = append(out, d)
		}
	}
	return out
}

func compareRun(rules *Rules, reference []*Trace, s *Trace) []Diff {
	var out []Diff
	subjectSteps := map[string]*Step{}
	for i := range s.Steps {
		subjectSteps[s.Steps[i].Name] = &s.Steps[i]
	}
	refSteps := map[string][]*Step{}
	var names []string
	for _, r := range reference {
		for i := range r.Steps {
			n := r.Steps[i].Name
			if refSteps[n] == nil {
				names = append(names, n)
			}
			refSteps[n] = append(refSteps[n], &r.Steps[i])
		}
	}
	for _, n := range names {
		sub := subjectSteps[n]
		if sub == nil {
			if len(refSteps[n]) == len(reference) {
				out = append(out, Diff{Step: n, Key: "step", Tauri: "reached", Gouri: Absent})
			}
			continue
		}
		out = append(out, compareFacts(rules, s.Scenario, n, refSteps[n], sub)...)
		out = append(out, compareStreams(rules, s.Scenario, n, refSteps[n], sub)...)
	}
	for i := range s.Steps {
		if refSteps[s.Steps[i].Name] == nil {
			out = append(out, Diff{Step: s.Steps[i].Name, Key: "step", Tauri: Absent, Gouri: "reached"})
		}
	}
	return out
}

func compareFacts(rules *Rules, scenario, step string, refs []*Step, sub *Step) []Diff {
	keys := map[string]bool{}
	for k := range sub.Facts {
		keys[k] = true
	}
	for _, r := range refs {
		for k := range r.Facts {
			keys[k] = true
		}
	}
	var out []Diff
	for _, k := range sorted(keys) {
		if rules.unstable(scenario, k) {
			continue
		}
		get := func(s *Step) any {
			if v, ok := s.Facts[k]; ok {
				return v
			}
			return Absent
		}
		got := get(sub)
		var values []string
		ok := false
		for _, r := range refs {
			want := get(r)
			if rules.same(scenario, k, want, got) {
				ok = true
				break
			}
			values = append(values, text(want))
		}
		if !ok {
			out = append(out, Diff{Step: step, Key: k, Tauri: distinct(values), Gouri: text(got)})
		}
	}
	return out
}

func compareStreams(rules *Rules, scenario, step string, refs []*Step, sub *Step) []Diff {
	streams := map[string]bool{}
	for s := range sub.Streams {
		streams[s] = true
	}
	for _, r := range refs {
		for s := range r.Streams {
			streams[s] = true
		}
	}
	var out []Diff
	for _, stream := range sorted(streams) {
		got := fold(rules, scenario, stream, sub.Streams[stream])
		var best []Diff
		for i, r := range refs {
			d := compareEvents(rules, scenario, stream, fold(rules, scenario, stream, r.Streams[stream]), got)
			if i == 0 || len(d) < len(best) {
				best = d
			}
			if len(best) == 0 {
				break
			}
		}
		for _, d := range best {
			d.Step = step
			out = append(out, d)
		}
	}
	return out
}

// fold applies the rules about events. A burst: between two other events, all occurrences of a
// burst event collapse into its first position with its last payload. How many
// intermediate sizes a drag reports depends on timing; that it reported, where
// it ended and whether it reported while the gesture was running do not.
func fold(rules *Rules, scenario, stream string, events []Event) []Event {
	var out []Event
	open := map[string]int{}
	for _, e := range rules.loosen(scenario, stream, events) {
		if !rules.burst(scenario, stream+"."+e.Name) || len(rules.match(KindSettled, scenario, stream+"."+e.Name)) > 0 {
			open = map[string]int{}
			out = append(out, e)
			continue
		}
		data := map[string]any{"fired": "once"}
		for k, v := range e.Data {
			data[k] = v
		}
		if at, ok := open[e.Name]; ok {
			data["fired"] = "repeatedly"
			out[at].Data = data
			for _, rule := range rules.match(KindBurst, scenario, stream+"."+e.Name) {
				rule.used = true
			}
			continue
		}
		open[e.Name] = len(out)
		out = append(out, Event{Name: e.Name, Data: data})
	}
	return out
}

// compareEvents aligns two sequences by event name (longest common
// subsequence), then compares the payloads of aligned events.
func compareEvents(rules *Rules, scenario, stream string, want, got []Event) []Diff {
	n, m := len(want), len(got)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if want[i].Name == got[j].Name {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	prefix := "events." + stream + "."
	var out []Diff
	count := map[string]int{}
	occurrence := func(side, name string) string {
		count[side+name]++
		if c := count[side+name]; c > 1 {
			return fmt.Sprintf("%s#%d", name, c)
		}
		return name
	}
	after := func(events []Event, at int) string {
		if at == 0 {
			return "first"
		}
		return "after " + events[at-1].Name
	}
	type gap struct {
		event Event
		where string
		diff  int
	}
	missing := map[string][]gap{}
	var extra []gap
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && want[i].Name == got[j].Name:
			label := prefix + occurrence("=", want[i].Name)
			out = append(out, compareData(rules, scenario, label, want[i].Data, got[j].Data)...)
			i++
			j++
		case j >= m || (i < n && lcs[i+1][j] >= lcs[i][j+1]):
			missing[want[i].Name] = append(missing[want[i].Name], gap{want[i], after(want, i), len(out)})
			out = append(out, Diff{Key: prefix + occurrence("-", want[i].Name), Tauri: "fired", Gouri: Absent})
			i++
		default:
			extra = append(extra, gap{got[j], after(got, j), len(out)})
			out = append(out, Diff{Key: prefix + occurrence("+", got[j].Name), Tauri: Absent, Gouri: "fired"})
			j++
		}
	}
	// An event missing in one place and extra in another fired at the wrong time:
	// one difference, and its payload is still compared.
	drop := map[int]bool{}
	for _, e := range extra {
		gaps := missing[e.event.Name]
		if len(gaps) == 0 {
			continue
		}
		g := gaps[0]
		missing[e.event.Name] = gaps[1:]
		label := prefix + e.event.Name
		out[g.diff] = Diff{Key: label + ":order", Tauri: g.where, Gouri: e.where}
		drop[e.diff] = true
		out = append(out, compareData(rules, scenario, label, g.event.Data, e.event.Data)...)
	}
	kept := out[:0]
	for at, d := range out {
		if !drop[at] {
			kept = append(kept, d)
		}
	}
	return kept
}

func compareData(rules *Rules, scenario, label string, want, got map[string]any) []Diff {
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for k := range got {
		keys[k] = true
	}
	var out []Diff
	for _, k := range sorted(keys) {
		full := label + ":" + k
		if rules.unstable(scenario, full) {
			continue
		}
		get := func(m map[string]any) any {
			if v, ok := m[k]; ok {
				return v
			}
			return Absent
		}
		if a, b := get(want), get(got); !rules.same(scenario, full, a, b) {
			out = append(out, Diff{Key: full, Tauri: text(a), Gouri: text(b)})
		}
	}
	return out
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func distinct(values []string) string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return strings.Join(out, " | ")
}

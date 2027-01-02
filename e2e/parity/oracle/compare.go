package oracle

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Diff is one observation of the subject that differs from the reference run
// it is closest to. Tauri and Gouri are rendered values (see render).
type Diff struct {
	Scenario string `json:"scenario"`
	Step     string `json:"step"`
	Key      string `json:"key"`
	Tauri    string `json:"tauri"`
	Gouri    string `json:"gouri"`
	Seen     int    `json:"seen"` // subject runs that show it
	Runs     int    `json:"runs"`
	Known    string `json:"known,omitempty"`
	Run      int    `json:"run,omitempty"` // the deviating Tauri run (Variance only)
	// Numbers are the counts behind a rate. They differ in each job, so no list compares them.
	Numbers string `json:"numbers,omitempty"`

	unit    string // the fact, or the stream the event is in
	strict  bool   // a single wrong final state suffices
	sampled bool   // compare the rates even if all three runs differ
}

func (d Diff) String() string {
	return fmt.Sprintf("%s/%s %s: tauri=%s gouri=%s (%d/%d runs)", d.Scenario, d.Step, d.Key, d.Tauri, d.Gouri, d.Seen, d.Runs)
}

// verdict is the comparison of one subject run with all reference runs.
type verdict struct {
	diffs []Diff
	// mixed are values that some reference run did show, but no single one
	// together with the rest: neither a proven difference nor a match.
	mixed []Diff
}

// judge compares a subject run with each reference run as a whole and keeps the
// closest one. Natural variance of Tauri is therefore only accepted in
// combinations that Tauri itself produced: step by step within one run.
func judge(rules *Rules, known knownList, refs []*Trace, sub *Trace) verdict {
	type pairing struct {
		diffs []Diff
		open  int // not explained by a known difference
	}
	all := make([]pairing, len(refs))
	best := 0
	for i, ref := range refs {
		p := &all[i]
		p.diffs = compareRun(rules, ref, sub)
		for j := range p.diffs {
			p.diffs[j].Scenario = sub.Scenario
		}
		known.mark(p.diffs)
		for _, d := range p.diffs {
			if d.Known == "" {
				p.open++
			}
		}
		if b := &all[best]; p.open < b.open || (p.open == b.open && len(p.diffs) < len(b.diffs)) {
			best = i
		}
	}
	var v verdict
	for _, d := range all[best].diffs {
		everywhere := true
		if d.Known == "" {
			for _, p := range all {
				everywhere = everywhere && slices.ContainsFunc(p.diffs, func(o Diff) bool {
					return o.Known == "" && o.Step == d.Step && o.unit == d.unit
				})
			}
		}
		if everywhere {
			v.diffs = append(v.diffs, d)
		} else {
			v.mixed = append(v.mixed, d)
		}
	}
	return v
}

// Compare judges every subject run and merges equal differences.
func Compare(rules *Rules, known knownList, reference, subject []*Trace) (diffs, mixed []Diff) {
	merge := func(into *[]Diff, found []Diff) {
		for _, d := range found {
			at := slices.IndexFunc(*into, func(o Diff) bool {
				return o.Step == d.Step && o.Key == d.Key && o.Tauri == d.Tauri && o.Gouri == d.Gouri
			})
			if at < 0 {
				d.Runs = len(subject)
				*into = append(*into, d)
				at = len(*into) - 1
			}
			(*into)[at].Seen++
		}
	}
	for _, s := range subject {
		v := judge(rules, known, reference, s)
		merge(&diffs, v.diffs)
		merge(&mixed, v.mixed)
	}
	return diffs, mixed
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
		for _, d := range judge(rules, nil, others, r).diffs {
			d.Seen, d.Runs, d.Run = 1, len(runs), r.Run
			d.Gouri = fmt.Sprintf("%s (tauri run %d)", d.Gouri, r.Run)
			out = append(out, d)
		}
	}
	return out
}

// variants counts the runs that differ from each other and lists the steps in
// which they do.
func variants(rules *Rules, runs []*Trace) (int, []string) {
	var different []*Trace
	var steps []string
next:
	for _, r := range runs {
		var found []Diff
		for _, d := range different {
			diffs := compareRun(rules, d, r)
			if len(diffs) == 0 {
				continue next
			}
			found = append(found, diffs...)
		}
		different = append(different, r)
		for _, d := range found {
			if !slices.Contains(steps, d.Step) {
				steps = append(steps, d.Step)
			}
		}
	}
	return len(different), steps
}

// Unstable returns the variance of steps in which two or more runs deviate. One
// run that deviates while the others agree is an outlier: a rare race, reported
// but not a reason to distrust the step. Two runs that disagree both deviate.
func Unstable(variance []Diff) []Diff {
	runs := map[string]map[int]bool{}
	for _, d := range variance {
		if runs[d.Step] == nil {
			runs[d.Step] = map[int]bool{}
		}
		runs[d.Step][d.Run] = true
	}
	var out []Diff
	for _, d := range variance {
		if len(runs[d.Step]) > 1 {
			out = append(out, d)
		}
	}
	return out
}

// compareRun compares two runs step by step. evidence has already checked that
// both follow the same plan, and that only the subject may have ended early.
func compareRun(rules *Rules, ref, sub *Trace) []Diff {
	var out []Diff
	for i := range max(len(ref.Steps), len(sub.Steps)) {
		switch {
		case i >= len(sub.Steps):
			out = append(out, Diff{Step: ref.Steps[i].Name, Key: "step", unit: "step", Tauri: render(reached), Gouri: render(Absent)})
		case i >= len(ref.Steps):
			out = append(out, Diff{Step: sub.Steps[i].Name, Key: "step", unit: "step", Tauri: render(Absent), Gouri: render(reached)})
		default:
			out = append(out, compareStep(rules, sub, &ref.Steps[i], &sub.Steps[i])...)
		}
	}
	return out
}

func compareStep(rules *Rules, trace *Trace, ref, sub *Step) []Diff {
	place := trace.Scenario + "/" + sub.Name
	var out []Diff
	if ref.Name != sub.Name {
		out = append(out, Diff{Key: "step", unit: "step", Tauri: render(ref.Name), Gouri: render(sub.Name)})
	}
	for _, k := range keys(ref.Facts, sub.Facts) {
		if a, b := lookup(ref.Facts, k), lookup(sub.Facts, k); !rules.same(place, k, a, b) {
			out = append(out, Diff{Key: k, unit: k, Tauri: render(a), Gouri: render(b)})
		}
	}
	a, b := view{ref.Facts, map[string][]Event{}}, view{sub.Facts, map[string][]Event{}}
	for _, stream := range keys(ref.Streams, sub.Streams) {
		want, got := ref.Streams[stream], sub.Streams[stream]
		// Compare complete sequences as values. Aligning the second resize
		// of a three-event stream with the last of two confounds two sizes.
		if rule := rules.sampledStream(place, stream, want, got); rule != nil {
			a.streams[stream], b.streams[stream] = want, got
			if left, right := render(want), render(got); left != right {
				rule.used = true
				out = append(out, Diff{Key: "events." + rule.Keys[0] + ":sequence", unit: "events." + stream, Tauri: left, Gouri: right, sampled: true})
			}
			continue
		}
		found := compareEvents(rules, place, stream, want, got)
		if len(found) > 0 {
			// Only a stream that is not equal as recorded needs the event rules.
			want, got = rules.loosen(place, stream, want, got)
			found = compareEvents(rules, place, stream, want, got)
		}
		rules.markSampledOptional(place, stream, want, got, found)
		a.streams[stream], b.streams[stream] = want, got
		for _, d := range found {
			d.unit = "events." + stream
			out = append(out, d)
		}
	}
	out = rules.dropObserved(place, a, b, out)
	scale := trace.OS == "windows" && scaleStep(trace.Scenario, sub.Name)
	for i := range out {
		out[i].Step = sub.Name
		if scale {
			out[i].strict = geometry(out[i].Key)
			// Alignment can pair an intermediate resize with the final one.
			// Keep those differences for the ordinary frequency test.
			if strings.HasPrefix(out[i].Key, "events.dom:main.resize") {
				out[i].sampled = true
			}
		}
	}
	// Validate the subject's own viewport independently of event alignment.
	// The reference has already passed the same check in checkSteps.
	if scale && trace.Runtime == "gouri" && !finalResize(sub) {
		const key = "events.dom:main.resize:final"
		out = append(out, Diff{Step: sub.Name, Key: key, unit: key, strict: true, Tauri: "matches viewport", Gouri: "missing or stale"})
	}
	return out
}

// compareEvents aligns two sequences by event name (longest common
// subsequence), then compares the payloads of aligned events.
func compareEvents(rules *Rules, place, stream string, want, got []Event) []Diff {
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
			return "(first)"
		}
		return "(after " + events[at-1].Name + ")"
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
			out = append(out, compareData(rules, place, label, want[i].Data, got[j].Data)...)
			i++
			j++
		case j >= m || (i < n && lcs[i+1][j] >= lcs[i][j+1]):
			missing[want[i].Name] = append(missing[want[i].Name], gap{want[i], after(want, i), len(out)})
			out = append(out, Diff{Key: prefix + occurrence("-", want[i].Name), Tauri: shown(want[i]), Gouri: render(Absent)})
			i++
		default:
			extra = append(extra, gap{got[j], after(got, j), len(out)})
			out = append(out, Diff{Key: prefix + occurrence("+", got[j].Name), Tauri: render(Absent), Gouri: shown(got[j])})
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
		out = append(out, compareData(rules, place, label, g.event.Data, e.event.Data)...)
	}
	kept := out[:0]
	for at, d := range out {
		if !drop[at] {
			kept = append(kept, d)
		}
	}
	return kept
}

// shown renders an event the other side does not have, payload included: a
// tracked extra event with another payload is a new difference.
func shown(e Event) string {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	return "(fired) " + render(data)
}

func compareData(rules *Rules, place, label string, want, got map[string]any) []Diff {
	var out []Diff
	for _, k := range keys(want, got) {
		full := label + ":" + k
		if a, b := lookup(want, k), lookup(got, k); !rules.same(place, full, a, b) {
			out = append(out, Diff{Key: full, Tauri: render(a), Gouri: render(b)})
		}
	}
	return out
}

// keys returns the sorted union of the keys of two maps.
func keys[V any](a, b map[string]V) []string {
	var out []string
	for k := range a {
		out = append(out, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Only the intermediate sizes vary at these scale changes. Do not let
// frequency testing excuse a single wrong position, scale or final size.
func scaleStep(scenario, step string) bool {
	switch scenario {
	case "native-view-dpi", "dpi":
		return step == "scale-up" || step == "scale-back"
	case "dpi-two-displays":
		return step == "api-to-scale-2" || step == "api-to-scale-1" || step == "drag-to-scale-2-released" || step == "drag-to-scale-1-released"
	}
	return false
}

func geometry(key string) bool {
	for _, prefix := range []string{
		"native.main.frame[", "native.main.client[", "native.main.dpi", "page.main.api.window.inner", "page.main.api.window.outer",
		"page.main.api.window.scaleFactor", "page.main.api.currentMonitor.", "page.main.dom.inner", "page.main.dom.dpr",
	} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

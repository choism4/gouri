package oracle

import (
	"cmp"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"slices"
)

// Three runs of each app cannot judge a value that is not always the same. In
// recordings of the same Tauri build from two jobs, one job "differs" from the
// other in about every tenth scenario. So a scenario whose runs differ in some
// runs only is recorded again, with many runs, and judged by how often each value
// came: Gouri is different if equal apps would hardly be this far apart.
const (
	// The runs of each app. Below twelve even a value of every second run is not
	// told from chance, and all runs of both have to fit into a word.
	fewestRepeated, mostRepeated = 12, 32
	// draws is how often the runs are divided at random.
	draws = 9999
)

// Repeat is what such a repetition found.
type Repeat struct {
	// Values are those that some runs have and others do not, the least likely
	// first.
	Values []Often `json:"values,omitempty"`
	// Unusable says why runs do not count, and TauriUnusable and GouriUnusable how
	// many do not. That one app has more of them is a difference as well.
	Unusable      []string `json:"unusable,omitempty"`
	TauriUnusable int      `json:"tauriUnusable,omitempty"`
	GouriUnusable int      `json:"gouriUnusable,omitempty"`
}

// Often is a value and the number of runs that have it.
type Often struct {
	Step  string `json:"step"`
	Key   string `json:"key"`
	Usual string `json:"usual"` // what the most typical Tauri run has there
	Value string `json:"value"`
	Tauri int    `json:"tauri"`
	Gouri int    `json:"gouri"`
	// Chance is how often one of the values, whichever it is, is at least this far
	// apart if the runs are divided among two equal apps at random.
	Chance float64 `json:"chance"`

	runs uint64
}

const (
	anyOther = "(any other)"
	unusable = "(no usable recording)"
)

// again says whether only a repetition can judge the scenario: something differs,
// but nothing in every Gouri run.
func (res *Result) again() bool {
	some := len(res.Mixed)+len(Unstable(res.Variance)) > 0
	for _, d := range res.Diffs {
		if d.Known == "" && d.Seen == d.Runs {
			return false
		}
		some = some || d.Known == ""
	}
	return some
}

// compareRates judges a repetition. bad are the runs without usable evidence.
func (res *Result) compareRates(rules *Rules, known knownList, tauri, gouri []*Trace, bad map[*Trace]string, shown map[string]bool) {
	rep := &Repeat{}
	res.Repeat = rep
	usable := func(runs []*Trace, lost *int) (out []*Trace) {
		for _, t := range runs {
			if why := bad[t]; why != "" {
				rep.Unusable = append(rep.Unusable, why)
				*lost++
			} else {
				out = append(out, t)
			}
		}
		return out
	}
	good, goodGouri := usable(tauri, &rep.TauriUnusable), usable(gouri, &rep.GouriUnusable)
	if len(good) < fewestRepeated {
		res.Reasons = append(res.Reasons, fmt.Sprintf("only %d of %d Tauri runs can be used: %s", len(good), len(tauri), rep.Unusable[0]))
		res.Status = Inconclusive
		return
	}
	usual := typical(rules, good)

	found := map[[3]string]*Often{}
	note := func(run int, step, key, want, value string) {
		o := found[[3]string{step, key, value}]
		if o == nil {
			o = &Often{Step: step, Key: key, Usual: want, Value: value}
			found[[3]string{step, key, value}] = o
		}
		o.runs |= 1 << run
	}
	all := slices.Concat(tauri, gouri)
	var tracked []Diff
	for i, t := range all {
		if bad[t] != "" {
			note(i, "", "run", "usable", unusable)
			continue
		}
		diffs := compareRun(rules, usual, t)
		for j := range diffs {
			diffs[j].Scenario = res.Name
		}
		if i >= len(tauri) {
			known.mark(diffs)
		}
		for _, d := range diffs {
			if d.Known != "" {
				tracked = append(tracked, d)
				continue
			}
			note(i, d.Step, d.Key, d.Tauri, d.Gouri)
			note(i, d.Step, d.Key, d.Tauri, anyOther)
		}
	}
	for _, o := range found {
		o.Tauri, o.Gouri = bits.OnesCount64(o.runs&(1<<len(tauri)-1)), bits.OnesCount64(o.runs>>len(tauri))
		// The sum says nothing more where there is only one other value.
		if o.Value != anyOther || !slices.ContainsFunc(values(found), func(p *Often) bool {
			return p != o && p.Step == o.Step && p.Key == o.Key && p.runs == o.runs
		}) {
			rep.Values = append(rep.Values, *o)
		}
	}
	chances(rep.Values, len(tauri), len(gouri))

	for _, d := range tracked {
		at := slices.IndexFunc(res.Diffs, func(o Diff) bool {
			return o.Step == d.Step && o.Key == d.Key && o.Tauri == d.Tauri && o.Gouri == d.Gouri
		})
		if at < 0 {
			at, d.Runs = len(res.Diffs), len(gouri)
			res.Diffs = append(res.Diffs, d)
		}
		res.Diffs[at].Seen++
	}
	for _, o := range rep.Values {
		if o.Chance < unlikely {
			res.Diffs = append(res.Diffs, Diff{Scenario: res.Name, Step: o.Step, Key: o.Key, Seen: o.Gouri, Runs: len(gouri),
				Tauri: fmt.Sprintf("%s, %s in %d of %d runs", o.Usual, o.Value, o.Tauri, len(tauri)), Gouri: o.Value})
		}
	}
	res.judge(rules, known, good, goodGouri, shown)
}

func values(m map[[3]string]*Often) (out []*Often) {
	for _, o := range m {
		out = append(out, o)
	}
	return out
}

// typical is the run that differs least from the others.
func typical(rules *Rules, runs []*Trace) *Trace {
	best, least := runs[0], -1
	for _, r := range runs {
		sum := 0
		for _, o := range runs {
			sum += len(compareRun(rules, r, o))
		}
		if least < 0 || sum < least {
			best, least = r, sum
		}
	}
	return best
}

// chances fills in the chance of each value and sorts by it. The runs of both apps
// are divided again and again as if they came from one, and what counts is the
// value that is furthest apart then, so that many values do not make a difference
// more likely (Westfall and Young).
func chances(values []Often, tauri, gouri int) {
	all := tauri + gouri
	apart := make([][]float64, all+1)
	for with := range apart {
		apart[with] = make([]float64, gouri+1)
		for n := range apart[with] {
			apart[with][n] = fisher(tauri, gouri, with, n)
		}
	}
	runs := map[uint64]bool{}
	for _, v := range values {
		runs[v.runs] = true
	}
	order := make([]int, all)
	for i := range order {
		order[i] = i
	}
	random := rand.New(rand.NewPCG(1, 2)) // the same recordings give the same verdict
	rarest := make([]float64, draws)
	for i := range rarest {
		var chosen uint64
		for j := range gouri {
			k := j + random.IntN(all-j)
			order[j], order[k] = order[k], order[j]
			chosen |= 1 << order[j]
		}
		rarest[i] = 1
		for r := range runs {
			rarest[i] = min(rarest[i], apart[bits.OnesCount64(r)][bits.OnesCount64(r&chosen)])
		}
	}
	slices.Sort(rarest)
	for i := range values {
		v := &values[i]
		// Values that are equally far apart differ in the last digits.
		n, _ := slices.BinarySearch(rarest, apart[v.Tauri+v.Gouri][v.Gouri]*(1+1e-9))
		v.Chance = float64(n+1) / (draws + 1)
	}
	slices.SortFunc(values, func(a, b Often) int {
		return cmp.Or(cmp.Compare(a.Chance, b.Chance), cmp.Compare(a.Step, b.Step), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Value, b.Value))
	})
}

// fisher is the chance that n or a less likely number of the gouri runs are among
// the with runs that have a value, if they are drawn from all of them.
func fisher(tauri, gouri, with, n int) float64 {
	ways := func(k int) float64 {
		if k < 0 || k > with || gouri-k < 0 || gouri-k > tauri+gouri-with {
			return 0
		}
		return choose(with, k) * choose(tauri+gouri-with, gouri-k)
	}
	own, sum, every := ways(n), 0.0, 0.0
	for k := range gouri + 1 {
		w := ways(k)
		every += w
		if w <= own*(1+1e-9) {
			sum += w
		}
	}
	return sum / every
}

func choose(n, k int) float64 {
	out := 1.0
	for i := range k {
		out = out * float64(n-i) / float64(i+1)
	}
	return out
}

package oracle

import (
	"cmp"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strings"
)

// Three runs of each app cannot judge a value that is not always the same. In
// recordings of the same Tauri build from two jobs, one job "differs" from the
// other in about every tenth scenario. So a scenario whose runs differ in some
// runs only is recorded again, with many runs, and judged by how often each value
// came: Gouri is different if equal apps would hardly be this far apart.
const (
	// The runs of each app. Twelve of Tauri that can be used and sixteen of Gouri
	// still tell a value that every second Gouri run has from one that none has. All
	// runs of both have to fit into a word.
	fewestRepeated, mostRepeated = 12, 32
	// mostOdd is how many Tauri runs may be unusable if one of them is odd, see Rules.odd.
	mostOdd = 4
	// draws is how often the runs are divided at random.
	draws = 9999
)

// Repeat is what such a repetition found.
type Repeat struct {
	// Values are those that some runs have and others do not, the least likely
	// first.
	Values []Often `json:"values,omitempty"`
	// Tauri and Gouri are the numbers of runs that count, and Unusable says why others
	// of Tauri do not. Those of Gouri are differences.
	Tauri    int      `json:"tauri"`
	Gouri    int      `json:"gouri"`
	Unusable []string `json:"unusable,omitempty"`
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
	// Known is the listed difference that this value is.
	Known string `json:"known,omitempty"`

	runs uint64
}

const (
	anyOther = "(any other)"
	onlyOne  = "(one without the other)"
	// somewhere is a run that differs at all, whatever it is.
	somewhere = "(any difference)"
)

// A single strict DPI mismatch proves a difference. The other fatal cases
// are when Gouri crashed, ended too early or
// with another code, did not do what the next step needs, or its page gave no answer
// where that of Tauri does. No run of either app did that in the jobs of 25 December,
// about 1600 of each. An app that still runs where it should have ended is not among
// them, because one Tauri run did.
func fatal(d Diff) bool {
	if d.strict {
		return true
	}
	switch d.Key {
	case "step":
		return true
	case "process.alive", "process.exitCode", "process.crash":
		return d.Gouri != render(Absent) && d.Gouri != "true"
	}
	return strings.HasSuffix(d.Key, unanswered) && d.Tauri == render(Absent)
}

// certain says that no repetition is needed to call d a new difference.
func certain(d Diff) bool { return d.Known == "" && (d.Seen == d.Runs && !d.sampled || fatal(d)) }

// again says whether only a repetition can judge the scenario: something differs,
// but nothing in every Gouri run, and nothing that is fatal.
func (res *Result) again() bool {
	some := len(res.Mixed)+len(Unstable(res.Variance)) > 0
	for _, d := range res.Diffs {
		if certain(d) {
			return false
		}
		some = some || d.Known == ""
	}
	return some
}

// compareRates judges a repetition. bad are the runs without usable evidence.
// It says whether there is a verdict.
func (res *Result) compareRates(rules *Rules, known knownList, tauri, gouri []*Trace, bad map[*Trace][]string, shown map[string]bool) bool {
	rep := &Repeat{}
	res.Repeat = rep
	var good, goodGouri []*Trace
	odd := rules.odd(tauri)
	for _, t := range tauri {
		if why := slices.Concat(bad[t], odd[t]); why != nil {
			rep.Unusable = append(rep.Unusable, why[0])
		} else {
			good = append(good, t)
		}
	}
	for _, t := range gouri {
		if bad[t] == nil {
			goodGouri = append(goodGouri, t)
		}
	}
	rep.Tauri, rep.Gouri = len(good), len(goodGouri)
	if len(good) < fewestRepeated || len(odd) > 0 && len(rep.Unusable) > mostOdd {
		res.Reasons = append(res.Reasons, fmt.Sprintf("only %d of %d Tauri runs can be used: %s", len(good), len(tauri), rep.Unusable[0]))
		res.Status = Inconclusive
		return false
	}
	usual := typical(rules, good)

	found := map[[4]string]*Often{}
	note := func(run int, step, key, want, value, known string) {
		o := found[[4]string{step, key, value, known}]
		if o == nil {
			o = &Often{Step: step, Key: key, Usual: want, Value: value, Known: known}
			found[[4]string{step, key, value, known}] = o
		}
		o.runs |= 1 << run
	}
	show := func(d Diff) {
		at := slices.IndexFunc(res.Diffs, func(o Diff) bool {
			return o.Step == d.Step && o.Key == d.Key && o.Tauri == d.Tauri && o.Gouri == d.Gouri
		})
		if at < 0 {
			at, d.Runs = len(res.Diffs), len(gouri)
			res.Diffs = append(res.Diffs, d)
		}
		res.Diffs[at].Seen++
	}
	for _, t := range gouri {
		if why := bad[t]; why != nil {
			// A Gouri that hangs or dies while it is looked at leaves such a recording.
			show(Diff{Scenario: res.Name, Key: "run", Tauri: "recorded to the end", Gouri: why[0]})
		}
	}
	var tracked []Diff
	for i, t := range slices.Concat(good, goodGouri) {
		diffs := compareRun(rules, usual, t)
		for j := range diffs {
			diffs[j].Scenario = res.Name
		}
		known.mark(diffs) // those of Tauri too: what both do is no difference
		for _, d := range diffs {
			switch {
			case fatal(d) && d.Known == "" && i >= len(good):
				show(d)
				continue
			case d.Known == "":
				note(i, "", "run", "as usual", somewhere, "")
				note(i, d.Step, d.Key, d.Tauri, anyOther, "")
			case i >= len(good):
				tracked = append(tracked, d)
			}
			note(i, d.Step, d.Key, d.Tauri, d.Gouri, d.Known)
		}
	}
	// Gouri may do something else wrong in each run, and nothing of it often.
	all := found[[4]string{"", "run", somewhere, ""}]
	for _, o := range found {
		o.Tauri, o.Gouri = bits.OnesCount64(o.runs&(1<<len(good)-1)), bits.OnesCount64(o.runs>>len(good))
		// A sum says nothing more where there is only one other value. A listed one is no reason to be silent.
		if o.Value != anyOther && o != all || !slices.ContainsFunc(values(found), func(p *Often) bool {
			return p != o && p.runs == o.runs && p.Known == "" && (o == all || p.Step == o.Step && p.Key == o.Key)
		}) {
			rep.Values = append(rep.Values, *o)
		}
	}
	chances(rep.Values, len(good), len(goodGouri))
	if pair := together(rep.Values, len(good), len(goodGouri)); pair != nil {
		rep.Values = slices.Insert(rep.Values, 0, *pair)
	}

	for _, d := range tracked {
		// A listed difference that Tauri shows about as often is not one here, but its
		// entry is not out of date either.
		at := slices.IndexFunc(rep.Values, func(o Often) bool {
			return o.Step == d.Step && o.Key == d.Key && o.Value == d.Gouri && o.Known == d.Known
		})
		if v := rep.Values[at]; v.Tauri == 0 || v.Chance < unlikely {
			show(d)
		} else {
			known.hit(d)
		}
	}
	for _, o := range rep.Values {
		// Those of listed values that Gouri has are there already.
		if o.Chance < unlikely && (o.Known == "" || o.Gouri == 0) {
			res.Diffs = append(res.Diffs, Diff{Scenario: res.Name, Step: o.Step, Key: o.Key, Known: o.Known, Seen: o.Gouri, Runs: len(goodGouri),
				Tauri: fmt.Sprintf("%s, %s in %d of %d runs", o.Usual, o.Value, o.Tauri, len(good)), Gouri: o.Value})
		}
	}
	res.judge(rules, known, good, goodGouri, shown)
	return true
}

// together looks for two values that are as often there in both apps, but not in the
// same runs: Tauri has both or none, and Gouri one of them. It returns the pair that
// is furthest apart if equal apps would hardly be, and only looks if no value alone
// is a new difference already. If a value is one of many, each is too rare for this.
func together(values []Often, tauri, gouri int) *Often {
	if slices.ContainsFunc(values, func(o Often) bool { return o.Known == "" && o.Chance < unlikely }) {
		return nil
	}
	var pairs []Often
	seen := map[uint64]bool{}
	for i, a := range values {
		for _, b := range values[i+1:] {
			runs := a.runs ^ b.runs
			if a.Step == b.Step && a.Key == b.Key || a.Known != "" || b.Known != "" || a.Value == somewhere || b.Value == somewhere || seen[runs] {
				continue
			}
			seen[runs] = true
			pairs = append(pairs, Often{Step: b.Step, Key: a.Step + " " + a.Key + " and " + b.Key, Usual: a.Value + " and " + b.Value, Value: onlyOne, runs: runs,
				Tauri: bits.OnesCount64(runs & (1<<tauri - 1)), Gouri: bits.OnesCount64(runs >> tauri)})
		}
	}
	if chances(pairs, tauri, gouri); len(pairs) == 0 || pairs[0].Chance >= unlikely {
		return nil
	}
	return &pairs[0]
}

func values(m map[[4]string]*Often) (out []*Often) {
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

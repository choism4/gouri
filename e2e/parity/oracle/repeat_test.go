package oracle

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// repetition judges 16 runs of each app. The first tauri and gouri of them have
// another value.
func repetition(t *testing.T, tauri, gouri int, change func(tauri, gouri []*Trace)) *Report {
	t.Helper()
	return repetitionWith(t, tauri, gouri, change, `[]`)
}

func repetitionWith(t *testing.T, tauri, gouri int, change func(tauri, gouri []*Trace), known string) *Report {
	t.Helper()
	runs := func(runtime string, other int) []*Trace {
		values := make([]float64, 16)
		for i := range other {
			values[i] = 1
		}
		return runsOf(runtime, values...)
	}
	a, b := runs("tauri", tauri), runs("gouri", gouri)
	if change != nil {
		change(a, b)
	}
	ex := expected(16)
	ex.Rates = true
	return build(t, ex, []Info{{Name: "s", Title: "Scenario S", Plan: planOf(traceOf("tauri", 1, step(LaunchStep, nil))), Shard: 1}},
		map[string]map[string][]*Trace{"s": {"tauri": a, "gouri": b}}, rules(t, `[]`), knowns(t, known))
}

func TestARepetitionJudgesByRates(t *testing.T) {
	for _, c := range []struct {
		tauri, gouri int
		status       string
	}{
		{0, 0, Same}, {3, 3, Same}, {16, 16, Same}, {1, 4, Same}, {8, 11, Same},
		{0, 2, Same}, // too rare for 16 runs, but it is listed
		{0, 8, Different}, {0, 16, Different}, {1, 11, Different},
		{8, 0, Different}, {16, 0, Different}, // Gouri never does what Tauri often does
	} {
		rep := repetition(t, c.tauri, c.gouri, nil)
		res := rep.Results[0]
		if res.Status != c.status || (len(problems(rep)) > 0) != (c.status != Same) {
			t.Errorf("%d and %d of 16 runs: %s, %v, want %s", c.tauri, c.gouri, res.Status, problems(rep), c.status)
		}
		if md := rep.Markdown(); c.tauri+c.gouri > 0 && c.tauri+c.gouri < 32 && !strings.Contains(md, "### How often each value came") {
			t.Errorf("%d and %d of 16 runs: the report does not say so\n%s", c.tauri, c.gouri, md)
		}
	}
}

// TestValuesThatAreNeverTheSameCount: each run has a value of its own, in Gouri only.
func TestValuesThatAreNeverTheSameCount(t *testing.T) {
	res := repetition(t, 0, 0, func(_, gouri []*Trace) {
		for i, r := range gouri {
			r.Steps[0].Facts["value"] = float64(i + 100)
		}
	}).Results[0]
	if res.Status != Different {
		t.Errorf("16 values that Tauri never has are %s", res.Status)
	}
}

// lose leaves the first n runs without evidence.
func lose(runs []*Trace, n int) {
	for _, r := range runs[:n] {
		r.Steps[0].Facts["native.read"] = "failed"
	}
}

func TestARepetitionCanLoseAFewRuns(t *testing.T) {
	for _, c := range []struct {
		tauri, gouri int
		status       string
	}{{4, 0, Same}, {5, 0, Inconclusive}, {0, 1, Different}, {4, 4, Different}, {0, 16, Different}, {5, 5, Inconclusive}} {
		rep := repetition(t, 0, 0, func(a, b []*Trace) { lose(a, c.tauri); lose(b, c.gouri) })
		if res := rep.Results[0]; res.Status != c.status || (len(problems(rep)) > 0) != (c.status != Same) {
			t.Errorf("%d and %d unusable runs: %s, %v, want %s", c.tauri, c.gouri, res.Status, problems(rep), c.status)
		}
	}
	// Without a verdict nothing is said about the list either.
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"value","values":[["0","1"]]}]}]`
	if rep := repetitionWith(t, 0, 16, func(a, _ []*Trace) { lose(a, 5) }, listed); rep.Results[0].Status != Inconclusive || len(rep.Findings()) > 0 {
		t.Errorf("a listed difference and five unusable runs: %s, %v", rep.Results[0].Status, rep.Findings())
	}
	// A run of another build is not a lost one.
	rep := repetition(t, 0, 0, func(a, _ []*Trace) { a[3].Build = "other" })
	if s := rep.Results[0].Status; s != Inconclusive {
		t.Errorf("a run of another build is %s", s)
	}
}

// TestValuesThatBelongTogetherAreJudgedTogether: Tauri has both values or neither, and
// Gouri always one of the two. Each value alone is as often there.
func TestValuesThatBelongTogetherAreJudgedTogether(t *testing.T) {
	runs := func(runtime string, second func(first int) int) (out []*Trace) {
		for i := range 16 {
			out = append(out, traceOf(runtime, i+1, step(LaunchStep, facts{"a": float64(i % 2), "b": float64(second(i % 2))})))
		}
		return out
	}
	same, other := func(v int) int { return v }, func(v int) int { return 1 - v }
	for _, c := range []struct {
		tauri, gouri func(int) int
		status       string
	}{{same, same, Same}, {same, other, Different}, {other, same, Different}, {other, other, Same}} {
		rep := repetition(t, 0, 0, func(a, b []*Trace) { copy(a, runs("tauri", c.tauri)); copy(b, runs("gouri", c.gouri)) })
		if res := rep.Results[0]; res.Status != c.status {
			t.Errorf("%s, want %s: %v", res.Status, c.status, res.Diffs)
		}
		// Where Tauri has both or neither, every Gouri run differs from what is usual.
		if md := rep.Markdown(); (strings.Contains(md, onlyOne) || strings.Contains(md, somewhere)) != (c.status == Different) {
			t.Errorf("%s: the report says\n%s", c.status, md)
		}
	}
	// In three runs of each such a mix leads to a repetition.
	three := report(t, `[]`, `[]`, runs("tauri", same)[:3], runs("gouri", other)[:3]).Results[0]
	if len(three.Mixed) == 0 || !three.Again || three.Status != Inconclusive {
		t.Errorf("three runs: %s, again %v, %d mixed values", three.Status, three.Again, len(three.Mixed))
	}
}

// TestTwoValuesTogetherHaveTheSameLimit: Tauri has both or neither, and some Gouri
// runs have one of them. Neither value alone comes more often.
func TestTwoValuesTogetherHaveTheSameLimit(t *testing.T) {
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"b","values":[["0","1"],["1","0"]]}]}]`
	for _, c := range []struct {
		one    int
		others int // values that vary in the same way in both apps
		known  string
		status string
	}{
		{6, 0, `[]`, Same},      // chance 0.018
		{7, 0, `[]`, Different}, // chance 0.007
		{12, 3, `[]`, Different},
		{12, 0, listed, Same}, // a listed value is left out
	} {
		runs := func(runtime string, one int) (out []*Trace) {
			for i := range 16 {
				a, b := i%2, i%2
				if i < one {
					b = 1 - b
				}
				values := facts{"a": float64(a), "b": float64(b)}
				for n := range c.others {
					values[fmt.Sprint("0", n)] = float64(i >> (n + 1) % 2)
				}
				out = append(out, traceOf(runtime, i+1, step(LaunchStep, values)))
			}
			return out
		}
		res := repetitionWith(t, 0, 0, func(a, b []*Trace) { copy(a, runs("tauri", 0)); copy(b, runs("gouri", c.one)) }, c.known).Results[0]
		if res.Status != c.status {
			t.Errorf("one without the other in %d of 16 runs, %d others: %s, %v", c.one, c.others, res.Status, res.Diffs)
		}
	}
}

// TestOneTauriRunWithoutEvidenceIsRepeated, unless something is certain already.
func TestOneTauriRunWithoutEvidenceIsRepeated(t *testing.T) {
	lost := func(r *Trace) { r.Steps[0].Facts["native.read"] = "failed" }
	for name, c := range map[string]struct {
		gouri  []float64
		change func(tauri, gouri []*Trace)
		status string
		again  bool
	}{
		"nothing else":      {[]float64{0, 0, 0}, func(a, _ []*Trace) { lost(a[1]) }, Inconclusive, true},
		"some Gouri runs":   {[]float64{0, 1, 0}, func(a, _ []*Trace) { lost(a[1]) }, Inconclusive, true},
		"every Gouri run":   {[]float64{1, 1, 1}, func(a, _ []*Trace) { lost(a[1]) }, Different, false},
		"a crash":           {[]float64{0, 0, 0}, func(a, b []*Trace) { lost(a[1]); b[2].Steps[0].Facts["process.crash"] = "SIGSEGV" }, Different, false},
		"two Tauri runs":    {[]float64{0, 0, 0}, func(a, _ []*Trace) { lost(a[1]); lost(a[2]) }, Inconclusive, false},
		"a Gouri run":       {[]float64{0, 0, 0}, func(_, b []*Trace) { lost(b[1]) }, Inconclusive, false},
		"a run of each":     {[]float64{0, 0, 0}, func(a, b []*Trace) { lost(a[1]); lost(b[1]) }, Inconclusive, false},
		"and another build": {[]float64{0, 0, 0}, func(a, b []*Trace) { lost(a[1]); b[1].Build = "other" }, Inconclusive, false},
	} {
		a, b := runsOf("tauri", 0, 0, 0), runsOf("gouri", c.gouri...)
		c.change(a, b)
		rep := report(t, `[]`, `[]`, a, b)
		if res := rep.Results[0]; res.Status != c.status || res.Again != c.again || !strings.Contains(strings.Join(rep.Gaps(), "\n"), "native reading") {
			t.Errorf("%s: %s, again %v, %v", name, res.Status, res.Again, problems(rep))
		}
	}
	// Two runs are too few to leave one out.
	a, b := runsOf("tauri", 0, 0), runsOf("gouri", 0, 0)
	lost(a[1])
	if res := report(t, `[]`, `[]`, a, b).Results[0]; res.Again {
		t.Error("one of two runs was left out")
	}
}

// TestOneCrashIsEnough: no repetition is asked for, and none excuses it.
func TestOneCrashIsEnough(t *testing.T) {
	for what, change := range map[string]func(*Trace){
		"a crash": func(r *Trace) {
			s := &r.Steps[1]
			s.Facts = facts{"action": "ok", "process.alive": false, "process.exitCode": float64(139), "process.crash": "SIGSEGV"}
			s.Screenshot = ""
		},
		"the text of a crash": func(r *Trace) { r.Steps[1].Facts["process.crash"] = "SIGSEGV" },
		"a page that hangs":   func(r *Trace) { r.Steps[1].Facts[Unanswered("page.main.dom")] = "the page did not answer" },
		"another exit code":   func(r *Trace) { r.Steps[1].Facts["process.exitCode"] = float64(1) },
		"an app that hangs": func(r *Trace) {
			r.Steps, r.Complete, r.Stopped = r.Steps[:2], false, "no window"
			r.Steps[1].Facts["action"] = "no window"
		},
	} {
		runs := func(runtime string, n int) (out []*Trace) {
			for i := range n {
				out = append(out, traceOf(runtime, i+1, step(LaunchStep, nil), step("next", nil)))
			}
			return out
		}
		a, b := runs("tauri", 3), runs("gouri", 3)
		change(b[1])
		if res := report(t, `[]`, `[]`, a, b).Results[0]; res.Status != Different || res.Again {
			t.Errorf("%s in one of 3 runs: %s, again %v, %v", what, res.Status, res.Again, res.Reasons)
		}
		a, b = runs("tauri", 16), runs("gouri", 16)
		change(b[5])
		ex := expected(16)
		ex.Rates = true
		rep := build(t, ex, []Info{{Name: "s", Title: "Scenario S", Plan: planOf(a[0]), Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": a, "gouri": b}}, rules(t, `[]`), knowns(t, `[]`))
		if res := rep.Results[0]; res.Status != Different || len(rep.Findings()) == 0 || res.Diffs[0].Seen != 1 || res.Diffs[0].Runs != 16 {
			t.Errorf("%s in one of 16 runs: %s, %v, %+v", what, res.Status, problems(rep), res.Diffs)
		}
	}
}

// TestLostRunsAreNotCounted: a value of 7 Gouri runs is a difference to 16 Tauri runs
// without it, but not to 12, of which 8 are needed.
func TestLostRunsAreNotCounted(t *testing.T) {
	for _, c := range []struct {
		lost, other int
		status      string
	}{{0, 7, Different}, {4, 7, Same}, {4, 8, Different}} {
		rep := repetition(t, 0, c.other, func(a, _ []*Trace) { lose(a, c.lost) })
		if res := rep.Results[0]; res.Status != c.status || res.Repeat.Tauri != 16-c.lost || res.Repeat.Gouri != 16 {
			t.Errorf("%d lost, %d with another value: %s, %v", c.lost, c.other, res.Status, res.Diffs)
		}
		if row := fmt.Sprintf("| 0/%d | %d/16 |", 16-c.lost, c.other); !strings.Contains(rep.Markdown(), row) {
			t.Errorf("no %q in\n%s", row, rep.Markdown())
		}
	}
}

// TestACrashOfTauriIsNoneOfGouri.
func TestACrashOfTauriIsNoneOfGouri(t *testing.T) {
	if res := repetition(t, 0, 0, func(a, _ []*Trace) { a[7].Steps[0].Facts["process.crash"] = "SIGSEGV" }).Results[0]; res.Status != Same {
		t.Errorf("%s, %v", res.Status, res.Diffs)
	}
}

// TestAListedDifferenceDoesNotDecideAboutOthers: one that always shows is listed, and
// another one shows in some runs.
func TestAListedDifferenceDoesNotDecideAboutOthers(t *testing.T) {
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"value","values":[["0","1"]]}]}]`
	b := runsOf("gouri", 1, 1, 1)
	b[1].Steps[0].Facts["other"] = 1.
	if res := report(t, `[]`, listed, runsOf("tauri", 0, 0, 0), b).Results[0]; !res.Again || res.Status != Inconclusive {
		t.Errorf("%s, again %v, %v", res.Status, res.Again, res.Diffs)
	}
}

// TestAnotherFaultInEachRunIsOne: no value comes often, but every Gouri run differs from
// Tauri, or as many of them as in the table of the README.
func TestAnotherFaultInEachRunIsOne(t *testing.T) {
	faults := func(runs []*Trace) {
		for i, r := range runs {
			r.Steps[0].Facts[fmt.Sprintf("lost%d", i)] = true
		}
	}
	for _, c := range []struct {
		tauri, gouri int
		status       string
	}{{0, 16, Different}, {0, 7, Different}, {0, 6, Same}, {8, 8, Same}} {
		res := repetition(t, 0, 0, func(a, b []*Trace) { faults(a[:c.tauri]); faults(b[:c.gouri]) }).Results[0]
		if res.Status != c.status {
			t.Errorf("%d and %d of 16 runs differ: %s, %v", c.tauri, c.gouri, res.Status, res.Diffs)
		}
	}
}

// TestAListedDifferenceHidesNoOtherFault: it shows in every run, and so does a fault that is another one each time.
func TestAListedDifferenceHidesNoOtherFault(t *testing.T) {
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"value","values":[["0","1"]]}]}]`
	for faults, status := range map[bool]int{false: 0, true: 1} {
		res := repetitionWith(t, 0, 16, func(_, b []*Trace) {
			for i, r := range b {
				if faults {
					r.Steps[0].Facts[fmt.Sprintf("lost%d", i)] = true
				}
			}
		}, listed).Results[0]
		if res.New != status {
			t.Errorf("faults %v: %d new, %v", faults, res.New, res.Diffs)
		}
	}
}

// TestAListedDifferenceHidesNoPair: it shows in every run, and two other values are not
// there together as in Tauri.
func TestAListedDifferenceHidesNoPair(t *testing.T) {
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"value","values":[["0","1"]]}]}]`
	for torn, want := range []string{0: "", 1: onlyOne} {
		rep := repetitionWith(t, 0, 16, func(a, b []*Trace) {
			for i := range a {
				one, two := float64(i%2), float64(i/2%2) // both vary in Tauri, so that a run with one of them is as usual as others
				a[i].Steps[0].Facts["a"], a[i].Steps[0].Facts["b"], a[i].Steps[0].Facts["c"] = one, one, two
				b[i].Steps[0].Facts["a"], b[i].Steps[0].Facts["b"], b[i].Steps[0].Facts["c"] = one, one, two
				if torn == 1 && i < 12 {
					b[i].Steps[0].Facts["b"] = 1 - one
				}
			}
		}, listed)
		res := rep.Results[0]
		if got := slices.ContainsFunc(res.Diffs, func(d Diff) bool { return d.Known == "" && d.Gouri == onlyOne }); got != (want != "") || res.New != torn {
			t.Errorf("torn %d: %d new, %v", torn, res.New, res.Diffs)
		}
	}
}

// TestAListedRateDoesNotDecideAboutOthers: a listed event that comes less often shows,
// and another value in one of three runs.
func TestAListedRateDoesNotDecideAboutOthers(t *testing.T) {
	const scenario = "native-view-dpi"
	for listed, again := range map[string]bool{`[]`: false,
		`[{"id":"K9","os":"windows","title":"a listed rate","scenarios":["native-view-dpi"],"match":[{"at":["native-view-dpi/scale-up + scale-back"],"key":"events.dom:main.resize:~sent","values":[["as recorded","less often"]]}]}]`: true} {
		known, err := ParseKnown([]byte(`{"differences":`+listed+`}`), "windows")
		if err != nil {
			t.Fatal(err)
		}
		gouri := sending("gouri", scenario, "00 00 00")
		gouri[1].Steps[0].Facts["value"] = 1.
		res := Result{Name: scenario}
		res.compare(committedRules(t), known, sending("tauri", scenario, "11 10 01"), gouri, map[string]bool{})
		if res.Again != again {
			t.Errorf("listed %v: again %v, %v", again, res.Again, res.Diffs)
		}
	}
}

// TestAnAppThatEndsLateIsRepeated: that happened to Tauri as well.
func TestAnAppThatEndsLateIsRepeated(t *testing.T) {
	for gouri, want := range map[string]bool{"true": false, "false": true} {
		if d := (Diff{Key: "process.alive", Gouri: gouri}); fatal(d) != want {
			t.Errorf("%v: fatal %v", d, !want)
		}
	}
	if d := (Diff{Key: Unanswered("page.main.api"), Tauri: "no answer", Gouri: "another one"}); fatal(d) {
		t.Error("a page that does not answer in Tauri either is fatal")
	}
	for key, gouri := range map[string]string{"process.exitCode": "(absent)", "process.crash": "(absent)", "native.main.title": "1"} {
		if d := (Diff{Key: key, Gouri: gouri}); fatal(d) {
			t.Errorf("%v is fatal", d)
		}
	}
}

// TestAListedDifferenceIsJudgedByRates: it is not new, whatever Tauri does, and no
// difference at all where Tauri does it as often.
func TestAListedDifferenceIsJudgedByRates(t *testing.T) {
	const listed = `[{"id":"K1","os":"darwin","title":"a listed difference","scenarios":["s"],"match":[{"at":["s/launch"],"key":"value","values":[["0","1"]]}]}]`
	for _, c := range []struct {
		tauri, gouri int
		status       string
		stale        bool
	}{{0, 16, Different, false}, {0, 3, Different, false}, {7, 7, Same, false}, {1, 14, Different, false}, {0, 0, Same, true}, {3, 0, Same, true}, {7, 0, Different, true}} {
		rep := repetitionWith(t, c.tauri, c.gouri, nil, listed)
		res := rep.Results[0]
		if res.Status != c.status || res.New != 0 || len(res.Diffs) > 1 || (len(rep.Stale) > 0) != c.stale {
			t.Errorf("%d and %d of 16 runs: %s, %d new, stale %v, %v", c.tauri, c.gouri, res.Status, res.New, rep.Stale, res.Diffs)
		}
	}
}

// TestARepetitionCountsRight looks at the table: which app had a value how often, and
// what is usual. The first run is an outlier.
func TestARepetitionCountsRight(t *testing.T) {
	res := repetition(t, 1, 5, nil).Results[0]
	if len(res.Repeat.Values) != 1 {
		t.Fatalf("values %+v", res.Repeat.Values)
	}
	if v := res.Repeat.Values[0]; v.Tauri != 1 || v.Gouri != 5 || v.Usual != "0" || v.Value != "1" {
		t.Errorf("%+v", v)
	}
	// However far apart, 9999 divisions cannot say that it never happens.
	if v := repetition(t, 0, 16, nil).Results[0].Repeat.Values[0]; v.Chance != 1./(draws+1) {
		t.Errorf("the chance is %g", v.Chance)
	}
}

func TestARepetitionNeedsManyRuns(t *testing.T) {
	for runs, ok := range map[int]bool{3: false, 11: false, 12: true, 32: true, 33: false} {
		ex := expected(runs)
		ex.Rates = true
		if err := ex.check(); (err == nil) != ok {
			t.Errorf("%d runs: %v", runs, err)
		}
	}
}

// TestEqualAppsAreRarelyDifferent has many values that come at random, as often in
// both apps.
func TestEqualAppsAreRarelyDifferent(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	different := 0
	const times = 200
	for range times {
		values := make([]Often, 20)
		for i := range values {
			rate := random.Float64()
			for run := range 32 {
				if random.Float64() < rate {
					values[i].runs |= 1 << run
					if run < 16 {
						values[i].Tauri++
					} else {
						values[i].Gouri++
					}
				}
			}
		}
		if chances(values, 16, 16); values[0].Chance < unlikely {
			different++
		}
	}
	if different > times*3/100 {
		t.Errorf("%d of %d pairs of equal apps are different", different, times)
	}
}

func TestFisherIsExact(t *testing.T) {
	for _, c := range []struct {
		tauri, gouri, with, n int
		want                  float64
	}{{16, 16, 8, 8, 0.00244716}, {16, 16, 16, 16, 3.3274e-9}, {3, 3, 3, 3, 0.1}, {16, 16, 0, 0, 1}, {24, 24, 11, 10, 0.00438733}} {
		if got := fisher(c.tauri, c.gouri, c.with, c.n); math.Abs(got-c.want) > c.want/1000 {
			t.Errorf("%d of %d values in the %d gouri runs of %d: %g, want %g", c.n, c.with, c.gouri, c.tauri+c.gouri, got, c.want)
		}
	}
}

// TestOnlyWhatDoesNotAlwaysShowIsRepeated: a difference in every run stands.
func TestOnlyWhatDoesNotAlwaysShowIsRepeated(t *testing.T) {
	for _, c := range []struct {
		tauri, gouri []float64
		status       string
		again        bool
	}{
		{[]float64{1, 1, 1}, []float64{1, 1, 1}, Same, false},
		{[]float64{1, 1, 1}, []float64{2, 1, 1}, Inconclusive, true},
		{[]float64{1, 1, 1}, []float64{2, 2, 1}, Inconclusive, true},
		{[]float64{1, 1, 1}, []float64{2, 2, 2}, Different, false},
		{[]float64{1, 1, 1}, []float64{2, 3, 4}, Inconclusive, true},
		{[]float64{1, 2, 3}, []float64{1, 1, 1}, Inconclusive, true},
		{[]float64{1, 2, 3}, []float64{4, 4, 4}, Different, false},
	} {
		rep := report(t, `[]`, `[]`, runsOf("tauri", c.tauri...), runsOf("gouri", c.gouri...))
		res := rep.Results[0]
		if res.Status != c.status || res.Again != c.again {
			t.Errorf("tauri %v, gouri %v: %s, again %v", c.tauri, c.gouri, res.Status, res.Again)
		}
		if c.again && len(rep.Gaps()) == 0 {
			t.Errorf("tauri %v, gouri %v: nothing says that a verdict is missing", c.tauri, c.gouri)
		}
	}
}

// TestTheReadmeSaysWhatARepetitionShows keeps its table right.
func TestTheReadmeSaysWhatARepetitionShows(t *testing.T) {
	var rows []string
	for _, tauri := range []int{0, 1, 2, 4, 8} {
		for gouri := tauri; gouri <= 16; gouri++ {
			if repetition(t, tauri, gouri, nil).Results[0].Status == Different {
				rows = append(rows, fmt.Sprintf("| %d of 16 | %d of 16 |", tauri, gouri))
				break
			}
		}
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if table := strings.Join(rows, "\n"); !strings.Contains(string(readme), table) {
		t.Errorf("README.md does not have this table:\n%s", table)
	}
}

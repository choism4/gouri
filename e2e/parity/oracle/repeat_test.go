package oracle

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// repetition judges 16 runs of each app. The first tauri and gouri of them have
// another value.
func repetition(t *testing.T, tauri, gouri int, change func(tauri, gouri []*Trace)) *Report {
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
		map[string]map[string][]*Trace{"s": {"tauri": a, "gouri": b}}, rules(t, `[]`), knowns(t, `[]`))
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

func TestARepetitionCanLoseAFewRuns(t *testing.T) {
	lose := func(runs []*Trace, n int) {
		for _, r := range runs[:n] {
			r.Steps[0].Facts["native.read"] = "failed"
		}
	}
	for _, c := range []struct {
		tauri, gouri int
		status       string
	}{{2, 1, Same}, {4, 4, Same}, {5, 5, Inconclusive}, {0, 9, Different}} {
		rep := repetition(t, 0, 0, func(a, b []*Trace) { lose(a, c.tauri); lose(b, c.gouri) })
		if res := rep.Results[0]; res.Status != c.status || (len(problems(rep)) > 0) != (c.status != Same) {
			t.Errorf("%d and %d unusable runs: %s, %v, want %s", c.tauri, c.gouri, res.Status, problems(rep), c.status)
		}
	}
	// A run of another build is not a lost one.
	rep := repetition(t, 0, 0, func(a, _ []*Trace) { a[3].Build = "other" })
	if s := rep.Results[0].Status; s != Inconclusive {
		t.Errorf("a run of another build is %s", s)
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

package oracle

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// judgeScale builds the report of runs that changed the scale, from the launch on.
func judgeScale(t *testing.T, repeated bool, tauri, gouri []*Trace) Result {
	t.Helper()
	for _, run := range slices.Concat(tauri, gouri) {
		run.Steps = slices.Insert(run.Steps, 0, step(LaunchStep, nil))
		for i := range run.Steps[:len(run.Steps)-1] {
			run.Steps[i].Screenshot = run.ScreenshotName(i, run.Steps[i].Name)
		}
	}
	ex := expected(len(tauri))
	ex.OS, ex.Rates = "windows", repeated
	name := tauri[0].Scenario
	return build(t, ex, []Info{{Name: name, Title: name, Plan: planOf(tauri[0]), Shard: 1}},
		map[string]map[string][]*Trace{name: {"tauri": tauri, "gouri": gouri}}, committedRules(t), nil).Results[0]
}

// odd leaves only the last resize of scale-back, which no recorded Tauri run did.
func odd(runs []*Trace, which ...int) {
	for _, i := range which {
		events := runs[i].Steps[1].Streams["dom:main"]
		runs[i].Steps[1].Streams["dom:main"] = events[len(events)-1:]
	}
}

// The runs of `dpi` in https://github.com/choism4/gouri/actions/runs/53105517336. Scale-back took 6.5 s in the
// second Tauri run, 2.5 s in the others, and its page heard only of the last size. No observation was lost.
func TestOneOddTauriRunIsRepeated(t *testing.T) {
	data, err := os.ReadFile("testdata/odd-tauri-run.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded []struct {
		App   string
		Run   int
		Steps map[string]struct {
			Size    [2]float64
			Resizes [][2]float64
		}
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	apps := map[string][]*Trace{}
	for _, r := range recorded {
		run := sending(r.App, "dpi", "11")[0]
		run.Run, run.RunID = r.Run, fmt.Sprint(r.App, r.Run)
		for i, name := range []string{"scale-up", "scale-back"} {
			s := &run.Steps[i]
			s.Facts["page.main.dom.innerW"], s.Facts["page.main.dom.innerH"] = r.Steps[name].Size[0], r.Steps[name].Size[1]
			s.Streams["dom:main"] = nil
			for _, size := range r.Steps[name].Resizes {
				s.Streams["dom:main"] = append(s.Streams["dom:main"], resized(size[0], size[1]))
			}
		}
		apps[r.App] = append(apps[r.App], run)
	}
	res := judgeScale(t, false, apps["tauri"], apps["gouri"])
	if why := strings.Join(res.Reasons, "\n"); res.Status != Inconclusive || !res.Again || res.New > 0 || !strings.Contains(why, "tauri run 2: scale-back: another sequence of dom:main.resize") {
		t.Errorf("%s, again %v, %v, %v", res.Status, res.Again, res.Reasons, res.Diffs)
	}
}

func TestOddRunsOfAFirstJob(t *testing.T) {
	wrong := func(runs []*Trace) { // a value that every Gouri run has wrong
		for _, r := range runs {
			r.Steps[0].Facts["value"] = 1.
		}
	}
	for name, c := range map[string]struct {
		change func(tauri, gouri []*Trace)
		status string
		again  bool
	}{
		"one of Tauri":                       {func(a, _ []*Trace) { odd(a, 1) }, Inconclusive, true},
		"two of Tauri":                       {func(a, _ []*Trace) { odd(a, 0, 1) }, Inconclusive, false},
		"one of Tauri, another lost":         {func(a, _ []*Trace) { odd(a, 1); a[2].Steps[0].Facts["native.read"] = "failed" }, Inconclusive, false},
		"one of Gouri":                       {func(_, b []*Trace) { odd(b, 1) }, Inconclusive, true}, // as before
		"one of each":                        {func(a, b []*Trace) { odd(a, 1); odd(b, 1) }, Inconclusive, true},
		"one of Tauri, a certain difference": {func(a, b []*Trace) { odd(a, 1); wrong(b) }, Different, false},
		"two of Tauri, a certain difference": {func(a, b []*Trace) { odd(a, 0, 1); wrong(b) }, Different, false},
		"one of Tauri, a wrong last size": {func(a, b []*Trace) {
			odd(a, 1)
			b[2].Steps[1].Streams["dom:main"] = b[2].Steps[1].Streams["dom:main"][:1]
		}, Different, false},
	} {
		tauri, gouri := sending("tauri", "dpi", "11 10 00"), sending("gouri", "dpi", "10 10 00")
		c.change(tauri, gouri)
		if res := judgeScale(t, false, tauri, gouri); res.Status != c.status || res.Again != c.again {
			t.Errorf("%s: %s, again %v, %v, %v", name, res.Status, res.Again, res.Reasons, res.Diffs)
		}
	}
}

func TestOddRunsOfARepetition(t *testing.T) {
	const usual = "11 10 01"
	for name, c := range map[string]struct {
		gouri      string
		tauri, own []int // which runs are odd
		lost       int   // Tauri runs without evidence, from the last
		status     string
	}{
		"one of Tauri":                        {times(10, usual), []int{4}, nil, 0, Same},
		"four of Tauri":                       {times(10, usual), []int{1, 4, 8, 9}, nil, 0, Same},
		"five of Tauri":                       {times(10, usual), []int{1, 4, 8, 9, 20}, nil, 0, Inconclusive},
		"two of Tauri, two others lost":       {times(10, usual), []int{1, 4}, nil, 2, Same},
		"two of Tauri, three others lost":     {times(10, usual), []int{1, 4}, nil, 3, Inconclusive},
		"one of Tauri, Gouri never sends it":  {times(30, "00"), []int{4}, nil, 0, Different},
		"four of Tauri, Gouri never sends it": {times(30, "00"), []int{1, 4, 8, 9}, nil, 0, Different},
		"one of Gouri":                        {times(10, usual), nil, []int{4}, 0, Same}, // as before
		"eight of Gouri":                      {times(10, usual), nil, []int{1, 2, 3, 4, 5, 6, 7, 8}, 0, Different},
		"four of Tauri do not excuse eight":   {times(10, usual), []int{1, 4, 8, 9}, []int{1, 2, 3, 4, 5, 6, 7, 8}, 0, Different},
	} {
		tauri, gouri := sending("tauri", "dpi", times(10, usual)), sending("gouri", "dpi", c.gouri)
		odd(tauri, c.tauri...)
		odd(gouri, c.own...)
		lose(tauri[30-c.lost:], c.lost)
		res := judgeScale(t, true, tauri, gouri)
		if res.Status != c.status || res.Again {
			t.Errorf("%s: %s, again %v, %v, %v", name, res.Status, res.Again, res.Reasons, res.Diffs)
		}
		if left := 30 - len(c.tauri) - c.lost; res.Repeat.Tauri != left || len(res.Repeat.Unusable) != 30-left {
			t.Errorf("%s: %d runs count, %d do not: %v", name, res.Repeat.Tauri, len(res.Repeat.Unusable), res.Repeat.Unusable)
		}
		md := (&Report{OS: "windows", Results: []Result{res}}).Markdown()
		for _, i := range c.tauri {
			if want := fmt.Sprintf("| dpi | | unusable | tauri run %d: scale-back: another sequence", i+1); !strings.Contains(md, want) {
				t.Errorf("%s: the report does not name run %d:\n%s", name, i+1, md)
			}
		}
	}
}

// A wrong or missing last size proves a fault of Gouri, whatever Tauri runs are odd.
func TestTheLastSizeOfGouriIsStrict(t *testing.T) {
	for name, change := range map[string]func([]Event) []Event{
		"missing": func(events []Event) []Event { return events[:len(events)-1] },
		"wrong":   func(events []Event) []Event { return append(slices.Clone(events[:len(events)-1]), resized(899, 640)) },
	} {
		for _, n := range []int{3, 30} {
			for _, which := range [][]int{nil, {1}} {
				tauri, gouri := sending("tauri", "dpi", times(n/3, "11 10 01")), sending("gouri", "dpi", times(n/3, "11 10 01"))
				odd(tauri, which...)
				back := gouri[2].Steps[1].Streams
				back["dom:main"] = change(back["dom:main"])
				if res := judgeScale(t, n > 3, tauri, gouri); res.Status != Different || res.New == 0 || res.Again {
					t.Errorf("%s in one of %d, odd Tauri runs %v: %s, again %v, %v, %v", name, n, which, res.Status, res.Again, res.Reasons, res.Diffs)
				}
			}
		}
	}
}

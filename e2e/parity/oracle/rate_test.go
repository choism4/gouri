package oracle

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// committedRules are allowed.json and recorded.json.
func committedRules(t *testing.T) *Rules {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile("../" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	r, err := ParseRules(read("allowed.json"), "windows")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Record(read("recorded.json")); err != nil {
		t.Fatal(err)
	}
	return r
}

func resized(w, h float64) Event {
	return Event{Name: "resize", Data: facts{"w": w, "h": h, "trusted": true}}
}

// threeResizes are those of a change of the scale. The middle one may be missing.
var threeResizes = map[string][3]Event{
	"native-view-dpi/scale-up":   {resized(952, 669), resized(952, 670), resized(762, 536)},
	"native-view-dpi/scale-back": {resized(608, 448), resized(608, 448), resized(760, 560)},
	"dpi/scale-up":               {resized(1004, 659), resized(1004, 659), resized(804, 528)},
	"dpi/scale-back":             {resized(720, 512), resized(720, 512), resized(900, 640)},
}

// scaled is a run that saw these events in one step.
func scaled(runtime, place string, events ...Event) *Trace {
	scenario, name, _ := strings.Cut(place, "/")
	s := step(name, facts{"native.main.nativeViews.own.rect[0]": 75.0})
	s.Streams["dom:main"] = events
	t := traceOf(runtime, 1, s)
	t.Scenario = scenario
	return t
}

// TestOnlyTheMiddleResizeMayBeMissing plants everything but that beside each of
// the two forms that Tauri has.
func TestOnlyTheMiddleResizeMayBeMissing(t *testing.T) {
	focus := Event{Name: "window-focus", Data: facts{"trusted": true}}
	r := committedRules(t)
	for place, three := range threeResizes {
		first, middle, last := three[0], three[1], three[2]
		sized := func(e Event, w, h float64) Event {
			return Event{Name: "resize", Data: facts{"w": e.Data["w"].(float64) + w, "h": e.Data["h"].(float64) + h, "trusted": true}}
		}
		forms := [][]Event{{first, middle, last}, {first, last}}
		for _, tauri := range forms {
			ref := scaled("tauri", place, tauri...)
			for _, gouri := range forms {
				if d := diffs(r, ref, scaled("gouri", place, gouri...)); len(d) != 0 {
					t.Errorf("%s: tauri %v, gouri %v: %v", place, tauri, gouri, d)
				}
			}
			for name, gouri := range map[string][]Event{
				"twice":                     {first, middle, middle, last},
				"another height":            {first, sized(middle, 0, 2), last},
				"another width":             {first, sized(middle, -1, 0), last},
				"not trusted":               {first, {Name: "resize", Data: facts{"w": middle.Data["w"], "h": middle.Data["h"], "trusted": false}}, last},
				"the middle one at the end": {first, last, middle},
				"another first one":         {sized(first, 0, -1), middle, last},
				"no first one":              {sized(middle, 0, 1), last},
				"no last one":               {first, middle},
				"only the last one":         {last},
				"another last one":          {first, middle, sized(last, 0, -1)},
				"another last one alone":    {first, sized(last, 0, -1)},
				"the last one twice":        {first, middle, last, last},
				"a focus in between":        {first, middle, focus, last},
				"none":                      {},
			} {
				if d := diffs(r, ref, scaled("gouri", place, gouri...)); len(d) == 0 {
					t.Errorf("%s: %s was accepted beside %v", place, name, tauri)
				}
			}
			if d := diffs(r, scaled("tauri", place, forms[0]...), scaled("gouri", place, first, sized(middle, 0, 2), last)); len(d) != 1 || d[0].Key != "events.dom:main.resize#2:h" {
				t.Errorf("%s: another height is more than one difference: %v", place, d)
			}
			moved := scaled("gouri", place, forms[1]...)
			moved.Steps[0].Facts["native.main.nativeViews.own.rect[0]"] = 76.0
			if d := diffs(r, ref, moved); len(d) != 1 || d[0].Key != "native.main.nativeViews.own.rect[0]" {
				t.Errorf("%s: a native view at another place: %v", place, d)
			}
		}
		// The place among other events is compared as well.
		if d := diffs(r, scaled("tauri", place, first, middle, last, focus), scaled("gouri", place, focus, first, last)); len(d) == 0 {
			t.Errorf("%s: another event before the resizes instead of after them was accepted", place)
		}
		elsewhere := strings.Replace(place, "scale", "click", 1)
		if d := diffs(r, scaled("tauri", elsewhere, forms[0]...), scaled("gouri", elsewhere, forms[1]...)); len(d) == 0 {
			t.Errorf("%s: a missing resize was accepted", elsewhere)
		}
	}
	up, back := threeResizes["dpi/scale-up"], threeResizes["dpi/scale-back"]
	if d := diffs(r, scaled("tauri", "dpi/scale-back", up[:]...), scaled("gouri", "dpi/scale-back", up[0], up[2])); len(d) == 0 {
		t.Error("the resizes of scale-up were accepted in scale-back")
	}
	if d := diffs(r, scaled("tauri", "dpi/scale-up", back[:]...), scaled("gouri", "dpi/scale-up", back[0], back[2])); len(d) == 0 {
		t.Error("the resizes of scale-back were accepted in scale-up")
	}
}

// sending makes a run for each word: "10" sent the middle resize when the scale
// rose and not when it fell.
func sending(runtime, scenario, words string) []*Trace {
	var out []*Trace
	for n, word := range strings.Fields(words) {
		var steps []Step
		for i, name := range []string{"scale-up", "scale-back"} {
			three := threeResizes[scenario+"/"+name]
			s := step(name, facts{"page.main.dom.innerW": three[2].Data["w"], "page.main.dom.innerH": three[2].Data["h"]})
			s.Streams["dom:main"] = three[:]
			if word[i] == '0' {
				s.Streams["dom:main"] = []Event{three[0], three[2]}
			}
			steps = append(steps, s)
		}
		t := traceOf(runtime, n+1, steps...)
		t.Scenario, t.OS = scenario, "windows"
		out = append(out, t)
	}
	return out
}

func times(n int, word string) string { return strings.Repeat(word+" ", n) }

// Even when the record fits Tauri, judge Gouri against this machine.
func TestAnEventThatNeverComesIsNoticed(t *testing.T) {
	const asEver = "11 10 01 11 10 01 11 10 01 00 "
	for _, scenario := range []string{"native-view-dpi", "dpi"} {
		for words, often := range map[string]string{
			times(3, asEver): "", times(30, "00"): "scale-up + scale-back less often", times(30, "11"): "scale-up + scale-back more often",
			// Each step has its own direction.
			times(30, "01"): "scale-up less often, scale-back more often", times(30, "10"): "scale-up more often, scale-back less often",
		} {
			res := Result{Name: scenario}
			res.compareRates(committedRules(t), nil, sending("tauri", scenario, times(3, asEver)), sending("gouri", scenario, words), nil, map[string]bool{})
			ok := res.Status == Same && len(res.Diffs) == 0
			if often != "" {
				var got []string
				for _, d := range res.Diffs {
					got = append(got, d.Step+" "+d.Gouri)
				}
				ok = res.Status == Different && strings.Join(got, ", ") == often
			}
			if !ok {
				t.Errorf("%s, %s is %s: %v", scenario, words, res.Status, res.Diffs)
			}
		}
	}
}

// TestARateCanBeTracked like any other difference, whatever runs show it.
func TestARateCanBeTracked(t *testing.T) {
	const known = `{"differences":[{"id":"K1","os":"windows","title":"A resize is missing","match":[{"at":["native-view-dpi/scale-up + scale-back"],` +
		`"key":"events.dom:main.resize:~sent","values":[["same job","less often"]]}]}]}`
	for gouri, want := range map[string]struct{ known, stale int }{
		times(30, "00"): {1, 0}, times(30, "01"): {0, 1}, times(30, "11"): {0, 1}, times(10, "11 01 10"): {0, 1},
	} {
		list, err := ParseKnown([]byte(known), "windows")
		if err != nil {
			t.Fatal(err)
		}
		res := Result{Name: "native-view-dpi"}
		res.compareRates(committedRules(t), list, sending("tauri", res.Name, times(10, "11 10 01")), sending("gouri", res.Name, gouri), nil, map[string]bool{})
		if got := len(res.Diffs) - res.New; got != want.known || len(list.stale(map[string]bool{res.Name: true})) != want.stale {
			t.Errorf("%s: %d known, stale %v", gouri, got, list.stale(map[string]bool{res.Name: true}))
		}
	}
}

// TestTauriMustFitItsRecord: Gouri is not judged by an old one.
func TestTauriMustFitItsRecord(t *testing.T) {
	const scenario = "native-view-dpi"
	odd := sending("tauri", scenario, "11 11 11 11")
	for _, r := range odd[2:] { // Build leaves out a single one
		r.Steps[0].Streams["dom:main"] = []Event{resized(762, 536)}
	}
	for name, c := range map[string]struct {
		tauri []*Trace
		gouri string
		why   string
	}{
		"Tauri and Gouri stopped sending it": {sending("tauri", scenario, "00 00 00"), "00 00 00", "how often Tauri sent dom:main.resize does not fit the 33 recorded runs of V17 (windows-"},
		"only Tauri did":                     {sending("tauri", scenario, "00 00 00"), "11 10 01", "record it anew, see the README"},
		"Tauri has a third form":             {odd, "11 11 11 11", "2 Tauri run(s) have another sequence of dom:main.resize than the 33 recorded runs of V17"},
	} {
		res := Result{Name: scenario}
		res.compare(committedRules(t), nil, c.tauri, sending("gouri", scenario, c.gouri), map[string]bool{})
		// A repetition finds the form that no rule describes again.
		if again := name != "Tauri has a third form"; res.Status != Inconclusive || res.Again != again || !strings.Contains(strings.Join(res.Reasons, "\n"), c.why) {
			t.Errorf("%s: %s, again %v, %v, %v", name, res.Status, res.Again, res.Reasons, res.Diffs)
		}
	}
}

// TestALostRunSentNothing: it does not count for the rate of an event either.
func TestALostRunSentNothing(t *testing.T) {
	const scenario = "native-view-dpi"
	tauri, gouri := sending("tauri", scenario, times(12, "11")+times(4, "00")), sending("gouri", scenario, times(16, "11"))
	bad := map[*Trace][]string{}
	for _, r := range tauri[12:] {
		bad[r] = []string{"lost"}
	}
	res := Result{Name: scenario}
	res.compareRates(committedRules(t), nil, tauri, gouri, bad, map[string]bool{})
	if len(res.Rates) != 1 || len(res.Rates[0].Tauri) != 12 {
		t.Errorf("%+v", res.Rates)
	}
}

// A rate and a difference in one of three runs both need repetition.
func TestARepetitionJudgesWhatTheRecordCannot(t *testing.T) {
	const scenario = "native-view-dpi"
	for name, c := range map[string]struct{ tauri, gouri, status string }{
		"another machine":  {"00 00 00", "00 00 00", Inconclusive},
		"another rate":     {"11 10 01", "00 00 00", Inconclusive},
		"nothing of these": {"11 10 01", "11 10 01", Inconclusive},
	} {
		gouri := sending("gouri", scenario, c.gouri)
		gouri[1].Steps[0].Facts["value"] = 1. // which alone would be repeated
		res := Result{Name: scenario}
		res.compare(committedRules(t), nil, sending("tauri", scenario, c.tauri), gouri, map[string]bool{})
		if !res.Again || res.Status != c.status {
			t.Errorf("%s: %s, again %v, %v", name, res.Status, res.Again, res.Reasons)
		}
	}
}

func TestTheReportShowsEveryRun(t *testing.T) {
	res := Result{Name: "native-view-dpi"}
	tauri := sending("tauri", res.Name, "11 10 01")
	tauri[0].Image = "win 2"
	tauri[0].Steps[1].Facts["page.main.dom.userAgent"] = "Mozilla/5.0 Chrome/159.0.0.0 Safari/537.36 Edg/159.0.1.0"
	res.compare(committedRules(t), nil, tauri, sending("gouri", res.Name, "00 00 00"), map[string]bool{})
	md := (&Report{OS: "windows", Results: []Result{res}}).Markdown()
	for _, row := range []string{
		"| native-view-dpi | V17 | `dom:main.resize` | 33 runs, scale-up: 22, scale-back: 23 | 11 10 01 | 1.0000 | 00 00 00 | 0.0014 |\n",
		", WebView2 158.0.0.0. This job ran on win 2, WebView2 159.0.1.0.\n",
		"These columns are diagnostic.",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no row %q in\n%s", row, md)
		}
	}
}

func TestChanceIsExact(t *testing.T) {
	for _, c := range []struct {
		recorded, runs string
		want           float64
	}{
		// Fisher's exact test.
		{times(3, "1"), times(3, "0"), 0.1}, {times(7, "1") + times(3, "0"), times(10, "0"), 0.003096},
		{times(5, "1") + times(5, "0"), times(10, "1"), 0.032508}, {times(8, "1") + times(2, "0"), times(6, "1") + times(4, "0"), 0.628483},
		{times(4, "0"), times(4, "0"), 1}, {"1 0", "", 1},
		// Three of the five runs without any event, of 36.
		{times(2, "00") + times(9, "01") + times(8, "10") + times(14, "11"), "00 00 00", 10.0 / 7140},
	} {
		if got := chance(strings.Fields(c.recorded), strings.Fields(c.runs)); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("%s against %s: %f, want %f", c.recorded, c.runs, got, c.want)
		}
	}
	// The same by trying every choice of runs.
	recorded := strings.Fields("11 10 01 11 10 00 11 01 10 11")
	for _, runs := range []string{"00 00 00", "00 01 00", "11 11 11", "01 01 01 01", "10 10 11 10", "11 11 11 11 11"} {
		got := chance(recorded, strings.Fields(runs))
		if want := chanceOfEveryChoice(recorded, strings.Fields(runs)); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %f, want %f", runs, got, want)
		}
	}
}

func chanceOfEveryChoice(recorded, runs []string) float64 {
	all := slices.Concat(recorded, runs)
	var choices [][3]int // events in the first step, in the second one, in both
	for set := range 1 << len(all) {
		var sent [3]int
		n := 0
		for i, word := range all {
			if set>>i&1 == 1 {
				n++
				a, b := int(word[0]-'0'), int(word[1]-'0')
				sent[0], sent[1], sent[2] = sent[0]+a, sent[1]+b, sent[2]+a+b
			}
		}
		if n == len(runs) {
			choices = append(choices, sent)
		}
	}
	own := choices[len(choices)-1] // the highest set holds the runs
	var mean [3]float64
	for _, c := range choices {
		for i := range c {
			mean[i] += float64(c[i]) / float64(len(choices))
		}
	}
	rarest := func(sent [3]int) int {
		least := len(choices)
		for i := range sent {
			far := 0
			for _, c := range choices {
				if math.Abs(float64(c[i])-mean[i]) > math.Abs(float64(sent[i])-mean[i])-1e-9 {
					far++
				}
			}
			least = min(least, far)
		}
		return least
	}
	limit, count := rarest(own), 0
	seen := map[[3]int]int{}
	for _, c := range choices {
		seen[c]++
	}
	for c, n := range seen {
		if rarest(c) <= limit {
			count += n
		}
	}
	return float64(count) / float64(len(choices))
}

// TestTheReadmeSaysWhatRunsCanShow computes the table in the README from the
// recorded runs. A broken Gouri is one that sends the event as Tauri does but for
// the fault.
func TestTheReadmeSaysWhatRunsCanShow(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	r := committedRules(t)
	for _, c := range []struct{ name, fault string }{
		{"never sends it", "00"}, {"never sends it in `scale-up`", "0."}, {"never sends it in `scale-back`", ".0"},
		{"always sends it", "11"}, {"always sends it in `scale-up`", "1."}, {"always sends it in `scale-back`", ".1"},
		{"sends it as Tauri does", ".."},
	} {
		row := "| " + c.name + " |"
		for _, id := range []string{"V17", "V14"} {
			at := slices.IndexFunc(r.List, func(r *Rule) bool { return r.ID == id })
			for _, runs := range []int{3, 5, 10} {
				row += fmt.Sprintf(" %.1f |", 100*detected(r.List[at].recorded.words, c.fault, runs))
			}
		}
		if !strings.Contains(string(readme), row+"\n") {
			t.Errorf("the README has no row\n%s", row)
		}
	}
}

// detected is the chance that so many runs with a fault do not fit the record. A
// digit in fault replaces that of the run.
func detected(recorded []string, fault string, runs int) (p float64) {
	pool := map[string]int{}
	for _, word := range recorded {
		made := []byte(word)
		for i := range made {
			if fault[i] != '.' {
				made[i] = fault[i]
			}
		}
		pool[string(made)]++
	}
	words := keys(pool, nil)
	var try func(from int, drawn []string, chanceOf float64)
	try = func(from int, drawn []string, chanceOf float64) {
		if from == len(words) {
			if c := chance(recorded, drawn); len(drawn) == runs && c < unlikely {
				p += chanceOf
			}
			return
		}
		share := float64(pool[words[from]]) / float64(len(recorded))
		for n := 1; len(drawn) <= runs; n++ {
			try(from+1, drawn, chanceOf)
			drawn = append(slices.Clone(drawn), words[from])
			// The new one can take any place among those drawn so far.
			chanceOf *= share * float64(len(drawn)) / float64(n)
		}
	}
	try(0, nil, 1)
	return p
}

func TestRecordsAreWhole(t *testing.T) {
	const rule = `[{"id":"X","os":"windows","at":["s/a","s/b"],"keys":["page.resize"],"kind":"skipped",` + reason + `,"sequences":[` +
		`[{"name":"resize"},{"name":"resize"},{"name":"resize","data":{"w":1}}],[{"name":"resize"},{"name":"resize"},{"name":"resize","data":{"w":1}}]]}]`
	const good = `[{"rule":"X","image":"i 1","webview":"1.0","runs":30,"sent":{"a":20,"b":10},"jobs":[` +
		`{"run":"https://github.com/o/r/actions/runs/1","commit":"0123456789012345678901234567890123456789","tauri":"11 10 00 11 10 00 11 10 00 11 10 00 11 10 00"},` +
		`{"run":"https://github.com/o/r/actions/runs/2","commit":"0123456789012345678901234567890123456789","tauri":"11 10 00 11 10 00 11 10 00 11 10 00 11 10 00"}]}]`
	for _, goos := range []string{"windows", "darwin"} {
		r, err := ParseRules([]byte(rule), goos)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Build(expected(1), []Info{{Name: "s"}}, map[string]map[string][]*Trace{"s": nil}, r, nil); err == nil {
			t.Error("a skipped rule without recorded runs was accepted")
		}
		if err := r.Record([]byte(good)); err != nil {
			t.Error(err)
		}
	}
	for name, change := range map[string][2]string{
		"another rule":           {`"X"`, `"Y"`},
		"no image":               {`"i 1"`, `""`},
		"no webview":             {`"1.0"`, `""`},
		"a run is gone":          {`"11 10 00 11 `, `"10 00 11 `},
		"a run was changed":      {`"11 10 00 11 `, `"10 10 00 11 `},
		"a job is gone":          {`{"run":"https://github.com/o/r/actions/runs/1","commit":"0123456789012345678901234567890123456789","tauri":"11 10 00 11 10 00 11 10 00 11 10 00 11 10 00"},`, ``},
		"a job is there twice":   {`runs/2`, `runs/1`},
		"a link to no job":       {`runs/2`, `runs/`},
		"no commit":              {`"commit":"0123456789012345678901234567890123456789","tauri":"11`, `"commit":"main","tauri":"11`},
		"a digit too few":        {`"11 10 00 11 `, `"1 10 00 11 `},
		"another digit":          {`"11 10 00 11 `, `"12 10 00 11 `},
		"another number of runs": {`"runs":30`, `"runs":31`},
		"another step":           {`"b":10`, `"c":10`},
		"a step without sum":     {`,"b":10`, ``},
		"an unknown field":       {`"runs":30`, `"runs":30,"gouri":"11"`},
	} {
		r, err := ParseRules([]byte(rule), "windows")
		if err != nil {
			t.Fatal(err)
		}
		data := strings.Replace(good, change[0], change[1], 1)
		if data == good {
			t.Fatalf("%s changes nothing", name)
		}
		if r.Record([]byte(data)) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	few := strings.NewReplacer(`11 10 00"},`, `11"},`, `"runs":30`, `"runs":28`, `"a":20`, `"a":19`).Replace(good)
	r, _ := ParseRules([]byte(rule), "windows")
	if err := r.Record([]byte(few)); err == nil || !strings.Contains(err.Error(), "have 28 runs, runs says 28") {
		t.Errorf("a record of few runs: %v", err)
	}
	r, _ = ParseRules([]byte(rule), "windows")
	if r.Record([]byte(strings.TrimSuffix(good, "]")+","+good[1:])) == nil {
		t.Error("two records of one rule were accepted")
	}
}

// TestSkippedRulesNameThreeEvents: the rule needs a neighbour on both sides.
func TestSkippedRulesNameThreeEvents(t *testing.T) {
	event := func(w string) string { return `{"name":"resize","data":{"w":` + w + `}}` }
	at := `["s/a"]`
	parse := func(keys, sequences string) error {
		_, err := ParseRules([]byte(`[{"id":"X","os":"*","at":`+at+`,"keys":`+keys+`,"kind":"skipped","sequences":`+sequences+`,`+reason+`}]`), "darwin")
		return err
	}
	if err := parse(`["page.resize"]`, `[[`+event("1")+`,`+event("1")+`,`+event("2")+`]]`); err != nil {
		t.Error(err)
	}
	for name, c := range map[string][2]string{
		"two events":            {`["page.resize"]`, `[[` + event("1") + `,` + event("2") + `]]`},
		"four events":           {`["page.resize"]`, `[[` + strings.Join(slices.Repeat([]string{event("1")}, 4), ",") + `]]`},
		"two sequences":         {`["page.resize"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `],[` + event("1") + `,` + event("1") + `,` + event("3") + `]]`},
		"a last one like it":    {`["page.resize"]`, `[[` + event("1") + `,` + event("2") + `,` + event("2") + `]]`},
		"a foreign event":       {`["page.resize"]`, `[[` + event("1") + `,{"name":"blur"},` + event("2") + `]]`},
		"another key beside it": {`["page.resize","page.blur"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `]]`},
		"a pattern":             {`["page*.resize"]`, `[[` + event("1") + `,` + event("1") + `,` + event("2") + `]]`},
	} {
		if parse(c[0], c[1]) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	row := `[` + event("1") + `,` + event("1") + `,` + event("2") + `]`
	for at = range map[string]bool{`["s/a","s/a"]`: true, `["s/a","r/b"]`: true, `["s/a*","s/b"]`: true} {
		if parse(`["page.resize"]`, `[`+row+`,`+row+`]`) == nil {
			t.Errorf("at %s: accepted", at)
		}
	}
	at = `["s/a","s/b","s/c"]`
	if parse(`["page.resize"]`, `[`+row+`,`+row+`,`+row+`]`) == nil {
		t.Error("three steps were accepted")
	}
	at = `["s/a","s/b"]`
	if err := parse(`["page.resize"]`, `[`+row+`,`+row+`]`); err != nil {
		t.Error(err)
	}
}

// TestTheTauriRunsBesideJudge: on some machines Tauri sends the event less often than in the record. The words of the
// first case are those of https://github.com/choism4/gouri/actions/runs/51838567334.
func TestTheTauriRunsBesideJudge(t *testing.T) {
	const (
		scenario = "native-view-dpi"
		seldom   = "00 00 00 01 10 01 00 10 00 00 00 10 10 00 01 00"
	)
	for _, c := range []struct{ tauri, gouri, status, often string }{
		{seldom, "11 00 10 00 11 00 00 01 01 10 11 00 00 11 01 00", Same, ""},
		{seldom, seldom, Same, ""},
		{seldom, times(16, "00"), Different, "less often"},
		{seldom, times(16, "11"), Different, "more often"},
		{seldom, times(16, "10"), Different, "more often"},
		{times(16, "11"), times(16, "11"), Same, ""},
		{times(16, "11"), times(16, "01"), Different, "less often"},
		// Too seldom to notice a Gouri that never sends it.
		{times(15, "00") + "10", times(16, "00"), Inconclusive, ""},
		{times(16, "00"), times(16, "00"), Inconclusive, ""},
		{times(11, "00") + times(5, "10"), times(16, "00"), Inconclusive, ""},       // 4 %
		{times(7, "00") + times(5, "10"), times(16, "00"), Different, "less often"}, // four Tauri runs were lost
		{times(5, "11 10 01"), times(5, "11 10 01"), Same, ""},                      // as in the record
	} {
		res := Result{Name: scenario}
		res.compareRates(committedRules(t), nil, sending("tauri", scenario, c.tauri), sending("gouri", scenario, c.gouri), map[*Trace][]string{}, map[string]bool{})
		var often string
		if len(res.Diffs) == 1 {
			often = res.Diffs[0].Gouri
		}
		if res.Status != c.status || often != c.often || res.Again {
			t.Errorf("Tauri %s, Gouri %s: %s, %v, %v", c.tauri, c.gouri, res.Status, res.Diffs, res.Reasons)
		}
		if said := strings.Contains((&Report{OS: "windows", Results: []Result{res}}).Markdown(), "the Tauri runs of this job judge Gouri"); said != (c.status != Inconclusive) {
			t.Errorf("Tauri %s, Gouri %s: the report says so: %v", c.tauri, c.gouri, said)
		}
	}
}

// TestAFirstJobAsksForARepetition, also if it had as many runs as for a new record.
func TestAFirstJobAsksForARepetition(t *testing.T) {
	const scenario = "native-view-dpi"
	for _, gouri := range []string{"11 10 01 11 10 01 11 11", "11 10 01 11 10 01 11 11 10 01"} {
		res := Result{Name: scenario}
		res.compare(committedRules(t), nil, sending("tauri", scenario, times(len(strings.Fields(gouri)), "11")), sending("gouri", scenario, gouri), map[string]bool{})
		if res.Status != Inconclusive || !res.Again || strings.Contains((&Report{OS: "windows", Results: []Result{res}}).Markdown(), "of this job judge Gouri") {
			t.Errorf("Gouri %s: %s, again %v, %v", gouri, res.Status, res.Again, res.Reasons)
		}
	}
}

// TestNoRepetitionHelps where the runs show enough already, or too often a form that no rule describes.
func TestNoRepetitionHelps(t *testing.T) {
	const scenario = "native-view-dpi"
	gouri := sending("gouri", scenario, "00 00 00")
	for _, r := range gouri {
		r.Steps[0].Facts["value"] = 1.
	}
	res := Result{Name: scenario}
	if res.compare(committedRules(t), nil, sending("tauri", scenario, "00 00 00"), gouri, map[string]bool{}); res.Status != Different || res.Again {
		t.Errorf("a certain difference: %s, again %v, %v", res.Status, res.Again, res.Reasons)
	}
	odd := sending("tauri", scenario, times(16, "01"))
	for _, r := range odd[2:7] {
		r.Steps[0].Streams["dom:main"] = []Event{resized(762, 536)}
	}
	res = Result{Name: scenario}
	res.compareRates(committedRules(t), nil, odd, sending("gouri", scenario, times(16, "01")), map[*Trace][]string{}, map[string]bool{})
	if len(res.Rates) != 0 || len(res.Repeat.Unusable) != 5 || res.Status != Inconclusive || res.Again {
		t.Errorf("another form: %s, again %v, %v", res.Status, res.Again, res.Reasons)
	}
}

// TestOnlyTheKnownRateIsTracked judges with the committed list, which has a gain at scale-up (#374).
// tauri and job are the words of https://github.com/choism4/gouri/actions/runs/52852681496. There
// scale-up has 11 and 19 of 30, and scale-back 4 and 17: that gain is not listed, so the job fails.
// gouri is tauri with 14 more resizes at scale-up.
func TestOnlyTheKnownRateIsTracked(t *testing.T) {
	const (
		scenario = "native-view-dpi"
		tauri    = "00 00 00 01 10 00 00 00 00 00 10 10 10 10 10 00 00 11 00 01 00 00 00 00 10 01 10 10 00 10"
		job      = "10 10 11 01 11 10 01 10 10 10 01 00 10 10 11 01 10 11 01 11 11 01 10 11 01 11 01 00 00 11"
		gouri    = "10 10 10 11 10 10 10 10 10 10 10 10 10 10 10 10 10 11 10 11 00 00 00 00 10 01 10 10 10 10"
	)
	data, err := os.ReadFile("../known_differences.json")
	if err != nil {
		t.Fatal(err)
	}
	// each makes new words of the digits of both steps.
	each := func(words string, change func(up, back byte) string) string {
		var out []string
		for _, w := range strings.Fields(words) {
			out = append(out, change(w[0], w[1]))
		}
		return strings.Join(out, " ")
	}
	swap := func(up, back byte) string { return string([]byte{back, up}) }
	both := func(up, _ byte) string { return string([]byte{up, up}) }
	// Every Tauri run sent the resize of scale-back here, and no Gouri run did.
	sent := func(up, _ byte) string { return string([]byte{up, '1'}) }
	lost := func(up, _ byte) string { return string([]byte{up, '0'}) }
	first := func(events []Event) []Event { return append(slices.Clone(events[:1]), events...) }
	stale := func(events []Event) []Event { return events[:len(events)-1] }
	other := func(events []Event) []Event {
		return append(slices.Clone(events[:len(events)-1]), resized(761, 536))
	}
	for name, c := range map[string]struct {
		tauri, gouri string
		change       func([]Event) []Event // of every Gouri run at scale-up
		status       string
		known        int
		fails        bool
	}{
		"a gain at scale-up":                 {tauri, gouri, nil, Different, 1, false},
		"the job":                            {tauri, job, nil, Different, 0, true},
		"equal apps":                         {tauri, tauri, nil, Same, 0, false},
		"the apps swapped":                   {gouri, tauri, nil, Different, 0, true},
		"the same at scale-back":             {each(tauri, swap), each(gouri, swap), nil, Different, 0, true},
		"the same at both":                   {each(tauri, both), each(gouri, both), nil, Different, 1, true},
		"with a loss at scale-back":          {each(tauri, sent), each(gouri, lost), nil, Different, 1, true},
		"with a gain at scale-back":          {each(tauri, lost), each(gouri, sent), nil, Different, 1, true},
		"with an additional resize":          {tauri, gouri, first, Different, 1, true},
		"with another last size":             {tauri, gouri, other, Different, 0, true},
		"without the last size":              {tauri, gouri, stale, Different, 0, true},
		"Gouri never sends it at scale-up":   {tauri, each(gouri, func(_, back byte) string { return string([]byte{'0', back}) }), nil, Different, 0, true},
		"Gouri never sends it at scale-back": {each(tauri, sent), each(tauri, lost), nil, Different, 0, true},
	} {
		list, err := ParseKnown(data, "windows")
		if err != nil {
			t.Fatal(err)
		}
		runs := sending("gouri", scenario, c.gouri)
		if c.change != nil {
			for _, r := range runs {
				r.Steps[0].Streams["dom:main"] = c.change(r.Steps[0].Streams["dom:main"])
			}
		}
		res := Result{Name: scenario}
		res.compareRates(committedRules(t), list, sending("tauri", scenario, c.tauri), runs, nil, map[string]bool{})
		known := len(res.Diffs) - res.New
		// With another payload the runs may have no rate, so a known one is no must there.
		if res.Status != c.status || res.New > 0 != c.fails || c.change == nil && known != c.known {
			t.Errorf("%s: %s, %d known, %d new: %v", name, res.Status, known, res.New, res.Diffs)
		}
		if s := list.stale(map[string]bool{scenario: true}); len(s) > 0 {
			t.Errorf("%s: stale %v", name, s)
		}
		if name != "a gain at scale-up" {
			continue
		}
		md := (&Report{OS: "windows", Results: []Result{res}, known: list}).Markdown()
		for _, want := range []string{"Seen in: native-view-dpi.", "scale-up: Tauri 11 of 30, Gouri 25 of 30"} {
			if _, listed, _ := strings.Cut(md, "### Known differences"); !strings.Contains(listed, want) {
				t.Errorf("no %q in\n%s", want, md)
			}
		}
	}
}

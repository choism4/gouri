package oracle

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Each line is a Windows report with three runs per app, through issue 374.
// Repeated job IDs are separate attempts. Keep the two steps of a run together.
func TestRecordedResizeRates(t *testing.T) {
	data, err := os.ReadFile("testdata/v17.txt")
	if err != nil {
		t.Fatal(err)
	}
	rules := committedRules(t)
	const scenario = "native-view-dpi"
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 85 {
		t.Fatalf("got %d historical jobs", len(lines))
	}
	for _, line := range lines {
		row := strings.Fields(line)
		res := Result{Name: scenario}
		res.compare(rules, nil, sending("tauri", scenario, strings.Join(row[1:4], " ")), sending("gouri", scenario, strings.Join(row[4:], " ")), map[string]bool{})
		if res.Status != Inconclusive || !res.Again || len(res.Diffs) != 0 {
			t.Fatalf("%s: %s, again %v, %v", line, res.Status, res.Again, res.Diffs)
		}
	}

	// Original order from run 52815903903. Also plant losses into the Gouri runs.
	const a = "10 00 11 10 00 10 01 11 10 00 10 11 10 10 10 01 01 11 10 01 00 10 10 01 11 10 10 01 11 00"
	const b = "10 00 01 01 00 11 10 11 10 11 10 01 01 10 01 10 10 00 10 10 01 10 10 01 10 01 10 10 10 10"
	partial := strings.Join(strings.Fields(b)[:8], " ") + " " + times(22, "00")
	for words, want := range map[string]string{a: Same, b: Same, times(30, "00"): Different, partial: Different} {
		res := Result{Name: scenario}
		res.compareRates(rules, nil, sending("tauri", scenario, a), sending("gouri", scenario, words), nil, map[string]bool{})
		if res.Status != want || res.Again {
			t.Errorf("%s: %s, want %s: %v", words, res.Status, want, res.Diffs)
		}
	}
}

// A and B are intermediate sizes seen on the return drag in run 52815903903.
// Both can be seen, always in that order. Every run ended at 640 by 480.
func dragRows(runtime, words string) []*Trace {
	var runs []*Trace
	for i, word := range strings.Fields(words) {
		var events []Event
		if strings.Contains(word, "A") {
			events = append(events, resized(511, 378))
		}
		if strings.Contains(word, "B") {
			events = append(events, resized(512, 384))
		}
		events = append(events, resized(640, 480))
		tr := scaled(runtime, "dpi-two-displays/drag-to-scale-1-released", events...)
		tr.OS, tr.Run = "windows", i+1
		tr.Steps[0].Facts["page.main.dom.innerW"] = 640.0
		tr.Steps[0].Facts["page.main.dom.innerH"] = 480.0
		runs = append(runs, tr)
	}
	return runs
}

func TestRecordedCrossDisplayResize(t *testing.T) {
	rules := committedRules(t)
	const scenario = "dpi-two-displays"
	// All three Gouri traces of run 52805230653 lack A.
	res := Result{Name: scenario}
	res.compare(rules, nil, dragRows("tauri", "AB AB A"), dragRows("gouri", "B B B"), map[string]bool{})
	if !res.Again || res.Status != Inconclusive {
		t.Errorf("first job: %s, %v", res.Status, res.Diffs)
	}
	const a = "A A B B A AB AB AB AB B B A AB AB AB B AB AB AB AB B A AB AB"
	const b = "A AB A AB AB AB AB AB A B B AB AB B AB AB B AB AB AB B AB AB AB"
	for words, want := range map[string]string{a: Same, b: Same, times(24, "B"): Different, times(20, "B") + times(4, "AB"): Different} {
		r := Result{Name: scenario}
		r.compareRates(rules, nil, dragRows("tauri", a), dragRows("gouri", words), nil, map[string]bool{})
		if r.Status != want {
			t.Errorf("%s: %s, want %s: %v", words, r.Status, want, r.Diffs)
		}
	}
	for _, key := range []string{"page.main.dom.innerW", "page.main.api.window.scaleFactor", "page.main.api.window.outerPosition.x", "native.main.frame[1]", "last", "missing", "untrusted"} {
		for _, repeat := range []bool{false, true} {
			tauri, gouri := dragRows("tauri", a), dragRows("gouri", a)
			s := &gouri[5].Steps[0]
			events := s.Streams["dom:main"]
			switch key {
			case "last":
				events[2] = resized(641, 480)
			case "missing":
				delete(s.Streams, "dom:main")
			case "untrusted":
				events[2].Data["trusted"] = false
			default:
				s.Facts[key] = 1.
			}
			r := Result{Name: scenario}
			if repeat {
				r.compareRates(rules, nil, tauri, gouri, nil, map[string]bool{})
			} else {
				r.compare(rules, nil, tauri[4:7], gouri[4:7], map[string]bool{})
			}
			if r.Status != Different || r.Again {
				t.Errorf("%s, repeat %v: %s", key, repeat, r.Status)
			}
		}
	}
}

func TestScaleRequiresFinalViewport(t *testing.T) {
	s := dragRows("tauri", "AB")[0].Steps[0]
	if !finalResize(&s) {
		t.Fatal("valid final viewport rejected")
	}
	s.Facts["page.main.dom.innerW"] = 641.
	if finalResize(&s) {
		t.Fatal("stale final size accepted")
	}
	delete(s.Streams, "dom:main")
	if finalResize(&s) {
		t.Fatal("missing resize accepted")
	}
}

func TestSampledSequenceRequiresCommonEnd(t *testing.T) {
	r := Rule{ID: "sample", Kind: KindSampled, OS: "windows", Keys: []string{"dom:main.resize"}, At: []string{"dpi-two-displays/drag-to-scale-1-released"}, Reason: "Test the final payload of each sequence."}
	for _, seq := range [][][]Event{
		{nil, {resized(640, 480)}},
		{{resized(640, 480)}, {resized(641, 480)}},
		{{resized(640, 480)}, {{Name: "other", Data: resized(640, 480).Data}}},
	} {
		r.Sequences = seq
		if r.check() == nil {
			t.Errorf("accepted %v", seq)
		}
	}
}

// Run 52820538063, in launch-pair order. Each word gives the intermediate
// resizes of the two API moves and the two drags. Tauri 6 duplicated B on
// the return drag. Gouri 15 duplicated B on the API return.
func displayRuns(runtime, rows string) []*Trace {
	var runs []*Trace
	for i, row := range strings.Fields(rows) {
		var steps []Step
		for j, word := range strings.Split(row, "/") {
			name := []string{"api-to-scale-2", "api-to-scale-1", "drag-to-scale-2-released", "drag-to-scale-1-released"}[j]
			a, b := resized(640, 480), resized(512, 384)
			if j == 2 {
				a, b = resized(804, 610), resized(802, 602)
			}
			if j == 3 {
				a = resized(511, 378)
			}
			last := resized(642, 482)
			if j%2 == 1 {
				last = resized(640, 480)
			}
			s := step(name, facts{"page.main.dom.innerW": last.Data["w"], "page.main.dom.innerH": last.Data["h"]})
			var events []Event
			for _, which := range word {
				if which == 'A' {
					events = append(events, a)
				} else {
					events = append(events, b)
				}
			}
			s.Streams["dom:main"] = append(events, last)
			steps = append(steps, s)
		}
		tr := traceOf(runtime, i+1, steps...)
		tr.OS, tr.Scenario = "windows", "dpi-two-displays"
		runs = append(runs, tr)
	}
	return runs
}

func TestReturnResizeFrequency(t *testing.T) {
	rules := committedRules(t)
	tauri := displayRuns("tauri", `AB/B/AB/A A/B/AB/B A/B/B/AB AB/B/A/AB AB/B/AB/B AB/B/AB/ABB
A/B/B/AB AB/B/A/AB AB/B/AB/AB AB/B/AB/A AB/B/B/AB AB/B/A/AB
A/B/AB/A A/B/AB/AB AB/B/AB/AB AB/B/AB/AB AB/B/AB/AB AB/B/AB/AB
AB/B/AB/AB AB/B/A/B A/B/AB/AB AB/B/B/A AB/B/AB/A AB/B/AB/AB`)
	gouri := displayRuns("gouri", `AB/B/A/AB AB/B/AB/A AB/B/AB/AB AB/B/AB/A AB/B/AB/AB A/B/AB/AB
AB/B/AB/AB A/B/AB/AB AB/B/B/AB A/B/AB/A A/B/AB/B AB/B/AB/AB
A/B/AB/AB AB/B/AB/AB A/BB/AB/AB AB/B/B/B A/B/B/AB A/B/AB/AB
A/B/A/AB AB/B/AB/AB A/B/B/AB AB/B/AB/AB A/B/AB/A AB/B/AB/AB`)

	// Keep the original duplicate and plant more in successive runs.
	for n := 1; n <= 12; n++ {
		if n > 1 {
			gouri[(14+n-1)%24].Steps[1].Streams["dom:main"] = gouri[14].Steps[1].Streams["dom:main"]
		}
		r := Result{Name: "dpi-two-displays"}
		r.compareRates(rules, nil, tauri, gouri, nil, map[string]bool{})
		at := slices.IndexFunc(r.Repeat.Values, func(o Often) bool {
			return o.Step == "api-to-scale-1" && o.Key == "events.dom:main.resize#2:w" && o.Value == "512" && o.Tauri == 0 && o.Gouri == n
		})
		if at < 0 {
			t.Fatalf("%d duplicates missing from report", n)
		}
		want := Same
		if n >= 9 {
			want = Different
		}
		if p := r.Repeat.Values[at].Chance; r.Status != want || r.Again || (p < unlikely) != (n >= 9) {
			t.Errorf("%d duplicates: %s p=%.4f, want %s", n, r.Status, p, want)
		}
	}
}

func TestUnlistedIntermediateOrder(t *testing.T) {
	rules := committedRules(t)
	tauri, gouri := dragRows("tauri", times(24, "AB")), dragRows("gouri", times(24, "AB"))
	for i := 0; i < 3; i++ {
		events := gouri[i].Steps[0].Streams["dom:main"]
		events[0], events[1] = events[1], events[0]
	}
	first := Result{Name: "dpi-two-displays"}
	first.compare(rules, nil, tauri[:3], gouri[:3], map[string]bool{})
	if first.Status != Inconclusive || !first.Again {
		t.Errorf("first: %s, again %v", first.Status, first.Again)
	}
	repeat := Result{Name: "dpi-two-displays"}
	repeat.compareRates(rules, nil, tauri, gouri, nil, map[string]bool{})
	if repeat.Status != Same || len(repeat.Repeat.Values) == 0 {
		t.Errorf("repeat: %s, %v", repeat.Status, repeat.Repeat)
	}
}

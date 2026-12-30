package oracle

import (
	"os"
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
	for _, key := range []string{"page.main.dom.innerW", "page.main.api.window.scaleFactor", "page.main.api.window.outerPosition.x", "native.main.frame[1]", "last", "order", "extra"} {
		for _, repeat := range []bool{false, true} {
			tauri, gouri := dragRows("tauri", a), dragRows("gouri", a)
			s := &gouri[5].Steps[0]
			events := s.Streams["dom:main"]
			switch key {
			case "last":
				events[2] = resized(641, 480)
			case "order":
				events[0], events[1] = events[1], events[0]
			case "extra":
				s.Streams["dom:main"] = append(events, events[2])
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

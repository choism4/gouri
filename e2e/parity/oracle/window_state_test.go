package oracle

import (
	"os"
	"testing"
)

func windowStateTrace(goos, runtime string, run int, stepName string, events []Event, extraFacts facts) *Trace {
	f := facts{"process.alive": true}
	for k, v := range extraFacts {
		f[k] = v
	}
	s := step(stepName, f)
	if len(events) > 0 {
		s.Streams["dom:main"] = events
	}
	return &Trace{
		OS:       goos,
		Runtime:  runtime,
		Scenario: "window-state",
		Run:      run,
		Steps:    []Step{s},
	}
}

func windowStateRuns(goos, runtime string, total, withResize int, stepName string, ev Event) []*Trace {
	out := make([]*Trace, 0, total)
	for i := range total {
		var events []Event
		if i < withResize {
			events = []Event{ev}
		}
		out = append(out, windowStateTrace(goos, runtime, i+1, stepName, events, nil))
	}
	return out
}

func parseAllowedFor(t *testing.T, goos string) *Rules {
	t.Helper()
	data, err := os.ReadFile("../allowed.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseRules(data, goos)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWindowStateResizeRequestsRepetition(t *testing.T) {
	rules := parseAllowedFor(t, "windows")
	cases := []struct {
		step string
		ev   Event
	}{
		{"save-and-restart", resized(760, 520)},
		{"maximize-and-restart", resized(1024, 697)},
	}
	for _, tc := range cases {
		for _, dir := range []struct {
			name         string
			tauri, gouri int
		}{
			{"gouri_3_of_3_vs_tauri_0_of_3", 0, 3},
			{"tauri_3_of_3_vs_gouri_0_of_3", 3, 0},
		} {
			t.Run(tc.step+"/"+dir.name, func(t *testing.T) {
				res := Result{Name: "window-state"}
				res.compare(rules, nil,
					windowStateRuns("windows", "tauri", 3, dir.tauri, tc.step, tc.ev),
					windowStateRuns("windows", "gouri", 3, dir.gouri, tc.step, tc.ev),
					map[string]bool{})
				if !res.Again || res.Status == Same || res.Status != Inconclusive {
					t.Fatalf("got status=%s again=%v diffs=%v; want inconclusive with again=true", res.Status, res.Again, res.Diffs)
				}
			})
		}

		// When all three runs agree, it stays same without requesting repetition.
		for _, both := range []int{0, 3} {
			res := Result{Name: "window-state"}
			res.compare(rules, nil,
				windowStateRuns("windows", "tauri", 3, both, tc.step, tc.ev),
				windowStateRuns("windows", "gouri", 3, both, tc.step, tc.ev),
				map[string]bool{})
			if res.Status != Same || res.Again {
				t.Fatalf("%s both=%d: got status=%s again=%v; want same without repetition", tc.step, both, res.Status, res.Again)
			}
		}

		// Another differing fact alongside the optional resize still fails at once.
		gouri := windowStateRuns("windows", "gouri", 3, 3, tc.step, tc.ev)
		for _, tr := range gouri {
			tr.Steps[0].Facts["ws.other"] = "bad"
		}
		res := Result{Name: "window-state"}
		res.compare(rules, nil, windowStateRuns("windows", "tauri", 3, 0, tc.step, tc.ev), gouri, map[string]bool{})
		if res.Status != Different || res.Again {
			t.Fatalf("%s with extra fact diff: got status=%s again=%v; want different without repetition", tc.step, res.Status, res.Again)
		}
	}
}

func TestWindowStateResizeRepetitionVerdicts(t *testing.T) {
	rules := parseAllowedFor(t, "windows")
	cases := []struct {
		step string
		ev   Event
	}{
		{"save-and-restart", resized(760, 520)},
		{"maximize-and-restart", resized(1024, 697)},
	}
	for _, tc := range cases {
		for _, c := range []struct {
			tauri, gouri int
			want         string
		}{
			{0, 16, Different},
			{16, 0, Different},
			{1, 1, Same},
			{5, 5, Same},
		} {
			res := Result{Name: "window-state"}
			res.compareRates(rules, nil,
				windowStateRuns("windows", "tauri", 16, c.tauri, tc.step, tc.ev),
				windowStateRuns("windows", "gouri", 16, c.gouri, tc.step, tc.ev),
				nil, map[string]bool{})
			if res.Status != c.want {
				t.Errorf("%s %d/16 vs %d/16: got %s (diffs=%v), want %s", tc.step, c.tauri, c.gouri, res.Status, res.Diffs, c.want)
			}
		}
	}

	// Find and print the minimum Gouri count (out of 16) that is different against 1 of 16 in Tauri.
	firstDiff := -1
	for g := 1; g <= 16; g++ {
		res := Result{Name: "window-state"}
		res.compareRates(rules, nil,
			windowStateRuns("windows", "tauri", 16, 1, "save-and-restart", resized(760, 520)),
			windowStateRuns("windows", "gouri", 16, g, "save-and-restart", resized(760, 520)),
			nil, map[string]bool{})
		if res.Status == Different {
			firstDiff = g
			break
		}
	}
	t.Logf("window-state repetition threshold vs 1/16 in Tauri: different from %d/16 Gouri runs on", firstDiff)
	if firstDiff < 1 {
		t.Fatal("never became different even at 16/16 vs 1/16")
	}
}

func TestWindowStateResizeStrictBoundaries(t *testing.T) {
	winRules := parseAllowedFor(t, "windows")
	macRules := parseAllowedFor(t, "darwin")

	badCases := []struct {
		name   string
		goos   string
		rules  *Rules
		step   string
		events []Event
	}{
		{"wrong_payload_save", "windows", winRules, "save-and-restart", []Event{resized(761, 520)}},
		{"wrong_payload_max", "windows", winRules, "maximize-and-restart", []Event{resized(1024, 698)}},
		{"untrusted_payload", "windows", winRules, "save-and-restart", []Event{{Name: "resize", Data: map[string]any{"w": 760.0, "h": 520.0, "trusted": false}}}},
		{"duplicate_resize", "windows", winRules, "save-and-restart", []Event{resized(760, 520), resized(760, 520)}},
		{"swapped_payload_step", "windows", winRules, "save-and-restart", []Event{resized(1024, 697)}},
		{"other_step", "windows", winRules, "handoff-from-tauri", []Event{resized(760, 520)}},
		{"other_event_key", "windows", winRules, "save-and-restart", []Event{{Name: "focus", Data: map[string]any{"trusted": true}}}},
		{"extra_event_alongside_resize", "windows", winRules, "save-and-restart", []Event{resized(760, 520), {Name: "focus", Data: map[string]any{"trusted": true}}}},
		{"macos", "darwin", macRules, "save-and-restart", []Event{resized(760, 520)}},
	}

	for _, bc := range badCases {
		t.Run(bc.name, func(t *testing.T) {
			tauri := windowStateRuns(bc.goos, "tauri", 3, 0, bc.step, resized(760, 520))
			var gouri []*Trace
			for i := range 3 {
				gouri = append(gouri, windowStateTrace(bc.goos, "gouri", i+1, bc.step, bc.events, nil))
			}
			res := Result{Name: "window-state"}
			res.compare(bc.rules, nil, tauri, gouri, map[string]bool{})
			if res.Status != Different || res.Again {
				t.Fatalf("%s: got status=%s again=%v diffs=%v; want different immediately", bc.name, res.Status, res.Again, res.Diffs)
			}
		})
	}
}

func TestSampledOptionalRuleValidation(t *testing.T) {
	base := func() Rule {
		return Rule{
			ID:        "S1",
			OS:        "windows",
			At:        []string{"window-state/save-and-restart"},
			Keys:      []string{"dom:main.resize"},
			Kind:      KindSampledOptional,
			Sequences: [][]Event{{}, {resized(760, 520)}},
			Reason:    "Valid test reason for sampled-optional validation.",
		}
	}
	valid := base()
	if err := valid.check(); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	bad := []struct {
		name   string
		mutate func(*Rule)
	}{
		{"no_empty", func(r *Rule) { r.Sequences = [][]Event{{resized(760, 520)}, {resized(761, 520)}} }},
		{"len_two", func(r *Rule) { r.Sequences = [][]Event{{}, {resized(760, 520), resized(760, 520)}} }},
		{"wildcard_at", func(r *Rule) { r.At = []string{"window-state/*"} }},
		{"wildcard_key", func(r *Rule) { r.Keys = []string{"dom:main.*"} }},
		{"two_keys", func(r *Rule) { r.Keys = []string{"dom:main.resize", "dom:main.focus"} }},
		{"wrong_event_name", func(r *Rule) { r.Sequences = [][]Event{{}, {{Name: "focus", Data: map[string]any{}}}} }},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			r := base()
			tc.mutate(&r)
			if err := r.check(); err == nil {
				t.Fatalf("invalid rule %s was accepted", tc.name)
			}
		})
	}
}

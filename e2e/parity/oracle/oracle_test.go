package oracle

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const reason = `"reason":"long enough to explain something"`

func rules(t *testing.T, js string) *Rules {
	t.Helper()
	r, err := ParseRules([]byte(js), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func trace(runtime string, facts map[string]any, events ...Event) *Trace {
	return &Trace{Runtime: runtime, Scenario: "s", Steps: []Step{{
		Name: "launch", Facts: facts, Streams: map[string][]Event{"page:main": events},
	}}}
}

func keys(ds []Diff) []string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.Key)
	}
	return out
}

func TestIdenticalTracesHaveNoDifference(t *testing.T) {
	a := trace("tauri", map[string]any{"native.main.level": 0.0}, Event{Name: "ready"})
	b := trace("gouri", map[string]any{"native.main.level": 0.0}, Event{Name: "ready"})
	if d := Compare(rules(t, `[]`), []*Trace{a}, []*Trace{b}); len(d) != 0 {
		t.Fatalf("unexpected differences %v", d)
	}
}

func TestEveryKindOfDifferenceIsReported(t *testing.T) {
	a := trace("tauri", map[string]any{"same": 1.0, "changed": "x", "missing": true},
		Event{Name: "focus"}, Event{Name: "resize", Data: map[string]any{"w": 900.0}}, Event{Name: "ready"})
	b := trace("gouri", map[string]any{"same": 1.0, "changed": "y", "extra": nil},
		Event{Name: "resize", Data: map[string]any{"w": 901.0}}, Event{Name: "ready"}, Event{Name: "blur"})
	got := keys(Compare(rules(t, `[]`), []*Trace{a}, []*Trace{b}))
	want := []string{"changed", "extra", "missing", "events.page:main.focus", "events.page:main.resize:w", "events.page:main.blur"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestOrderOfEventsMatters(t *testing.T) {
	a := trace("tauri", nil, Event{Name: "focus"}, Event{Name: "ready"})
	b := trace("gouri", nil, Event{Name: "ready"}, Event{Name: "focus"})
	d := Compare(rules(t, `[]`), []*Trace{a}, []*Trace{b})
	if len(d) != 1 || d[0].Key != "events.page:main.focus:order" || d[0].Tauri != "first" || d[0].Gouri != "after ready" {
		t.Fatalf("a reordered event must be one difference: %v", d)
	}
}

func TestAMissingStepIsADifference(t *testing.T) {
	a := trace("tauri", nil)
	b := trace("gouri", nil)
	b.Steps = nil
	if got := keys(Compare(rules(t, `[]`), []*Trace{a}, []*Trace{b})); !reflect.DeepEqual(got, []string{"step"}) {
		t.Fatalf("got %v", got)
	}
}

func TestReferenceVarianceIsNotHeldAgainstTheSubject(t *testing.T) {
	refs := []*Trace{trace("tauri", map[string]any{"focused": true}), trace("tauri", map[string]any{"focused": false})}
	if d := Compare(rules(t, `[]`), refs, []*Trace{trace("gouri", map[string]any{"focused": false})}); len(d) != 0 {
		t.Fatalf("a value Tauri also showed was reported: %v", d)
	}
	d := Compare(rules(t, `[]`), refs, []*Trace{trace("gouri", map[string]any{"focused": "rejected"})})
	if len(d) != 1 || d[0].Tauri != "true | false" {
		t.Fatalf("got %v", d)
	}
	if v := Variance(rules(t, `[]`), refs); len(v) != 2 {
		t.Fatalf("variance not measured: %v", v)
	}
}

func TestOneOutlierIsReportedAndTwoAreUnstable(t *testing.T) {
	runs := func(values ...float64) []*Trace {
		var out []*Trace
		for i, v := range values {
			r := trace("tauri", map[string]any{"value": v})
			r.Run = i + 1
			out = append(out, r)
		}
		return out
	}
	for _, c := range []struct {
		values           []float64
		variance, unstab int
	}{{[]float64{1, 1, 1}, 0, 0}, {[]float64{1, 1, 2}, 1, 0}, {[]float64{1, 2, 3}, 3, 3}, {[]float64{1, 2}, 2, 2}} {
		v := Variance(rules(t, `[]`), runs(c.values...))
		if len(v) != c.variance || len(Unstable(v)) != c.unstab {
			t.Errorf("%v: variance %d, unstable %d", c.values, len(v), len(Unstable(v)))
		}
	}
}

func TestDifferencesCountTheRunsThatShowThem(t *testing.T) {
	ref := []*Trace{trace("tauri", map[string]any{"value": 1.0})}
	sub := []*Trace{trace("gouri", map[string]any{"value": 2.0}), trace("gouri", map[string]any{"value": 1.0})}
	d := Compare(rules(t, `[]`), ref, sub)
	if len(d) != 1 || d[0].Seen != 1 || d[0].Runs != 2 {
		t.Fatalf("got %+v", d)
	}
}

func TestToleranceIsBoundedAndPairIsExact(t *testing.T) {
	r := rules(t, `[
	 {"id":"T","os":"*","keys":["frame.width"],"kind":"tolerance","tolerance":1,`+reason+`},
	 {"id":"P","os":"*","keys":["page.origin"],"kind":"pair","tauri":"tauri://localhost","gouri":"gouri://localhost",`+reason+`}]`)
	ref := []*Trace{trace("tauri", map[string]any{"frame.width": 900.0, "page.origin": "tauri://localhost"})}
	ok := trace("gouri", map[string]any{"frame.width": 901.0, "page.origin": "gouri://localhost"})
	if d := Compare(r, ref, []*Trace{ok}); len(d) != 0 {
		t.Fatalf("allowed values reported: %v", d)
	}
	bad := trace("gouri", map[string]any{"frame.width": 902.0, "page.origin": "http://localhost"})
	if d := Compare(r, ref, []*Trace{bad}); len(d) != 2 {
		t.Fatalf("got %v", d)
	}
	if u := r.Unused(); len(u) != 0 {
		t.Fatalf("used rules reported unused: %v", u)
	}
}

func TestBurstKeepsPositionLastPayloadAndRepetition(t *testing.T) {
	r := rules(t, `[{"id":"B","os":"*","keys":["page:main.resize"],"kind":"burst",`+reason+`},{"id":"B2","os":"*","keys":["page:main.move*"],"kind":"burst",`+reason+`}]`)
	size := func(w float64) Event { return Event{Name: "resize", Data: map[string]any{"w": w}} }
	move := Event{Name: "move"}
	ref := trace("tauri", nil, size(1), move, size(2), size(3), move, Event{Name: "up"})
	fewer := trace("gouri", nil, size(2), move, move, size(3), Event{Name: "up"})
	if d := Compare(r, []*Trace{ref}, []*Trace{fewer}); len(d) != 0 {
		t.Fatalf("a shorter burst with the same end was reported: %v", d)
	}
	once := trace("gouri", nil, size(3), move, move, Event{Name: "up"})
	if got := keys(Compare(r, []*Trace{ref}, []*Trace{once})); !reflect.DeepEqual(got, []string{"events.page:main.resize:fired"}) {
		t.Fatalf("a resize that only fires at the end must differ: %v", got)
	}
	late := trace("gouri", nil, size(1), move, move, Event{Name: "up"}, size(3))
	if d := Compare(r, []*Trace{ref}, []*Trace{late}); len(d) == 0 {
		t.Fatal("a burst was folded across another event")
	}
}

func TestEventRulesLoosenOnlyWhatTheyName(t *testing.T) {
	r := rules(t, `[{"id":"S","os":"*","keys":["page:main.resize"],"kind":"settled",`+reason+`},
	 {"id":"O","os":"*","keys":["page:main.visibility"],"kind":"unordered",`+reason+`},
	 {"id":"U","os":"*","keys":["events.page:main.helper"],"kind":"unstable",`+reason+`}]`)
	size := func(w float64) Event { return Event{Name: "resize", Data: map[string]any{"w": w}} }
	see := func(s string) Event { return Event{Name: "visibility", Data: map[string]any{"state": s}} }
	up, down, helper := Event{Name: "up"}, Event{Name: "down"}, Event{Name: "helper"}
	ref := trace("tauri", nil, size(1), down, see("hidden"), size(2), up, see("visible"), helper)
	same := trace("gouri", nil, down, up, see("hidden"), see("visible"), size(2))
	if d := Compare(r, []*Trace{ref}, []*Trace{same}); len(d) != 0 {
		t.Fatalf("allowed event timing was reported: %v", d)
	}
	for name, bad := range map[string]*Trace{
		"wrong final size":    trace("gouri", nil, down, up, see("hidden"), see("visible"), size(1)),
		"no resize at all":    trace("gouri", nil, down, up, see("hidden"), see("visible")),
		"order of its own":    trace("gouri", nil, down, up, see("visible"), see("hidden"), size(2)),
		"order of the others": trace("gouri", nil, up, down, see("hidden"), see("visible"), size(2)),
	} {
		if d := Compare(r, []*Trace{ref}, []*Trace{bad}); len(d) == 0 {
			t.Errorf("%s was not reported", name)
		}
	}
	if u := r.Unused(); len(u) != 0 {
		t.Errorf("used rules reported unused: %v", u)
	}
}

func TestARuleForOneStepDoesNotReachTheOthers(t *testing.T) {
	ref := []*Trace{trace("tauri", map[string]any{"handle": 1.0})}
	sub := []*Trace{trace("gouri", map[string]any{"handle": 2.0})}
	for place, want := range map[string]int{"s/launch": 0, "s/other": 1, "s": 0} {
		r := rules(t, `[{"id":"U","os":"*","scenario":"`+place+`","keys":["handle"],"kind":"unstable",`+reason+`}]`)
		if d := Compare(r, ref, sub); len(d) != want {
			t.Errorf("%s: got %v", place, d)
		}
	}
}

func TestBlanketRulesAreRejected(t *testing.T) {
	for name, js := range map[string]string{
		"everything":     `[{"id":"X","os":"*","keys":["*"],"kind":"unstable",` + reason + `}]`,
		"a whole branch": `[{"id":"X","os":"*","keys":["native.main.*"],"kind":"unstable",` + reason + `}]`,
		"no reason":      `[{"id":"X","os":"*","keys":["native.main.number"],"kind":"unstable","reason":""}]`,
		"zero tolerance": `[{"id":"X","os":"*","keys":["native.main.number"],"kind":"tolerance",` + reason + `}]`,
		"unknown kind":   `[{"id":"X","os":"*","keys":["native.main.number"],"kind":"skip",` + reason + `}]`,
		"unknown field":  `[{"id":"X","os":"*","keys":["native.main.number"],"kind":"unstable","all":true,` + reason + `}]`,
		"duplicate id": `[{"id":"X","os":"*","keys":["native.main.number"],"kind":"unstable",` + reason + `},
			{"id":"X","os":"*","keys":["native.main.number"],"kind":"unstable",` + reason + `}]`,
	} {
		if _, err := ParseRules([]byte(js), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func build(t *testing.T, known string, gouri *Trace) *Report {
	t.Helper()
	ks, err := ParseKnown([]byte(known), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	ref := []*Trace{trace("tauri", map[string]any{"value": 1.0}), trace("tauri", map[string]any{"value": 1.0})}
	return Build("darwin", []Info{{"s", "Scenario S"}}, map[string]map[string][]*Trace{"s": {"tauri": ref, "gouri": {gouri}}}, rules(t, `[]`), ks)
}

func TestKnownDifferencesStayVisible(t *testing.T) {
	known := `[{"id":"D01","os":"darwin","title":"value is two instead of one","match":[{"scenario":"s","key":"value","gouri":"2"}]}]`
	rep := build(t, known, trace("gouri", map[string]any{"value": 2.0}))
	if len(rep.Problems()) != 0 {
		t.Fatalf("a tracked difference failed the run: %v", rep.Problems())
	}
	if rep.Results[0].Status != Different || !strings.Contains(rep.Markdown(), "| Scenario S | **different** |") {
		t.Fatalf("a tracked difference must still read different:\n%s", rep.Markdown())
	}
	if rep := build(t, known, trace("gouri", map[string]any{"value": 3.0})); len(rep.Problems()) != 2 {
		t.Fatalf("a changed value must be new and the entry stale: %v", rep.Problems())
	}
	if rep := build(t, known, trace("gouri", map[string]any{"value": 1.0})); len(rep.Problems()) != 1 || rep.Stale[0] != "D01" {
		t.Fatalf("a fixed difference must make its entry stale: %v", rep.Problems())
	}
}

func TestAKnownOffsetDoesNotCoverAnotherOne(t *testing.T) {
	known, err := ParseKnown([]byte(`[{"id":"M","os":"darwin","title":"taller by the title bar","match":[{"scenario":"*","key":"frame.height","delta":28}]}]`), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	for gouri, want := range map[string]bool{"668": true, "667": false, "640": false, "(absent)": false} {
		if got := known[0].matches(Diff{Scenario: "s", Key: "frame.height", Tauri: "640", Gouri: gouri}); got != want {
			t.Errorf("%s: got %v", gouri, got)
		}
	}
	if _, err := ParseKnown([]byte(`[{"id":"M","os":"darwin","title":"covers all scenarios","match":[{"scenario":"*","key":"frame.height"}]}]`), "darwin"); err == nil {
		t.Error("an entry for every scenario without a value was accepted")
	}
}

func TestCouldNotRunIsNeverSame(t *testing.T) {
	blockedTrace := trace("gouri", map[string]any{"value": 1.0})
	blockedTrace.CouldNotRun = "no tray area"
	if rep := build(t, `[]`, blockedTrace); rep.Results[0].Status != CouldNotRun {
		t.Fatalf("got %s", rep.Results[0].Status)
	}
	rep := Build("darwin", []Info{{"s", "S"}}, nil, rules(t, `[]`), nil)
	if rep.Results[0].Status != CouldNotRun || len(rep.Problems()) != 1 {
		t.Fatalf("a scenario with no trace must fail: %+v", rep)
	}
}

func TestFlatten(t *testing.T) {
	out := map[string]any{}
	Flatten("a", map[string]any{"b": []any{1.0, map[string]any{"c": "x"}}, "d": map[string]any{}, "e": []any{}}, out)
	want := map[string]any{"a.b.0": 1.0, "a.b.1.c": "x", "a.d": "{}", "a.e": "[]"}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got %v", out)
	}
}

// TestCommittedListsParse keeps the two reviewed lists valid on every OS.
func TestCommittedListsParse(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		if _, err := LoadRules("../allowed.json", goos); err != nil {
			t.Error(err)
		}
		data, err := os.ReadFile("../known_differences.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseKnown(data, goos); err != nil {
			t.Error(err)
		}
	}
}

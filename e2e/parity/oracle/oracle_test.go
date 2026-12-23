package oracle

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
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

func knowns(t *testing.T, js string) knownList {
	t.Helper()
	k, err := ParseKnown([]byte(js), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type facts = map[string]any

// step is a step with everything the evidence check asks for.
func step(name string, extra facts, events ...Event) Step {
	f := facts{"action": "ok", "process.alive": true, "native.read": "ok"}
	for k, v := range extra {
		f[k] = v
	}
	return Step{Name: name, Facts: f, Streams: map[string][]Event{
		"page": events, "host": {{Name: "started"}}, "native": {{Name: "show"}}, "runtime:main": {{Name: "ready"}},
	}}
}

// traceOf is a complete run of the scenario "s".
func traceOf(runtime string, n int, steps ...Step) *Trace {
	steps = append(append([]Step{}, steps...), Step{Name: EndStep, Facts: facts{"action": "ok", "process.alive": true}})
	return &Trace{Format: FormatVersion, Runtime: runtime, OS: "darwin", Scenario: "s", Run: n,
		RunID: fmt.Sprint(runtime, n), Recording: "r", Build: runtime, Steps: steps, Complete: true}
}

func launch(runtime string, extra facts, events ...Event) *Trace {
	return traceOf(runtime, 1, step(LaunchStep, extra, events...))
}

func planOf(t *Trace) []string {
	var out []string
	for _, s := range t.Steps {
		out = append(out, s.Name)
	}
	return out
}

// report builds the report of one scenario whose plan is that of the first
// Tauri run, with as many runs asked for as Tauri has.
func report(t *testing.T, rulesJSON, knownJSON string, tauri, gouri []*Trace) *Report {
	t.Helper()
	return Build("darwin", len(tauri), []Info{{Name: "s", Title: "Scenario S", Plan: planOf(tauri[0])}},
		map[string]map[string][]*Trace{"s": {"tauri": tauri, "gouri": gouri}}, rules(t, rulesJSON), knowns(t, knownJSON))
}

func statusOf(t *testing.T, tauri, gouri *Trace) Result {
	t.Helper()
	return report(t, `[]`, `[]`, []*Trace{tauri}, []*Trace{gouri}).Results[0]
}

// clone copies a trace the way it reaches the report: through a file.
func clone(t *testing.T, tr *Trace, runtime string) *Trace {
	t.Helper()
	data, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	var out Trace
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	out.Runtime, out.RunID, out.Build = runtime, runtime+out.RunID, runtime
	return &out
}

func diffKeys(ds []Diff) []string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.Key)
	}
	return out
}

func diffs(r *Rules, reference, subject *Trace) []Diff {
	d, mixed := Compare(r, nil, []*Trace{reference}, []*Trace{subject})
	return append(d, mixed...)
}

func TestIdenticalRunsAreSame(t *testing.T) {
	a := launch("tauri", facts{"level": 0.0}, Event{Name: "ready"})
	rep := report(t, `[]`, `[]`, []*Trace{a}, []*Trace{clone(t, a, "gouri")})
	if rep.Results[0].Status != Same || len(rep.Problems()) != 0 {
		t.Fatalf("got %+v", rep)
	}
}

// ---- typed equality ---------------------------------------------------------

// TestValuesOfAnotherTypeAreDifferent covers every pair that used to be equal
// once it was turned into text.
func TestValuesOfAnotherTypeAreDifferent(t *testing.T) {
	missing := struct{}{}
	for _, c := range [][2]any{
		{true, "true"}, {nil, "null"}, {1.0, "1"}, {missing, "(absent)"}, {missing, nil},
		{map[string]any{}, "{}"}, {[]any{}, "[]"}, {map[string]any{}, []any{}},
		{[]any{"x"}, map[string]any{"0": "x"}}, {map[string]any{"a.b": 1.0}, map[string]any{"a": map[string]any{"b": 1.0}}},
	} {
		for _, pair := range [][2]any{{c[0], c[1]}, {c[1], c[0]}} {
			with := func(runtime string, v any) *Trace {
				f, data := facts{}, facts{}
				if v != missing {
					Flatten("page.main.api.window.isVisible", v, f)
					Flatten("payload", v, data)
				}
				return launch(runtime, f, Event{Name: "seen", Data: data})
			}
			a, b := with("tauri", pair[0]), with("gouri", pair[1])
			res := statusOf(t, a, clone(t, b, "gouri"))
			if res.Status != Different || res.New < 2 {
				t.Errorf("%#v and %#v: %s with %d new difference(s)", pair[0], pair[1], res.Status, res.New)
			}
			if d := res.Diffs; len(d) > 0 && d[0].Tauri == d[0].Gouri && d[0].Key == d[len(d)-1].Key {
				t.Errorf("the report renders %#v and %#v alike", pair[0], pair[1])
			}
		}
	}
}

func TestKnownDifferencesAreTyped(t *testing.T) {
	k := knowns(t, `[{"id":"D","os":"darwin","title":"visible is false","match":[{"at":["s/launch"],"key":"visible","values":[["true","false"]]}]}]`)
	d := Diff{Scenario: "s", Step: "launch", Key: "visible", Tauri: render(true), Gouri: render(false)}
	if k.find(d) != "D" {
		t.Error("the tracked difference was not found")
	}
	if d.Gouri = render("false"); k.find(d) != "" {
		t.Error(`the string "false" passed as the tracked boolean`)
	}
}

func TestFlattenKeepsTypes(t *testing.T) {
	out := facts{}
	Flatten("a", facts{"b": []any{1.0, facts{"c": "x"}}, "d": facts{}, "e": []any{}, "f.g": nil}, out)
	want := facts{"a.b[0]": 1.0, "a.b[1].c": "x", "a.d": facts{}, "a.e": []any{}, `a."f.g"`: nil}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got %v", out)
	}
}

// ---- evidence ---------------------------------------------------------------

func focusRun(runtime string, n int) *Trace {
	return traceOf(runtime, n, step(LaunchStep, nil), step("click-second", facts{"order": "second main"}), step("click-main", facts{"order": "main second"}))
}

func TestMissingOrPartialEvidenceIsInconclusive(t *testing.T) {
	stop := func(tr *Trace, steps int) {
		tr.Steps = tr.Steps[:steps]
		tr.Steps[steps-1].Facts["action"] = "the page did not answer"
		tr.Stopped, tr.Complete = "the page did not answer", false
	}
	both := func(change func(*Trace)) func(a, b *Trace) {
		return func(a, b *Trace) { change(a); change(b) }
	}
	for name, change := range map[string]func(tauri, gouri *Trace){
		"two steps in another order": func(_, b *Trace) { b.Steps[1], b.Steps[2] = b.Steps[2], b.Steps[1] },
		"a repeated step":            func(_, b *Trace) { b.Steps = slices.Insert(b.Steps, 2, b.Steps[1]) },
		"a missing step":             func(_, b *Trace) { b.Steps = slices.Delete(b.Steps, 1, 2) },
		"no steps on both sides":     both(func(x *Trace) { x.Steps = nil }),
		"empty steps on both sides": both(func(x *Trace) {
			for i := range x.Steps {
				x.Steps[i] = Step{Name: x.Steps[i].Name}
			}
		}),
		"both stop at the same error":      both(func(x *Trace) { stop(x, 2) }),
		"Tauri stops, Gouri goes on":       func(a, _ *Trace) { stop(a, 2) },
		"a failed action that went on":     func(a, _ *Trace) { a.Steps[1].Facts["action"] = "no such window" },
		"never completed":                  func(_, b *Trace) { b.Complete = false },
		"the end of the run is missing":    func(_, b *Trace) { b.Steps = b.Steps[:3] },
		"the app never came to rest":       both(func(x *Trace) { x.Steps[1].Problem = "the app did not come to rest within 15s" }),
		"a failed screenshot in Gouri":     func(_, b *Trace) { b.Steps[1].Problem = "the screen could not be captured" },
		"Tauri's page did not answer":      both(func(x *Trace) { x.Steps[1].Facts[Unanswered("page.main.api")] = "the page did not answer" }),
		"Tauri's native state was missing": both(func(x *Trace) { delete(x.Steps[1].Facts, "native.read") }),
		"no native observer":               both(func(x *Trace) { delete(x.Steps[0].Streams, "native") }),
		"the wrong system":                 both(func(x *Trace) { x.OS = "windows" }),
		"the same run twice":               func(a, b *Trace) { b.RunID = a.RunID },
		"no run ID":                        func(_, b *Trace) { b.RunID = "" },
		"another recording":                func(_, b *Trace) { b.Recording = "older" },
		"the same binary twice":            func(a, b *Trace) { b.Build = a.Build },
		"another run number":               func(_, b *Trace) { b.Run = 2 },
		"a constraint only Gouri has":      func(_, b *Trace) { b.Blocked = "no display" },
		"a blocked scenario with a trace":  func(a, _ *Trace) { a.Blocked = "no display" },
	} {
		a, b := focusRun("tauri", 1), focusRun("gouri", 1)
		change(a, b)
		info := []Info{{Name: "s", Title: "S", Plan: planOf(focusRun("tauri", 1)), MayBlock: true}}
		rep := Build("darwin", 1, info, map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {b}}}, rules(t, `[]`), nil)
		if res := rep.Results[0]; res.Status != Inconclusive || len(rep.Problems()) == 0 {
			t.Errorf("%s: %s, problems %v", name, res.Status, rep.Problems())
		}
	}
}

func TestEveryRequestedRunIsNeeded(t *testing.T) {
	info := []Info{{Name: "s", Title: "S", Plan: planOf(focusRun("tauri", 1))}}
	build := func(tauri, gouri int) string {
		by := map[string][]*Trace{}
		for n := 1; n <= tauri; n++ {
			by["tauri"] = append(by["tauri"], focusRun("tauri", n))
		}
		for n := 1; n <= gouri; n++ {
			by["gouri"] = append(by["gouri"], focusRun("gouri", n))
		}
		return Build("darwin", 3, info, map[string]map[string][]*Trace{"s": by}, rules(t, `[]`), nil).Results[0].Status
	}
	for _, c := range []struct {
		tauri, gouri int
		want         string
	}{{3, 3, Same}, {1, 3, Inconclusive}, {3, 1, Inconclusive}, {0, 0, Inconclusive}, {3, 0, Inconclusive}, {4, 3, Inconclusive}} {
		if got := build(c.tauri, c.gouri); got != c.want {
			t.Errorf("%d and %d runs: %s, want %s", c.tauri, c.gouri, got, c.want)
		}
	}
}

func TestWhatOnlyGouriDoesNotDoIsADifference(t *testing.T) {
	a, b := focusRun("tauri", 1), focusRun("gouri", 1)
	b.Steps = b.Steps[:2]
	b.Steps[1].Facts["action"], b.Stopped, b.Complete = "the page did not answer", "the page did not answer", false
	res := statusOf(t, a, b)
	if res.Status != Different || !slices.Contains(diffKeys(res.Diffs), "action") || !slices.Contains(diffKeys(res.Diffs), "step") {
		t.Fatalf("got %+v", res)
	}
}

func TestAMachineConstraintIsBlockedAndMustBeExpected(t *testing.T) {
	blocked := &Trace{Runtime: "tauri", OS: "darwin", Scenario: "s", Run: 1, Blocked: "a single display"}
	for _, expected := range []bool{true, false} {
		rep := Build("darwin", 3, []Info{{Name: "s", Title: "S", Plan: []string{LaunchStep, EndStep}, MayBlock: expected}},
			map[string]map[string][]*Trace{"s": {"tauri": {blocked}}}, rules(t, `[]`), nil)
		if rep.Results[0].Status != Blocked || (len(rep.Problems()) == 0) != expected || !strings.Contains(rep.Markdown(), "0 same, 0 different, 0 inconclusive, 1 blocked") {
			t.Errorf("expected=%v: %+v %v", expected, rep.Results[0], rep.Problems())
		}
	}
}

func TestADamagedTraceIsNotSkipped(t *testing.T) {
	for name, text := range map[string]string{"cut off": `{"format":2,"scenario":"s"`, "old": `{"runtime":"tauri","scenario":"s","run":1}`} {
		dir := t.TempDir()
		if err := os.WriteFile(dir+"/s.tauri.1.json", []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadTraces(dir); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// ---- comparison -------------------------------------------------------------

func TestEveryKindOfDifferenceIsReported(t *testing.T) {
	a := launch("tauri", facts{"same": 1.0, "changed": "x", "missing": true},
		Event{Name: "focus"}, Event{Name: "resize", Data: facts{"w": 900.0}}, Event{Name: "ready"})
	b := launch("gouri", facts{"same": 1.0, "changed": "y", "extra": nil},
		Event{Name: "resize", Data: facts{"w": 901.0}}, Event{Name: "ready"}, Event{Name: "blur"})
	got := diffKeys(diffs(rules(t, `[]`), a, b))
	want := []string{"changed", "extra", "missing", "events.page.focus", "events.page.resize:w", "events.page.blur"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestOrderOfEventsMatters(t *testing.T) {
	a := launch("tauri", nil, Event{Name: "focus"}, Event{Name: "ready"})
	b := launch("gouri", nil, Event{Name: "ready"}, Event{Name: "focus"})
	d := diffs(rules(t, `[]`), a, b)
	if len(d) != 1 || d[0].Key != "events.page.focus:order" || d[0].Tauri != "(first)" || d[0].Gouri != "(after ready)" {
		t.Fatalf("a reordered event must be one difference: %v", d)
	}
}

func TestAnExtraEventShowsItsPayload(t *testing.T) {
	a := launch("tauri", nil)
	b := launch("gouri", nil, Event{Name: "move", Data: facts{"x": 5.0}})
	if d := diffs(rules(t, `[]`), a, b); len(d) != 1 || d[0].Gouri != `(fired) {"x":5}` {
		t.Fatalf("got %v", d)
	}
}

// TestCoupledFactsComeFromOneRun is the outlier case: Tauri once lost the
// foreground and showed another cursor with it. Gouri losing the foreground
// alone matches no run.
func TestCoupledFactsComeFromOneRun(t *testing.T) {
	run := func(runtime string, n int, foreground bool, cursor string) *Trace {
		return traceOf(runtime, n, step(LaunchStep, facts{"foreground": foreground, "cursor": cursor}))
	}
	tauri := []*Trace{run("tauri", 1, true, "arrow"), run("tauri", 2, true, "arrow"), run("tauri", 3, false, "hand")}
	gouri := func(foreground bool, cursor string) []*Trace {
		return []*Trace{run("gouri", 1, foreground, cursor), run("gouri", 2, foreground, cursor), run("gouri", 3, foreground, cursor)}
	}
	if s := report(t, `[]`, `[]`, tauri, gouri(false, "hand")).Results[0].Status; s != Same {
		t.Errorf("a run Tauri also had is %s", s)
	}
	rep := report(t, `[]`, `[]`, tauri, gouri(false, "arrow"))
	if res := rep.Results[0]; res.Status != Inconclusive || len(res.Mixed) != 1 || len(rep.Problems()) == 0 {
		t.Errorf("a mix of two runs is %s, mixed %v", res.Status, res.Mixed)
	}
	if res := report(t, `[]`, `[]`, tauri, gouri(false, "text")).Results[0]; res.Status != Different || res.New == 0 {
		t.Errorf("a value no run had is %s", res.Status)
	}
}

func TestStepsOfOneRunStayTogether(t *testing.T) {
	run := func(runtime string, n int, a, b float64) *Trace {
		return traceOf(runtime, n, step(LaunchStep, facts{"v": a}), step("next", facts{"v": b}))
	}
	tauri := []*Trace{run("tauri", 1, 1, 1), run("tauri", 2, 2, 2)}
	gouri := []*Trace{run("gouri", 1, 1, 2), run("gouri", 2, 1, 2)}
	if res := report(t, `[]`, `[]`, tauri, gouri).Results[0]; res.Status != Inconclusive || len(res.Mixed) == 0 {
		t.Fatalf("got %+v", res)
	}
}

func TestStreamsOfOneRunStayTogether(t *testing.T) {
	run := func(runtime string, n int, name string, focused bool) *Trace {
		return traceOf(runtime, n, step(LaunchStep, facts{"focused": focused}, Event{Name: name}))
	}
	tauri := []*Trace{run("tauri", 1, "focus", true), run("tauri", 2, "focus", true), run("tauri", 3, "blur", false)}
	gouri := []*Trace{run("gouri", 1, "blur", true), run("gouri", 2, "blur", true), run("gouri", 3, "blur", true)}
	if res := report(t, `[]`, `[]`, tauri, gouri).Results[0]; res.Status != Inconclusive {
		t.Fatalf("the events of one run with the facts of another are %s", res.Status)
	}
}

func TestOneOutlierIsReportedAndTwoAreUnstable(t *testing.T) {
	runs := func(values ...float64) []*Trace {
		var out []*Trace
		for i, v := range values {
			out = append(out, traceOf("tauri", i+1, step(LaunchStep, facts{"value": v})))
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
	tauri := runs(1, 2, 3)
	var gouri []*Trace
	for _, r := range tauri {
		gouri = append(gouri, clone(t, r, "gouri"))
	}
	if s := report(t, `[]`, `[]`, tauri, gouri).Results[0].Status; s != Inconclusive {
		t.Errorf("a Tauri that never repeats itself is %s", s)
	}
}

func TestDifferencesCountTheRunsThatShowThem(t *testing.T) {
	d, _ := Compare(rules(t, `[]`), nil, []*Trace{launch("tauri", facts{"value": 1.0})},
		[]*Trace{launch("gouri", facts{"value": 2.0}), launch("gouri", facts{"value": 1.0})})
	if len(d) != 1 || d[0].Seen != 1 || d[0].Runs != 2 {
		t.Fatalf("got %+v", d)
	}
}

// ---- allowed differences ----------------------------------------------------

func TestToleranceIsBoundedAndPairIsExact(t *testing.T) {
	r := rules(t, `[
	 {"id":"T","os":"*","at":["s/launch"],"keys":["frame.width"],"kind":"tolerance","tolerance":1,`+reason+`},
	 {"id":"P","os":"*","at":["*"],"keys":["native.class"],"kind":"pair","tauri":"TaoWindow","gouri":"GouriWindow",`+reason+`}]`)
	ref := launch("tauri", facts{"frame.width": 900.0, "native.class": "TaoWindow"})
	if d := diffs(r, ref, launch("gouri", facts{"frame.width": 901.0, "native.class": "GouriWindow"})); len(d) != 0 {
		t.Fatalf("allowed values reported: %v", d)
	}
	if d := diffs(r, ref, launch("gouri", facts{"frame.width": 902.0, "native.class": "NSWindow"})); len(d) != 2 {
		t.Fatalf("got %v", d)
	}
	if u := r.Unused(); len(u) != 0 {
		t.Fatalf("used rules reported unused: %v", u)
	}
}

func TestBurstKeepsPositionLastPayloadAndRepetition(t *testing.T) {
	r := rules(t, `[{"id":"B","os":"*","at":["s/launch"],"keys":["page.resize"],"kind":"burst","max":4,`+reason+`}]`)
	size := func(w float64) Event { return Event{Name: "resize", Data: facts{"w": w}} }
	up := Event{Name: "mouseup"}
	ref := launch("tauri", nil, size(1), size(2), size(3), up)
	if d := diffs(r, ref, launch("gouri", nil, size(2), size(3), up)); len(d) != 0 {
		t.Fatalf("a shorter burst with the same end was reported: %v", d)
	}
	for name, events := range map[string][]Event{
		"only at the end":               {size(3), up},
		"across another event":          {size(1), up, size(3)},
		"another end":                   {size(1), size(2), up},
		"a value out of the way":        {size(1), size(-99999), size(3), up},
		"far too many":                  {size(1), size(2), size(2), size(2), size(2), size(3), up},
		"another type in between":       {size(1), {Name: "resize", Data: facts{"w": "2"}}, size(3), up},
		"another field in between":      {size(1), {Name: "resize", Data: facts{"w": 2.0, "defect": true}}, size(3), up},
		"a missing payload in between":  {size(1), {Name: "resize"}, size(3), up},
		"nothing at all in this stream": {up},
	} {
		if d := diffs(r, ref, launch("gouri", nil, events...)); len(d) == 0 {
			t.Errorf("%s was not reported", name)
		}
	}
}

func TestTimingRulesKeepPresenceAndPayload(t *testing.T) {
	r := rules(t, `[{"id":"S","os":"*","at":["s/launch"],"keys":["page.resize"],"kind":"settled","max":3,`+reason+`},
	 {"id":"O","os":"*","at":["s/launch"],"keys":["page.visibility"],"kind":"unordered",`+reason+`}]`)
	size := func(w float64) Event { return Event{Name: "resize", Data: facts{"w": w}} }
	see := func(s string) Event { return Event{Name: "visibility", Data: facts{"state": s}} }
	up, down := Event{Name: "up"}, Event{Name: "down"}
	ref := launch("tauri", nil, size(1), down, see("hidden"), size(2), up, see("visible"))
	if d := diffs(r, ref, launch("gouri", nil, down, size(1), up, see("hidden"), see("visible"), size(2))); len(d) != 0 {
		t.Fatalf("allowed event timing was reported: %v", d)
	}
	for name, events := range map[string][]Event{
		"wrong final size":    {down, up, see("hidden"), see("visible"), size(2), size(1)},
		"no resize at all":    {down, up, see("hidden"), see("visible")},
		"too many resizes":    {down, up, see("hidden"), see("visible"), size(1), size(1), size(1), size(2)},
		"order of its own":    {down, up, see("visible"), see("hidden"), size(1), size(2)},
		"order of the others": {up, down, see("hidden"), see("visible"), size(1), size(2)},
		"shown once more":     {down, up, see("hidden"), see("visible"), see("visible"), size(1), size(2)},
	} {
		if d := diffs(r, ref, launch("gouri", nil, events...)); len(d) == 0 {
			t.Errorf("%s was not reported", name)
		}
	}
}

func TestReorderedKeepsEveryPayload(t *testing.T) {
	r := rules(t, `[{"id":"R","os":"*","at":["s/launch"],"keys":["page.keyup"],"kind":"reordered",`+reason+`}]`)
	up := func(code string) Event { return Event{Name: "keyup", Data: facts{"code": code}} }
	ref := launch("tauri", nil, up("KeyA"), up("MetaLeft"))
	if d := diffs(r, ref, launch("gouri", nil, up("MetaLeft"), up("KeyA"))); len(d) != 0 {
		t.Fatalf("got %v", d)
	}
	for _, events := range [][]Event{{up("KeyA")}, {up("KeyA"), up("KeyA")}, {up("MetaLeft"), up("KeyA"), up("KeyA")}} {
		if d := diffs(r, ref, launch("gouri", nil, events...)); len(d) == 0 {
			t.Errorf("%v was accepted", events)
		}
	}
}

// TestSequencesAcceptOnlyWhatWasObserved includes the review's case: a
// drag-over with an impossible coordinate, after the drop.
func TestSequencesAcceptOnlyWhatWasObserved(t *testing.T) {
	r := rules(t, `[{"id":"V","os":"*","at":["s/launch"],"keys":["page.drag-over"],"kind":"sequences","before":"drag-drop","max":5,
	 "sequences":[[],[{"name":"drag-over","data":{"x":145}}]],`+reason+`}]`)
	over := func(x float64) Event { return Event{Name: "drag-over", Data: facts{"x": x}} }
	drop := Event{Name: "drag-drop", Data: facts{"x": 145.0}}
	ref := launch("tauri", nil, drop)
	for _, events := range [][]Event{{over(145), drop}, {over(145), over(145), over(145), drop}} {
		if d := diffs(r, ref, launch("gouri", nil, events...)); len(d) != 0 {
			t.Errorf("an observed sequence was reported: %v", d)
		}
	}
	for name, events := range map[string][]Event{
		"after the drop":          {drop, over(145)},
		"impossible, after":       {drop, over(-99999)},
		"impossible, before":      {over(-99999), drop},
		"another position before": {over(145), over(146), drop},
		"far too often":           {over(145), over(145), over(145), over(145), over(145), over(145), drop},
		"without the drop":        {over(145)},
	} {
		if d := diffs(r, ref, launch("gouri", nil, events...)); len(d) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestValuesBelongTogether(t *testing.T) {
	r := rules(t, `[{"id":"C","os":"*","at":["s/launch"],"keys":["outer.x","client.x","events.page.moved:x"],"kind":"values","values":[[26,34,26],[52,60,52]],`+reason+`}]`)
	at := func(runtime string, outer, client, event float64) *Trace {
		return launch(runtime, facts{"outer.x": outer, "client.x": client}, Event{Name: "moved", Data: facts{"x": event}})
	}
	ref := at("tauri", 26, 34, 26)
	if d := diffs(r, ref, at("gouri", 52, 60, 52)); len(d) != 0 {
		t.Fatalf("another observed place was reported: %v", d)
	}
	for _, bad := range []*Trace{at("gouri", 52, 34, 52), at("gouri", 52, 60, 26), at("gouri", 78, 86, 78)} {
		if d := diffs(r, ref, bad); len(d) == 0 {
			t.Errorf("%v was accepted", bad.Steps[0].Facts)
		}
	}
}

func TestARuleForOneStepDoesNotReachTheOthers(t *testing.T) {
	ref, sub := launch("tauri", facts{"handle": 1.0}), launch("gouri", facts{"handle": 2.0})
	for place, want := range map[string]int{"s/launch": 0, "s/other": 1, "other/launch": 1} {
		r := rules(t, `[{"id":"U","os":"*","at":["`+place+`"],"keys":["handle"],"kind":"tolerance","tolerance":5,`+reason+`}]`)
		if d := diffs(r, ref, sub); len(d) != want {
			t.Errorf("%s: got %v", place, d)
		}
	}
}

func TestBlanketRulesAreRejected(t *testing.T) {
	for name, js := range map[string]string{
		"everything":            `"at":["s/a"],"keys":["*"],"kind":"tolerance","tolerance":1`,
		"a whole branch":        `"at":["s/a"],"keys":["native.main.*"],"kind":"pair","tauri":1,"gouri":2`,
		"no place":              `"keys":["native.number"],"kind":"pair","tauri":1,"gouri":2`,
		"every step":            `"at":["*"],"keys":["native.number"],"kind":"tolerance","tolerance":1`,
		"dropping an event":     `"at":["s/a"],"keys":["page.keyup"],"kind":"unstable"`,
		"zero tolerance":        `"at":["s/a"],"keys":["native.number"],"kind":"tolerance"`,
		"an endless burst":      `"at":["s/a"],"keys":["page.resize"],"kind":"burst"`,
		"a pattern of values":   `"at":["s/a"],"keys":["native.*.x"],"kind":"values","values":[[1],[2]]`,
		"too few values":        `"at":["s/a"],"keys":["native.x"],"kind":"values","values":[[1]]`,
		"a value too few":       `"at":["s/a"],"keys":["native.x","native.y"],"kind":"values","values":[[1],[2]]`,
		"a foreign event":       `"at":["s/a"],"keys":["page.keyup"],"kind":"sequences","sequences":[[],[{"name":"blur"}]]`,
		"two streams":           `"at":["s/a"],"keys":["page.keyup","native.close"],"kind":"sequences","sequences":[[],[]]`,
		"a pair of equal value": `"at":["s/a"],"keys":["native.x"],"kind":"pair","tauri":1,"gouri":1`,
		"unknown field":         `"at":["s/a"],"keys":["native.x"],"kind":"pair","tauri":1,"gouri":2,"all":true`,
	} {
		if _, err := ParseRules([]byte(`[{"id":"X","os":"*",`+js+`,`+reason+`}]`), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	good := `{"id":"X","os":"*","at":["s/a"],"keys":["native.x"],"kind":"pair","tauri":1,"gouri":2,`
	for name, js := range map[string]string{"no reason": good + `"reason":""}`, "duplicate id": good + reason + `},` + good + reason + `}`} {
		if _, err := ParseRules([]byte(`[`+js+`]`), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// ---- known differences --------------------------------------------------------

func TestKnownDifferencesStayVisible(t *testing.T) {
	known := `[{"id":"D01","os":"darwin","title":"value is two instead of one","match":[{"at":["s/launch"],"key":"value","values":[["1","2"]]}]}]`
	build := func(value any) *Report {
		return report(t, `[]`, known, []*Trace{launch("tauri", facts{"value": 1.0})}, []*Trace{launch("gouri", facts{"value": value})})
	}
	rep := build(2.0)
	if len(rep.Problems()) != 0 {
		t.Fatalf("a tracked difference failed the run: %v", rep.Problems())
	}
	if rep.Results[0].Status != Different || !strings.Contains(rep.Markdown(), "| Scenario S | **different** |") {
		t.Fatalf("a tracked difference must still read different:\n%s", rep.Markdown())
	}
	if rep := build(3.0); len(rep.Problems()) != 2 {
		t.Fatalf("a changed value must be new and the entry stale: %v", rep.Problems())
	}
	if rep := build(1.0); len(rep.Problems()) != 1 || len(rep.Stale) != 1 {
		t.Fatalf("a fixed difference must make its entry stale: %v", rep.Problems())
	}
}

// TestANewValueNextToAKnownOneIsNew is the review's native.main.newDefect.
func TestANewValueNextToAKnownOneIsNew(t *testing.T) {
	known := `[{"id":"W30","os":"darwin","title":"unminimize restores the window","match":[{"at":["s/launch"],"key":"native.main.maximized","values":[["true","false"]]}]}]`
	rep := report(t, `[]`, known, []*Trace{launch("tauri", facts{"native.main.maximized": true})},
		[]*Trace{launch("gouri", facts{"native.main.maximized": false, "native.main.newDefect": true})})
	if res := rep.Results[0]; res.New != 1 || len(rep.Problems()) != 1 {
		t.Fatalf("got %+v", res)
	}
}

func TestStalenessIsPerMatchAndPlace(t *testing.T) {
	known := `[{"id":"D","os":"darwin","title":"three places of one difference","match":[
	 {"at":["s/launch","s/next"],"key":"a","values":[["1","2"]]},
	 {"at":["s/launch"],"key":"b","values":[["1","2"]]},
	 {"at":["s/launch"],"key":"c","values":[["1","2"]],"flaky":true},
	 {"at":["other/launch"],"key":"d","values":[["1","2"]]}]}]`
	run := func(runtime string, a float64) *Trace {
		return traceOf(runtime, 1, step(LaunchStep, facts{"a": a, "b": 1.0, "c": 1.0}), step("next", facts{"a": 1.0}))
	}
	rep := report(t, `[]`, known, []*Trace{run("tauri", 1)}, []*Trace{run("gouri", 2)})
	if want := []string{"D: a at s/next", "D: b at s/launch"}; !reflect.DeepEqual(rep.Stale, want) {
		t.Fatalf("got %v want %v", rep.Stale, want)
	}
}

func TestAKnownOffsetDoesNotCoverAnotherOne(t *testing.T) {
	known := knowns(t, `[{"id":"M","os":"darwin","title":"taller by the title bar","match":[{"at":["*"],"key":"frame.height","delta":28}]}]`)
	for gouri, want := range map[string]string{"668": "M", "667": "", "640": "", "(absent)": "", `"668"`: ""} {
		if got := known.find(Diff{Scenario: "s", Step: "launch", Key: "frame.height", Tauri: "640", Gouri: gouri}); got != want {
			t.Errorf("%s: got %q", gouri, got)
		}
	}
}

func TestWideKnownDifferencesAreRejected(t *testing.T) {
	for name, match := range map[string]string{
		"a branch of keys":    `{"at":["s/launch"],"key":"native.main.*","values":[["1","2"]]}`,
		"a prefix":            `{"at":["s/launch"],"key":"events.*","values":[["1","2"]]}`,
		"no value":            `{"at":["s/launch"],"key":"native.main.x"}`,
		"no place":            `{"key":"native.main.x","values":[["1","2"]]}`,
		"a scenario pattern":  `{"at":["*-close/launch"],"key":"native.main.x","values":[["1","2"]]}`,
		"a scenario, no step": `{"at":["s"],"key":"native.main.x","values":[["1","2"]]}`,
	} {
		if _, err := ParseKnown([]byte(`[{"id":"X","os":"darwin","title":"long enough title","match":[`+match+`]}]`), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCompatibilityDifferencesHaveTheirOwnSection(t *testing.T) {
	known := `[{"id":"M28","os":"darwin","title":"The page has another origin","compatibility":true,"match":[{"at":["*"],"key":"page.main.dom.origin","values":[["\"tauri://localhost\"","\"gouri://localhost\""]]}]}]`
	rep := report(t, `[]`, known, []*Trace{launch("tauri", facts{"page.main.dom.origin": "tauri://localhost"})},
		[]*Trace{launch("gouri", facts{"page.main.dom.origin": "gouri://localhost"})})
	_, section, _ := strings.Cut(rep.Markdown(), "### Compatibility differences")
	section, _, _ = strings.Cut(section, "###")
	if rep.Results[0].Status != Different || !strings.Contains(section, "**M28**") {
		t.Fatalf("status %s:\n%s", rep.Results[0].Status, rep.Markdown())
	}
}

// ---- the committed lists --------------------------------------------------------

func TestCommittedListsParse(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		r, err := LoadRules("../allowed.json", goos)
		if err != nil {
			t.Fatal(err)
		}
		// What an app can notice is never "same".
		for _, visible := range [][3]any{
			{"page.main.dom.origin", "tauri://localhost", "gouri://localhost"},
			{"native.otherVisibleWindows.Tao Thread Event Target", 1.0, Absent},
		} {
			if r.same("s/launch", visible[0].(string), visible[1], visible[2]) {
				t.Errorf("%s: %s is allowed", goos, visible[0])
			}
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

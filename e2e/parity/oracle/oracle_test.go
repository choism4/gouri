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
	k, err := ParseKnown([]byte(`{"places":{"all":["s/launch","s/next"]},"differences":`+js+`}`), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// find returns the group of a difference that is the only one of its step.
func (l knownList) find(d Diff) string {
	one := []Diff{d}
	l.mark(one)
	return one[0].Known
}

type facts = map[string]any

// step is a step with everything the evidence check asks for.
func step(name string, extra facts, events ...Event) Step {
	f := facts{"action": "ok", "process.alive": true, "native.read": "ok", "native.main.visible": true, "page.main.dom.title": "Parity"}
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
	t := &Trace{Format: FormatVersion, Runtime: runtime, OS: "darwin", Scenario: "s", Run: n,
		RunID: fmt.Sprint(runtime, n), Recording: "r", Build: runtime, Steps: steps, Complete: true}
	for i := range steps[:len(steps)-1] {
		steps[i].Screenshot = t.ScreenshotName(i, steps[i].Name)
	}
	return t
}

// expected is what a caller asks of traces made by traceOf.
func expected(runs int) *Expected {
	return &Expected{OS: "darwin", Runs: runs, Shards: 1, Builds: map[string]string{"tauri": "tauri", "gouri": "gouri"},
		Required: &Required{
			Launch: []string{"host.started", "native.show", "runtime:<window>.ready"},
			Step:   map[string]Spec{"native.read": {Any: []any{"ok"}}},
			Window: map[string]Spec{"native.<window>.visible": {Type: "bool"}},
			Page:   map[string]Spec{"page.<window>.dom.title": {Type: "string"}},
		},
		Essential:  Essential{},
		Screenshot: func(string) error { return nil }}
}

func build(t *testing.T, ex *Expected, order []Info, traces map[string]map[string][]*Trace, r *Rules, k knownList) *Report {
	t.Helper()
	for _, info := range order {
		if ex.Essential[info.Name] == nil { // the test is about something else
			ex.Essential[info.Name] = effectsOf(info.Plan)
		}
	}
	rep, err := Build(ex, order, traces, r, k)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// effectsOf demands nothing but the steps of the plan.
func effectsOf(plan []Planned) Effects {
	out := Effects{}
	for _, p := range plan[min(1, len(plan)):max(len(plan)-1, 0)] {
		out = append(out, Effect{Step: p.Name})
	}
	return out
}

// problems is everything that keeps the exit code from being 0.
func problems(r *Report) []string { return append(r.Findings(), r.Gaps()...) }

func launch(runtime string, extra facts, events ...Event) *Trace {
	return traceOf(runtime, 1, step(LaunchStep, extra, events...))
}

// planOf is the plan of a scenario in which the main window stays open.
func planOf(t *Trace) []Planned {
	var out []Planned
	for _, s := range t.Steps {
		out = append(out, Planned{Name: s.Name, Windows: []string{"main"}})
	}
	return out
}

// report builds the report of one scenario whose plan is that of the first
// Tauri run, with as many runs asked for as Tauri has.
func report(t *testing.T, rulesJSON, knownJSON string, tauri, gouri []*Trace) *Report {
	t.Helper()
	return build(t, expected(len(tauri)), []Info{{Name: "s", Title: "Scenario S", Plan: planOf(tauri[0]), Shard: 1}},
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
	for i := range out.Steps {
		if out.Steps[i].Screenshot != "" {
			out.Steps[i].Screenshot = out.ScreenshotName(i, out.Steps[i].Name)
		}
	}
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
	if rep.Results[0].Status != Same || len(problems(rep)) != 0 {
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
			ex := expected(1) // null is only an observation where it is listed
			ex.Required.Page["page.<window>.api.window.isVisible"] = Spec{Any: []any{lookup(a.Steps[0].Facts, "page.main.api.window.isVisible")}}
			res := build(t, ex, []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}},
				map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {clone(t, b, "gouri")}}}, rules(t, `[]`), nil).Results[0]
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
		info := []Info{{Name: "s", Title: "S", Plan: planOf(focusRun("tauri", 1)), Shard: 1}}
		rep := build(t, expected(1), info, map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {b}}}, rules(t, `[]`), nil)
		if res := rep.Results[0]; res.Status != Inconclusive || len(problems(rep)) == 0 {
			t.Errorf("%s: %s, problems %v", name, res.Status, problems(rep))
		}
	}
}

func TestEveryRequestedRunIsNeeded(t *testing.T) {
	info := []Info{{Name: "s", Title: "S", Plan: planOf(focusRun("tauri", 1)), Shard: 1}}
	status := func(tauri, gouri int) string {
		by := map[string][]*Trace{}
		for n := 1; n <= tauri; n++ {
			by["tauri"] = append(by["tauri"], focusRun("tauri", n))
		}
		for n := 1; n <= gouri; n++ {
			by["gouri"] = append(by["gouri"], focusRun("gouri", n))
		}
		return build(t, expected(3), info, map[string]map[string][]*Trace{"s": by}, rules(t, `[]`), nil).Results[0].Status
	}
	for _, c := range []struct {
		tauri, gouri int
		want         string
	}{{3, 3, Same}, {1, 3, Inconclusive}, {3, 1, Inconclusive}, {0, 0, Inconclusive}, {3, 0, Inconclusive}, {4, 3, Inconclusive}} {
		if got := status(c.tauri, c.gouri); got != c.want {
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

func TestAMachineConstraintIsBlockedAndStillAGap(t *testing.T) {
	blocked := Trace{Runtime: "tauri", OS: "darwin", Scenario: "s", Run: 1, RunID: "1", Recording: "r", Build: "tauri", Blocked: "a single display"}
	info := []Info{{Name: "s", Title: "S", Plan: planOf(focusRun("tauri", 1)), Shard: 1}}
	status := func(tr Trace) *Report {
		return build(t, expected(3), info, map[string]map[string][]*Trace{"s": {"tauri": {&tr}}}, rules(t, `[]`), nil)
	}
	rep := status(blocked)
	if rep.Results[0].Status != Blocked || len(rep.Gaps()) != 1 || !strings.Contains(rep.Markdown(), "0 same, 0 different, 0 inconclusive, 1 blocked") {
		t.Errorf("%+v %v", rep.Results[0], problems(rep))
	}
	for name, change := range map[string]func(*Trace){
		"no run ID": func(x *Trace) { x.RunID = "" }, "no recording": func(x *Trace) { x.Recording = "" },
		"no build": func(x *Trace) { x.Build = "" }, "another system": func(x *Trace) { x.OS = "windows" },
	} {
		tr := blocked
		change(&tr)
		if s := status(tr).Results[0].Status; s != Inconclusive {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// ---- what the plan demands ----------------------------------------------------

// TestTheReferenceMustHaveBeenObserved are the cases in which both sides show
// the same nothing. Everything here is equal in Tauri and in Gouri.
func TestTheReferenceMustHaveBeenObserved(t *testing.T) {
	die := func(x *Trace) {
		for i := range x.Steps {
			x.Steps[i].Facts["process.alive"], x.Steps[i].Facts["process.exitCode"] = false, 1.0
		}
	}
	for name, change := range map[string]func(*Trace){
		"both crash right after they were ready": func(x *Trace) { die(x); x.Steps[0].Facts["process.crash"] = "fatal" },
		"neither ever started": func(x *Trace) {
			for i := range x.Steps {
				x.Steps[i].Facts = facts{"action": "ok", "process.alive": false, "process.exitCode": 1.0}
				x.Steps[i].Streams = nil
			}
			failed := []Event{{Name: "error"}}
			x.Steps[0].Streams = map[string][]Event{"host": failed, "native": failed, "runtime:main": failed}
		},
		"other events instead of a launch": func(x *Trace) { x.Steps[0].Streams["runtime:main"] = []Event{{Name: "error"}} },
		"no ready page":                    func(x *Trace) { x.Steps[0].Streams["runtime:main"] = []Event{{Name: "other"}} },
		"only the marks of the harness": func(x *Trace) {
			x.Steps[0].Facts = facts{"action": "ok", "process.alive": true, "native.read": "ok"}
		},
		"no native window in a later step": func(x *Trace) { delete(x.Steps[1].Facts, "native.main.visible") },
		"no page in a later step":          func(x *Trace) { delete(x.Steps[2].Facts, "page.main.dom.title") },
		"silent where the plan is not": func(x *Trace) {
			x.Steps[0].Silent = true
			delete(x.Steps[0].Facts, "page.main.dom.title")
			x.Steps[0].Facts[Unanswered("page.main.api")] = "timeout"
		},
		"silent, but it answered":        func(x *Trace) { x.Steps[1].Silent = true },
		"a window nobody planned":        func(x *Trace) { x.Steps[1].Facts["page.second.dom.title"] = "?" },
		"dies after the last action":     func(x *Trace) { x.Steps[3].Facts["process.alive"] = false },
		"no screenshot":                  func(x *Trace) { x.Steps[1].Screenshot = "" },
		"the screenshot of another step": func(x *Trace) { x.Steps[1].Screenshot = x.Steps[0].Screenshot },
	} {
		a, b := focusRun("tauri", 1), focusRun("gouri", 1)
		change(a)
		change(b)
		res := report(t, `[]`, `[]`, []*Trace{a}, []*Trace{b})
		if s := res.Results[0].Status; s != Inconclusive || len(res.Gaps()) == 0 {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// TestAnObservationHasAValue: a key that is there but says nothing is no
// observation, however equal both sides are.
func TestAnObservationHasAValue(t *testing.T) {
	for name, c := range map[string]struct {
		key   string
		value any
		want  string
	}{
		"as the recorder writes it":   {"native.read", "ok", Same},
		"native.read null":            {"native.read", nil, Inconclusive},
		"native.read says otherwise":  {"native.read", "failed", Inconclusive},
		"a required number as text":   {"native.main.visible", "true", Inconclusive},
		"a required value null":       {"page.main.dom.title", nil, Inconclusive},
		"any other value null":        {"native.main.extra", nil, Inconclusive},
		"an empty object, not a text": {"page.main.dom.title", facts{}, Inconclusive},
	} {
		a, b := focusRun("tauri", 1), focusRun("gouri", 1)
		a.Steps[1].Facts[c.key], b.Steps[1].Facts[c.key] = c.value, c.value
		if res := statusOf(t, a, b); res.Status != c.want {
			t.Errorf("%s: %s (%v)", name, res.Status, res.Reasons)
		}
	}
	// The subject alone: what the recorder failed to read is no difference.
	b := focusRun("gouri", 1)
	b.Steps[1].Facts["native.read"] = nil
	if res := statusOf(t, focusRun("tauri", 1), b); res.Status != Inconclusive {
		t.Errorf("only Gouri has no native reading: %s", res.Status)
	}
}

// TestNullOnlyWhereItIsListed: one step can demand what the others exclude.
func TestNullOnlyWhereItIsListed(t *testing.T) {
	run := func(runtime string, launch, next any) *Trace {
		return traceOf(runtime, 1, step(LaunchStep, facts{"page.main.dom.fullscreen": launch}), step("next", facts{"page.main.dom.fullscreen": next}))
	}
	for _, c := range []struct {
		launch, next any
		want         string
	}{{nil, "target", Same}, {nil, nil, Inconclusive}, {"target", "target", Inconclusive}} {
		ex := expected(1)
		ex.Required.Page["page.<window>.dom.fullscreen"] = Spec{Any: []any{nil}}
		ex.Essential["s"] = Effects{{Step: "next", Facts: facts{"page.main.dom.fullscreen": "target"}}}
		a := run("tauri", c.launch, c.next)
		rep := build(t, ex, []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {run("gouri", c.launch, c.next)}}}, rules(t, `[]`), nil)
		if s := rep.Results[0].Status; s != c.want {
			t.Errorf("%v, then %v: %s (%v)", c.launch, c.next, s, rep.Gaps())
		}
	}
}

// TestAStepMustHaveItsEffect: a gesture that is gone from the scenario, or does
// nothing on both sides, is no match.
func TestAStepMustHaveItsEffect(t *testing.T) {
	effect := Effect{Step: "next", Facts: facts{"menu": Absent}, Events: []string{"page.copy"}, Inputs: []string{"chord c"}}
	run := func(runtime string) *Trace {
		x := traceOf(runtime, 1, step(LaunchStep, nil), step("next", nil, Event{Name: "copy"}))
		x.Steps[1].Inputs = []string{"101 chord c mod 2"}
		return x
	}
	for name, c := range map[string]struct {
		change  func(*Trace)
		effects Effects
		want    string
	}{
		"as listed":                    {func(*Trace) {}, Effects{effect}, Same},
		"no event":                     {func(x *Trace) { x.Steps[1].Streams["page"] = nil }, Effects{effect}, Inconclusive},
		"no input":                     {func(x *Trace) { x.Steps[1].Inputs = nil }, Effects{effect}, Inconclusive},
		"another input":                {func(x *Trace) { x.Steps[1].Inputs = []string{"101 chord v mod 2"} }, Effects{effect}, Inconclusive},
		"another state":                {func(x *Trace) { x.Steps[1].Facts["menu"] = 1.0 }, Effects{effect}, Inconclusive},
		"a step the scenario lacks":    {func(*Trace) {}, Effects{effect, {Step: "more"}}, Inconclusive},
		"a step the list lacks":        {func(*Trace) {}, Effects{}, Inconclusive},
		"another order or other names": {func(*Trace) {}, Effects{{Step: "other"}}, Inconclusive},
	} {
		a, b := run("tauri"), run("gouri")
		c.change(a)
		c.change(b)
		ex := expected(1)
		ex.Essential["s"] = c.effects
		rep := build(t, ex, []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {b}}}, rules(t, `[]`), nil)
		if s := rep.Results[0].Status; s != c.want {
			t.Errorf("%s: %s, want %s (%v)", name, s, c.want, rep.Gaps())
		}
	}
}

func TestVagueEssentialStepsAreRejected(t *testing.T) {
	for name, js := range map[string]string{
		"nothing to see":        `{"step":"a"}`,
		"no reason":             `{"step":"a","none":"-"}`,
		"both":                  `{"step":"a","none":"long enough to explain something","inputs":["x"]}`,
		"only the other system": `{"step":"a","windows":{"inputs":["x"]}}`,
		"an unknown field":      `{"step":"a","inputs":["x"],"maybe":true}`,
	} {
		if _, err := ParseEssential([]byte(`{"scenarios":{"s":[`+js+`]}}`), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestAScenarioMayEndTheApp: death is expected exactly where the plan has no
// window left.
func TestAScenarioMayEndTheApp(t *testing.T) {
	run := func(runtime string, dead bool) *Trace {
		x := traceOf(runtime, 1, step(LaunchStep, nil), step("close", nil))
		if dead {
			gone := facts{"action": "ok", "process.alive": false, "process.exitCode": 0.0, "process.crash": ""}
			x.Steps[1].Facts, x.Steps[2].Facts, x.Steps[1].Screenshot = gone, gone, ""
		}
		return x
	}
	plan := planOf(run("tauri", false))
	zero := 0
	for i := 1; i < 3; i++ {
		plan[i].Windows, plan[i].ExitCode = nil, &zero
	}
	for _, c := range []struct {
		tauri, gouri bool
		want         string
	}{{true, true, Same}, {true, false, Different}, {false, false, Inconclusive}, {false, true, Inconclusive}} {
		rep := build(t, expected(1), []Info{{Name: "s", Title: "S", Plan: plan, Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": {run("tauri", c.tauri)}, "gouri": {run("gouri", c.gouri)}}}, rules(t, `[]`), nil)
		if s := rep.Results[0].Status; s != c.want {
			t.Errorf("tauri ended %v, gouri ended %v: %s, want %s", c.tauri, c.gouri, s, c.want)
		}
	}
}

// TestACrashIsNoPlannedEnd: the reference ends where it should, but by a crash.
func TestACrashIsNoPlannedEnd(t *testing.T) {
	zero := 0
	for name, c := range map[string]struct {
		code, crash any
		planned     *int
		want        string
	}{
		"as planned":                      {0.0, "", &zero, Same},
		"a crash":                         {101.0, "panicked at", &zero, Inconclusive},
		"another exit code":               {1.0, "", &zero, Inconclusive},
		"a crash with code 0":             {0.0, "panicked at", &zero, Inconclusive},
		"no exit code":                    {Absent, "", &zero, Inconclusive},
		"no word about a crash":           {0.0, Absent, &zero, Inconclusive},
		"an end the plan is silent about": {0.0, "", nil, Inconclusive},
	} {
		plan := []Planned{{Name: LaunchStep, Windows: []string{"main"}}, {Name: EndStep, ExitCode: c.planned}}
		run := func(runtime string) *Trace {
			x := launch(runtime, nil)
			x.Steps[1].Facts = facts{"action": "ok", "process.alive": false, "process.exitCode": c.code, "process.crash": c.crash}
			for k, v := range x.Steps[1].Facts {
				if v == Absent {
					delete(x.Steps[1].Facts, k)
				}
			}
			return x
		}
		rep := build(t, expected(1), []Info{{Name: "s", Title: "S", Plan: plan, Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": {run("tauri")}, "gouri": {run("gouri")}}}, rules(t, `[]`), nil)
		if s := rep.Results[0].Status; s != c.want {
			t.Errorf("%s: %s, want %s (%v)", name, s, c.want, rep.Gaps())
		}
	}
}

func TestASubjectThatDiesIsADifference(t *testing.T) {
	a, b := focusRun("tauri", 1), focusRun("gouri", 1)
	for i := range b.Steps {
		b.Steps[i].Facts = facts{"action": "ok", "process.alive": false, "process.exitCode": 1.0, "process.crash": "fatal"}
		b.Steps[i].Screenshot = ""
	}
	if res := statusOf(t, a, b); res.Status != Different || !slices.Contains(diffKeys(res.Diffs), "process.alive") {
		t.Fatalf("got %+v", res)
	}
}

// TestAStopNeedsItsCause: a subject that claims to have stopped must show the
// step that failed, as its last one.
func TestAStopNeedsItsCause(t *testing.T) {
	for name, change := range map[string]func(*Trace){
		"after the whole plan":      func(x *Trace) {},
		"where the last step is ok": func(x *Trace) { x.Steps = x.Steps[:2] },
		"for another reason":        func(x *Trace) { x.Steps = x.Steps[:2]; x.Steps[1].Facts["action"] = "something else" },
	} {
		b := focusRun("gouri", 1)
		b.Complete, b.Stopped = false, "did not finish"
		change(b)
		if res := statusOf(t, focusRun("tauri", 1), b); res.Status != Inconclusive {
			t.Errorf("%s: %s", name, res.Status)
		}
	}
}

// ---- what the caller expects ----------------------------------------------------

func TestAnEmptyReportIsAnError(t *testing.T) {
	a := focusRun("tauri", 1)
	order := []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}}
	traces := map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {focusRun("gouri", 1)}}}
	with := func(change func(*Expected)) *Expected { ex := expected(1); change(ex); return ex }
	if _, err := Build(expected(1), order, traces, rules(t, `[]`), nil); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]func() (*Report, error){
		"no traces":   func() (*Report, error) { return Build(expected(1), order, nil, rules(t, `[]`), nil) },
		"no scenario": func() (*Report, error) { return Build(expected(1), nil, traces, rules(t, `[]`), nil) },
		"no runs":     func() (*Report, error) { return Build(expected(0), order, nil, rules(t, `[]`), nil) },
		"no build": func() (*Report, error) {
			return Build(with(func(ex *Expected) { ex.Builds = nil }), order, traces, rules(t, `[]`), nil)
		},
		"the same build": func() (*Report, error) {
			return Build(with(func(ex *Expected) { ex.Builds["gouri"] = "tauri" }), order, traces, rules(t, `[]`), nil)
		},
		"nothing required": func() (*Report, error) {
			return Build(with(func(ex *Expected) { ex.Required = nil }), order, traces, rules(t, `[]`), nil)
		},
	} {
		if rep, err := try(); err == nil {
			t.Errorf("%s: %+v", name, rep.Counts)
		}
	}
}

// TestAllRecordingsAreOfTheExpectedBuild has two scenarios. Each is consistent
// in itself, so only the caller and the other scenario can tell.
func TestAllRecordingsAreOfTheExpectedBuild(t *testing.T) {
	status := func(shardOfSecond, shards int, change func(tauri, gouri *Trace)) [2]string {
		traces := map[string]map[string][]*Trace{}
		var order []Info
		for i, name := range []string{"s", "z"} {
			a, b := focusRun("tauri", 1), focusRun("gouri", 1)
			for _, x := range []*Trace{a, b} {
				x.Scenario, x.RunID = name, x.RunID+name
				for i := range x.Steps[:len(x.Steps)-1] {
					x.Steps[i].Screenshot = x.ScreenshotName(i, x.Steps[i].Name)
				}
			}
			shard := 1
			if i == 1 {
				shard = shardOfSecond
				change(a, b)
			}
			traces[name] = map[string][]*Trace{"tauri": {a}, "gouri": {b}}
			order = append(order, Info{Name: name, Title: name, Plan: planOf(a), Shard: shard})
		}
		ex := expected(1)
		ex.Shards = shards
		rep := build(t, ex, order, traces, rules(t, `[]`), nil)
		return [2]string{rep.Results[0].Status, rep.Results[1].Status}
	}
	other := func(what func(*Trace)) func(a, b *Trace) { return func(a, b *Trace) { what(a); what(b) } }
	for name, c := range map[string]struct {
		shard, shards int
		change        func(a, b *Trace)
		want          [2]string
	}{
		"one recording":                      {1, 1, other(func(*Trace) {}), [2]string{Same, Same}},
		"two shards, two recordings":         {2, 2, other(func(x *Trace) { x.Recording = "r2" }), [2]string{Same, Same}},
		"another build in one scenario":      {2, 2, other(func(x *Trace) { x.Recording, x.Build = "r2", x.Build+" old" }), [2]string{Same, Inconclusive}},
		"another recording in the same part": {1, 1, other(func(x *Trace) { x.Recording = "r2" }), [2]string{Inconclusive, Inconclusive}},
		"one recording for two parts":        {2, 2, other(func(*Trace) {}), [2]string{Inconclusive, Inconclusive}},
		"another system":                     {2, 2, other(func(x *Trace) { x.Recording, x.OS = "r2", "windows" }), [2]string{Same, Inconclusive}},
	} {
		if got := status(c.shard, c.shards, c.change); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAMissingScreenshotIsNoticed(t *testing.T) {
	a, b := focusRun("tauri", 1), focusRun("gouri", 1)
	ex := expected(1)
	ex.Screenshot = func(name string) error {
		if name == b.Steps[1].Screenshot {
			return os.ErrNotExist
		}
		return nil
	}
	rep := build(t, ex, []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}},
		map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {b}}}, rules(t, `[]`), nil)
	if res := rep.Results[0]; res.Status != Inconclusive || !strings.Contains(strings.Join(res.Reasons, ""), "screenshot") {
		t.Fatalf("got %+v", res)
	}
}

// TestLargeIntegersKeepEveryDigit goes through a file, as the report does.
func TestLargeIntegersKeepEveryDigit(t *testing.T) {
	read := func(runtime, number string) *Trace {
		x := launch(runtime, facts{"handle": json.Number(number)}, Event{Name: "seen", Data: facts{"id": json.Number(number)}})
		dir := t.TempDir()
		if err := x.Save(dir); err != nil {
			t.Fatal(err)
		}
		traces, err := LoadTraces(dir)
		if err != nil {
			t.Fatal(err)
		}
		return traces["s"][runtime][0]
	}
	for _, c := range []struct {
		a, b string
		want string
	}{
		{"9007199254740992", "9007199254740993", Different}, {"-9007199254740992", "-9007199254740993", Different},
		{"18446744073709551615", "18446744073709551614", Different}, {"9007199254740993", "9007199254740993", Same},
		{"1", "1.0", Same}, {"1000", "1e3", Same},
	} {
		res := statusOf(t, read("tauri", c.a), read("gouri", c.b))
		if res.Status != c.want || (c.want == Different && len(res.Diffs) != 2) {
			t.Errorf("%s and %s: %s %v", c.a, c.b, res.Status, res.Diffs)
		}
	}
	known := knowns(t, `[{"id":"M","os":"darwin","title":"another handle","match":[{"at":["s/launch"],"key":"handle","delta":0}]}]`)
	if got := known.find(Diff{Scenario: "s", Step: "launch", Key: "handle", Tauri: "9007199254740992", Gouri: "9007199254740993"}); got != "" {
		t.Error("an offset was computed from digits that were lost")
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
	if res := rep.Results[0]; res.Status != Inconclusive || len(res.Mixed) != 1 || len(problems(rep)) == 0 {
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

// TestVariantsThatRepeatAreNotStable: every run has an equal one, so none is an
// outlier, but Tauri still does two things.
func TestVariantsThatRepeatAreNotStable(t *testing.T) {
	runs := func(runtime string, values ...float64) []*Trace {
		var out []*Trace
		for i, v := range values {
			out = append(out, traceOf(runtime, i+1, step(LaunchStep, facts{"value": v})))
		}
		return out
	}
	for want, values := range map[string][]float64{
		"stable over 4 runs":                 {1, 1, 1, 1},
		"2 variants in 4 runs, at launch":    {1, 2, 2, 1},
		"1 value(s) differ in one of 4 runs": {1, 1, 2, 1},
		"**4 value(s) vary**":                {1, 2, 3, 4},
	} {
		if md := report(t, `[]`, `[]`, runs("tauri", values...), runs("gouri", 1, 1, 1, 1)).Markdown(); !strings.Contains(md, "| "+want+" |") {
			t.Errorf("%v: no %q in\n%s", values, want, md)
		}
	}
}

func TestTheReportNamesWhoseRunsItCounts(t *testing.T) {
	runs := func(runtime string, values ...float64) []*Trace {
		var out []*Trace
		for i, v := range values {
			out = append(out, traceOf(runtime, i+1, step(LaunchStep, facts{"value": v})))
		}
		return out
	}
	md := report(t, `[]`, `[]`, runs("tauri", 1, 1, 2), runs("gouri", 3, 1, 1)).Markdown()
	for _, table := range []string{
		"### Differences not yet tracked\n\n| Scenario | Step | What | Tauri | Gouri | Gouri runs that show it |\n| --- | --- | --- | --- | --- | --- |\n| s | launch | `value` | `1` | `3` | 1/3 |\n",
		"### Values that vary between Tauri runs\n\n| Scenario | Step | What | Other Tauri runs | Deviating Tauri run | Tauri runs that show it |\n| --- | --- | --- | --- | --- | --- |\n| s | launch | `value` | `1` | `2 (tauri run",
	} {
		if !strings.Contains(md, table) {
			t.Errorf("no table %q in\n%s", table, md)
		}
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
	if u := r.Unused([]string{"s/launch"}); len(u) != 0 {
		t.Fatalf("used rules reported unused: %v", u)
	}
}

func TestBurstKeepsPositionBothEndsAndRepetition(t *testing.T) {
	r := rules(t, `[{"id":"B","os":"*","at":["s/launch"],"keys":["page.resize"],"kind":"burst","max":4,`+reason+`}]`)
	size := func(w float64) Event { return Event{Name: "resize", Data: facts{"w": w}} }
	up := Event{Name: "mouseup"}
	ref := launch("tauri", nil, size(1), size(2), size(3), up)
	if d := diffs(r, ref, launch("gouri", nil, size(1), size(3), up)); len(d) != 0 {
		t.Fatalf("a shorter burst with the same ends was reported: %v", d)
	}
	for name, events := range map[string][]Event{
		"another start":                 {size(2), size(3), up},
		"a start far away":              {size(-9000), size(2), size(3), up},
		"a field only at the start":     {{Name: "resize", Data: facts{"w": 1.0, "defect": true}}, size(2), size(3), up},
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

// TestAnOptionalEventNeedsWhatFollowsIt: without a drop on either side nothing
// says that the button was still held.
func TestAnOptionalEventNeedsWhatFollowsIt(t *testing.T) {
	r := rules(t, `[{"id":"V","os":"*","at":["s/launch"],"keys":["page.drag-over"],"kind":"sequences","before":"drag-drop",
	 "sequences":[[],[{"name":"drag-over","data":{"x":145}}]],`+reason+`}]`)
	other, over := Event{Name: "other"}, Event{Name: "drag-over", Data: facts{"x": 145.0}}
	if d := diffs(r, launch("tauri", nil, other), launch("gouri", nil, other, over)); len(d) != 1 {
		t.Errorf("got %v", d)
	}
	if d := diffs(r, launch("tauri", nil, other, over), launch("gouri", nil, other)); len(d) != 1 {
		t.Errorf("the other way round: %v", d)
	}
}

func TestARuleIsOnlyUsedIfItAllowedSomething(t *testing.T) {
	r := rules(t, `[{"id":"V","os":"*","at":["s/launch"],"keys":["page.keyup"],"kind":"sequences","sequences":[[],[{"name":"keyup"}]],`+reason+`},
	 {"id":"W","os":"*","at":["other/launch"],"keys":["native.x"],"kind":"pair","tauri":1,"gouri":2,`+reason+`}]`)
	places := []string{"s/launch"}
	keyup, blur := Event{Name: "keyup"}, Event{Name: "blur"}
	diffs(r, launch("tauri", nil), launch("gouri", nil, blur))
	if u := r.Unused(places); !reflect.DeepEqual(u, []string{"V"}) {
		t.Errorf("without the event on either side: %v", u)
	}
	diffs(r, launch("tauri", nil, keyup), launch("gouri", nil, keyup, blur))
	if u := r.Unused(places); !reflect.DeepEqual(u, []string{"V"}) {
		t.Errorf("with the same events on both sides: %v", u)
	}
	diffs(r, launch("tauri", nil, keyup), launch("gouri", nil))
	if u := r.Unused(places); len(u) != 0 {
		t.Errorf("after it allowed a missing event: %v", u)
	}
	if u := r.Unused([]string{"other/launch"}); !reflect.DeepEqual(u, []string{"W"}) {
		t.Errorf("a rule for a step that was not compared: %v", u)
	}
}

func TestAWildcardStaysInItsPlace(t *testing.T) {
	r := rules(t, `[{"id":"C","os":"*","at":["*/launch"],"keys":["native.*.class","events.page*.move:x"],"kind":"tolerance","tolerance":1,`+reason+`}]`)
	rule := r.List[0]
	for key, want := range map[string]bool{
		"native.main.class": true, "native.second.class": true, "native.main.webviews[0].class": false, "native.main.icon.class": false,
		"native.menu>File.class": false, "events.page.move:x": true, "events.page.moved.move:x": false, "events.page:old.move:x": false,
	} {
		if rule.covers(key) != want {
			t.Errorf("%s: covered=%v", key, !want)
		}
	}
	if !rule.applies("s/launch") || rule.applies("s/other/launch") {
		t.Error("the place reaches too far or not far enough")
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
	with := func(value any) *Report {
		return report(t, `[]`, known, []*Trace{launch("tauri", facts{"value": 1.0})}, []*Trace{launch("gouri", facts{"value": value})})
	}
	rep := with(2.0)
	if len(problems(rep)) != 0 {
		t.Fatalf("a tracked difference failed the run: %v", problems(rep))
	}
	if rep.Results[0].Status != Different || !strings.Contains(rep.Markdown(), "| Scenario S | **different** |") {
		t.Fatalf("a tracked difference must still read different:\n%s", rep.Markdown())
	}
	if rep := with(3.0); len(problems(rep)) != 2 {
		t.Fatalf("a changed value must be new and the entry stale: %v", problems(rep))
	}
	if rep := with(1.0); len(problems(rep)) != 1 || len(rep.Stale) != 1 {
		t.Fatalf("a fixed difference must make its entry stale: %v", problems(rep))
	}
}

// TestANewValueNextToAKnownOneIsNew is the review's native.main.newDefect.
func TestANewValueNextToAKnownOneIsNew(t *testing.T) {
	known := `[{"id":"W30","os":"darwin","title":"unminimize restores the window","match":[{"at":["s/launch"],"key":"native.main.maximized","values":[["true","false"]]}]}]`
	rep := report(t, `[]`, known, []*Trace{launch("tauri", facts{"native.main.maximized": true})},
		[]*Trace{launch("gouri", facts{"native.main.maximized": false, "native.main.newDefect": true})})
	if res := rep.Results[0]; res.New != 1 || len(problems(rep)) != 1 {
		t.Fatalf("got %+v", res)
	}
}

// TestAKnownDifferenceCountsAsAWhole: Gouri's API lacks a method, which shows
// in three keys. The method that answers nothing at all is another defect.
func TestAKnownDifferenceCountsAsAWhole(t *testing.T) {
	known := `[{"id":"W01","os":"darwin","title":"the method theme is missing","match":[
	 {"at":["@all"],"key":"theme","values":[["\"light\"","(absent)"]]},
	 {"at":["@all"],"key":"theme.$kind","values":[["(absent)","\"no such method\""]]},
	 {"at":["@all"],"key":"theme.text","values":[["(absent)","\"\""]]},
	 {"at":["s/launch"],"key":"race","values":[["1","2"]],"flaky":true}]}]`
	marker := facts{"theme.$kind": "no such method", "theme.text": ""}
	for name, c := range map[string]struct {
		next facts
		new  int
	}{
		"missing method":     {marker, 0},
		"missing answer":     {nil, 1},
		"another value":      {facts{"theme": "cyan"}, 1},
		"another reason":     {facts{"theme.$kind": "error", "theme.text": ""}, 3},
		"a part of a marker": {facts{"theme.$kind": "no such method"}, 2},
	} {
		a := traceOf("tauri", 1, step(LaunchStep, facts{"theme": "light", "race": 1.0}), step("next", facts{"theme": "light"}))
		b := traceOf("gouri", 1, step(LaunchStep, marker, nil...), step("next", c.next))
		b.Steps[0].Facts["race"] = 1.0
		rep := report(t, `[]`, known, []*Trace{a}, []*Trace{b})
		if res := rep.Results[0]; res.New != c.new || (len(rep.Findings()) == 0) != (c.new == 0) {
			t.Errorf("%s: %d new, want %d: %v", name, res.New, c.new, rep.Findings())
		}
		for _, d := range rep.Results[0].Diffs {
			if d.Step == LaunchStep && d.Known != "W01" {
				t.Errorf("%s: the whole marker at launch is not tracked: %v", name, d)
			}
		}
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

// TestStalenessNeedsAMeasurement: a report of some scenarios says nothing about
// the entries of others.
func TestStalenessNeedsAMeasurement(t *testing.T) {
	known := `[{"id":"D","os":"darwin","title":"a difference and its places","match":[
	 {"at":["other/launch"],"key":"a","values":[["1","2"]]}, {"at":["other/launch"],"key":"b","values":[["1","2"]]},
	 {"at":["s/launch"],"key":"c","values":[["1","2"],["1","3"]]}]}]`
	stale := func(alive any) []string {
		a, b := launch("tauri", facts{"c": 1.0}), launch("gouri", facts{"c": 2.0})
		a.Steps[0].Facts["process.alive"] = alive
		return build(t, expected(1), []Info{{Name: "s", Title: "S", Plan: planOf(a), Shard: 1}},
			map[string]map[string][]*Trace{"s": {"tauri": {a}, "gouri": {b}}}, rules(t, `[]`), knowns(t, known)).Stale
	}
	value := "D: c with tauri=1 gouri=3"
	if got := stale(true); !reflect.DeepEqual(got, []string{value}) {
		t.Errorf("one of several scenarios: %v", got)
	}
	if got := stale(false); len(got) != 0 {
		t.Errorf("an inconclusive scenario: %v", got)
	}
}

func TestAKnownOffsetDoesNotCoverAnotherOne(t *testing.T) {
	known := knowns(t, `[{"id":"M","os":"darwin","title":"taller by the title bar","match":[{"at":["s/launch"],"key":"frame.height","delta":28}]}]`)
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
		"every step":          `{"at":["*"],"key":"native.main.x","values":[["1","2"]]}`,
		"a whole scenario":    `{"at":["s/*"],"key":"native.main.x","values":[["1","2"]]}`,
		"an unknown set":      `{"at":["s/launch","@all"],"key":"native.main.x","values":[["1","2"]]}`,
		"a scenario, no step": `{"at":["s"],"key":"native.main.x","values":[["1","2"]]}`,
	} {
		if _, err := ParseKnown([]byte(`{"differences":[{"id":"X","os":"darwin","title":"long enough title","match":[`+match+`]}]}`), "darwin"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCompatibilityDifferencesHaveTheirOwnSection(t *testing.T) {
	known := `[{"id":"M28","os":"darwin","title":"The page has another origin","compatibility":true,"match":[{"at":["s/launch"],"key":"page.main.dom.origin","values":[["\"tauri://localhost\"","\"gouri://localhost\""]]}]}]`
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
		data, err := os.ReadFile("../required.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseRequired(data, goos); err != nil {
			t.Error(err)
		}
		if data, err = os.ReadFile("../essential.json"); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseEssential(data, goos); err != nil {
			t.Error(err)
		}
		if data, err = os.ReadFile("../allowed.json"); err != nil {
			t.Fatal(err)
		}
		r, err := ParseRules(data, goos)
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
		if data, err = os.ReadFile("../known_differences.json"); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseKnown(data, goos); err != nil {
			t.Error(err)
		}
	}
}

// TestFlattenedMenuKeysMatchLists checks that every native fact key containing
// a colon in required.json or known_differences.json uses the quoted form that
// Flatten produces (for example native."menu:items", not native.menu:items).
func TestFlattenedMenuKeysMatchLists(t *testing.T) {
	out := facts{}
	Flatten("native", facts{"menu:items": "A | B", "menu>File:items": "Close"}, out)
	if _, ok := out[`native."menu:items"`]; !ok {
		t.Fatalf("Flatten did not quote menu:items: %v", out)
	}
	if _, ok := out[`native."menu>File:items"`]; !ok {
		t.Fatalf("Flatten did not quote menu>File:items: %v", out)
	}

	hasUnquotedColon := func(key string) bool {
		rest, ok := strings.CutPrefix(key, "native.")
		if !ok || strings.HasPrefix(rest, `"`) {
			return false
		}
		return strings.Contains(rest, ":")
	}

	data, err := os.ReadFile("../required.json")
	if err != nil {
		t.Fatal(err)
	}
	req, err := ParseRequired(data, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := req.Step[`native."menu:items"`]; !ok {
		t.Fatalf(`required.json darwin.step is missing native."menu:items"`)
	}
	for _, m := range []map[string]Spec{req.Step, req.Window, req.Page} {
		for k := range m {
			if hasUnquotedColon(k) {
				t.Errorf("required.json darwin has unquoted colon key %q", k)
			}
		}
	}

	data, err = os.ReadFile("../known_differences.json")
	if err != nil {
		t.Fatal(err)
	}
	known, err := ParseKnown(data, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	for _, kd := range known {
		for _, m := range kd.Match {
			if hasUnquotedColon(m.Key) {
				t.Errorf("known_differences.json %s has unquoted colon key %q", kd.ID, m.Key)
			}
		}
		if len(kd.Scenarios) == 0 || kd.Upstream == "" || kd.Ledger == "" || kd.Adoption == "" {
			t.Errorf("known_differences.json %s is missing scenarios/upstream/ledger/adoption metadata", kd.ID)
		}
	}
}

func TestCascadeRule(t *testing.T) {
	rulesJSON := []byte(`[{
		"id": "W01",
		"os": "windows",
		"at": ["launch/launch"],
		"keys": [
			"native.main.outer[0]", "native.main.outer[1]",
			"native.main.client[0]", "native.main.client[1]",
			"native.main.frame[0]", "native.main.frame[1]"
		],
		"kind": "cascade",
		"reason": "Windows CW_USEDEFAULT cascade with exact relative offsets only when position is unset."
	}]`)
	rules, err := ParseRules(rulesJSON, "windows")
	if err != nil {
		t.Fatal(err)
	}
	makeStep := func(ox, oy, cx, cy, fx, fy float64) view {
		return view{facts: facts{
			"native.main.outer[0]": ox, "native.main.outer[1]": oy,
			"native.main.client[0]": cx, "native.main.client[1]": cy,
			"native.main.frame[0]": fx, "native.main.frame[1]": fy,
		}}
	}
	allDiffs := func() []Diff {
		return []Diff{
			{Key: "native.main.outer[0]"}, {Key: "native.main.outer[1]"},
			{Key: "native.main.client[0]"}, {Key: "native.main.client[1]"},
			{Key: "native.main.frame[0]"}, {Key: "native.main.frame[1]"},
		}
	}

	// Valid cascade steps: 78,78 -> 104,89 and clamped 108,89 with identical relative offsets (+8,+31 and +7,0).
	if got := rules.dropObserved("launch/launch", makeStep(78, 78, 86, 109, 85, 78), makeStep(104, 89, 112, 120, 111, 89), allDiffs()); len(got) != 0 {
		t.Fatalf("expected cascade step to match, got %d remaining diffs: %+v", len(got), got)
	}
	if got := rules.dropObserved("launch/launch", makeStep(78, 78, 86, 109, 85, 78), makeStep(108, 89, 116, 120, 115, 89), allDiffs()); len(got) != 0 {
		t.Fatalf("expected clamped cascade step 108,89 to match, got %d remaining diffs: %+v", len(got), got)
	}
	// Centered position (54,24): 54 is not a multiple of 26 -> must NOT match.
	if got := rules.dropObserved("launch/launch", makeStep(78, 78, 86, 109, 85, 78), makeStep(54, 24, 62, 55, 61, 24), allDiffs()); len(got) != 6 {
		t.Fatalf("expected non-cascade centered position to stay flagged, got %d diffs", len(got))
	}
	// Relative offset off by 1px -> must NOT match.
	if got := rules.dropObserved("launch/launch", makeStep(78, 78, 86, 109, 85, 78), makeStep(104, 89, 113, 120, 111, 89), allDiffs()); len(got) != 6 {
		t.Fatalf("expected 1px client offset mismatch to stay flagged, got %d diffs", len(got))
	}
	// Scenario with app-set position (outside at) -> must NOT match.
	if got := rules.dropObserved("positioned/launch", makeStep(78, 78, 86, 109, 85, 78), makeStep(104, 89, 112, 120, 111, 89), allDiffs()); len(got) != 6 {
		t.Fatalf("expected app-set position scenario to stay exact, got %d diffs", len(got))
	}
	// Exact window size requirement: matching sizes pass, differing width/height stays flagged.
	sizedA := makeStep(78, 78, 86, 109, 85, 78)
	sizedA.facts["native.main.outer[2]"], sizedA.facts["native.main.outer[3]"] = float64(916), float64(679)
	sizedB := makeStep(104, 89, 112, 120, 111, 89)
	sizedB.facts["native.main.outer[2]"], sizedB.facts["native.main.outer[3]"] = float64(916), float64(679)
	if got := rules.dropObserved("launch/launch", sizedA, sizedB, allDiffs()); len(got) != 0 {
		t.Fatalf("expected cascade step with equal window size to match, got %d diffs", len(got))
	}
	sizedB.facts["native.main.outer[2]"] = float64(917)
	if got := rules.dropObserved("launch/launch", sizedA, sizedB, allDiffs()); len(got) != 6 {
		t.Fatalf("expected cascade step with mismatched window size to stay flagged, got %d diffs", len(got))
	}
}

func TestKnownDifferencesPortIsEmptyAndValid(t *testing.T) {
	data, err := os.ReadFile("../known_differences_port.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"darwin", "windows"} {
		list, err := ParseKnown(data, goos)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if len(list) != 0 {
			t.Fatalf("%s: expected empty gouri_port known differences list, got %d", goos, len(list))
		}
	}
}

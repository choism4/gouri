package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/e2e/parity/oracle"
)

func init() {
	settlePoll, gapLimit, exitLimit = 10*time.Millisecond, 100*time.Millisecond, 200*time.Millisecond
}

func TestWindowKey(t *testing.T) {
	for title, want := range map[string]string{
		"Parity App": "main", "Parity second": "second", "Parity hidden": "hidden", "": "", "drag source": "",
	} {
		if got := windowKey(title); got != want {
			t.Errorf("%q: got %q want %q", title, got, want)
		}
	}
}

// onEveryOS runs do as the report does for traces of each OS.
func onEveryOS(do func(goos string)) {
	savedMac, savedWin := mac, win
	defer func() { mac, win = savedMac, savedWin }()
	for _, goos := range []string{"darwin", "windows"} {
		mac, win = goos == "darwin", goos == "windows"
		do(goos)
	}
}

func TestScenarioShards(t *testing.T) {
	onEveryOS(func(goos string) {
		for i, s := range scenarios() {
			for _, count := range []int{1, 2, 3, 4} {
				want := i%count + 1
				if count == 3 && s.name == "drag-command" {
					want = 3
				}
				if goos == "darwin" && count == 3 && s.name == "dialog" {
					want = 1
				}
				if goos == "windows" && count == 3 {
					switch s.name {
					case "ime-compose":
						want = 1
					case "ime-candidate":
						want = 3
					case "dpi-two-displays":
						want = 4
					}
				}
				if got := scenarioShard(goos, s.name, i, count); got != want {
					t.Errorf("%s/%s: part %d of %d, want %d", goos, s.name, got, count, want)
				}
			}
		}
	})
}

func TestFullDragFitsMacWorkArea(t *testing.T) {
	onEveryOS(func(goos string) {
		if goos != "darwin" {
			return
		}
		const top = 31
		const right = 1024
		const bottom = top + 677
		p := startPosition()
		if p[1] < top {
			t.Errorf("placement above work area: %d", p[1])
		}
		for _, s := range scenarios() {
			if s.name != "drag-region" && s.name != "drag-command" {
				continue
			}
			w := s.configured()[0]
			width, height := w["width"].(int), w["height"].(int)
			if width < 760 || height < 530 {
				t.Errorf("%s: handle clipped at %dx%d", s.name, width, height)
			}
			if p[0]+width+80 > right || p[1]+height+60+28 > bottom {
				t.Errorf("%s: drag hits work area boundary", s.name)
			}
		}
	})
}

func TestShortCommandDrag(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			rec := recorded(t, goos, "drag-command", 3)
			args := []string{"-only", "^drag-command$", "-runs", "3"}
			if code, why := rec.report(args...); code != 0 {
				t.Fatalf("full gesture: %d: %.250s", code, why)
			}
			shorten := func(side string) {
				for _, x := range rec.traces {
					if x.Runtime != side {
						continue
					}
					for _, step := range x.Steps {
						if step.Name == "drag" {
							step.Facts["page.main.api.window.outerPosition.x"] = 89
						}
					}
				}
			}
			shorten("gouri")
			if code, why := rec.report(args...); code != exitFindings {
				t.Fatalf("only Gouri stopped short: %d: %.250s", code, why)
			}
			shorten("tauri")
			if code, why := rec.report(args...); code != exitInconclusive {
				t.Fatalf("reference also stopped short: %d: %.250s", code, why)
			}
		})
	}
}

// The report must still reject a dialog recording mixed in from another
// part, even when -only selects a subset of the original plan.
func TestDialogRecordingMatchesFirstMacShard(t *testing.T) {
	rec := recorded(t, "darwin", "launch", 3)
	dialog := recorded(t, "darwin", "dialog", 3)
	for _, x := range dialog.traces {
		x.RunID += "-dialog"
	}
	rec.traces = append(rec.traces, dialog.traces...)
	args := []string{"-shards", "3", "-only", "^(launch|dialog)$"}
	if code, why := rec.report(args...); code != 0 {
		t.Fatalf("same recording: %d: %s", code, why)
	}
	for _, x := range dialog.traces {
		x.Recording = "another"
	}
	if code, why := rec.report(args...); code != exitInconclusive {
		t.Fatalf("mixed recordings: %d: %s", code, why)
	}
}

func TestScenarioNamesAreUniqueOnEveryOS(t *testing.T) {
	onEveryOS(func(goos string) {
		seen := map[string]bool{}
		for _, s := range scenarios() {
			if s.name == "" || s.title == "" || s.do == nil || seen[s.name] {
				t.Errorf("%s: bad scenario %+v", goos, s)
			}
			seen[s.name] = true
		}
	})
}

// TestEveryScenarioHasAPlan runs every scenario without an app: the plan must
// not depend on one, and no step may be recorded twice under one name.
func TestEveryScenarioHasAPlan(t *testing.T) {
	onEveryOS(func(goos string) {
		for _, s := range scenarios() {
			var p []string
			for i, step := range plan(s) {
				p = append(p, step.Name)
				// A window that opens or an app that ends is said before the step.
				if i == 0 && len(step.Windows) != len(s.configured()) || step.Name == oracle.LaunchStep && step.Silent {
					t.Errorf("%s/%s: launches with %+v", goos, s.name, step)
				}
			}
			if p[0] != oracle.LaunchStep || p[len(p)-1] != oracle.EndStep {
				t.Errorf("%s/%s: %v", goos, s.name, p)
			}
			sorted := slices.Clone(p)
			slices.Sort(sorted)
			if len(slices.Compact(sorted)) != len(p) {
				t.Errorf("%s/%s: a step name is used twice: %v", goos, s.name, p)
			}
		}
	})
}

// TestTheListsNameRealSteps keeps the two lists from pointing at places that no
// longer exist, where they would silently match nothing.
func TestTheListsNameRealSteps(t *testing.T) {
	places := map[string][]string{} // by entry and place, the systems
	add := func(id, goos string, at []string) {
		for _, a := range at {
			key := id + " " + a
			places[key] = append(places[key], goos)
		}
	}
	var allowed []struct {
		ID, OS string
		At     []string
	}
	if err := json.Unmarshal(list(t, "allowed.json"), &allowed); err != nil {
		t.Fatal(err)
	}
	for _, e := range allowed {
		add(e.ID, e.OS, e.At)
	}
	for _, goos := range []string{"darwin", "windows"} {
		known, err := oracle.ParseKnown(list(t, "known_differences.json"), goos)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range known {
			for _, m := range k.Match {
				add(k.ID, goos, m.At)
			}
		}
	}
	onEveryOS(func(goos string) {
		var real []string
		for _, s := range scenarios() {
			for _, step := range plan(s) {
				real = append(real, s.name+"/"+step.Name)
			}
		}
		for key, systems := range places {
			_, at, _ := strings.Cut(key, " ")
			if at == "*" || !slices.Contains(systems, goos) {
				continue
			}
			re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(at), `\*`, "[^/]*") + "$")
			if !slices.ContainsFunc(real, re.MatchString) {
				t.Errorf("%s: no step for %s", goos, key)
			}
		}
	})
}

// TestARemovedStepIsNoticed compares the scenarios with the list beside them, so a
// step cannot vanish from a scenario, and with it from the plan and both recordings.
func TestARemovedStepIsNoticed(t *testing.T) {
	unknown := map[string]int{}
	onEveryOS(func(goos string) {
		essential, err := oracle.ParseEssential(list(t, "essential.json"), goos)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range scenarios() {
			var got, want []string
			for _, p := range plan(s) {
				got = append(got, p.Name)
			}
			for _, e := range essential[s.name] {
				want = append(want, e.Step)
			}
			if got = got[1 : len(got)-1]; !slices.Equal(got, want) {
				t.Errorf("%s/%s: the scenario has %v, essential.json %v", goos, s.name, got, want)
			}
			delete(essential, s.name)
		}
		for name := range essential {
			if unknown[name]++; unknown[name] == 2 {
				t.Errorf("essential.json knows %q, which is no scenario on any system", name)
			}
		}
	})
}

// ---- recording without an app -----------------------------------------------

// fakePage answers every command the way app.js does.
type fakePage struct{ app *app }

func (f fakePage) Write(line []byte) (int, error) {
	var c struct {
		ID int
		Op string
	}
	if err := json.Unmarshal(line, &c); err != nil {
		return 0, err
	}
	answer := `{}`
	if c.Op == "api" {
		answer = `{"observed":{"doc":"a","seq":0}}`
	}
	f.app.add(message{Kind: "reply", ID: c.ID, OK: true, Data: json.RawMessage(answer)})
	return len(line), nil
}
func (fakePage) Close() error { return nil }

func (a *app) add(m message) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = append(a.messages, m)
}

func pageEvent(doc string, seq int, event, data string) message {
	return message{Kind: "page", Label: "main", Doc: doc, Seq: seq, Event: event, Data: json.RawMessage(data)}
}

// fakeHands records nothing and fails where the test says so.
type fakeHands struct {
	osinput.Injector
	calls []string
	fail  string
}

func (f *fakeHands) did(what string) error {
	f.calls = append(f.calls, what)
	if what == f.fail {
		f.fail = ""
		return errors.New("injected failure")
	}
	return nil
}
func (f *fakeHands) Move(float64, float64) error                 { return f.did("move") }
func (f *fakeHands) Down(osinput.Button, float64, float64) error { return f.did("down") }
func (f *fakeHands) Up(osinput.Button, float64, float64) error   { return f.did("up") }
func (f *fakeHands) Drag(osinput.Button, float64, float64) error { return f.did("drag") }

func fakeRun(in *fakeHands) *run {
	a := &app{exited: make(chan struct{})}
	a.stdin = fakePage{a}
	a.state = func() (*nativeState, error) {
		return &nativeState{Windows: map[string]*nativeWindow{"main": {}}, Facts: map[string]any{"windowCount": 1}}, nil
	}
	a.capture = func(string) (image.Image, error) { return image.NewGray(image.Rect(0, 0, 1, 1)), nil }
	return &run{app: a, in: &hands{Injector: in}, trace: &oracle.Trace{}, undo: &undo{}}
}

func eventNames(s oracle.Step, stream string) []string {
	var out []string
	for _, e := range s.Streams[stream] {
		out = append(out, e.Name)
	}
	return out
}

// TestNoEventFallsBetweenSteps lets something happen in every place that used
// to be blind: during the action, while the state is read, during the
// screenshot, between two steps and after the last one.
func TestNoEventFallsBetweenSteps(t *testing.T) {
	r := fakeRun(&fakeHands{})
	seq := 0
	happen := func(name string) {
		seq++
		r.app.add(pageEvent("a", seq, name, `{}`))
	}
	r.app.capture = func(string) (image.Image, error) {
		happen("during the capture")
		return image.NewGray(image.Rect(0, 0, 1, 1)), nil
	}
	happen("before the first step")
	r.step("one", func() error { happen("during the action"); return nil })
	happen("between the steps")
	r.step("two", nil)
	happen("after the last action")
	r.step(oracle.EndStep, nil)
	r.app.add(pageEvent("a", seq+1, "the runner ends the app", `{}`))

	want := map[string][]string{
		"one":          {"before the first step", "during the action", "during the capture"},
		"two":          {"between the steps", "during the capture"},
		oracle.EndStep: {"after the last action"},
	}
	for _, s := range r.trace.Steps {
		if got := eventNames(s, "runtime:main"); !reflect.DeepEqual(got, want[s.Name]) || s.Problem != "" {
			t.Errorf("%s: got %q (%s), want %q", s.Name, got, s.Problem, want[s.Name])
		}
	}
	if !r.trace.Complete || len(r.trace.Steps) != 3 {
		t.Errorf("not complete: %+v", r.trace)
	}
}

// TestTheReleaseOfADragIsInsideItsStep: what the app does on mouse up belongs
// to the "-released" step.
func TestTheReleaseOfADragIsInsideItsStep(t *testing.T) {
	in := &fakeHands{}
	r := fakeRun(in)
	r.dragSteps("edge", func() (point, error) { return point{1, 1}, nil }, 10, 0)
	held, released := r.trace.Steps[0], r.trace.Steps[1]
	if slices.ContainsFunc(held.Inputs, func(s string) bool { return strings.Contains(s, " up ") }) {
		t.Errorf("released in the held step: %v", held.Inputs)
	}
	if len(released.Inputs) != 1 || !strings.Contains(released.Inputs[0], " up 0 11,1") {
		t.Errorf("the released step has the inputs %v", released.Inputs)
	}
}

// TestTheScaleChangeIsInsideItsStep is the DPI case: the change itself is what
// the app reacts to.
func TestTheScaleChangeIsInsideItsStep(t *testing.T) {
	r := fakeRun(&fakeHands{})
	r.step("activate", nil)
	r.step("scale-up", func() error {
		return r.scaleUp(func() (func() error, error) {
			r.app.add(pageEvent("a", 1, "tauri://scale-change", `{}`))
			return func() error { r.app.add(pageEvent("a", 2, "tauri://scale-change", `{}`)); return nil }, nil
		})
	})
	r.step("scale-back", r.undo.pop)
	for i, want := range [][]string{nil, {"tauri://scale-change"}, {"tauri://scale-change"}} {
		if got := eventNames(r.trace.Steps[i], "runtime:main"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", r.trace.Steps[i].Name, got)
		}
	}
}

func TestADragAtRestIsQuietAndAMovingOneIsNot(t *testing.T) {
	// The poll must be slower than the drag, also where a sleep takes 15 ms.
	defer func(old time.Duration) { settlePoll = old }(settlePoll)
	settlePoll = 60 * time.Millisecond
	for _, moving := range []bool{false, true} {
		r := fakeRun(&fakeHands{})
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for i := 1; ; i++ {
				data := `{"x":1}`
				if moving {
					data = `{"x":` + strings.Repeat("1", i%9+1) + `}`
				}
				r.app.add(pageEvent("a", i, "tauri://drag-over", data))
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		}()
		_, quiet := r.settle(900 * time.Millisecond)
		close(stop)
		<-done
		if quiet == moving {
			t.Errorf("moving=%v: quiet=%v", moving, quiet)
		}
	}
}

// TestWhatWasNotSeenIsNoEvidence: an app that never rests, a failed screenshot,
// an unreadable native state and lost page messages all mark their step.
func TestWhatWasNotSeenIsNoEvidence(t *testing.T) {
	r := fakeRun(&fakeHands{})
	n := 0
	r.app.state = func() (*nativeState, error) {
		n++
		return &nativeState{Facts: map[string]any{"n": n}}, nil
	}
	if _, quiet := r.settle(200 * time.Millisecond); quiet {
		t.Error("an app that keeps changing passed as quiet")
	}
	for name, change := range map[string]func(*app){
		"screen":       func(a *app) { a.capture = func(string) (image.Image, error) { return nil, errors.New("no access") } },
		"native state": func(a *app) { a.state = func() (*nativeState, error) { return nil, errors.New("no access") } },
		"lost":         func(a *app) { a.add(pageEvent("a", 1, "one", `{}`)); a.add(pageEvent("a", 3, "three", `{}`)) },
	} {
		r := fakeRun(&fakeHands{})
		change(r.app)
		r.step("launch", nil)
		if p := r.trace.Steps[0].Problem; !strings.Contains(p, name) {
			t.Errorf("%s: problem %q", name, p)
		}
	}
}

// TestOnlyTheAppCanCauseAFinding separates what the app did not do from what
// the harness could not do.
func TestOnlyTheAppCanCauseAFinding(t *testing.T) {
	for _, c := range []struct {
		err     error
		stopped bool
	}{{findingf("window %q does not exist", "second"), true}, {errNoAnswer, true}, {errors.New("the OS refused the input"), false}} {
		r := fakeRun(&fakeHands{})
		r.step("launch", func() error { return c.err })
		r.step("never", nil)
		r.step(oracle.EndStep, nil)
		if (r.trace.Stopped != "") != c.stopped || (r.trace.Steps[0].Problem == "") != c.stopped || r.trace.Complete || len(r.trace.Steps) != 1 {
			t.Errorf("%v: stopped %q, problem %q, %d steps", c.err, r.trace.Stopped, r.trace.Steps[0].Problem, len(r.trace.Steps))
		}
	}
}

// ---- observers --------------------------------------------------------------

// TestStreamsKeepEachObserversOrder feeds messages in the order IPC delivered
// them and expects the order the page saw.
func TestStreamsKeepEachObserversOrder(t *testing.T) {
	a := &app{
		messages: []message{
			pageEvent("a", 1, "before the cut", `{}`),
			pageEvent("a", 3, "dom:blur", `{}`),
			{Kind: "host", Event: "started", Data: json.RawMessage(`{"pid":7}`)},
			{Kind: "reply", ID: 1},
			pageEvent("a", 4, "tauri://focus", `{}`),
			pageEvent("a", 2, "tauri://move", `{"payload":{"x":1}}`),
		},
		cutMessages: 1,
		native:      []nativeEvent{{Name: "show@main"}},
	}
	got, order, problem := a.cut(false)
	empty := map[string]any{"$": map[string]any{}}
	want := map[string][]oracle.Event{
		"runtime:main": {{Name: "tauri://move", Data: map[string]any{"payload.x": 1.0}}, {Name: "tauri://focus", Data: empty}},
		"dom:main":     {{Name: "blur", Data: empty}},
		"host":         {{Name: "started", Data: map[string]any{}}},
		"native":       {{Name: "show@main", Data: map[string]any{}}},
	}
	if !reflect.DeepEqual(got, want) || problem != "" {
		t.Fatalf("got  %v\nwant %v (%s)", got, want, problem)
	}
	if want := []string{"tauri://move", "dom:blur", "tauri://focus"}; !reflect.DeepEqual(order["main"], want) {
		t.Errorf("the page's own order is %v, want %v", order["main"], want)
	}
	if again, _, _ := a.cut(true); len(again) != 0 {
		t.Errorf("a second cut returned %v", again)
	}
}

// TestAReloadStartsANewSequence: the numbering restarts, and the order before
// and after the reload must survive that.
func TestAReloadStartsANewSequence(t *testing.T) {
	a := &app{messages: []message{
		pageEvent("old", 1, "ready", `{}`), pageEvent("old", 2, "dom:keydown", `{}`), pageEvent("old", 3, "dom:pagehide", `{}`),
		pageEvent("new", 2, "dom:keyup", `{}`), pageEvent("new", 1, "ready", `{}`),
	}, cutMessages: 1}
	got, order, problem := a.cut(false)
	names := func(stream string) (out []string) {
		for _, e := range got[stream] {
			out = append(out, e.Name)
		}
		return out
	}
	if want := []string{"keydown", "pagehide", "(new document)", "keyup"}; !reflect.DeepEqual(names("dom:main"), want) || problem != "" {
		t.Errorf("got %v (%s)", names("dom:main"), problem)
	}
	if want := []string{"(new document)", "ready"}; !reflect.DeepEqual(names("runtime:main"), want) {
		t.Errorf("got %v", names("runtime:main"))
	}
	if want := []string{"dom:keydown", "dom:pagehide", "(new document)", "ready", "dom:keyup"}; !reflect.DeepEqual(order["main"], want) {
		t.Errorf("got %v", order["main"])
	}
}

func TestOnlyATrueRepetitionIsDropped(t *testing.T) {
	a := &app{messages: []message{pageEvent("a", 1, "dom:keyup", `{"key":"a"}`), pageEvent("a", 1, "dom:keyup", `{"key":"a"}`)}}
	if got, _, problem := a.cut(false); len(got["dom:main"]) != 1 || problem != "" {
		t.Errorf("a resent message: %v (%s)", got, problem)
	}
	a = &app{messages: []message{pageEvent("a", 1, "dom:keyup", `{"key":"a"}`), pageEvent("a", 1, "dom:keyup", `{"key":"b"}`)}}
	if _, _, problem := a.cut(false); problem == "" {
		t.Error("two different observations with one number were taken for one")
	}
}

// TestARepetitionInALaterStepIsDropped: the page sent an observation again
// after the step that already has it.
func TestARepetitionInALaterStepIsDropped(t *testing.T) {
	first := pageEvent("a", 1, "dom:keyup", `{"key":"a"}`)
	a := &app{messages: []message{first}}
	if got, _, _ := a.cut(false); len(got["dom:main"]) != 1 {
		t.Fatalf("got %v", got)
	}
	a.add(first)
	if got, order, problem := a.cut(false); len(got) != 0 || len(order) != 0 || problem != "" {
		t.Errorf("shown a second time: %v %v (%s)", got, order, problem)
	}
	a.add(pageEvent("a", 1, "dom:keyup", `{"key":"b"}`))
	if _, _, problem := a.cut(false); problem == "" {
		t.Error("another observation with an old number was dropped without a word")
	}
	a.add(pageEvent("b", 1, "dom:keyup", `{"key":"a"}`))
	if got, _, problem := a.cut(true); len(got["dom:main"]) != 2 || problem != "" {
		t.Errorf("the same number in a new document: %v (%s)", got, problem)
	}
}

// TestALostLastEventIsNoticed: it leaves no gap in the numbering, so the page
// has to say how far it had counted.
func TestALostLastEventIsNoticed(t *testing.T) {
	a := &app{messages: []message{pageEvent("a", 1, "ready", `{}`)}}
	if err := a.promise("main", map[string]any{"observed": map[string]any{"doc": "a", "seq": 2.0}}); err != nil {
		t.Fatal(err)
	}
	if _, _, problem := a.cut(false); !strings.Contains(problem, "1 observation(s)") {
		t.Errorf("problem %q", problem)
	}
	a.add(pageEvent("a", 2, "late", `{}`))
	if got, _, problem := a.cut(false); problem != "" || len(got["runtime:main"]) != 1 {
		t.Errorf("after it came: %v (%s)", got, problem)
	}
	if err := a.promise("main", map[string]any{}); err == nil {
		t.Error("a page that says nothing was accepted")
	}
	// The count is for the harness and must not reach the trace.
	r := fakeRun(&fakeHands{})
	r.step("launch", nil)
	for k := range r.trace.Steps[0].Facts {
		if strings.Contains(k, "observed") {
			t.Errorf("the trace has %s", k)
		}
	}
}

func TestDamagedOutputIsNoEvidence(t *testing.T) {
	a := &app{}
	a.receive([]byte("a line some library prints"))
	a.receive([]byte(`{"kind":"page","label":"main","doc":"a","seq":1,"event":"ready"}`))
	if _, _, problem := a.cut(false); problem != "" {
		t.Errorf("problem %q", problem)
	}
	a.receive([]byte(`{"kind":"page","label":"main","doc":"a","se`))
	if _, _, problem := a.cut(false); !strings.Contains(problem, "unreadable") {
		t.Errorf("a message that was cut off: %q", problem)
	}
	if _, _, problem := a.cut(true); problem != "" {
		t.Errorf("reported twice: %q", problem)
	}
}

func TestLargeIntegersReachTheTrace(t *testing.T) {
	a := &app{messages: []message{pageEvent("a", 1, "one", `{"v":9007199254740993}`)}, native: []nativeEvent{{Name: "n", Data: map[string]any{"v": int64(9007199254740993)}}}}
	got, _, _ := a.cut(false)
	for _, stream := range []string{"runtime:main", "native"} {
		if v := got[stream][0].Data["v"]; v != json.Number("9007199254740993") {
			t.Errorf("%s: %v", stream, v)
		}
	}
	if v := decoded(map[string]any{"v": uint64(1<<64 - 1)}).(map[string]any)["v"]; v != json.Number("18446744073709551615") {
		t.Errorf("a fact: %v", v)
	}
}

func TestTypesReachTheTrace(t *testing.T) {
	a := &app{messages: []message{
		pageEvent("a", 1, "one", `{"v":null}`), pageEvent("a", 2, "two", `{"v":"null"}`), pageEvent("a", 3, "three", `[]`), pageEvent("a", 4, "four", `null`),
	}}
	got, _, _ := a.cut(false)
	want := []map[string]any{{"v": nil}, {"v": "null"}, {"$": []any{}}, {"$": nil}}
	for i, e := range got["runtime:main"] {
		if !reflect.DeepEqual(e.Data, want[i]) {
			t.Errorf("%s: got %#v", e.Name, e.Data)
		}
	}
}

func TestTheClipboardSentinelHasOneNameInEveryRun(t *testing.T) {
	a := &app{aliases: strings.NewReplacer("parity-clipboard-xyz", "<clipboard sentinel>")}
	got := a.tidy(map[string]any{"text": "abcparity-clipboard-xyz", "list": []any{"parity-clipboard-xyz", 1.0}})
	if want := map[string]any{"text": "abc<clipboard sentinel>", "list": []any{"<clipboard sentinel>", 1.0}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

// ---- the machine ----------------------------------------------------------------

func TestOnlyAHostedRunnerOrAnExplicitYesIsDriven(t *testing.T) {
	for name, c := range map[string]struct {
		env map[string]string
		ok  bool
	}{
		"nothing set":             {nil, false},
		"an inherited variable":   {map[string]string{"GOURI_GUI_TESTS": "1"}, false},
		"some CI":                 {map[string]string{"GOURI_GUI_TESTS": "1", "CI": "true", "GITHUB_ACTIONS": "true"}, false},
		"a self-hosted runner":    {map[string]string{"GOURI_GUI_TESTS": "1", "GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "self-hosted"}, false},
		"a hosted runner":         {map[string]string{"GOURI_GUI_TESTS": "1", "GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted"}, true},
		"hosted, but not enabled": {map[string]string{"GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted"}, false},
		"an explicit yes":         {map[string]string{"GOURI_GUI_TESTS": "1", driveEnv: "yes"}, true},
		"only the explicit yes":   {map[string]string{driveEnv: "yes"}, false},
	} {
		if err := mayDrive(func(k string) string { return c.env[k] }); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestTheRecorderAsksBeforeItTouchesAnything runs the real command line: the
// refusal must come before the output directory is even created.
func TestRecordOrder(t *testing.T) {
	for _, first := range []bool{false, true} {
		o := options{gouriFirst: first}
		expected := [2]string{"tauri", "gouri"}
		if first {
			expected = [2]string{"gouri", "tauri"}
		}
		for n := 1; n <= 8; n++ {
			if got := o.recordOrder(n); got != expected {
				t.Fatalf("first=%t, recording %d got %v, want %v", first, n, got, expected)
			}
			expected[0], expected[1] = expected[1], expected[0]
		}
	}
}

func TestTheRecorderAsksBeforeItTouchesAnything(t *testing.T) {
	t.Setenv("GOURI_GUI_TESTS", "1")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv(driveEnv, "")
	out := t.TempDir() + "/out"
	err := recordAll([]string{"-tauri", "a", "-gouri", "b", "-out", out})
	if err == nil || !strings.Contains(err.Error(), driveEnv) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the recorder had already begun")
	}
}

func TestTheScaleIsRestoredWhateverHappens(t *testing.T) {
	scale, failures := 1, 0
	change := func(err error) func() (func() error, error) {
		return func() (func() error, error) {
			scale = 2
			return func() error {
				if failures > 0 {
					failures--
					return errors.New("the driver refused")
				}
				scale = 1
				return nil
			}, err
		}
	}
	end := func(r *run) (err error) { restoreAll(r.in, r.undo, &err); return err }

	// The step after the change fails.
	r := fakeRun(&fakeHands{})
	r.step("scale-up", func() error { return r.scaleUp(change(nil)) })
	r.step("broken", func() error { return errNoAnswer })
	r.step("scale-back", r.undo.pop)
	if scale != 2 {
		t.Fatal("the fixture does not skip the step")
	}
	if err := end(r); err != nil || scale != 1 {
		t.Errorf("after a failed step: scale %d, %v", scale, err)
	}
	// The change reports an error but took effect.
	r = fakeRun(&fakeHands{})
	r.step("scale-up", func() error { return r.scaleUp(change(errors.New("timeout"))) })
	if err := end(r); err != nil || scale != 1 {
		t.Errorf("after a failed change: scale %d, %v", scale, err)
	}
	// The first restoration fails: the step is no evidence, the end tries again.
	r, failures = fakeRun(&fakeHands{}), 1
	r.step("scale-up", func() error { return r.scaleUp(change(nil)) })
	r.step("scale-back", r.undo.pop)
	if r.trace.Steps[1].Problem == "" {
		t.Error("a failed restoration is no problem")
	}
	if err := end(r); err != nil || scale != 1 {
		t.Errorf("on the second attempt: scale %d, %v", scale, err)
	}
	// It cannot be restored: the job must fail.
	r, failures = fakeRun(&fakeHands{}), 9
	r.step("scale-up", func() error { return r.scaleUp(change(nil)) })
	if err := end(r); !errors.As(err, new(notRestored)) {
		t.Errorf("a display left at another scale: %v", err)
	}
}

func TestAnActivationFailureNeverChangesTheScale(t *testing.T) {
	r := fakeRun(&fakeHands{})
	r.halted = true
	dpi(r) // would call the real changeScale
	if len(r.undo.list) != 0 || len(r.trace.Steps) != 0 {
		t.Error("the scale was changed after a failed step")
	}
}

func TestAHeldButtonIsReleasedOnEveryPath(t *testing.T) {
	for _, fail := range []string{"down", "drag", "up"} {
		in := &fakeHands{fail: fail}
		r := fakeRun(in)
		r.dragSteps("edge", func() (point, error) { return point{1, 1}, nil }, 10, 0)
		var err error
		restoreAll(r.in, r.undo, &err)
		if len(r.in.held) != 0 || in.calls[len(in.calls)-1] != "up" || err != nil {
			t.Errorf("failure of %s: still held %v, calls %v, %v", fail, r.in.held, in.calls, err)
		}
	}
	in := &fakeHands{}
	h := &hands{Injector: in}
	_ = h.Down(osinput.Left, 1, 1)
	in.fail = "up"
	var err error
	if restoreAll(h, &undo{}, &err); !errors.As(err, new(notRestored)) {
		t.Errorf("a button that stays down: %v", err)
	}
}

func TestTheScriptLeavesTheMachineToTheRunner(t *testing.T) {
	script, err := os.ReadFile("../../../scripts/parity.sh")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(script, []byte("defaults write")) {
		t.Error("scripts/parity.sh changes macOS defaults before the runner has checked the machine")
	}
}

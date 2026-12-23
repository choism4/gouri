package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

const testCommit = "0123456789abcdef"

// recording is a directory as `record` leaves it, with complete traces of real
// scenarios: every observation required.json names, and the screenshots.
type recording struct {
	t      *testing.T
	dir    string
	goos   string
	traces []*oracle.Trace
	known  string // known_differences.json
}

func recorded(t *testing.T, goos, name string, runs int) *recording {
	t.Helper()
	required, err := oracle.ParseRequired(list(t, "required.json"), goos)
	if err != nil {
		t.Fatal(err)
	}
	essential, err := oracle.ParseEssential(list(t, "essential.json"), goos)
	if err != nil {
		t.Fatal(err)
	}
	savedMac, savedWin := mac, win
	t.Cleanup(func() { mac, win = savedMac, savedWin })
	mac, win = goos == "darwin", goos == "windows"
	all := scenarios()
	s := all[slices.IndexFunc(all, func(s scenario) bool { return s.name == name })]
	effects := essential[name]
	rec := &recording{t: t, dir: t.TempDir(), goos: goos, known: `{"differences":[]}`}
	for _, side := range []string{"tauri", "gouri"} {
		for n := 1; n <= runs; n++ {
			x := &oracle.Trace{Format: oracle.FormatVersion, Runtime: side, OS: goos, Scenario: name, Run: n,
				RunID: fmt.Sprint(side, n), Recording: "r", Build: side + " hash", Complete: true}
			for i, p := range plan(s) {
				step := oracle.Step{Name: p.Name, Silent: p.Silent, Streams: map[string][]oracle.Event{},
					Facts: map[string]any{"action": "ok", "process.alive": len(p.Windows) > 0}}
				switch {
				case len(p.Windows) == 0:
					step.Facts["process.exitCode"], step.Facts["process.crash"] = *p.ExitCode, ""
				case p.Name != oracle.EndStep:
					step.Screenshot = x.ScreenshotName(i, p.Name)
					for _, w := range p.Windows {
						for _, specs := range []map[string]oracle.Spec{required.Step, required.Window, required.Page} {
							for k, spec := range specs {
								step.Facts[strings.ReplaceAll(k, "<window>", w)] = sample(spec)
							}
						}
						for _, e := range required.Launch {
							stream, event, _ := strings.Cut(strings.ReplaceAll(e, "<window>", w), ".")
							step.Streams[stream] = append(step.Streams[stream], oracle.Event{Name: event})
						}
					}
				}
				if i > 0 && i <= len(effects) {
					does(&step, effects[i-1])
				}
				x.Steps = append(x.Steps, step)
			}
			rec.traces = append(rec.traces, x)
		}
	}
	return rec
}

func list(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sample(spec oracle.Spec) any {
	if spec.Any != nil {
		return spec.Any[0]
	}
	return map[string]any{"number": 1, "string": "seen", "bool": true}[spec.Type]
}

// does gives a step the effect it has on Tauri.
func does(s *oracle.Step, effect oracle.Effect) {
	for k, v := range effect.Facts {
		if s.Facts[k] = v; v == oracle.Absent {
			delete(s.Facts, k)
		}
	}
	for _, e := range effect.Events {
		stream, name, _ := strings.Cut(e, ".")
		s.Streams[stream] = append(s.Streams[stream], oracle.Event{Name: name})
	}
	for i, input := range effect.Inputs {
		s.Inputs = append(s.Inputs, recordedAs(i, input))
	}
}

// recordedAs is the line the recorder writes for a gesture (hands.go).
func recordedAs(millis int, gesture string) string {
	verb, rest, _ := strings.Cut(gesture, " ")
	switch verb {
	case "move":
		gesture = "move 420.5,-31"
	case "down", "drag", "up":
		gesture += " 420.5,300"
	case "click":
		button, count, _ := strings.Cut(rest, " ")
		gesture = fmt.Sprintf("click %s 420.5,300 %s", button, count)
	}
	return fmt.Sprintf("%d %s", millis, gesture)
}

// report writes everything and runs the real command.
func (rec *recording) report(args ...string) (int, string) {
	rec.t.Helper()
	var shot bytes.Buffer
	if err := png.Encode(&shot, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		rec.t.Fatal(err)
	}
	for _, x := range rec.traces {
		if err := x.Save(rec.dir); err != nil {
			rec.t.Fatal(err)
		}
		for _, s := range x.Steps {
			if s.Screenshot != "" {
				file := filepath.Join(rec.dir, s.Screenshot)
				if have, err := os.Stat(file); err == nil && have.Size() == int64(shot.Len()) {
					continue // from the report before
				}
				if err := os.WriteFile(file, shot.Bytes(), 0o600); err != nil {
					rec.t.Fatal(err)
				}
			}
		}
	}
	lists := rec.t.TempDir()
	for _, name := range []string{"allowed.json", "required.json", "essential.json"} {
		if err := os.WriteFile(filepath.Join(lists, name), list(rec.t, name), 0o600); err != nil {
			rec.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(lists, "known_differences.json"), []byte(rec.known), 0o600); err != nil {
		rec.t.Fatal(err)
	}
	builds := filepath.Join(lists, "builds.json")
	data, _ := json.Marshal(manifest{Commit: testCommit, OS: rec.goos, Builds: map[string]string{"tauri": "tauri hash", "gouri": "gouri hash", "mutant": "mutant hash"}})
	if err := os.WriteFile(builds, data, 0o600); err != nil {
		rec.t.Fatal(err)
	}
	code, err := report(append([]string{"-in", rec.dir, "-lists", lists, "-builds", builds, "-commit", testCommit, "-os", rec.goos,
		"-md", filepath.Join(lists, "report.md")}, args...))
	text := ""
	if err != nil {
		text = err.Error()
	}
	return code, text
}

func (rec *recording) of(runtime string) (out []*oracle.Trace) {
	for _, x := range rec.traces {
		if x.Runtime == runtime {
			out = append(out, x)
		}
	}
	return out
}

func TestExitCodesOfTheReport(t *testing.T) {
	launch := func(t *testing.T) *recording { return recorded(t, "windows", "launch", 3) }
	only := []string{"-only", "^launch$"}
	for name, c := range map[string]struct {
		make func(t *testing.T) *recording
		args []string
		want int
	}{
		"complete and same": {launch, only, 0},
		"a new difference": {func(t *testing.T) *recording {
			rec := launch(t)
			for _, x := range rec.of("gouri") {
				x.Steps[0].Facts["abc"] = 1
			}
			return rec
		}, only, exitFindings},
		"a run is missing": {func(t *testing.T) *recording {
			rec := launch(t)
			rec.traces = rec.traces[1:]
			return rec
		}, only, exitInconclusive},
		"scenarios that were not recorded": {launch, nil, exitInconclusive},
		"the expected difference and a scenario without evidence": {func(t *testing.T) *recording {
			rec, focus := launch(t), recorded(t, "windows", "focus", 3)
			for _, x := range rec.of("gouri") {
				x.Steps[0].Facts["abc"] = 1
			}
			for _, x := range focus.traces {
				x.RunID += "focus"
			}
			rec.traces = append(rec.traces, focus.traces[1:]...)
			return rec
		}, []string{"-only", "^(launch|focus)$", "-expect", "abc"}, exitInconclusive},
		"the expected difference, everything there": {func(t *testing.T) *recording {
			rec := launch(t)
			for _, x := range rec.of("gouri") {
				x.Steps[0].Facts["abc"] = 1
			}
			return rec
		}, append([]string{"-expect", "abc"}, only...), 0},
		"an expected difference that is not there": {launch, append([]string{"-expect", "abc"}, only...), exitFindings},
		"blocked on macOS": {func(t *testing.T) *recording {
			rec := recorded(t, "darwin", "dpi", 1)
			rec.traces = rec.traces[:1]
			rec.traces[0].Blocked, rec.traces[0].Steps, rec.traces[0].Complete = "a single display", nil, false
			return rec
		}, []string{"-only", "^dpi$"}, exitBlocked},
		"blocked in mutant mode": {func(t *testing.T) *recording {
			rec := recorded(t, "darwin", "dpi", 1)
			rec.traces = rec.traces[:1]
			rec.traces[0].Blocked, rec.traces[0].Steps, rec.traces[0].Complete = "a single display", nil, false
			return rec
		}, []string{"-only", "^dpi$", "-expect", "abc"}, exitFindings | exitBlocked},
		"no runs asked for":          {launch, append([]string{"-runs", "0"}, only...), noReport},
		"no scenario selected":       {launch, []string{"-only", "^not-a-scenario$"}, noReport},
		"an empty directory":         {func(t *testing.T) *recording { rec := launch(t); rec.traces = nil; return rec }, only, noReport},
		"an empty directory, 0 runs": {func(t *testing.T) *recording { rec := launch(t); rec.traces = nil; return rec }, append([]string{"-runs", "0"}, only...), noReport},
		"another commit":             {launch, append([]string{"-commit", "fedcba"}, only...), noReport},
		"no commit":                  {launch, append([]string{"-commit", ""}, only...), noReport},
		"another build":              {launch, append([]string{"-subject", "mutant"}, only...), exitInconclusive},
		"a build nobody made":        {launch, append([]string{"-subject", "nothing"}, only...), noReport},
		"a scenario nobody knows": {func(t *testing.T) *recording {
			rec := launch(t)
			x := *rec.traces[0]
			x.Scenario = "launch-old"
			x.Steps = nil
			rec.traces = append(rec.traces, &x)
			return rec
		}, only, noReport},
	} {
		t.Run(name, func(t *testing.T) {
			if got, why := c.make(t).report(c.args...); got != c.want {
				t.Errorf("exit code %d, want %d: %.300s", got, c.want, why)
			}
		})
	}
}

// TestTheReviewedCasesAreNotSame are recordings that once gave exit code 0.
func TestTheReviewedCasesAreNotSame(t *testing.T) {
	both := func(name string, change func(*oracle.Trace)) func(t *testing.T) *recording {
		return func(t *testing.T) *recording {
			rec := recorded(t, "windows", name, 1)
			for _, x := range rec.traces {
				change(x)
			}
			return rec
		}
	}
	without := func(x *oracle.Trace, step string) {
		x.Steps = slices.DeleteFunc(x.Steps, func(s oracle.Step) bool { return s.Name == step })
		for i := range x.Steps {
			if x.Steps[i].Screenshot != "" {
				x.Steps[i].Screenshot = x.ScreenshotName(i, x.Steps[i].Name)
			}
		}
	}
	for name, c := range map[string]struct {
		scenario string
		change   func(*oracle.Trace)
	}{
		"every fact of the launch is null": {"launch", func(x *oracle.Trace) {
			for k := range x.Steps[0].Facts {
				if k != "action" && k != "process.alive" {
					x.Steps[0].Facts[k] = nil
				}
			}
		}},
		"only native.read is null": {"launch", func(x *oracle.Trace) { x.Steps[0].Facts["native.read"] = nil }},
		"exit code 1 at the last close": {"last-close", func(x *oracle.Trace) {
			for i := range x.Steps {
				if x.Steps[i].Facts["process.exitCode"] != nil {
					x.Steps[i].Facts["process.exitCode"] = 1
				}
			}
		}},
		"nothing says who closed the window": {"last-close", func(x *oracle.Trace) {
			for i := range x.Steps {
				delete(x.Steps[i].Streams, "host")
				if i == 0 {
					x.Steps[i].Streams["host"] = []oracle.Event{{Name: "started"}}
				}
			}
		}},
		"the copy did nothing": {"accel-edit", func(x *oracle.Trace) {
			for i := range x.Steps {
				if x.Steps[i].Name == "copy" {
					x.Steps[i].Streams, x.Steps[i].Inputs = nil, nil
				}
			}
		}},
		"the copy step is gone": {"accel-edit", func(x *oracle.Trace) { without(x, "copy") }},
	} {
		t.Run(name, func(t *testing.T) {
			args := []string{"-only", "^" + c.scenario + "$", "-runs", "1"}
			if code, why := both(c.scenario, func(*oracle.Trace) {})(t).report(args...); code != 0 {
				t.Fatalf("unchanged: exit code %d: %s", code, why)
			}
			if code, why := both(c.scenario, c.change)(t).report(args...); code != exitInconclusive {
				t.Errorf("exit code %d: %.300s", code, why)
			}
		})
	}
}

// TestAMissingThemeIsNotTheKnownMissingMethod uses the committed entry W01.
func TestAMissingThemeIsNotTheKnownMissingMethod(t *testing.T) {
	var file struct {
		Places      json.RawMessage   `json:"places"`
		Differences []json.RawMessage `json:"differences"`
	}
	if err := json.Unmarshal(list(t, "known_differences.json"), &file); err != nil {
		t.Fatal(err)
	}
	var w01 json.RawMessage
	for _, d := range file.Differences {
		if strings.Contains(string(d), `"W01"`) {
			w01 = d
		}
	}
	if w01 == nil {
		t.Skip("W01 is fixed; TestAKnownDifferenceCountsAsAWhole covers the rule")
	}
	const theme = "page.main.api.window.theme"
	method := func(f map[string]any) {
		delete(f, theme)
		f[theme+".$kind"], f[theme+".text"] = "no such method", ""
	}
	nothing := func(f map[string]any) { delete(f, theme) }
	cyan := func(f map[string]any) { f[theme] = "cyan" }
	type runs [3]func(map[string]any)
	for name, c := range map[string]struct {
		runs runs
		want int
	}{
		"the missing method":           {runs{method, method, method}, 0},
		"no answer in run 1":           {runs{nothing, method, method}, exitFindings},
		"no answer in run 2":           {runs{method, nothing, method}, exitFindings},
		"no answer in run 3":           {runs{method, method, nothing}, exitFindings},
		"no answer in runs 1 and 2":    {runs{nothing, nothing, method}, exitFindings},
		"no answer in runs 1 and 3":    {runs{nothing, method, nothing}, exitFindings},
		"no answer in runs 2 and 3":    {runs{method, nothing, nothing}, exitFindings},
		"no answer at all":             {runs{nothing, nothing, nothing}, exitFindings},
		"another theme":                {runs{cyan, cyan, cyan}, exitFindings},
		"another theme in run 3 alone": {runs{method, method, cyan}, exitFindings},
	} {
		t.Run(name, func(t *testing.T) {
			rec := recorded(t, "windows", "launch", 3)
			rec.known = fmt.Sprintf(`{"places":%s,"differences":[%s]}`, file.Places, w01)
			for i, x := range rec.of("gouri") {
				c.runs[i](x.Steps[0].Facts)
			}
			if code, why := rec.report("-only", "^launch$"); code != c.want {
				t.Errorf("exit code %d, want %d: %.300s", code, c.want, why)
			}
		})
	}
}

// TestTheInputIsProvenInEveryRun changes nothing but the record of what was
// injected in the copy step, in one run after the other on each side. Every
// observation stays equal, so only that record can tell.
func TestTheInputIsProvenInEveryRun(t *testing.T) {
	args := []string{"-only", "^accel-edit$"}
	for name, c := range map[string]struct {
		inputs []string
		want   int
	}{
		"the copy at another time":     {[]string{"977 chord c mod 2"}, 0},
		"nothing":                      {nil, exitInconclusive},
		"a paste":                      {[]string{"1 chord v mod 2"}, exitInconclusive},
		"a paste as well":              {[]string{"1 chord c mod 2", "2 chord v mod 2"}, exitInconclusive},
		"the copy twice":               {[]string{"1 chord c mod 2", "2 chord c mod 2"}, exitInconclusive},
		"a copy with Shift":            {[]string{"1 chord c mod 3"}, exitInconclusive},
		"more after the letter":        {[]string{"1 chord cat mod 2"}, exitInconclusive},
		"more after the modifier":      {[]string{"1 chord c mod 23"}, exitInconclusive},
		"no modifier":                  {[]string{"1 chord c"}, exitInconclusive},
		"no time":                      {[]string{"chord c mod 2"}, exitInconclusive},
		"a copy that failed":           {[]string{"1 chord c mod 2 failed: no access"}, exitInconclusive},
		"a failure before the success": {[]string{"1 chord c mod 2 failed: no access", "2 chord c mod 2"}, exitInconclusive},
		"the copy and noise":           {[]string{"1 chord c mod 2", "2 something"}, exitInconclusive},
	} {
		t.Run(name, func(t *testing.T) {
			rec := recorded(t, "windows", "accel-edit", 3)
			check := func(where string, changed ...*oracle.Trace) {
				t.Helper()
				saved := map[*oracle.Step][]string{}
				for _, x := range changed {
					s := &x.Steps[slices.IndexFunc(x.Steps, func(s oracle.Step) bool { return s.Name == "copy" })]
					saved[s], s.Inputs = s.Inputs, c.inputs
				}
				if code, why := rec.report(args...); code != c.want {
					t.Errorf("%s: exit code %d, want %d: %.300s", where, code, c.want, why)
				}
				for s, inputs := range saved {
					s.Inputs = inputs
				}
			}
			for _, x := range rec.traces {
				check(fmt.Sprintf("%s run %d", x.Runtime, x.Run), x)
			}
			check("every Gouri run", rec.of("gouri")...)
			check("every run", rec.traces...)
		})
	}
}

// TestAStoppedGouriIsStillDifferent: the app did not react, so the last step has
// only a part of its input, or none. That is a finding and no lack of evidence. A
// step before it is held to its input like any other.
func TestAStoppedGouriIsStillDifferent(t *testing.T) {
	for _, c := range []struct {
		lost string // the step whose input is gone
		want int
	}{{"copy", exitFindings}, {"type", exitInconclusive}} {
		rec := recorded(t, "windows", "accel-edit", 3)
		for _, x := range rec.of("gouri") {
			at := func(name string) int {
				return slices.IndexFunc(x.Steps, func(s oracle.Step) bool { return s.Name == name })
			}
			x.Steps = x.Steps[:at("copy")+1]
			x.Complete, x.Stopped = false, "the app did not react"
			x.Steps[at("copy")].Facts["action"] = x.Stopped
			x.Steps[at(c.lost)].Inputs = nil
		}
		if code, why := rec.report("-only", "^accel-edit$"); code != c.want {
			t.Errorf("no input in %s: exit code %d, want %d: %.300s", c.lost, code, c.want, why)
		}
	}
}

// TestAStepWithoutInputHasNone: a gesture the scenario does not have is noticed
// too, also in the first and the last step, which no list describes.
func TestAStepWithoutInputHasNone(t *testing.T) {
	for _, step := range []string{oracle.LaunchStep, "place", "guard", oracle.EndStep} {
		rec := recorded(t, "windows", "close-veto", 1)
		for _, x := range rec.of("gouri") {
			for i := range x.Steps {
				if x.Steps[i].Name == step {
					x.Steps[i].Inputs = []string{"1 move 1,1"}
				}
			}
		}
		if code, why := rec.report("-only", "^close-veto$", "-runs", "1"); code != exitInconclusive {
			t.Errorf("%s: exit code %d: %.300s", step, code, why)
		}
	}
}

// TestContradictoryRecordsAreNoEvidence are records the recorder cannot write.
func TestContradictoryRecordsAreNoEvidence(t *testing.T) {
	last := func(x *oracle.Trace) map[string]any { return x.Steps[len(x.Steps)-1].Facts }
	for name, c := range map[string]struct {
		scenario string
		change   func(*oracle.Trace)
		sides    []string // each alone; "" is both together
	}{
		"alive with an exit code and a crash": {"launch", func(x *oracle.Trace) {
			x.Steps[0].Facts["process.exitCode"], x.Steps[0].Facts["process.crash"] = 1, "fatal error"
		}, []string{"tauri", "gouri", ""}},
		"alive with an exit code":    {"launch", func(x *oracle.Trace) { last(x)["process.exitCode"] = 0 }, []string{"tauri", "gouri", ""}},
		"ended without an exit code": {"last-close", func(x *oracle.Trace) { delete(last(x), "process.exitCode") }, []string{"tauri", "gouri", ""}},
		"ended without a crash text": {"last-close", func(x *oracle.Trace) { delete(last(x), "process.crash") }, []string{"tauri", "gouri", ""}},
		// Null in Gouri alone is a difference.
		"null at the end":            {"launch", func(x *oracle.Trace) { last(x)["unexpected"] = nil }, []string{"tauri", ""}},
		"null after a planned death": {"last-close", func(x *oracle.Trace) { last(x)["unexpected"] = nil }, []string{"tauri", ""}},
	} {
		for _, side := range c.sides {
			rec := recorded(t, "windows", c.scenario, 1)
			for _, x := range rec.traces {
				if side == "" || side == x.Runtime {
					c.change(x)
				}
			}
			if code, why := rec.report("-only", "^"+c.scenario+"$", "-runs", "1"); code&exitInconclusive == 0 {
				t.Errorf("%s, side %q: exit code %d: %.300s", name, side, code, why)
			}
		}
	}
}

func TestADeletedScreenshotIsNoticed(t *testing.T) {
	rec := recorded(t, "windows", "launch", 1)
	args := []string{"-only", "^launch$", "-runs", "1"}
	if code, why := rec.report(args...); code != 0 {
		t.Fatal(why)
	}
	for name, spoil := range map[string]func(string) error{
		"deleted": os.Remove,
		"cut off": func(file string) error { return os.Truncate(file, 4) },
		// The signature and the whole header: enough to know its size.
		"only the header": func(file string) error { return os.Truncate(file, 41) },
	} {
		file := filepath.Join(rec.dir, rec.traces[1].Steps[0].Screenshot)
		if code, _ := rec.report(args...); code != 0 {
			t.Fatal("not restored")
		}
		if err := spoil(file); err != nil {
			t.Fatal(err)
		}
		saved := rec.traces
		rec.traces = nil // leave the files as they are
		if code, why := rec.report(args...); code != exitInconclusive || !strings.Contains(why, "screenshot") {
			t.Errorf("%s: exit code %d, %s", name, code, why)
		}
		rec.traces = saved
	}
}

// TestEveryScenarioCanBeSame records nothing but what the plan demands, for
// every scenario of both systems: the demands do not contradict each other.
func TestEveryScenarioCanBeSame(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		var names []string
		onEveryOS(func(g string) {
			if g == goos {
				for _, s := range scenarios() {
					names = append(names, s.name)
				}
			}
		})
		all := &recording{t: t, dir: t.TempDir(), goos: goos, known: `{"differences":[]}`}
		for _, name := range names {
			for _, x := range recorded(t, goos, name, 1).traces {
				x.RunID += name
				all.traces = append(all.traces, x)
			}
		}
		if code, why := all.report("-runs", "1"); code != 0 {
			t.Errorf("%s: exit code %d: %.600s", goos, code, why)
		}
	}
}

func TestTheManifestNamesTheCommitOfABinary(t *testing.T) {
	exe, err := exec.LookPath("go") // a Go binary that was not built from this repository
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "builds.json")
	if err := writeManifest([]string{"-commit", testCommit, "-os", "darwin", "-out", out, "tauri=" + exe}); err != nil {
		t.Fatal(err)
	}
	if builds, err := readManifest(out, testCommit, "darwin", "gouri"); err != nil || len(builds["tauri"]) != 64 || builds["gouri"] != "" {
		t.Errorf("%v %v", builds, err)
	}
	if _, err := readManifest(out, testCommit, "windows", "gouri"); err == nil {
		t.Error("the builds of another system were accepted")
	}
	if err := writeManifest([]string{"-commit", testCommit, "-os", "darwin", "-out", out, "gouri=" + exe}); err == nil {
		t.Error("a Go binary of an unknown commit was accepted")
	}
}

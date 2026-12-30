package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

const testCommit = "0123456789abcdef"

// recording is a directory as `record` leaves it, with complete traces of real
// scenarios: every observation required.json names, the events that recorded.json
// counts, and the screenshots.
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
	allowed, err := oracle.ParseRules(list(t, "allowed.json"), goos)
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
				for _, rule := range allowed.List {
					if at := slices.Index(rule.At, name+"/"+p.Name); at >= 0 && (rule.Kind == oracle.KindSkipped || rule.Kind == oracle.KindSampled) {
						stream, _, _ := strings.Cut(rule.Keys[0], ".")
						step.Streams[stream] = append(step.Streams[stream], rule.Sequences[at]...)
					}
				}
				if goos == "windows" && name == "dpi-two-displays" && p.Name == "api-to-scale-1" {
					step.Streams["dom:main"] = []oracle.Event{
						{Name: "resize", Data: map[string]any{"w": 512, "h": 384, "trusted": true}},
						{Name: "resize", Data: map[string]any{"w": 640, "h": 480, "trusted": true}},
					}
				}
				for _, e := range step.Streams["dom:main"] {
					if e.Name == "resize" {
						step.Facts["page.main.dom.innerW"], step.Facts["page.main.dom.innerH"] = e.Data["w"], e.Data["h"]
					}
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
	for _, input := range effect.Inputs {
		s.Inputs = append(s.Inputs, "1 "+input)
	}
}

// report writes everything and runs the real command.
func (rec *recording) report(args ...string) (int, string) {
	rec.t.Helper()
	for _, x := range rec.traces {
		if err := x.Save(rec.dir); err != nil {
			rec.t.Fatal(err)
		}
		for _, s := range x.Steps {
			if s.Screenshot != "" {
				f, err := os.Create(filepath.Join(rec.dir, s.Screenshot))
				if err == nil {
					err = png.Encode(f, image.NewGray(image.Rect(0, 0, 1, 1)))
					f.Close()
				}
				if err != nil {
					rec.t.Fatal(err)
				}
			}
		}
	}
	lists := rec.t.TempDir()
	for _, name := range []string{"allowed.json", "recorded.json", "required.json", "essential.json"} {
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
		"a new difference in some runs only": {func(t *testing.T) *recording {
			rec := launch(t)
			rec.of("gouri")[1].Steps[0].Facts["abc"] = 1
			return rec
		}, only, exitAgain},
		"a new difference in 3 of 16 runs": {func(t *testing.T) *recording {
			rec := recorded(t, "windows", "launch", 16)
			for _, x := range rec.of("gouri")[:3] {
				x.Steps[0].Facts["abc"] = 1
			}
			return rec
		}, append([]string{"-rates", "-runs", "16"}, only...), 0},
		"a crash in one run": {func(t *testing.T) *recording {
			rec := launch(t)
			s := &rec.of("gouri")[1].Steps[0]
			s.Facts["process.alive"], s.Facts["process.exitCode"], s.Facts["process.crash"], s.Screenshot = false, 139, "SIGSEGV", ""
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

// TestTheListOfWhatToRepeat: the exit code leaves out what is on the list, and
// nothing else.
func TestTheListOfWhatToRepeat(t *testing.T) {
	everywhere := func(runs []*oracle.Trace) {
		for _, x := range runs {
			x.Steps[0].Facts["abc"] = 1
		}
	}
	for name, c := range map[string]struct {
		launch, focus func(*recording)
		list          string
		code          int
	}{
		"nothing":              {nil, nil, `[]`, 0},
		"one":                  {nil, func(rec *recording) { everywhere(rec.of("gouri")[:1]) }, `["focus"]`, 0},
		"both":                 {func(rec *recording) { everywhere(rec.of("gouri")[:1]) }, func(rec *recording) { everywhere(rec.of("gouri")[1:]) }, `["launch","focus"]`, 0},
		"beside a difference":  {func(rec *recording) { everywhere(rec.of("gouri")) }, func(rec *recording) { everywhere(rec.of("gouri")[:1]) }, `["focus"]`, exitFindings},
		"beside a missing run": {func(rec *recording) { rec.traces = rec.traces[1:] }, func(rec *recording) { everywhere(rec.of("gouri")[:1]) }, `["focus"]`, exitInconclusive},
	} {
		t.Run(name, func(t *testing.T) {
			rec, focus := recorded(t, "windows", "launch", 3), recorded(t, "windows", "focus", 3)
			for _, x := range focus.traces {
				x.RunID += "focus"
			}
			if c.launch != nil {
				c.launch(rec)
			}
			if c.focus != nil {
				c.focus(focus)
			}
			rec.traces = append(rec.traces, focus.traces...)
			list := filepath.Join(t.TempDir(), "again.json")
			code, why := rec.report("-only", "^(launch|focus)$", "-again", list)
			data, err := os.ReadFile(list)
			if err != nil || strings.TrimSpace(string(data)) != c.list || code != c.code {
				t.Errorf("exit code %d, want %d; the list is %s, want %s (%v): %.300s", code, c.code, data, c.list, err, why)
			}
			want := c.code
			if c.list != `[]` {
				want |= exitAgain
			}
			if code, why := rec.report("-only", "^(launch|focus)$"); code != want {
				t.Errorf("exit code %d without a list, want %d: %.300s", code, want, why)
			}
		})
	}
}

// TestACrashThatTheRecorderNotesIsOne: what a Gouri leaves that dies or hangs while
// it is looked at.
func TestACrashThatTheRecorderNotesIsOne(t *testing.T) {
	crash := func(a *app) {
		a.cmd = exec.Command("sh", "-c", "exit 139")
		_ = a.cmd.Run()
		_, _ = a.stderr.Write([]byte("SIGSEGV: segmentation violation"))
		close(a.exited)
	}
	for name, prepare := range map[string]func(*app){
		"the main thread hangs": func(a *app) {
			a.state = func() (*nativeState, error) { return nil, errors.New("probe: main thread did not answer in 5s") }
		},
		"a crash":                                  crash,
		"a crash that cuts the last line off":      func(a *app) { a.receive([]byte(`{"kind":"page","label":"main","doc":"a","se`)); crash(a) },
		"a crash that loses a message of the page": func(a *app) { a.add(pageEvent("a", 1, "one", `{}`)); a.add(pageEvent("a", 3, "three", `{}`)); crash(a) },
	} {
		t.Run(name, func(t *testing.T) {
			limit, poll, gap := settleLimit, settlePoll, gapLimit
			settleLimit, settlePoll, gapLimit = 200*time.Millisecond, 5*time.Millisecond, 20*time.Millisecond
			defer func() { settleLimit, settlePoll, gapLimit = limit, poll, gap }()
			r := fakeRun(&fakeHands{})
			prepare(r.app)
			r.step(oracle.LaunchStep, nil)
			seen := r.trace.Steps[0]

			rec := recorded(t, "darwin", "launch", 16)
			x := rec.of("gouri")[4]
			seen.Screenshot = ""
			x.Steps, x.Complete, x.Stopped = []oracle.Step{seen}, false, "the page did not answer"
			x.Steps[0].Facts["action"] = x.Stopped
			if code, why := rec.report("-only", "^launch$", "-runs", "16", "-rates"); code != exitFindings {
				t.Errorf("one of 16 runs: exit code %d: %.300s", code, why)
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
	for name, c := range map[string]struct {
		change func(facts map[string]any)
		want   int
	}{
		"the missing method": {func(f map[string]any) {
			delete(f, theme)
			f[theme+".$kind"], f[theme+".text"] = "no such method", ""
		}, 0},
		"no answer at all": {func(f map[string]any) { delete(f, theme) }, exitFindings},
		"another theme":    {func(f map[string]any) { f[theme] = "cyan" }, exitFindings},
	} {
		rec := recorded(t, "windows", "launch", 3)
		rec.known = fmt.Sprintf(`{"places":%s,"differences":[%s]}`, file.Places, w01)
		for _, x := range rec.of("gouri") {
			c.change(x.Steps[0].Facts)
		}
		if code, why := rec.report("-only", "^launch$"); code != c.want {
			t.Errorf("%s: exit code %d, want %d: %.300s", name, code, c.want, why)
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
		again := filepath.Join(t.TempDir(), "again.json")
		if code, why := all.report("-runs", "1", "-again", again); code != 0 {
			t.Errorf("%s: exit code %d: %.600s", goos, code, why)
		}
		data, err := os.ReadFile(again)
		var got, want []string
		if err != nil || json.Unmarshal(data, &got) != nil {
			t.Fatalf("reading repeats: %s (%v)", data, err)
		}
		if goos == "windows" {
			want = []string{"dpi", "dpi-two-displays", "native-view-dpi"}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s repeats %v, want %v", goos, got, want)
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

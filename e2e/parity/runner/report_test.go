package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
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
}

func recorded(t *testing.T, goos, name string, runs int) *recording {
	t.Helper()
	data, err := os.ReadFile("../required.json")
	if err != nil {
		t.Fatal(err)
	}
	required, err := oracle.ParseRequired(data, goos)
	if err != nil {
		t.Fatal(err)
	}
	savedMac, savedWin := mac, win
	t.Cleanup(func() { mac, win = savedMac, savedWin })
	mac, win = goos == "darwin", goos == "windows"
	list := scenarios()
	s := list[slices.IndexFunc(list, func(s scenario) bool { return s.name == name })]
	rec := &recording{t: t, dir: t.TempDir(), goos: goos}
	for _, side := range []string{"tauri", "gouri"} {
		for n := 1; n <= runs; n++ {
			x := &oracle.Trace{Format: oracle.FormatVersion, Runtime: side, OS: goos, Scenario: name, Run: n,
				RunID: fmt.Sprint(side, n), Recording: "r", Build: side + " hash", Complete: true}
			for i, p := range plan(s) {
				step := oracle.Step{Name: p.Name, Silent: p.Silent, Streams: map[string][]oracle.Event{},
					Facts: map[string]any{"action": "ok", "process.alive": len(p.Windows) > 0}}
				switch {
				case len(p.Windows) == 0:
					step.Facts["process.exitCode"] = 0
				case p.Name != oracle.EndStep:
					step.Screenshot = x.ScreenshotName(i, p.Name)
					for _, w := range p.Windows {
						for _, k := range slices.Concat(required.Step, required.Window, required.Page) {
							if k = strings.ReplaceAll(k, "<window>", w); step.Facts[k] == nil {
								step.Facts[k] = "seen"
							}
						}
						for _, e := range required.Launch {
							stream, event, _ := strings.Cut(strings.ReplaceAll(e, "<window>", w), ".")
							step.Streams[stream] = append(step.Streams[stream], oracle.Event{Name: event})
						}
					}
				}
				x.Steps = append(x.Steps, step)
			}
			rec.traces = append(rec.traces, x)
		}
	}
	return rec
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
	for _, name := range []string{"allowed.json", "required.json"} {
		data, err := os.ReadFile("../" + name)
		if err == nil {
			err = os.WriteFile(filepath.Join(lists, name), data, 0o600)
		}
		if err != nil {
			rec.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(lists, "known_differences.json"), []byte("[]"), 0o600); err != nil {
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

func TestADeletedScreenshotIsNoticed(t *testing.T) {
	rec := recorded(t, "windows", "launch", 1)
	args := []string{"-only", "^launch$", "-runs", "1"}
	if code, why := rec.report(args...); code != 0 {
		t.Fatal(why)
	}
	for name, spoil := range map[string]func(string) error{
		"deleted": os.Remove,
		"cut off": func(file string) error { return os.Truncate(file, 4) },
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
		all := &recording{t: t, dir: t.TempDir(), goos: goos}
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
	exe, err := os.Executable()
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
	// A test binary carries no commit, or that of this repository.
	if err := writeManifest([]string{"-commit", testCommit, "-os", "darwin", "-out", out, "gouri=" + exe}); err == nil {
		t.Error("a Go binary of an unknown commit was accepted")
	}
}

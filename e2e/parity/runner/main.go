// Command runner records what the parity sample app does under real OS input,
// once built with Tauri and once with Gouri, and compares the two.
//
//	runner record -tauri <bin> -gouri <bin> -out <dir>   drive both apps
//	runner report -in <dir> -md <file>                   compare; exit 1 on an untracked difference
//
// record moves the real pointer, types on the real keyboard and changes the
// clipboard and the display scale. It needs GOURI_GUI_TESTS=1 and either a
// GitHub-hosted runner or PARITY_DRIVE_THIS_DESKTOP=yes.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/e2e/parity/oracle"
)

type options struct {
	tauri, gouri string
	probe        string // macOS: the probe dylib
	dragSource   string
	out, scratch string
	runs         int
	recording    string
	builds       map[string]string // hash of the binary, by runtime
	only         *regexp.Regexp
	shard, of    int
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: runner record|report [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "record":
		err = recordAll(os.Args[2:])
	case "report":
		err = report(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "parity:", err)
		os.Exit(1)
	}
}

func recordAll(args []string) error {
	fs := flag.NewFlagSet("record", flag.ExitOnError)
	var o options
	fs.StringVar(&o.tauri, "tauri", "", "the Tauri build of the sample app")
	fs.StringVar(&o.gouri, "gouri", "", "the Gouri build of the sample app")
	fs.StringVar(&o.probe, "probe", "", "macOS: probe dylib")
	fs.StringVar(&o.dragSource, "dragsource", "", "the Gate 4 drag source helper")
	fs.StringVar(&o.out, "out", "", "directory for traces and screenshots")
	fs.IntVar(&o.runs, "runs", 3, "runs per scenario and runtime")
	only := fs.String("only", "", "regular expression of scenario names")
	shard := fs.String("shard", "1/1", "record every n-th scenario only, as index/count")
	_ = fs.Parse(args)
	if n, err := fmt.Sscanf(*shard, "%d/%d", &o.shard, &o.of); n != 2 || err != nil || o.shard < 1 || o.shard > o.of {
		return fmt.Errorf("-shard %q: want index/count", *shard)
	}
	if err := mayDrive(os.Getenv); err != nil {
		return err
	}
	if o.tauri == "" || o.gouri == "" || o.out == "" {
		return fmt.Errorf("-tauri, -gouri and -out are required")
	}
	var err error
	if o.only, err = regexp.Compile(*only); err != nil {
		return err
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return err
	}
	if o.scratch, err = os.MkdirTemp("", "par"); err != nil {
		return err
	}
	defer os.RemoveAll(o.scratch)
	o.recording = newID()
	o.builds = map[string]string{}
	for name, bin := range map[string]string{"tauri": o.tauri, "gouri": o.gouri} {
		if o.builds[name], err = hashFile(bin); err != nil {
			return err
		}
	}
	if err := prepareMachine(); err != nil {
		return err
	}
	injector, err := osinput.New()
	fmt.Println("osinput:", osinput.Diagnose())
	if err != nil {
		return err
	}
	defer injector.Close()
	in := &hands{Injector: injector}
	// A scenario that cannot be recorded leaves a hole the report notices; the
	// others still run.
	var errs []error
	for i, s := range scenarios() {
		if !o.only.MatchString(s.name) || i%o.of != o.shard-1 {
			continue
		}
		if err := recordScenario(o, in, s); err != nil {
			err = fmt.Errorf("%s: %w", s.name, err)
			fmt.Println(err)
			errs = append(errs, err)
			if errors.As(err, new(notRestored)) {
				break // the machine is not what the next scenario expects
			}
		}
	}
	return errors.Join(errs...)
}

// notRestored is a machine left changed. It always fails the job.
type notRestored struct{ error }

func recordScenario(o options, in *hands, s scenario) error {
	var limit constraint
	if err := checkBlocked(o, in, s); errors.As(err, &limit) {
		t := newTrace(o, s, "tauri", 1)
		t.Blocked = limit.text
		fmt.Printf("%-16s blocked: %s\n", s.name, limit.text)
		return t.Save(o.out)
	} else if err != nil {
		return err
	}
	for n := 1; n <= o.runs; n++ {
		// Alternate which runtime goes first, so that neither always finds the
		// machine as the other one left it.
		order := []string{"tauri", "gouri"}
		if n%2 == 0 {
			order = []string{"gouri", "tauri"}
		}
		for _, name := range order {
			start := time.Now()
			t, err := record(o, in, s, name, n)
			if t != nil {
				err = errors.Join(err, t.Save(o.out))
				fmt.Printf("%-16s %-6s run %d  %d steps  %s\n", s.name, name, n, len(t.Steps), time.Since(start).Round(100*time.Millisecond))
				for _, step := range t.Steps {
					if step.Problem != "" {
						fmt.Printf("  no evidence: %s/%s: %s\n", s.name, step.Name, step.Problem)
					}
				}
			}
			if err != nil {
				return fmt.Errorf("%s, run %d: %w", name, n, err)
			}
		}
	}
	return nil
}

func newTrace(o options, s scenario, name string, n int) *oracle.Trace {
	return &oracle.Trace{Format: oracle.FormatVersion, Runtime: name, OS: runtime.GOOS, Scenario: s.name, Run: n,
		RunID: newID(), Recording: o.recording, Build: o.builds[name]}
}

func newID() string { return strings.ToLower(rand.Text()) }

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// restoreAll puts the machine back at the end of a run, whatever ended it.
func restoreAll(in *hands, u *undo, err *error) {
	if failed := errors.Join(in.letGo(), u.all()); failed != nil {
		*err = notRestored{errors.Join(failed, *err)}
	}
}

func checkBlocked(o options, in *hands, s scenario) (err error) {
	if s.blocked == nil {
		return nil
	}
	a, err := startApp(o, o.tauri, s.config(), "")
	if err != nil {
		return err
	}
	defer a.stop()
	u := &undo{}
	defer u.onInterrupt()()
	defer restoreAll(in, u, &err)
	if err := a.waitPage("main", "ready", 40*time.Second); err != nil {
		return err
	}
	return s.blocked(&run{app: a, in: in, undo: u})
}

// record returns the trace also when it failed, as far as it got.
func record(o options, in *hands, s scenario, name string, n int) (t *oracle.Trace, err error) {
	t = newTrace(o, s, name, n)
	in.begin()
	if err := park(in); err != nil {
		return nil, err
	}
	// Whatever a paste finds must come from this run, not from the app before.
	sentinel := "parity-clipboard-" + t.RunID
	if err := setClipboard(sentinel); err != nil {
		return nil, fmt.Errorf("clipboard: %w", err)
	}
	bin := o.tauri
	if name == "gouri" {
		bin = o.gouri
	}
	a, err := startApp(o, bin, s.config(), sentinel)
	if err != nil {
		return nil, err
	}
	defer a.stop()
	r := &run{app: a, in: in, trace: t, dir: o.out, undo: &undo{}}
	defer r.undo.onInterrupt()()
	defer restoreAll(in, r.undo, &err)
	r.step(oracle.LaunchStep, func() error {
		if err := a.waitPage("main", "ready", 40*time.Second); err != nil {
			return err
		}
		for _, w := range s.windows {
			if label := fmt.Sprint(w["label"]); label != "main" {
				if err := a.waitPage(label, "ready", 20*time.Second); err != nil {
					return err
				}
			}
		}
		return nil
	})
	s.do(r)
	r.step(oracle.EndStep, nil)
	if t.Stopped != "" {
		fmt.Printf("  %s/%s run %d stopped: %s\n", s.name, name, n, t.Stopped)
		if text := strings.TrimSpace(a.stderr.String()); text != "" {
			fmt.Printf("  stderr: %s\n", text[max(0, len(text)-1500):])
		}
	}
	return t, nil
}

// park puts the pointer where no window opens, so nothing hovers at launch.
func park(in osinput.Injector) error {
	err := in.Move(4, 400)
	time.Sleep(200 * time.Millisecond)
	return err
}

func report(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	dir := fs.String("in", "", "directory written by record")
	lists := fs.String("lists", "e2e/parity", "directory of allowed.json and known_differences.json")
	md := fs.String("md", "", "write the Markdown report here (default: stdout)")
	goos := fs.String("os", runtime.GOOS, "OS the traces were recorded on")
	only := fs.String("only", "", "regular expression of scenario names")
	runs := fs.Int("runs", 3, "runs per scenario and runtime that record was asked for")
	expect := fs.String("expect", "", "comma-separated keys: succeed only if each is reported as an untracked difference")
	_ = fs.Parse(args)
	mac, win = *goos == "darwin", *goos == "windows"
	onlyRe, err := regexp.Compile(*only)
	if err != nil {
		return err
	}
	rules, err := oracle.LoadRules(filepath.Join(*lists, "allowed.json"), *goos)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(*lists, "known_differences.json"))
	if err != nil {
		return err
	}
	known, err := oracle.ParseKnown(data, *goos)
	if err != nil {
		return err
	}
	traces, err := oracle.LoadTraces(*dir)
	if err != nil {
		return err
	}
	var order []oracle.Info
	for _, s := range scenarios() {
		if onlyRe.MatchString(s.name) {
			order = append(order, oracle.Info{Name: s.name, Title: s.title, Plan: plan(s), MayBlock: s.mayBlock})
		}
	}
	rep := oracle.Build(*goos, *runs, order, traces, rules, known)
	full, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, "report.json"), full, 0o644); err != nil {
		return err
	}
	if *md == "" {
		fmt.Println(rep.Markdown())
	} else if err := os.WriteFile(*md, []byte(rep.Markdown()), 0o644); err != nil {
		return err
	}
	if *expect != "" {
		return caught(rep, strings.Split(*expect, ","))
	}
	if problems := rep.Problems(); len(problems) > 0 {
		return fmt.Errorf("%d problem(s):\n  %s", len(problems), strings.Join(problems, "\n  "))
	}
	return nil
}

// caught checks a run against a deliberately broken Gouri: every expected key
// must be reported, and as a new difference rather than a tracked one.
func caught(rep *oracle.Report, keys []string) error {
	var missed []string
	for _, key := range keys {
		found := false
		for _, res := range rep.Results {
			for _, d := range res.Diffs {
				if d.Key == key && d.Known == "" {
					fmt.Println("caught:", d)
					found = true
				}
			}
		}
		if !found {
			missed = append(missed, key)
		}
	}
	if len(missed) > 0 {
		return fmt.Errorf("the broken build was not caught: no new difference for %s", strings.Join(missed, ", "))
	}
	return nil
}

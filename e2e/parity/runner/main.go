// Command runner records what the parity sample app does under real OS input,
// once built with Tauri and once with Gouri, and compares the two.
//
//	runner record -tauri <bin> -gouri <bin> -out <dir>   drive both apps
//	runner report -in <dir> -md <file>                   compare; exit 1 on an untracked difference
//
// record moves the real pointer and types on the real keyboard. It refuses to
// run unless GOURI_GUI_TESTS=1, which only CI sets.
package main

import (
	"encoding/json"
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
	"github.com/choism4/gouri/internal/guitest"
)

type options struct {
	tauri, gouri string
	probe        string // macOS: the probe dylib
	dragSource   string
	out, scratch string
	runs         int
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
	if !guitest.Enabled() {
		return fmt.Errorf("refusing to run: %s", guitest.SkipReason("the parity runner"))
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
	in, err := osinput.New()
	fmt.Println("osinput:", osinput.Diagnose())
	if err != nil {
		return err
	}
	defer in.Close()
	for i, s := range scenarios() {
		if !o.only.MatchString(s.name) || i%o.of != o.shard-1 {
			continue
		}
		blocked, err := checkBlocked(o, in, s)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		// Alternate the runtimes, so drift of the machine hits both alike.
		for n := 1; n <= o.runs; n++ {
			for _, rt := range []struct{ name, bin string }{{"tauri", o.tauri}, {"gouri", o.gouri}} {
				start := time.Now()
				t, err := record(o, in, s, rt.name, rt.bin, n, blocked)
				if err != nil {
					return fmt.Errorf("%s on %s, run %d: %w", s.name, rt.name, n, err)
				}
				if err := t.Save(o.out); err != nil {
					return err
				}
				fmt.Printf("%-16s %-6s run %d  %d steps  %s %s\n", s.name, rt.name, n, len(t.Steps), time.Since(start).Round(100*time.Millisecond), t.CouldNotRun)
			}
			if blocked != "" {
				break
			}
		}
	}
	return nil
}

func checkBlocked(o options, in osinput.Injector, s scenario) (string, error) {
	if s.blocked == nil {
		return "", nil
	}
	a, err := startApp(o, o.tauri, s.config())
	if err != nil {
		return "", err
	}
	defer a.stop()
	if err := a.waitPage("main", "ready", 40*time.Second); err != nil {
		return "", err
	}
	return s.blocked(&run{app: a, in: in}), nil
}

func record(o options, in osinput.Injector, s scenario, name, bin string, n int, blocked string) (*oracle.Trace, error) {
	t := &oracle.Trace{Runtime: name, OS: runtime.GOOS, Scenario: s.name, Run: n, CouldNotRun: blocked}
	if blocked != "" {
		return t, nil
	}
	if err := park(in); err != nil {
		return nil, err
	}
	a, err := startApp(o, bin, s.config())
	if err != nil {
		return nil, err
	}
	defer a.stop()
	r := &run{app: a, in: in, trace: t, dir: o.out}
	r.step("launch", func() error {
		if err := a.waitPage("main", "ready", 40*time.Second); err != nil {
			return err
		}
		for _, w := range s.windows {
			if label := fmt.Sprint(w["label"]); label != "main" {
				return a.waitPage(label, "ready", 20*time.Second)
			}
		}
		return nil
	})
	s.do(r)
	if r.failed != nil {
		fmt.Printf("  %s/%s run %d stopped: %v\n", s.name, name, n, r.failed)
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
			order = append(order, oracle.Info{Name: s.name, Title: s.title})
		}
	}
	rep := oracle.Build(*goos, order, traces, rules, known)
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

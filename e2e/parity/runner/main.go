// Command runner records what the parity sample app does under real OS input,
// once built with Tauri and once with Gouri, and compares the two.
//
//	runner manifest -commit <sha> -os <goos> -out <file> tauri=<bin> gouri=<bin>
//	                                                     name the builds, where they are made
//	runner record -tauri <bin> -gouri <bin> -out <dir>   drive both apps
//	runner report -in <dir> -builds <file> -commit <sha> compare
//
// The exit code of report adds up: 1 for a difference that is not tracked, a
// tracked one that is gone or a broken build that was not caught, 4 for scenarios
// that are inconclusive and 8 for blocked ones. 2 means that there is no report.
// Only 0 says that every scenario was compared.
//
// record moves the real pointer, types on the real keyboard and changes the
// clipboard and the display scale. It needs GOURI_GUI_TESTS=1 and either a
// GitHub-hosted runner or PARITY_DRIVE_THIS_DESKTOP=yes.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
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
	gouriFirst   bool
	recording    string
	storageToken string
	extraEnv     []string
	args         []string          // of the command line of the app
	builds       map[string]string // hash of the binary, by runtime
	only         *regexp.Regexp
	shard, of    int
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: runner manifest|record|report [flags]")
		os.Exit(2)
	}
	var err error
	code := 1
	switch os.Args[1] {
	case "record":
		err = recordAll(os.Args[2:])
	case "report":
		code, err = report(os.Args[2:])
	case "manifest":
		err = writeManifest(os.Args[2:])
	case inputSourceCommand:
		err = inputSource(os.Args[2:])
	case "summary":
		err = writeSummary(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "parity:", err)
		os.Exit(code)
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
	fs.BoolVar(&o.gouriFirst, "gouri-first", false, "start each recorded scenario with Gouri")
	fs.IntVar(&o.runs, "runs", 3, "runs per scenario and runtime")
	only := fs.String("only", "", "regular expression of scenario names")
	shard := fs.String("shard", "1/1", "record one part, as index/count")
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
		if !o.only.MatchString(s.name) || scenarioShard(runtime.GOOS, s.name, i, o.of) != o.shard {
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

// The report reconstructs this assignment on Linux to detect mixed recordings.
// On macOS parts 1/2/3 took 1063/1373/1613 s. Moving dialog from 3 to 1
// transfers about 236 s (21 min for 16 runs scaled to 3), plus part 1
// already has the 37 s mutant check. Keep the order within each part.
func scenarioShard(goos, name string, index, count int) int {
	// Keep the new gesture away from the long dialog and plugins parts.
	if count == 3 && name == "drag-command" {
		return 3
	}
	if goos == "darwin" && count == 3 && name == "dialog" {
		return 1
	}
	// The Windows plugins scenario takes ~980 s. With both of the slow
	// IME recordings (~360 s each on a busy host), part 2 hit the 45 min
	// timeout before its final native view. Keep all three repetitions.
	// dpi-two-displays needs a virtual second monitor and runs in its own job
	// so shards 1-3 keep the default single-monitor runner desktop.
	if goos == "windows" && count == 3 {
		switch name {
		case "ime-compose":
			return 1
		case "ime-candidate":
			return 3
		case "dpi-two-displays":
			return 4
		}
	}
	return index%max(count, 1) + 1
}

// notRestored is a machine left changed. It always fails the job.
type notRestored struct{ error }

// Alternate runtimes while allowing a controlled first launch on a
// fresh desktop. Keep the runtime identities and the oracle unchanged.
func (o options) recordOrder(n int) [2]string {
	if (n%2 == 0) != o.gouriFirst {
		return [2]string{"gouri", "tauri"}
	}
	return [2]string{"tauri", "gouri"}
}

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
		for _, name := range o.recordOrder(n) {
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
		RunID: newID(), Recording: o.recording, Build: o.builds[name],
		Image: strings.TrimSpace(os.Getenv("ImageOS") + " " + os.Getenv("ImageVersion"))} // of a GitHub-hosted runner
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
	u := &undo{}
	defer u.onInterrupt()()
	a, err := prepare(o, in, s, u, o.tauri, "")
	if err != nil {
		return err
	}
	defer a.stop()
	defer restoreAll(in, u, &err)
	if err := a.waitPage("main", "ready", 40*time.Second); err != nil {
		return err
	}
	return s.blocked(&run{app: a, in: in, undo: u})
}

// prepare changes what the scenario needs changed on the machine and starts the
// app. If that fails it puts the machine back itself.
func prepare(o options, in *hands, s scenario, u *undo, bin, sentinel string) (a *app, err error) {
	defer func() {
		if err != nil {
			restoreAll(in, u, &err)
		}
	}()
	if s.setup != nil {
		if err := s.setup(in, u); err != nil {
			return nil, err
		}
	}
	if s.name == "tray-setup" {
		o.extraEnv = append(o.extraEnv, "PARITY_SETUP_TRAY=1")
	}
	o.args = s.args
	return startApp(o, bin, s.config(), sentinel)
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
	startBin := bin
	readerBin := bin
	if s.name == "storage" {
		o.storageToken = "parity-storage-" + t.RunID
		startBin = o.tauri
	}
	stDirs, upd, marker, cleanupStage6, err := initStage6(&o, s, t.RunID)
	if err != nil {
		return nil, err
	}
	defer cleanupStage6()
	u := &undo{}
	defer u.onInterrupt()()
	a, err := prepare(o, in, s, u, startBin, sentinel)
	if err != nil {
		return nil, err
	}
	r := &run{opts: o, readerBin: readerBin, sentinel: sentinel, storageToken: o.storageToken, storage: stDirs, updater: upd, relaunchMarker: marker, app: a, in: in, trace: t, dir: o.out, undo: u}
	defer func() { r.app.stop() }()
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
		if text := strings.TrimSpace(r.app.stderr.String()); text != "" {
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

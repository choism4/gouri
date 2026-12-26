package main

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

// Exit codes of report, which add up. noReport stands alone.
const (
	exitFindings     = 1
	noReport         = 2
	exitInconclusive = 4
	exitBlocked      = 8
	exitAgain        = 16 // only a repetition with many runs can judge a scenario
)

// manifest says which binaries were built from which commit. The job that builds
// them writes it, so a recording cannot vouch for itself.
type manifest struct {
	Commit string            `json:"commit"`
	OS     string            `json:"os"`
	Builds map[string]string `json:"builds"` // SHA-256 by name: tauri, gouri, mutant
}

func writeManifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	var m manifest
	fs.StringVar(&m.Commit, "commit", "", "commit the binaries were built from")
	fs.StringVar(&m.OS, "os", "", "GOOS they were built for")
	out := fs.String("out", "", "file to write")
	_ = fs.Parse(args)
	if m.Commit == "" || m.OS == "" || *out == "" || fs.NArg() == 0 {
		return errors.New("-commit, -os, -out and at least one name=binary are required")
	}
	m.Builds = map[string]string{}
	for _, arg := range fs.Args() {
		name, bin, _ := strings.Cut(arg, "=")
		hash, err := hashFile(bin)
		if err != nil {
			return err
		}
		m.Builds[name] = hash
		if name == "tauri" {
			continue // a Rust binary does not say; it is cached by its sources
		}
		if err := builtFrom(bin, m.Commit); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(*out, append(data, '\n'), 0o644)
}

// builtFrom asks a Go binary which commit it was built from.
func builtFrom(bin, commit string) error {
	info, err := buildinfo.ReadFile(bin)
	if err != nil {
		return err
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value == commit {
			return nil
		} else if s.Key == "vcs.revision" {
			return fmt.Errorf("%s was built from %s, not from %s", bin, s.Value, commit)
		}
	}
	return fmt.Errorf("%s does not say which commit it was built from", bin)
}

func readManifest(path, commit, goos, subject string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if commit == "" || m.Commit != commit {
		return nil, fmt.Errorf("the builds are of commit %q, expected was %q", m.Commit, commit)
	}
	if m.OS != goos {
		return nil, fmt.Errorf("the builds are for %q, expected was %q", m.OS, goos)
	}
	return map[string]string{"tauri": m.Builds["tauri"], "gouri": m.Builds[subject]}, nil
}

// report compares and returns the exit code with the reason for it.
func report(args []string) (int, error) {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	dir := fs.String("in", "", "directory written by record")
	lists := fs.String("lists", "e2e/parity", "directory of allowed.json, recorded.json, known_differences.json, required.json and essential.json")
	knownFile := fs.String("known", "known_differences.json", "known-differences file inside -lists")
	builds := fs.String("builds", "", "manifest of the job that built the apps")
	commit := fs.String("commit", "", "commit the apps must be built from")
	subject := fs.String("subject", "gouri", "build in the manifest that was compared with Tauri")
	md := fs.String("md", "", "write the Markdown report here (default: stdout)")
	goos := fs.String("os", runtime.GOOS, "OS the traces were recorded on")
	only := fs.String("only", "", "regular expression of scenario names")
	runs := fs.Int("runs", 3, "runs per scenario and runtime that record was asked for")
	shards := fs.Int("shards", 1, "number of parts record was divided into")
	rates := fs.Bool("rates", false, "judge a repetition with many runs by how often each value came")
	again := fs.String("again", "", "write the names of the scenarios that need such a repetition here, as JSON, and leave them out of the exit code")
	expect := fs.String("expect", "", "comma-separated keys that must be reported as untracked differences; nothing else is a finding")
	_ = fs.Parse(args)
	mac, win = *goos == "darwin", *goos == "windows"

	ex := &oracle.Expected{OS: *goos, Runs: *runs, Rates: *rates, Shards: *shards, Screenshot: func(name string) error {
		f, err := os.Open(filepath.Join(*dir, name))
		if err != nil {
			return err
		}
		defer f.Close()
		// The whole image: a file that was cut off still has its header.
		_, err = png.Decode(f)
		return err
	}}
	var err error
	if ex.Builds, err = readManifest(*builds, *commit, *goos, *subject); err != nil {
		return noReport, err
	}
	rep, err := compare(ex, *dir, *lists, *knownFile, *only)
	if err != nil {
		return noReport, err
	}
	full, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		return noReport, err
	}
	if err := os.WriteFile(filepath.Join(*dir, "report.json"), full, 0o644); err != nil {
		return noReport, err
	}
	if *md == "" {
		fmt.Println(rep.Markdown())
	} else if err := os.WriteFile(*md, []byte(rep.Markdown()), 0o644); err != nil {
		return noReport, err
	}
	findings := rep.Findings()
	if *expect != "" {
		findings = missed(rep, strings.Split(*expect, ","))
	}
	code, reason := verdict(rep, findings)
	if *again != "" {
		names := []string{}
		for _, res := range rep.Results {
			if res.Again {
				names = append(names, res.Name)
			}
		}
		list, err := json.Marshal(names)
		if err != nil {
			return noReport, err
		}
		if err := os.WriteFile(*again, append(list, '\n'), 0o644); err != nil {
			return noReport, err
		}
		if len(names) > 0 {
			code &^= exitAgain // whoever has the list repeats them
		}
	}
	return code, reason
}

func compare(ex *oracle.Expected, dir, lists, knownFile, only string) (*oracle.Report, error) {
	selected, err := regexp.Compile(only)
	if err != nil {
		return nil, err
	}
	read := func(name string) []byte {
		data, e := os.ReadFile(filepath.Join(lists, name))
		err = errors.Join(err, e)
		return data
	}
	allowed, recorded, tracked := read("allowed.json"), read("recorded.json"), read(knownFile)
	required, essential := read("required.json"), read("essential.json")
	if err != nil {
		return nil, err
	}
	rules, err := oracle.ParseRules(allowed, ex.OS)
	if err != nil {
		return nil, err
	}
	if err := rules.Record(recorded); err != nil {
		return nil, err
	}
	known, err := oracle.ParseKnown(tracked, ex.OS)
	if err != nil {
		return nil, err
	}
	if ex.Required, err = oracle.ParseRequired(required, ex.OS); err != nil {
		return nil, err
	}
	if ex.Essential, err = oracle.ParseEssential(essential, ex.OS); err != nil {
		return nil, err
	}
	traces, err := oracle.LoadTraces(dir)
	if err != nil {
		return nil, err
	}
	var order []oracle.Info
	all := map[string]bool{}
	for i, s := range scenarios() {
		all[s.name] = true
		if selected.MatchString(s.name) {
			order = append(order, oracle.Info{Name: s.name, Title: s.title, Plan: plan(s), Shard: scenarioShard(ex.OS, s.name, i, ex.Shards)})
		}
	}
	for name := range traces {
		if !all[name] {
			return nil, fmt.Errorf("there are traces of %q, which is no scenario on %s", name, ex.OS)
		}
	}
	return oracle.Build(ex, order, traces, rules, known)
}

// missed checks a run against a deliberately broken Gouri: every expected key
// must be reported, and as a new difference rather than a tracked one.
func missed(rep *oracle.Report, keys []string) (out []string) {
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
			out = append(out, "the broken build was not caught: no new difference for "+key)
		}
	}
	return out
}

// verdict turns a report into an exit code. A gap in the evidence always shows
// in it, also if it was to be expected on this system.
func verdict(rep *oracle.Report, findings []string) (code int, err error) {
	if len(findings) > 0 {
		code |= exitFindings
	}
	for _, res := range rep.Results {
		if res.Status == oracle.Blocked {
			code |= exitBlocked
		} else if res.Again {
			code |= exitAgain
		} else if len(res.Reasons) > 0 {
			code |= exitInconclusive
		}
	}
	if code == 0 {
		return 0, nil
	}
	gaps := rep.Gaps()
	return code, fmt.Errorf("%d finding(s), %d gap(s) in the evidence:\n  %s", len(findings), len(gaps), strings.Join(append(findings, gaps...), "\n  "))
}

// writeSummary reads every expected report.json (passed as name=path with
// -expect listing all expected systems/parts) and writes a single combined count
// line. Every missing, unreadable, empty, or invalid report is named, counted
// as "not measured", and makes the command return an error.
func writeSummary(args []string) error {
	fs := flag.NewFlagSet("summary", flag.ExitOnError)
	out := fs.String("out", "", "write the summary line here (default: stdout)")
	expect := fs.String("expect", "", "comma-separated list of expected systems or parts (e.g. darwin,windows)")
	_ = fs.Parse(args)

	var expected []string
	for _, raw := range strings.Split(*expect, ",") {
		if name := strings.TrimSpace(raw); name != "" {
			expected = append(expected, name)
		}
	}
	if len(expected) == 0 {
		return errors.New("summary requires -expect listing the expected systems or parts")
	}

	paths := map[string]string{}
	for _, arg := range fs.Args() {
		name, path, ok := strings.Cut(arg, "=")
		if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(path) == "" {
			return fmt.Errorf("summary argument %q must be name=path", arg)
		}
		paths[strings.TrimSpace(name)] = strings.TrimSpace(path)
	}

	var reps []*oracle.Report
	var missing []string
	for _, name := range expected {
		path, ok := paths[name]
		if !ok {
			missing = append(missing, name+": missing path")
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				missing = append(missing, name+": missing")
			} else {
				missing = append(missing, fmt.Sprintf("%s: unreadable (%v)", name, err))
			}
			continue
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			missing = append(missing, name+": empty")
			continue
		}
		var rep oracle.Report
		if err := json.Unmarshal(data, &rep); err != nil {
			missing = append(missing, fmt.Sprintf("%s: invalid JSON (%v)", name, err))
			continue
		}
		totalCounts := 0
		for _, n := range rep.Counts {
			totalCounts += n
		}
		if rep.OS == "" || (len(rep.Results) == 0 && totalCounts == 0) {
			missing = append(missing, name+": empty report")
			continue
		}
		reps = append(reps, &rep)
	}

	line := oracle.CombinedSummary(reps, missing) + "\n"
	var writeErr error
	if *out == "" {
		fmt.Print(line)
	} else {
		writeErr = os.WriteFile(*out, []byte(line), 0o644)
	}
	if writeErr != nil {
		return writeErr
	}
	if len(missing) > 0 {
		return fmt.Errorf("incomplete summary (%d not measured): %s", len(missing), strings.Join(missing, "; "))
	}
	return nil
}

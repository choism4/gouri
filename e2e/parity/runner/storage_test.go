package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

func TestStorageCandidatesAndNormalize(t *testing.T) {
	darwin := storageCandidates("darwin", "/Users/alice", "", "", "io.github.choism4.gouri.parity", "Parity App")
	for _, want := range []string{
		"/Users/alice/Library/WebKit/io.github.choism4.gouri.parity",
		"/Users/alice/Library/WebKit/Parity App",
		"/Users/alice/Library/Application Support/io.github.choism4.gouri.parity",
	} {
		if !slices.Contains(darwin, want) {
			t.Errorf("darwin candidates missing %q: %v", want, darwin)
		}
	}
	win := storageCandidates("windows", `C:\Users\alice`, `C:\Users\alice\AppData\Local`, `C:\Users\alice\AppData\Roaming`, "io.github.choism4.gouri.parity", "parity-app.exe")
	for _, want := range []string{
		filepath.Join(`C:\Users\alice\AppData\Local`, "io.github.choism4.gouri.parity", "EBWebView"),
		filepath.Join(`C:\Users\alice\AppData\Local`, "Gouri", "io.github.choism4.gouri.parity", "WebView2"),
	} {
		if !slices.Contains(win, want) {
			t.Errorf("windows candidates missing %q: %v", want, win)
		}
	}
	if got := normalizeStoragePath("/Users/alice/Library/WebKit/app", "/Users/alice", "", ""); got != "<home>/Library/WebKit/app" {
		t.Errorf("normalize darwin = %q", got)
	}
	if got := normalizeStoragePath(`C:\Users\alice\AppData\Local\Gouri\app\WebView2`, `C:\Users\alice`, `C:\Users\alice\AppData\Local`, `C:\Users\alice\AppData\Roaming`); got != "<localappdata>/Gouri/app/WebView2" {
		t.Errorf("normalize windows = %q", got)
	}
}

func TestStorageDirsIsolationAndCleanup(t *testing.T) {
	parent := t.TempDir()
	preexisting := filepath.Join(parent, "user-folder")
	if err := os.MkdirAll(preexisting, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(preexisting, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	d1, err := newStorageDirs(parent, "run1")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := newStorageDirs(parent, "run2")
	if err != nil {
		t.Fatal(err)
	}
	if d1.root == d2.root {
		t.Fatalf("expected distinct dirs per run, both %q", d1.root)
	}
	checkSubs := []string{d1.home, d1.localAppData, d1.appData, d2.home, d2.localAppData, d2.appData}
	if runtime.GOOS == "windows" {
		checkSubs = []string{d1.localAppData, d1.appData, d2.localAppData, d2.appData}
	}
	for _, sub := range checkSubs {
		if err := requireEmptyDir(sub); err != nil {
			t.Errorf("expected empty dir %q: %v", sub, err)
		}
	}
	env := strings.Join(d1.env(), "\n")
	for _, want := range []string{"HOME=" + d1.home, "LOCALAPPDATA=" + d1.localAppData, "APPDATA=" + d1.appData} {
		if !strings.Contains(env, want) {
			t.Errorf("env missing %q: %s", want, env)
		}
	}
	// Removing our own dirs must leave unrelated pre-existing folders untouched.
	if err := os.RemoveAll(d1.root); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(d2.root); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
		t.Fatalf("pre-existing folder modified: %q %v", data, err)
	}
	if err := requireEmptyDir(preexisting); err == nil {
		t.Fatal("requireEmptyDir should fail on non-empty directory")
	}
}

type nopWriteCloser struct{ bytes.Buffer }

func (*nopWriteCloser) Close() error { return nil }

func TestStopStorageWriterReportsErrorsAndTimeout(t *testing.T) {
	t.Run("destroy rejected and timeout", func(t *testing.T) {
		a := &app{
			stdin:  &nopWriteCloser{},
			exited: make(chan struct{}),
		}
		go func() {
			time.Sleep(10 * time.Millisecond)
			a.mu.Lock()
			a.messages = append(a.messages, message{Kind: "reply", ID: 1, OK: false, Data: json.RawMessage(`"blocked"`)})
			a.mu.Unlock()
		}()
		probs := stopStorageWriter(a, 30*time.Millisecond)
		joined := strings.Join(probs, "; ")
		if !strings.Contains(joined, "writer destroy failed") || !strings.Contains(joined, "did not exit") {
			t.Fatalf("expected destroy failure and timeout, got %q", joined)
		}
	})

	t.Run("clean exit before reply", func(t *testing.T) {
		exited := make(chan struct{})
		close(exited)
		a := &app{
			stdin:  &nopWriteCloser{},
			exited: exited,
		}
		if probs := stopStorageWriter(a, 30*time.Millisecond); len(probs) != 0 {
			t.Fatalf("expected no problems on clean exit before reply, got %v", probs)
		}
	})
}

func TestCombinedSummary(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	writeRep := func(name string, rep oracle.Report) string {
		data, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		return write(name, string(data))
	}
	d := writeRep("darwin.json", oracle.Report{
		OS:     "darwin",
		Counts: map[string]int{oracle.Same: 2, oracle.Different: 22, oracle.Inconclusive: 1, oracle.Blocked: 1},
		Results: []oracle.Result{
			{Name: "launch", Status: oracle.Different, DecisionOnly: true},
		},
	})
	w := writeRep("windows.json", oracle.Report{
		OS:     "windows",
		Counts: map[string]int{oracle.Same: 3, oracle.Different: 19, oracle.Inconclusive: 0, oracle.Blocked: 2},
		Results: []oracle.Result{
			{Name: "launch", Status: oracle.Different, DecisionOnly: true},
		},
	})
	out := filepath.Join(dir, "summary.txt")

	// Both systems present.
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + w}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "Total (darwin + windows): equal 5 of 46 measured, 4 not measured, 2 different by decision\n"
	if string(got) != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}

	// Only one system present: must fail and count missing system as not measured.
	missing := filepath.Join(dir, "missing.json")
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + missing}); err == nil || !strings.Contains(err.Error(), "windows: missing") {
		t.Fatalf("expected missing windows error, got %v", err)
	}
	got, _ = os.ReadFile(out)
	wantOne := "Total (darwin): equal 2 of 24 measured, 3 not measured, 1 different by decision (missing: windows: missing)\n"
	if string(got) != wantOne {
		t.Fatalf("one-system summary = %q, want %q", got, wantOne)
	}

	// Empty report.json must fail and count as not measured.
	emptyFile := write("empty.json", "   \n")
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + emptyFile}); err == nil || !strings.Contains(err.Error(), "windows: empty") {
		t.Fatalf("expected empty error, got %v", err)
	}

	// Unreadable report.json (directory path) must fail and count as not measured.
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + dir}); err == nil || !strings.Contains(err.Error(), "windows: unreadable") {
		t.Fatalf("expected unreadable error, got %v", err)
	}

	// Invalid JSON must fail.
	badJSON := write("bad.json", "{not-json")
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + badJSON}); err == nil || !strings.Contains(err.Error(), "windows: invalid JSON") {
		t.Fatalf("expected invalid JSON error, got %v", err)
	}

	// Empty JSON object (no OS, no results, zero counts) must fail.
	zeroObj := write("zero.json", "{}")
	if err := writeSummary([]string{"-expect", "darwin,windows", "-out", out, "darwin=" + d, "windows=" + zeroObj}); err == nil || !strings.Contains(err.Error(), "windows: empty report") {
		t.Fatalf("expected empty report error, got %v", err)
	}

	// Missing -expect must fail.
	if err := writeSummary([]string{"-out", out, "darwin=" + d}); err == nil {
		t.Fatal("expected error when -expect is omitted")
	}
}

func TestMadeUpLogsNeverFalseSame(t *testing.T) {
	storage := func(t *testing.T) *recording { return recorded(t, "darwin", "storage", 1) }
	only := []string{"-only", "^storage$", "-runs", "1"}

	for name, tc := range map[string]struct {
		mut  func(*recording)
		want int
	}{
		"one side crashed": {func(rec *recording) {
			for _, x := range rec.of("gouri") {
				x.Steps[1].Facts["process.alive"] = false
				x.Steps[1].Facts["process.exitCode"] = float64(139)
				x.Steps[1].Facts["process.crash"] = "SIGSEGV"
			}
		}, exitFindings},
		"both crashed": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps[1].Facts["process.alive"] = false
				x.Steps[1].Facts["process.exitCode"] = float64(139)
				x.Steps[1].Facts["process.crash"] = "SIGSEGV"
			}
		}, exitInconclusive},
		"both timed out": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps[1].Problem = "the app did not come to rest within 15s"
			}
		}, exitInconclusive},
		"both empty incomplete": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps = nil
				x.Complete = false
			}
		}, exitInconclusive},
		"both empty marked complete": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps = nil
				x.Complete = true
			}
		}, exitInconclusive},
		"storage both read missing keys": {func(rec *recording) {
			for _, x := range rec.traces {
				delete(x.Steps[2].Facts, "storage.read.localStorage")
				delete(x.Steps[2].Facts, "storage.read.indexedDB")
			}
		}, exitInconclusive},
		"storage both read old stale token": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps[2].Facts["storage.read.localStorage"] = "parity-storage-old-run"
				x.Steps[2].Facts["storage.read.indexedDB"] = "parity-storage-old-run"
			}
		}, exitInconclusive},
		"storage both read null": {func(rec *recording) {
			for _, x := range rec.traces {
				x.Steps[2].Facts["storage.read.localStorage"] = nil
				x.Steps[2].Facts["storage.read.indexedDB"] = nil
			}
		}, exitInconclusive},
		"storage gouri read wrong token while tauri matches": {func(rec *recording) {
			for _, x := range rec.of("gouri") {
				x.Steps[2].Facts["storage.read.localStorage"] = "parity-storage-old-run"
			}
		}, exitFindings},
	} {
		t.Run(name, func(t *testing.T) {
			rec := storage(t)
			tc.mut(rec)
			if got, why := rec.report(only...); got != tc.want {
				t.Fatalf("exit code %d, want %d: %s", got, tc.want, why)
			}
		})
	}
}

func TestReportCountsDifferentByDecision(t *testing.T) {
	rec := recorded(t, "darwin", "launch", 1)
	rec.known = `{"differences":[{
		"id":"M28",
		"os":"darwin",
		"title":"Page origin is gouri://localhost instead of tauri://localhost",
		"compatibility":true,
		"decision":"keep gouri://localhost origin",
		"match":[{"at":["launch/launch"],"key":"page.main.dom.origin","values":[["\"tauri://localhost\"","\"gouri://localhost\""]]}]
	}]}`
	for _, x := range rec.of("tauri") {
		x.Steps[0].Facts["page.main.dom.origin"] = "tauri://localhost"
	}
	for _, x := range rec.of("gouri") {
		x.Steps[0].Facts["page.main.dom.origin"] = "gouri://localhost"
	}
	if code, why := rec.report("-only", "^launch$", "-runs", "1"); code != 0 {
		t.Fatalf("decision-only tracked difference exit=%d: %s", code, why)
	}
	data, err := os.ReadFile(filepath.Join(rec.dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep oracle.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Counts[oracle.Same] != 0 || rep.Counts[oracle.Different] != 1 || !rep.Results[0].DecisionOnly {
		t.Fatalf("unexpected report counts/result: counts=%v result=%+v", rep.Counts, rep.Results[0])
	}
	md := rep.Markdown()
	wantLine := "equal 0 of 1 measured, 0 not measured, 1 different by decision"
	if !strings.Contains(md, wantLine) {
		t.Fatalf("markdown missing %q:\n%s", wantLine, md)
	}
}

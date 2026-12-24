package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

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

func TestCombinedSummary(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, rep oracle.Report) string {
		data, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	d := write("darwin.json", oracle.Report{OS: "darwin", Counts: map[string]int{oracle.Same: 2, oracle.Different: 22, oracle.Inconclusive: 1, oracle.Blocked: 1}})
	w := write("windows.json", oracle.Report{OS: "windows", Counts: map[string]int{oracle.Same: 3, oracle.Different: 19, oracle.Inconclusive: 0, oracle.Blocked: 2}})
	out := filepath.Join(dir, "summary.txt")
	if err := writeSummary([]string{"-out", out, d, w, filepath.Join(dir, "missing.json")}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "Total (darwin + windows): 5 same, 41 different, 1 inconclusive, 3 blocked\n"
	if string(got) != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

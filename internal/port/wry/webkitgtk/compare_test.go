// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The comparison with the published wry may accept only runs that came to their end. Here it gets files instead of
// programs: the recordings for both sides, and mostly the same damage on both.
func TestComparisonNeedsAnEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("compare.sh is for Linux")
	}
	script, err := os.ReadFile("testdata/webview/compare.sh")
	ok(t, err)
	recordings, err := filepath.Glob("testdata/webview/recordings/*.txt")
	ok(t, err)
	eq(t, "recordings", len(recordings), 24)

	type files = map[string]string // of one scenario, by their endings
	// compare runs the check after change has altered the files.
	compare := func(change func(side, scenario string, f files)) (string, bool) {
		dir := t.TempDir()
		ok(t, os.WriteFile(filepath.Join(dir, "compare.sh"), script, 0o600))
		for _, side := range []string{"rust", "go"} {
			ok(t, os.MkdirAll(filepath.Join(dir, "work", side), 0o700))
			for _, recording := range recordings {
				b, err := os.ReadFile(recording)
				ok(t, err)
				scenario := strings.TrimSuffix(filepath.Base(recording), ".txt")
				f := files{"txt": string(b), "status": "0\n"}
				change(side, scenario, f)
				for ending, text := range f {
					ok(t, os.WriteFile(filepath.Join(dir, "work", side, scenario+"."+ending), []byte(text), 0o600))
				}
			}
		}
		out, err := exec.Command("sh", filepath.Join(dir, "compare.sh"), "check").CombinedOutput()
		if _, exited := err.(*exec.ExitError); err != nil && !exited {
			t.Fatal(err)
		}
		return string(out), err == nil
	}

	if out, good := compare(func(string, string, files) {}); !good || strings.Count(out, "equal: ") != 24 {
		t.Fatalf("the recordings are refused:\n%s", out)
	}

	cut := func(from string) func(files) {
		return func(f files) {
			before, _, found := strings.Cut(f["txt"], from)
			if !found {
				t.Errorf("no %q", from)
			}
			f["txt"] = before
		}
	}
	both := []string{"rust", "go"}
	cases := []struct {
		scenario string
		sides    []string
		change   func(files)
		want     string
	}{
		{"eval", both, func(f files) { f["status"] = "124\n" }, "exit status 124"}, // both killed by the timeout
		{"scheme", both[:1], func(f files) { f["status"] = "101\n" }, "exit status 101"},
		{"bounds", both[1:], func(f files) { f["status"] = "2\n" }, "exit status 2"},
		{"cookie", both, func(f files) { delete(f, "status") }, "exit status missing"},
		{"drag", both, func(f files) { f["txt"] = "" }, "no output"},
		{"version", both, func(f files) { delete(f, "txt") }, "no output"},
		{"mouse", both, func(f files) { f["txt"] += "timeout: page\n" }, "a step did not end"},
		{"x11", both, cut("# closed"), "does not end with"},
		{"shared", both, cut("title: second \"four\""), "does not end with"},
		{"close-ipc", both, cut("load: again finished"), "does not end with"},
		{"close-title", both, func(f files) {
			f["txt"] = strings.Replace(f["txt"], "close: in title true", "close: in title false", 1)
		}, "the web view was not closed in the handler"},
	}
	out, good := compare(func(side, scenario string, f files) {
		for _, c := range cases {
			if c.scenario == scenario && slices.Contains(c.sides, side) {
				c.change(f)
			}
		}
		if scenario == "window" && side == "go" { // came to its end, but is not the same
			f["txt"] += "eval: x\n"
		}
	})
	for _, c := range cases {
		for _, side := range both {
			line := side + " " + c.scenario + ": " + c.want
			if strings.Contains("\n"+out, "\n"+line) != slices.Contains(c.sides, side) {
				t.Errorf("%q is wrong", line)
			}
		}
		if !strings.Contains(out, "\nnot compared: "+c.scenario+"\n") {
			t.Errorf("%s was compared", c.scenario)
		}
	}
	if good || !strings.Contains(out, "\n+eval: x\n") || strings.Contains(out, "equal: window") || strings.Count(out, "equal: ") != 24-len(cases)-1 {
		t.Errorf("accepted: %v:\n%s", good, out)
	}

	// Every scenario needs an end of its own: here each one stops after its first line.
	out, good = compare(func(_, scenario string, f files) {
		f["txt"], _, _ = strings.Cut(f["txt"], "\n")
		if scenario == "version" {
			f["txt"] = "version: 0 parts"
		}
	})
	if good || strings.Contains(out, "equal: ") || strings.Count(out, ": does not end with ") != 48 {
		t.Errorf("accepted: %v:\n%s", good, out)
	}
}

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestRepositoryLedger validates every committed row and Go reference. It needs no
// network, so it runs with the normal tests; CI also compares with the sources.
func TestRepositoryLedger(t *testing.T) {
	l, err := openLedger("../..")
	if err != nil {
		t.Fatal(err)
	}
	if l.count() == 0 {
		t.Fatal("the ledger is empty")
	}
	for i, p := range l.checkRows() {
		if i == 20 {
			t.Fatal("more problems follow")
		}
		t.Error(p)
	}
}

func write(t *testing.T, root, file, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, files map[string]string) []upstreamEntry {
	t.Helper()
	root := t.TempDir()
	for f, src := range files {
		write(t, root, f, src)
	}
	entries, errs := scanCrate(root)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return entries
}

func TestScanCrate(t *testing.T) {
	entries := scan(t, map[string]string{
		"src/lib.rs": `
#[cfg(target_os = "macos")]
mod mac;
#[cfg(windows)]
#[path = "win.rs"]
mod imp;
#[cfg(any(target_os = "ios", target_os = "android"))]
mod mobile { pub fn plugin() {} }
pub trait Run { fn run(&self); }
impl<T> Run for Vec<T> { fn run(&self) { fn nested() {} } }
#[cfg(not(feature = "x"))]
fn always_possible() {}
#[cfg(test)]
mod tests { fn helper() {} #[test] fn works() {} }
`,
		"src/mac.rs": `fn a() {} #[cfg(windows)] fn never() {}`,
		"src/win.rs": `
struct W;
impl W { fn new() {} }
fn wndproc(msg: u32) { match msg { win32wm::WM_SIZE => {} WM_CLOSE | WM_DESTROY => {} _ => {} } }
`,
	})
	got := map[string]string{}
	for _, e := range entries {
		got[strings.TrimPrefix(e.File, "src/")+" "+e.ID] = e.Kind + " " + e.OS.String()
	}
	all := osAll.String()
	want := map[string]string{
		"lib.rs mobile::plugin":            "fn ios,android",
		"lib.rs trait Run::run":            "trait-fn " + all,
		"lib.rs <Vec as Run>":              "impl " + all,
		"lib.rs <Vec as Run>::run":         "method " + all,
		"lib.rs <Vec as Run>::run::nested": "fn " + all,
		"lib.rs always_possible":           "fn " + all,
		"lib.rs tests::works":              "test " + all,
		"mac.rs a":                         "fn macos",
		"win.rs W::new":                    "method windows",
		"win.rs wndproc":                   "fn windows",
		"win.rs wndproc::on WM_SIZE":       "branch windows",
		"win.rs wndproc::on WM_CLOSE":      "branch windows",
		"win.rs wndproc::on WM_DESTROY":    "branch windows",
	}
	if !reflect.DeepEqual(got, want) {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %q, want %q", k, got[k], v)
			}
			delete(got, k)
		}
		for k, v := range got {
			t.Errorf("unexpected %s = %q", k, v)
		}
	}
}

func TestScanCrateReportsUnreachedFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/lib.rs", "fn a() {}")
	write(t, root, "src/orphan.rs", "fn b() {}")
	if _, errs := scanCrate(root); len(errs) != 1 || !strings.Contains(errs[0].Error(), "orphan.rs") {
		t.Fatalf("errors = %v, want one about orphan.rs", errs)
	}
}

// fixture is a repository with two reviewed rows and matching upstream entries.
func fixture(t *testing.T) (string, map[string][]upstreamEntry) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "port/upstream.json", `[{"name":"c","version":"1.0.0"}]`)
	write(t, root, "pkg/w.go", "package pkg\n\ntype W struct{}\n\nfunc (w *W) Show(m int) {\n\tswitch m {\n\tcase WM_SIZE:\n\t}\n}\n")
	write(t, root, "port/ledger/c/src/lib.tsv", header+"\n"+
		"1\twindows\tfn\tshow\tported\tread\tpkg/w.go#W.Show@WM_SIZE\t\n"+
		"2\tmacos,windows\tfn\thide\tmissing\tread:windows\t\tNothing hides.\n")
	return root, map[string][]upstreamEntry{"c/src/lib.rs": {
		{File: "src/lib.rs", Line: 1, OS: osWindows, Kind: kindFn, ID: "show"},
		{File: "src/lib.rs", Line: 2, OS: osMacOS | osWindows, Kind: kindFn, ID: "hide"},
	}}
}

func problems(t *testing.T, root string, up map[string][]upstreamEntry) []string {
	t.Helper()
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	return append(l.checkUpstream(up), l.checkRows()...)
}

func wantProblem(t *testing.T, got []string, want string) {
	t.Helper()
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Errorf("problems = %q, want exactly one with %q", got, want)
	}
}

func TestCheck(t *testing.T) {
	root, up := fixture(t)
	if got := problems(t, root, up); len(got) != 0 {
		t.Fatalf("clean fixture has problems: %q", got)
	}

	const f = "c/src/lib.rs"
	extra := map[string][]upstreamEntry{f: append(append([]upstreamEntry(nil), up[f]...), upstreamEntry{File: "src/lib.rs", Line: 9, OS: osLinux, Kind: kindFn, ID: "new_one"})}
	wantProblem(t, problems(t, root, extra), "new_one is not in the ledger")
	wantProblem(t, problems(t, root, map[string][]upstreamEntry{f: up[f][:1]}), "hide has no upstream entry")

	write(t, root, "pkg/w.go", "package pkg\n\ntype W struct{}\n\nfunc (w *W) Display() {}\n")
	wantProblem(t, problems(t, root, up), "has no symbol W.Show")
	write(t, root, "pkg/w.go", "package pkg\n\ntype W struct{}\n\nfunc (w *W) Show(m int) {}\n")
	wantProblem(t, problems(t, root, up), "does not mention WM_SIZE")
	if err := os.Remove(filepath.Join(root, "pkg", "w.go")); err != nil {
		t.Fatal(err)
	}
	if got := problems(t, root, up); len(got) != 1 {
		t.Errorf("deleted Go file: problems = %q, want one", got)
	}
}

func TestRowProblem(t *testing.T) {
	both := osMacOS | osWindows
	for _, tc := range []struct {
		name string
		row  row
		want string
	}{
		{"unreviewed", row{OS: both, Status: stUnreviewed}, ""},
		{"ported", row{OS: both, Status: stPorted, Evidence: "unit", Go: "a.go#B"}, ""},
		{"partial evidence", row{OS: both | osLinux, Status: stMissing, Evidence: "read:macos,windows", Note: "x"}, ""},
		{"guessed", row{OS: both, Status: stPorted, Go: "a.go#B"}, "needs evidence"},
		{"evidence without review", row{OS: both, Status: stUnreviewed, Evidence: "read"}, "cannot have evidence"},
		{"ported to nothing", row{OS: both, Status: stPorted, Evidence: "read"}, "needs a Go reference"},
		{"ported with a difference", row{OS: both, Status: stPorted, Evidence: "read", Go: "a.go#B", Note: "but"}, "cannot have a note"},
		{"unexplained", row{OS: both, Status: stMissing, Evidence: "read"}, "needs a note"},
		{"evidence for another system", row{OS: both, Status: stMissing, Evidence: "read:linux", Note: "x"}, "must name systems"},
		{"unknown status", row{OS: both, Status: "done"}, "unknown status"},
	} {
		if got := tc.row.problem(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: problem = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestUpdateKeepsReviews(t *testing.T) {
	root, up := fixture(t)
	const f = "c/src/lib.rs"
	up[f][0].Line = 40
	up[f] = append(up[f], upstreamEntry{File: "src/lib.rs", Line: 50, OS: osLinux, Kind: kindFn, ID: "new_one"})
	l, err := openLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.update(up); err != nil {
		t.Fatal(err)
	}
	if got := problems(t, root, up); len(got) != 0 {
		t.Fatalf("after update: %q", got)
	}
	l, _ = openLedger(root)
	if r := l.rows[f][0]; r.Line != 40 || r.Status != stPorted {
		t.Errorf("reviewed row = %+v, want line 40 and still ported", r)
	}
	if r := l.rows[f][2]; r.Status != stUnreviewed {
		t.Errorf("new row status = %s, want unreviewed", r.Status)
	}
}

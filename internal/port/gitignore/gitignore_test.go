// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT

package gitignore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func giFromStr(t *testing.T, root, s string) *Gitignore {
	t.Helper()
	b := NewBuilder(root)
	if err := b.AddString("", s); err != nil {
		t.Fatalf("AddString(%q) failed: %v", s, err)
	}
	gi, err := b.Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	return gi
}

func TestUpstreamIgnoreSuite(t *testing.T) {
	const root = "/repo/project"
	ignored := []struct {
		name  string
		root  string
		gi    string
		path  string
		isDir bool
	}{
		{"ig1", root, "months", "months", false},
		{"ig2", root, "*.lock", "Cargo.lock", false},
		{"ig3", root, "*.rs", "src/main.rs", false},
		{"ig4", root, "src/*.rs", "src/main.rs", false},
		{"ig5", root, "/*.c", "cat-file.c", false},
		{"ig6", root, "/src/*.rs", "src/main.rs", false},
		{"ig7", root, "!src/main.rs\n*.rs", "src/main.rs", false},
		{"ig8", root, "foo/", "foo", true},
		{"ig9", root, "**/foo", "foo", false},
		{"ig10", root, "**/foo", "src/foo", false},
		{"ig11", root, "**/foo/**", "src/foo/bar", false},
		{"ig12", root, "**/foo/**", "wat/src/foo/bar/baz", false},
		{"ig13", root, "**/foo/bar", "foo/bar", false},
		{"ig14", root, "**/foo/bar", "src/foo/bar", false},
		{"ig15", root, "abc/**", "abc/x", false},
		{"ig16", root, "abc/**", "abc/x/y", false},
		{"ig17", root, "abc/**", "abc/x/y/z", false},
		{"ig18", root, "a/**/b", "a/b", false},
		{"ig19", root, "a/**/b", "a/x/b", false},
		{"ig20", root, "a/**/b", "a/x/y/b", false},
		{"ig21", root, `\!xy`, "!xy", false},
		{"ig22", root, `\#foo`, "#foo", false},
		{"ig23", root, "foo", "./foo", false},
		{"ig24", root, "target", "grep/target", false},
		{"ig25", root, "Cargo.lock", "./tabwriter-bin/Cargo.lock", false},
		{"ig26", root, "/foo/bar/baz", "./foo/bar/baz", false},
		{"ig27", root, "foo/", "xyz/foo", true},
		{"ig28", "./src", "/llvm/", "./src/llvm", true},
		{"ig29", root, "node_modules/ ", "node_modules", true},
		{"ig30", root, "**/", "foo/bar", true},
		{"ig31", root, "path1/*", "path1/foo", false},
		{"ig32", root, ".a/b", ".a/b", false},
		{"ig33", "./", ".a/b", ".a/b", false},
		{"ig34", ".", ".a/b", ".a/b", false},
		{"ig35", "./.", ".a/b", ".a/b", false},
		{"ig36", "././", ".a/b", ".a/b", false},
		{"ig37", "././.", ".a/b", ".a/b", false},
		{"ig38", root, `\[`, "[", false},
		{"ig39", root, `\?`, "?", false},
		{"ig40", root, `\*`, "*", false},
		{"ig41", root, `\a`, "a", false},
		{"ig42", root, "s*.rs", "sfoo.rs", false},
		{"ig43", root, "**", "foo.rs", false},
		{"ig44", root, "**/**/*", "a/foo.rs", false},
	}
	for _, tc := range ignored {
		t.Run(tc.name, func(t *testing.T) {
			gi := giFromStr(t, tc.root, tc.gi)
			if !gi.Matched(tc.path, tc.isDir).IsIgnore() {
				t.Fatalf("expected ignore for root=%q gi=%q path=%q isDir=%v", tc.root, tc.gi, tc.path, tc.isDir)
			}
		})
	}

	notIgnored := []struct {
		name  string
		root  string
		gi    string
		path  string
		isDir bool
	}{
		{"ignot1", root, "amonths", "months", false},
		{"ignot2", root, "monthsa", "months", false},
		{"ignot3", root, "/src/*.rs", "src/grep/src/main.rs", false},
		{"ignot4", root, "/*.c", "mozilla-sha1/sha1.c", false},
		{"ignot6", root, "*.rs\n!src/main.rs", "src/main.rs", false},
		{"ignot7", root, "foo/", "foo", false},
		{"ignot8", root, "**/foo/**", "wat/src/afoo/bar/baz", false},
		{"ignot9", root, "**/foo/**", "wat/src/fooa/bar/baz", false},
		{"ignot10", root, "**/foo/bar", "foo/src/bar", false},
		{"ignot11", root, "#foo", "#foo", false},
		{"ignot12", root, "\n\n\n", "foo", false},
		{"ignot13", root, "foo/**", "foo", true},
		{"ignot14", "./third_party/protobuf", "m4/ltoptions.m4", "./third_party/protobuf/csharp/src/packages/repositories.config", false},
		{"ignot15", root, "!/bar", "foo/bar", false},
		{"ignot16", root, "*\n!**/", "foo", true},
		{"ignot17", root, "src/*.rs", "src/grep/src/main.rs", false},
		{"ignot18", root, "path1/*", "path2/path1/foo", false},
		{"ignot19", root, "s*.rs", "src/foo.rs", false},
		{"reg106", "/", " ", "foo", false},
	}
	for _, tc := range notIgnored {
		t.Run(tc.name, func(t *testing.T) {
			gi := giFromStr(t, tc.root, tc.gi)
			if gi.Matched(tc.path, tc.isDir).IsIgnore() {
				t.Fatalf("expected NOT ignore for root=%q gi=%q path=%q isDir=%v", tc.root, tc.gi, tc.path, tc.isDir)
			}
		})
	}
}

func TestReview162BlockersAndEdgeCases(t *testing.T) {
	// Blocker 3: gen/ followed by !gen/keep.txt must protect gen/keep.txt
	gi := giFromStr(t, "/proj", "gen/\n!gen/keep.txt\n")
	if gi.MatchedPathOrAnyParents("gen/keep.txt", false).Kind != MatchWhitelist {
		t.Fatalf("expected whitelist for gen/keep.txt")
	}
	if !gi.MatchedPathOrAnyParents("gen/drop.rs", false).IsIgnore() {
		t.Fatalf("expected ignore for gen/drop.rs (via parent gen/)")
	}
	if !gi.MatchedPathOrAnyParents("gen/sub/deep/x.rs", false).IsIgnore() {
		t.Fatalf("expected ignore for gen/sub/deep/x.rs")
	}

	// ** edge cases from review-162.md
	gi2 := giFromStr(t, "/proj", "gen/**\n")
	if gi2.Matched("generated/x", false).IsIgnore() {
		t.Fatalf("gen/** must not match generated/x")
	}
	if !gi2.Matched("gen/a.txt", false).IsIgnore() {
		t.Fatalf("gen/** must match gen/a.txt")
	}
	if got := gi2.globs[0].Actual(); got != "gen/**/*" {
		t.Fatalf("gen/** must expand Actual() to gen/**/*, got %q", got)
	}
	// Rust Path::parent("foo") returns Some(""), so "**/\n" ignores bare filenames via parent.
	giParent := giFromStr(t, "/proj", "**/\n")
	if !giParent.MatchedPathOrAnyParents("foo", false).IsIgnore() {
		t.Fatalf("**/ must ignore bare filename via empty parent (matching Rust Path::parent)")
	}

	gi3 := giFromStr(t, "/proj", "foo/**/bar\n")
	if gi3.Matched("foo bar", false).IsIgnore() {
		t.Fatalf("foo/**/bar must not match 'foo bar'")
	}
	if !gi3.Matched("foo/bar", false).IsIgnore() {
		t.Fatalf("foo/**/bar must match foo/bar")
	}
	if !gi3.Matched("foo/x/y/bar", false).IsIgnore() {
		t.Fatalf("foo/**/bar must match foo/x/y/bar")
	}

	gi4 := giFromStr(t, "/proj", "**/gen/**\n")
	if !gi4.Matched("gen/a.txt", false).IsIgnore() {
		t.Fatalf("**/gen/** must match gen/a.txt")
	}
	if !gi4.Matched("src/gen/a.txt", false).IsIgnore() {
		t.Fatalf("**/gen/** must match src/gen/a.txt")
	}

	// BOM, trailing spaces, escaped trailing space, braces, classes, unclosed class
	gi5 := giFromStr(t, "/proj", "\ufeff*.{rs,toml}\ntrailing\\ \n[abc\n")
	if !gi5.Matched("src/main.rs", false).IsIgnore() || !gi5.Matched("Cargo.toml", false).IsIgnore() {
		t.Fatalf("BOM + braces failed")
	}
	if gi5.Matched("Cargo.lock", false).IsIgnore() {
		t.Fatalf("braces over-matched")
	}
	if !gi5.Matched("trailing ", false).IsIgnore() || gi5.Matched("trailing", false).IsIgnore() {
		t.Fatalf("escaped trailing space failed")
	}
	if !gi5.Matched("[abc", false).IsIgnore() {
		t.Fatalf("unclosed class should match literal '['")
	}

	// Windows separators parameter
	bw := NewBuilder(`C:\proj`).WindowsSeparators(true)
	if err := bw.AddString("", "gen/\n!gen/keep.txt\n"); err != nil {
		t.Fatal(err)
	}
	giw, err := bw.Build()
	if err != nil {
		t.Fatal(err)
	}
	if giw.MatchedPathOrAnyParents(`C:\proj\gen\keep.txt`, false).Kind != MatchWhitelist {
		t.Fatalf("Windows keep.txt should be whitelisted")
	}
	if !giw.MatchedPathOrAnyParents(`C:\proj\gen\drop.rs`, false).IsIgnore() {
		t.Fatalf("Windows drop.rs should be ignored")
	}

	// Checked error for absolute path outside root
	if _, err := gi.MatchedPathOrAnyParentsChecked("/other/file", false); !errors.Is(err, ErrPathNotUnderRoot) {
		t.Fatalf("expected ErrPathNotUnderRoot, got %v", err)
	}

	// Real file AddFile with BOM + missing file
	dir := t.TempDir()
	giPath := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(giPath, []byte("\ufeffgen/\n!gen/keep.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gif, errs := New(giPath, false)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}
	if gif.NumIgnores() != 1 || gif.NumWhitelists() != 1 {
		t.Fatalf("unexpected counts: ign=%d wl=%d", gif.NumIgnores(), gif.NumWhitelists())
	}
	if !gif.Matched(filepath.Join(dir, "gen"), true).IsIgnore() {
		t.Fatalf("expected dir gen ignored")
	}
	if _, errs := New(filepath.Join(dir, "missing.gitignore"), false); len(errs) != 0 {
		t.Fatalf("missing file should not error: %v", errs)
	}
}

func TestGlobErrorsAndCaseInsensitive(t *testing.T) {
	if err := NewBuilder("/").AddLine("", "{a,b"); !errors.Is(err, ErrUnclosedAlternates) {
		t.Fatalf("want ErrUnclosedAlternates, got %v", err)
	}
	if err := NewBuilder("/").AddLine("", "a,b}"); !errors.Is(err, ErrUnopenedAlternates) {
		t.Fatalf("want ErrUnopenedAlternates, got %v", err)
	}
	if err := NewBuilder("/").AddLine("", "[z-a]"); err == nil {
		t.Fatal("expected invalid range error")
	}
	if err := NewBuilder("/").AllowUnclosedClass(false).AddLine("", "[abc"); !errors.Is(err, ErrUnclosedClass) {
		t.Fatalf("want ErrUnclosedClass, got %v", err)
	}

	gi, err := NewBuilder("/").CaseInsensitive(true).Build()
	_ = err
	b := NewBuilder("/").CaseInsensitive(true)
	if err := b.AddString("", "*.html\n"); err != nil {
		t.Fatal(err)
	}
	gi, err = b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !gi.Matched("foo.HTML", false).IsIgnore() || gi.Matched("foo.htm", false).IsIgnore() {
		t.Fatalf("case insensitive failed")
	}
	_ = gi
}

func TestCommittedRustSampleFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/ignore_0_4_33_sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytesReader(data))
	sc.Buffer(nil, 4<<20)
	checked := 0
	for sc.Scan() {
		var row oracleIgnoreRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		verifyOracleRow(t, row)
		checked += len(row.Queries)
	}
	if checked < 500 {
		t.Fatalf("expected at least 500 sample checks, got %d", checked)
	}
}

func bytesReader(b []byte) *sliceReader { return &sliceReader{b: b} }

type sliceReader struct {
	b []byte
	i int
}

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, errors.New("EOF")
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

type oracleIgnoreRow struct {
	Name            string `json:"name"`
	Root            string `json:"root"`
	CaseInsensitive bool   `json:"case_insensitive"`
	Gitignore       string `json:"gitignore"`
	Queries         []struct {
		Path  string `json:"path"`
		IsDir bool   `json:"is_dir"`
	} `json:"queries"`
	Ok      bool       `json:"ok"`
	Err     string     `json:"err"`
	Results [][]string `json:"results"`
}

func matchStr(m Match) string {
	switch m.Kind {
	case MatchIgnore:
		return "ignore"
	case MatchWhitelist:
		return "whitelist"
	default:
		return "none"
	}
}

func verifyOracleRow(t *testing.T, row oracleIgnoreRow) {
	t.Helper()
	b := NewBuilder(row.Root).CaseInsensitive(row.CaseInsensitive)
	err := b.AddString("", row.Gitignore)
	if (err == nil) != row.Ok {
		t.Fatalf("case %s: ok mismatch rust=%v (%s) go=%v (%v)", row.Name, row.Ok, row.Err, err == nil, err)
	}
	if !row.Ok {
		return
	}
	gi, err := b.Build()
	if err != nil {
		t.Fatalf("case %s: build err: %v", row.Name, err)
	}
	for i, q := range row.Queries {
		wantM := row.Results[i][0]
		wantMP := row.Results[i][1]
		gotM := matchStr(gi.Matched(q.Path, q.IsDir))
		if gotM != wantM {
			t.Errorf("case %s path=%q isDir=%v Matched: go=%s rust=%s (gi=%q)", row.Name, q.Path, q.IsDir, gotM, wantM, row.Gitignore)
		}
		if wantMP != "skip" {
			gotMP := matchStr(gi.MatchedPathOrAnyParents(q.Path, q.IsDir))
			if gotMP != wantMP {
				t.Errorf("case %s path=%q isDir=%v MatchedPathOrAnyParents: go=%s rust=%s (gi=%q)", row.Name, q.Path, q.IsDir, gotMP, wantMP, row.Gitignore)
			}
		}
	}
}

func TestOracleIfSet(t *testing.T) {
	inPath := os.Getenv("IGNORE_ORACLE_IN")
	outPath := os.Getenv("IGNORE_ORACLE_OUT")
	if inPath == "" || outPath == "" {
		t.Skip("IGNORE_ORACLE_IN / IGNORE_ORACLE_OUT not set")
	}
	fin, err := os.Open(inPath)
	if err != nil {
		t.Fatal(err)
	}
	defer fin.Close()
	fout, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer fout.Close()
	si := bufio.NewScanner(fin)
	si.Buffer(nil, 4<<20)
	so := bufio.NewScanner(fout)
	so.Buffer(nil, 4<<20)
	sets, evals := 0, 0
	for si.Scan() && so.Scan() {
		var row oracleIgnoreRow
		if err := json.Unmarshal(si.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		var res struct {
			Ok      bool       `json:"ok"`
			Err     string     `json:"err"`
			Results [][]string `json:"results"`
		}
		if err := json.Unmarshal(so.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		row.Ok = res.Ok
		row.Err = res.Err
		row.Results = res.Results
		verifyOracleRow(t, row)
		sets++
		evals += len(row.Queries)
	}
	t.Log(fmt.Sprintf("VERIFIED %d rulesets, %d path evaluations (%d total decisions)", sets, evals, evals*2))
}

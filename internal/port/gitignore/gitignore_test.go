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
	"runtime"
	"strings"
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
	gif, errs := New(giPath, runtime.GOOS == "windows")
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}
	if gif.NumIgnores() != 1 || gif.NumWhitelists() != 1 {
		t.Fatalf("unexpected counts: ign=%d wl=%d", gif.NumIgnores(), gif.NumWhitelists())
	}
	if !gif.Matched(filepath.Join(dir, "gen"), true).IsIgnore() {
		t.Fatalf("expected dir gen ignored")
	}
	if _, errs := New(filepath.Join(dir, "missing.gitignore"), runtime.GOOS == "windows"); len(errs) != 0 {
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

func TestReview170BlockersAndComplexity(t *testing.T) {
	// 1. Byte-level matching (?-u): 한.txt is 3 UTF-8 bytes + ".txt".
	b := NewBuilder(".")
	if err := b.AddString("", "*.txt\n!???.txt\n"); err != nil {
		t.Fatal(err)
	}
	gi, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !gi.Matched("한.txt", false).IsWhitelist() {
		t.Fatalf("한.txt should be whitelisted by !???.txt (3 UTF-8 bytes)")
	}
	b2 := NewBuilder(".")
	_ = b2.AddString("", "?.txt\n")
	gi2, _ := b2.Build()
	if gi2.Matched("한.txt", false).IsIgnore() {
		t.Fatalf("?.txt must not match 3-byte 한.txt")
	}
	if !gi2.Matched("\xff.txt", false).IsIgnore() {
		t.Fatalf("?.txt must match single raw byte 0xff")
	}
	// ASCII-only case folding when case-insensitive: ä must not match Ä.
	b3 := NewBuilder(".").CaseInsensitive(true)
	_ = b3.AddString("", "ä\n")
	gi3, _ := b3.Build()
	if gi3.Matched("Ä", false).IsIgnore() {
		t.Fatalf("ASCII-only case folding must not fold ä to Ä")
	}

	// 2. Empty alternatives elided while retaining surrounding tokens.
	b4 := NewBuilder(".")
	_ = b4.AddString("", "*.txt\n!{,}user.txt\n")
	gi4, _ := b4.Build()
	if !gi4.Matched("user.txt", false).IsWhitelist() {
		t.Fatalf("!{,}user.txt must whitelist user.txt")
	}
	// Nested empty alternatives.
	b4n := NewBuilder(".")
	_ = b4n.AddString("", "*.txt\n!{{,},{}}user.txt\n")
	gi4n, _ := b4n.Build()
	if !gi4n.Matched("user.txt", false).IsWhitelist() {
		t.Fatalf("!{{,},{}}user.txt must whitelist user.txt")
	}

	// 3a. Invalid UTF-8 stops AddReader with a partial error, keeping earlier rules.
	b5 := NewBuilder(".")
	errs := b5.AddReader(".gitignore", strings.NewReader("*.txt\n!user.txt\n\xff\nuser.txt\n"))
	if len(errs) == 0 {
		t.Fatalf("expected invalid UTF-8 error")
	}
	gi5, _ := b5.Build()
	if !gi5.Matched("user.txt", false).IsWhitelist() {
		t.Fatalf("rule after invalid UTF-8 must not be loaded; user.txt must remain whitelisted")
	}

	// 3b. Comment line over 4 MiB must not stop AddReader (no bufio.Scanner limit).
	huge := "*.txt\n#" + strings.Repeat("A", (4<<20)+1024) + "\n!user.txt\n"
	b6 := NewBuilder(".")
	if errs := b6.AddReader(".gitignore", strings.NewReader(huge)); len(errs) != 0 {
		t.Fatalf("unexpected error on >4 MiB comment line: %v", errs)
	}
	gi6, _ := b6.Build()
	if !gi6.Matched("user.txt", false).IsWhitelist() {
		t.Fatalf("!user.txt after >4 MiB comment line must whitelist user.txt")
	}

	// 3c. Unix c:file.txt is NOT rooted; doubled slashes in gen//keep.txt still match parent gen/.
	b7 := NewBuilder(".")
	_ = b7.AddString("", "*.txt\n")
	gi7, _ := b7.Build()
	m, err := gi7.MatchedPathOrAnyParentsChecked("c:file.txt", false)
	if err != nil || !m.IsIgnore() {
		t.Fatalf("c:file.txt on Unix should match *.txt without error, got %v, %v", m, err)
	}
	b8 := NewBuilder(".")
	_ = b8.AddString("", "gen/\n!gen/keep.txt\n")
	gi8, _ := b8.Build()
	if !gi8.MatchedPathOrAnyParents("gen//keep.txt", false).IsIgnore() {
		t.Fatalf("gen//keep.txt must match ignored parent gen/")
	}
	bDot := NewBuilder(".")
	_ = bDot.AddString("", "[^a]\n")
	giDot, _ := bDot.Build()
	if giDot.MatchedPathOrAnyParents("gen/./keep.txt", false).IsIgnore() {
		t.Fatalf("gen/./keep.txt parent should skip '.' and not match [^a]")
	}

	// 5. Shared continuation state across alternatives: {a,a}^18 z against 18 a's + b.
	pat := strings.Repeat("{a,a}", 18) + "z"
	path := strings.Repeat("a", 18) + "b"
	bp := NewBuilder(".")
	if err := bp.AddLine("", pat); err != nil {
		t.Fatal(err)
	}
	gip, _ := bp.Build()
	var allocBytes uint64
	allocs := testing.AllocsPerRun(10, func() {
		if gip.Matched(path, false).IsIgnore() {
			t.Fatal("should not match")
		}
	})
	_ = allocBytes
	if allocs > 20 {
		t.Fatalf("too many allocations (%v) for alternating NFA match", allocs)
	}
}

func TestBuildLimitsAndParentDotAndWindowsDrive(t *testing.T) {
	// 1. Nesting limit (generated regex AST depth <= 100) fails closed with unrelated *.txt rule.
	dir := t.TempDir()
	// Plain nested braces around `other`: depth = 1 (outer) + 1 (concat with **/) + max(4, 97+1) = 100 -> ok; 98 -> 101 > 100 -> fail.
	okRule := "*.txt\n" + strings.Repeat("{", 97) + "other" + strings.Repeat("}", 97) + "\n"
	okPath := filepath.Join(dir, "ok.gitignore")
	if err := os.WriteFile(okPath, []byte(okRule), 0o644); err != nil {
		t.Fatal(err)
	}
	giOK, errs := New(okPath, runtime.GOOS == "windows")
	if len(errs) != 0 || giOK.Len() != 2 {
		t.Fatalf("depth 97 plain braces should build 2 rules with no error, got len=%d errs=%v", giOK.Len(), errs)
	}
	if !giOK.MatchedPathOrAnyParents(filepath.Join(dir, "safe.txt"), false).IsIgnore() {
		t.Fatalf("expected safe.txt ignored via unrelated *.txt rule")
	}

	// Plain braces at 98 (Rust fails at 249), `{a,` at 50 (Rust fails at 125),
	// and `{ab` at 50 / 60 (Rust fails at 125) must all fail closed.
	for _, tc := range []struct {
		name string
		rule string
	}{
		{"plain98", "*.txt\n" + strings.Repeat("{", 98) + "other" + strings.Repeat("}", 98) + "\n"},
		{"alt50", "*.txt\n" + strings.Repeat("{a,", 50) + "z" + strings.Repeat("}", 50) + "\n"},
		{"alt125", "*.txt\n" + strings.Repeat("{a,", 125) + "z" + strings.Repeat("}", 125) + "\n"},
		{"concat50", "*.txt\n" + strings.Repeat("{ab", 50) + "z" + strings.Repeat("}", 50) + "\n"},
		{"concat60", "*.txt\n" + strings.Repeat("{ab", 60) + "z" + strings.Repeat("}", 60) + "\n"},
	} {
		p := filepath.Join(dir, tc.name+".gitignore")
		if err := os.WriteFile(p, []byte(tc.rule), 0o644); err != nil {
			t.Fatal(err)
		}
		giBad, errs := New(p, runtime.GOOS == "windows")
		if len(errs) == 0 || !errors.Is(errs[0], ErrRegexNestLimit) || giBad.Len() != 0 {
			t.Fatalf("%s must fail closed with 0 rules and ErrRegexNestLimit, got len=%d errs=%v", tc.name, giBad.Len(), errs)
		}
		if giBad.MatchedPathOrAnyParents(filepath.Join(dir, "safe.txt"), false).IsIgnore() {
			t.Fatalf("%s must protect safe.txt (empty matcher)", tc.name)
		}
	}

	// 1b. Combined 10 MiB conservative pre-compile budget fails closed on all four d305 families
	// and stops compiling immediately.
	for _, tc := range []struct {
		name string
		rule string
	}{
		{"lines12000_q", "*.txt\n" + strings.Repeat("a?b\n", 12000)},
		{"class33000", "*.txt\n" + strings.Repeat("[acegikmoqsuwyACEGIKMOQSUWY02468]", 33000) + "z\n"},
		{"alt35000", "*.txt\n" + strings.Repeat("{ab,cd}", 35000) + "z\n"},
		{"dstar30000", "*.txt\n" + strings.Repeat("a/**/", 30000) + "z\n"},
	} {
		b := NewBuilder(".")
		_ = b.AddString("", tc.rule)
		gi, err := b.Build()
		if !errors.Is(err, ErrNFASizeLimit) || gi.Len() != 0 {
			t.Fatalf("%s must fail closed with ErrNFASizeLimit and 0 rules, got len=%d err=%v", tc.name, gi.Len(), err)
		}
		if gi.MatchedPathOrAnyParents("safe.txt", false).IsIgnore() {
			t.Fatalf("%s must protect safe.txt", tc.name)
		}
	}

	// 1c. 1,000 ordinary lines still build and match.
	bOrd := NewBuilder(".")
	for i := 0; i < 1000; i++ {
		if err := bOrd.AddLine("", fmt.Sprintf("build/out-%d/*.tmp", i)); err != nil {
			t.Fatal(err)
		}
	}
	giOrd, err := bOrd.Build()
	if err != nil || giOrd.Len() != 1000 {
		t.Fatalf("1,000 ordinary lines should succeed, got len=%d err=%v", giOrd.Len(), err)
	}
	if !giOrd.Matched("build/out-999/a.tmp", false).IsIgnore() {
		t.Fatalf("expected build/out-999/a.tmp ignored")
	}

	// 2. Trailing /. paths follow Rust std::path::Path::parent: a/b/. -> parent is a, gen/. -> parent is "".
	bTrail := NewBuilder(".")
	_ = bTrail.AddString("", "***/*\n")
	giTrail, _ := bTrail.Build()
	if giTrail.MatchedPathOrAnyParents("a/b/.", false).IsIgnore() {
		t.Fatalf("a/b/. parent must be a (not a/b) and not match ***/*")
	}
	bGenDot := NewBuilder(".")
	_ = bGenDot.AddString("", "**[a-z]\n")
	giGenDot, _ := bGenDot.Build()
	if giGenDot.MatchedPathOrAnyParents("gen/.", false).IsIgnore() {
		t.Fatalf("gen/. parent must be empty (not gen) and not match **[a-z]")
	}

	// 3. Explicit Windows C:gen (drive-relative, NOT rooted) vs C:/gen (rooted), and Unix mode.
	bw := NewBuilder(`C:\proj`).WindowsSeparators(true)
	_ = bw.AddString("", "gen/\n!gen/keep.txt\n")
	giw, _ := bw.Build()
	if _, err := giw.MatchedPathOrAnyParentsChecked(`D:\proj\gen`, true); !errors.Is(err, ErrPathNotUnderRoot) {
		t.Fatalf("D:\\proj\\gen should be rejected as rooted outside C:\\proj, got %v", err)
	}
	if _, err := giw.MatchedPathOrAnyParentsChecked(`C:\other\gen`, true); !errors.Is(err, ErrPathNotUnderRoot) {
		t.Fatalf("C:\\other\\gen should be rejected as rooted outside C:\\proj, got %v", err)
	}
	if m, err := giw.MatchedPathOrAnyParentsChecked(`C:gen`, true); err != nil || m.IsIgnore() {
		t.Fatalf("drive-relative C:gen must not be treated as rooted (has_root=false), got %v, %v", m, err)
	}
	if !giw.MatchedPathOrAnyParents(`C:\proj\gen`, true).IsIgnore() {
		t.Fatalf("C:\\proj\\gen should be ignored")
	}
	if !giw.MatchedPathOrAnyParents(`C:\proj\gen\keep.txt`, false).IsWhitelist() {
		t.Fatalf("C:\\proj\\gen\\keep.txt should be whitelisted")
	}

	// 4. Nested alternatives up to depth 30 compile without quadratic patch copying.
	deepOK := strings.Repeat("{a,", 30) + "z" + strings.Repeat("}", 30)
	var msBefore, msAfter runtime.MemStats
	runtime.ReadMemStats(&msBefore)
	if _, err := parseGlob(deepOK, globOptions{literalSeparator: true, backslashEscape: true, allowUnclosedClass: true}); err != nil {
		t.Fatalf("depth 30 parseGlob failed: %v", err)
	}
	runtime.ReadMemStats(&msAfter)
	if delta := msAfter.TotalAlloc - msBefore.TotalAlloc; delta > 1<<20 {
		t.Fatalf("nested compile allocated too much memory: %d bytes", delta)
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

func TestEmptyAndNearEmptyPatterns(t *testing.T) {
	// parentDir must match Rust std::path::Path::parent() on relative normalized paths:
	// "." and "./." have parent "" (Some("")), while "" and "/" have no parent (None).
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{".", "", true},
		{"./.", "", true},
		{"./", "", true},
		{"", "", false},
		{"/", "", false},
		{"a", "", true},
		{"a/.", "", true},
		{"a/b/.", "a", true},
	} {
		got, ok := parentDir(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("parentDir(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	// Expected values captured directly from ignore 0.4.33:
	// pair format is "<matched><matched_path_or_any_parents>" with 0=None, 1=Ignore, 2=Whitelist.
	kindChar := func(m Match) byte {
		switch m.Kind {
		case MatchIgnore:
			return '1'
		case MatchWhitelist:
			return '2'
		default:
			return '0'
		}
	}

	paths := []string{"", ".", "./", "./.", "a", "a/b", "safe.txt", "dir/safe.txt"}
	cases := []struct {
		rule string
		want []string // [filePair, dirPair] per path in paths
	}{
		{"/", []string{"11/11", "01/01", "11/11", "01/01", "01/01", "01/01", "01/01", "01/01"}},
		{"//", []string{"00/11", "01/01", "00/11", "01/01", "01/01", "01/01", "01/01", "01/01"}},
		{"!/", []string{"22/22", "02/02", "22/22", "02/02", "02/02", "02/02", "02/02", "02/02"}},
		{"/ ", []string{"11/11", "01/01", "11/11", "01/01", "01/01", "01/01", "01/01", "01/01"}},
		{`\/`, []string{"00/11", "01/11", "00/11", "01/11", "01/11", "01/11", "01/11", "01/11"}},
		{"/**", []string{"11/11", "11/11", "11/11", "11/11", "11/11", "11/11", "11/11", "11/11"}},
		{"/**/", []string{"00/11", "01/11", "00/11", "01/11", "01/11", "01/11", "01/11", "01/11"}},
		{"**/", []string{"00/11", "01/11", "00/11", "01/11", "01/11", "01/11", "01/11", "01/11"}},
		{".", []string{"00/00", "11/11", "00/00", "11/11", "00/00", "00/00", "00/00", "00/00"}},
		{"/{,}", []string{"11/11", "01/01", "11/11", "01/01", "01/01", "01/01", "01/01", "01/01"}},
		{"{,}/", []string{"00/11", "01/01", "00/11", "01/01", "01/01", "01/01", "01/01", "01/01"}},
	}

	for _, tc := range cases {
		gi := giFromStr(t, ".", tc.rule+"\n")
		for i, p := range paths {
			gotF := string([]byte{kindChar(gi.Matched(p, false)), kindChar(gi.MatchedPathOrAnyParents(p, false))})
			gotD := string([]byte{kindChar(gi.Matched(p, true)), kindChar(gi.MatchedPathOrAnyParents(p, true))})
			got := gotF + "/" + gotD
			if got != tc.want[i] {
				t.Fatalf("rule %q path %q: got %s, want %s", tc.rule, p, got, tc.want[i])
			}
		}
	}

	// Non-dot root with single-line "/" must also ignore root itself, root/., and children.
	giRoot := giFromStr(t, "/repo/project", "/\n")
	for _, p := range []string{".", "./.", "/repo/project", "/repo/project/.", "/repo/project/a", "/repo/project/a/b"} {
		for _, isDir := range []bool{false, true} {
			if !giRoot.MatchedPathOrAnyParents(p, isDir).IsIgnore() {
				t.Fatalf("rule \"/\" root=/repo/project path=%q isDir=%v: expected ignore", p, isDir)
			}
		}
	}

	// globset 0.4.20 MatchStrategy::new + pathutil::file_name: when case_insensitive
	// is false, BasenameLiteral ("..", "../", "**/..") and RequiredExtension ("*/..",
	// "[a]/..", "?/..") check file_name(path), which is None for any path ending in "..".
	// Literal ("/..", "a/.."), Suffix ("**/a/.."), Regex ("{..,x}"), and ci=true match normally.
	for _, tc := range []struct {
		rule string
		ci   bool
		path string
		dir  bool
		want MatchKind
	}{
		{"..", false, "..", false, MatchNone},
		{"..", false, "a/..", true, MatchNone},
		{"..", false, "../a", false, MatchNone},
		{"..", true, "..", false, MatchIgnore},
		{"..", true, "a/../b", false, MatchIgnore},
		{"../", false, "..", true, MatchNone},
		{"../", true, "..", true, MatchIgnore},
		{"/..", false, "..", false, MatchIgnore},
		{"a/..", false, "a/..", false, MatchIgnore},
		{"**/a/..", false, "a/..", false, MatchIgnore},
		{"*/..", false, "a/..", false, MatchNone},
		{"*/..", true, "a/..", false, MatchIgnore},
		{"[a]/..", false, "a/..", false, MatchNone},
		{"?/..", false, "a/..", false, MatchNone},
		{"{..,x}", false, "..", false, MatchIgnore},
		{"!..", false, "..", false, MatchNone},
		{"!..", true, "..", false, MatchWhitelist},
	} {
		b := NewBuilder(".").CaseInsensitive(tc.ci)
		if err := b.AddString("", tc.rule+"\n"); err != nil {
			t.Fatal(err)
		}
		gi, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		got := gi.MatchedPathOrAnyParents(tc.path, tc.dir).Kind
		if got != tc.want {
			t.Fatalf("rule %q ci=%v path=%q dir=%v: got %v, want %v", tc.rule, tc.ci, tc.path, tc.dir, got, tc.want)
		}
	}

	// Unix strip_prefix (ignore 0.4.33 src/pathutil.rs:99-111): raw byte prefix
	// without trimming a trailing slash from root.
	giTrail := giFromStr(t, "a/b/", "/\n")
	if giTrail.Matched("a/b", false).IsIgnore() {
		t.Fatalf("root=a/b/ must not strip trailing-slashless a/b on Unix")
	}
	giAbsTrail := giFromStr(t, "/a/", "/\n")
	if _, err := giAbsTrail.MatchedPathOrAnyParentsChecked("/a", false); !errors.Is(err, ErrPathNotUnderRoot) {
		t.Fatalf("root=/a/ path=/a: expected ErrPathNotUnderRoot, got %v", err)
	}
	giPref := giFromStr(t, "/repo/project", "/2/a\n")
	if !giPref.Matched("/repo/project2/a", false).IsIgnore() {
		t.Fatalf("root=/repo/project path=/repo/project2/a should byte-strip to 2/a on Unix")
	}
}

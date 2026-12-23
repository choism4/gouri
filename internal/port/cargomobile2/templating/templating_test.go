// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package templating

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
	"github.com/choism4/gouri/internal/port/gitignore"
)

type fakeRunner struct {
	fn func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	if f.fn != nil {
		out, err := f.fn(cmd)
		return util.CheckExitCode(cmd, out, err)
	}
	return util.CommandOutput{}, nil
}

func TestLookupListAndFancyPack(t *testing.T) {
	dir := t.TempDir()
	baseDir := filepath.Join(dir, "base")
	extDir := filepath.Join(dir, "ext")
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ext.toml"), []byte("path = \"ext\"\nbase = \"base\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "brainstorm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := ListAppPacksIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(packs, []string{".hidden", "base", "ext"}) {
		t.Fatalf("packs = %v, want [.hidden base ext]", packs)
	}
	p, err := Lookup(dir, "ext")
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != PackFancy {
		t.Fatalf("expected fancy pack, got %v", p.Kind)
	}
	if _, err := p.ExpectLocal(); err == nil {
		t.Fatal("ExpectLocal should error on fancy pack")
	}
	chain, err := p.Resolve(git.Git{}, nil, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(chain, []string{baseDir, extDir}) {
		t.Fatalf("chain = %v", chain)
	}
	// Resolve propagates submodule commit only when base shares the same submodule path.
	sharedCommit := "abc123"
	var checkoutCalls []util.Command
	rSub := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if len(c.Args) >= 3 && c.Args[2] == "checkout" {
			checkoutCalls = append(checkoutCalls, c)
		}
		return util.CommandOutput{}, nil
	}}
	sameSub := &FancyPack{
		Path:      extDir,
		Submodule: &git.Submodule{Remote: "https://example.com/demo.git", Path: "sub"},
		Base: &Pack{Kind: PackFancy, Fancy: &FancyPack{
			Path:      baseDir,
			Submodule: &git.Submodule{Remote: "https://example.com/demo.git", Path: "sub"},
		}},
	}
	if _, err := sameSub.Resolve(git.New(dir, rSub), &sharedCommit, "linux"); err != nil {
		t.Fatal(err)
	}
	if len(checkoutCalls) != 2 {
		t.Fatalf("expected 2 checkouts when base shares submodule path, got %d", len(checkoutCalls))
	}
	checkoutCalls = nil
	diffSub := &FancyPack{
		Path:      extDir,
		Submodule: &git.Submodule{Remote: "https://example.com/demo.git", Path: "sub1"},
		Base: &Pack{Kind: PackFancy, Fancy: &FancyPack{
			Path:      baseDir,
			Submodule: &git.Submodule{Remote: "https://example.com/demo.git", Path: "sub2"},
		}},
	}
	if _, err := diffSub.Resolve(git.New(dir, rSub), &sharedCommit, "linux"); err != nil {
		t.Fatal(err)
	}
	if len(checkoutCalls) != 1 {
		t.Fatalf("expected 1 checkout when base has different submodule path, got %d", len(checkoutCalls))
	}

	// Submodule parsing, Init invocation, and missing pack path error.
	existsDir := filepath.Join(dir, "exists")
	if err := os.MkdirAll(existsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	subToml := filepath.Join(dir, "sub.toml")
	if err := os.WriteFile(subToml, []byte("path = \"exists/\"\n[submodule]\nremote = \"https://example.com/demo.git\"\npath = \"sub\"\nlfs = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err := ParseFancyPackWithHome(subToml, dir)
	if err != nil {
		t.Fatal(err)
	}
	if sp.Submodule == nil || sp.Submodule.Remote != "https://example.com/demo.git" || !sp.Submodule.LFS {
		t.Fatalf("unexpected submodule: %+v", sp.Submodule)
	}
	sep := string(filepath.Separator)
	if sp.Path != dir+sep+"exists/" {
		t.Fatalf("FancyPack should preserve trailing slash like Path::join: got %q want %q", sp.Path, dir+sep+"exists/")
	}
	// Empty lookup name preserves trailing separator like Path::join("").
	emptyPack, err := Lookup(dir, "")
	if err != nil || emptyPack.Path != dir+sep {
		t.Fatalf("Lookup(dir, \"\") = %+v err=%v, want path %q", emptyPack, err, dir+sep)
	}
	// Missing lookup preserves "./" in TriedTOML like Path::join.
	if _, err := Lookup(dir, "./nope"); err == nil {
		t.Fatal("expected missing pack error for ./nope")
	} else if le, ok := err.(*LookupError); !ok || le.TriedTOML != dir+sep+"./nope.toml" {
		t.Fatalf("TriedTOML = %v, want %q", err, dir+sep+"./nope.toml")
	}
	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 128}, nil
	}}
	if _, err := sp.Resolve(git.New(dir, rFail), nil, "linux"); err == nil {
		t.Fatal("expected submodule Init failure even when f.Path exists")
	}
	missToml := filepath.Join(dir, "miss.toml")
	if err := os.WriteFile(missToml, []byte("path = \"missing\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mp, err := ParseFancyPackWithHome(missToml, dir)
	if err != nil {
		t.Fatal(err)
	}
	rOK := &fakeRunner{}
	if _, err := mp.Resolve(git.New(dir, rOK), nil, "linux"); err == nil {
		t.Fatal("expected FancyResolvePackNotFound for missing path")
	}
}

func TestFilterWildWestAndProtected(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("/gen/\n*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fw, err := NewFilter(root, true, false)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := NewFilter(root, false, false)
	if err != nil {
		t.Fatal(err)
	}
	aGen := bicycle.Action{Kind: bicycle.ActionCreateDirectory, Dest: filepath.Join(root, "gen", "android")}
	aGenDir := bicycle.Action{Kind: bicycle.ActionCreateDirectory, Dest: filepath.Join(root, "gen")}
	aSrc := bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "src", "main.go")}
	aLog := bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "app.log")}
	aGenFile := bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "gen")}
	if !fw.Allow(aSrc) {
		t.Fatal("WildWest should allow all")
	}
	if !fp.Allow(aGen) || !fp.Allow(aGenDir) || !fp.Allow(aLog) || fp.Allow(aSrc) {
		t.Fatalf("Protected: gen=%v genDir=%v log=%v src=%v", fp.Allow(aGen), fp.Allow(aGenDir), fp.Allow(aLog), fp.Allow(aSrc))
	}
	// `/gen/` is dir-only: a file named `gen` must stay protected.
	if fp.Allow(aGenFile) {
		t.Fatal("Protected must keep file named gen when rule is /gen/")
	}
}

func TestHelpersAndDetectAuthor(t *testing.T) {
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if len(c.Args) >= 4 && c.Args[3] == "user.name" {
			return util.CommandOutput{Stdout: []byte("Alice\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte("alice@example.com\n")}, nil
	}}
	if got := DetectAuthor(r); got != "Alice <alice@example.com>" {
		t.Fatalf("DetectAuthor = %q", got)
	}
	bike := Init(nil, r)
	got, err := bike.Render(`{{ident-no-last-part "com.acme.app"}}|{{ident-last-part "com.acme.app"}}|{{dot-to-slash "com.acme.app"}}`, nil)
	if err != nil || got != "com.acme|app|com/acme/app" {
		t.Fatalf("helpers got %q err %v", got, err)
	}
}

type fakeMatcher struct {
	empty bool
	match gitignore.Match
	err   error
}

func (m fakeMatcher) IsEmpty() bool      { return m.empty }
func (m fakeMatcher) NumIgnores() uint64 { return 1 }
func (m fakeMatcher) MatchedPathOrAnyParentsChecked(string, bool) (gitignore.Match, error) {
	return m.match, m.err
}

func TestFilterMatcherErrorProtectsAllAndPassesHostSeparator(t *testing.T) {
	root := t.TempDir()
	// 1. Partial error alongside a valid matcher keeps the other rules active.
	var gotWin bool
	fPartial, err := newFilterWithLoader(root, false, false, "windows", func(path string, winSep bool) (pathMatcher, []error) {
		gotWin = winSep
		return fakeMatcher{match: gitignore.Match{Kind: gitignore.MatchIgnore}}, []error{errors.New("bad line")}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !gotWin {
		t.Fatal("expected windowsSeparators=true for goos=windows")
	}
	if !fPartial.Allow(bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "app.log")}) {
		t.Fatal("partial error must keep valid ignore rules active")
	}

	// 2. Failed set build (empty or nil matcher with error) protects every existing file.
	for _, m := range []pathMatcher{nil, fakeMatcher{empty: true, match: gitignore.Match{Kind: gitignore.MatchIgnore}}} {
		fBuildErr, err := newFilterWithLoader(root, false, false, "linux", func(path string, winSep bool) (pathMatcher, []error) {
			return m, []error{errors.New("failed to build gitignore set")}
		})
		if err != nil {
			t.Fatal(err)
		}
		if fBuildErr.Allow(bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "app.log")}) {
			t.Fatal("failed set build must protect every existing file (ignore nothing)")
		}
	}

	// 3. Match error protects the affected action, and non-windows passes false.
	for _, goos := range []string{"linux", "darwin"} {
		gotWin = true
		fMatchErr, err := newFilterWithLoader(root, false, false, goos, func(path string, winSep bool) (pathMatcher, []error) {
			gotWin = winSep
			return fakeMatcher{match: gitignore.Match{Kind: gitignore.MatchIgnore}, err: errors.New("match failed")}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if gotWin {
			t.Fatalf("expected windowsSeparators=false for goos=%s", goos)
		}
		if fMatchErr.Allow(bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "app.log")}) {
			t.Fatalf("match error on %s must protect the affected action", goos)
		}
	}
}

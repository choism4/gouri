// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package templating

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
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

	// Submodule parsing, Init invocation, and missing pack path error.
	subToml := filepath.Join(dir, "sub.toml")
	if err := os.WriteFile(subToml, []byte("path = \"missing\"\n[submodule]\nremote = \"https://example.com/demo.git\"\npath = \"sub\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err := ParseFancyPackWithHome(subToml, dir)
	if err != nil {
		t.Fatal(err)
	}
	if sp.Submodule == nil || sp.Submodule.Remote != "https://example.com/demo.git" {
		t.Fatalf("unexpected submodule: %+v", sp.Submodule)
	}
	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 128}, nil
	}}
	if _, err := sp.Resolve(git.New(dir, rFail), nil, "linux"); err == nil {
		t.Fatal("expected submodule Init failure")
	}
	rOK := &fakeRunner{}
	if _, err := sp.Resolve(git.New(dir, rOK), nil, "linux"); err == nil {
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
	aSrc := bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "src", "main.go")}
	aLog := bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(root, "app.log")}
	if !fw.Allow(aSrc) {
		t.Fatal("WildWest should allow all")
	}
	if !fp.Allow(aGen) || !fp.Allow(aLog) || fp.Allow(aSrc) {
		t.Fatalf("Protected: gen=%v log=%v src=%v", fp.Allow(aGen), fp.Allow(aLog), fp.Allow(aSrc))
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

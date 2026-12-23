// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package git

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn != nil {
		out, err := f.fn(cmd)
		return util.CheckExitCode(cmd, out, err)
	}
	return util.CommandOutput{ExitCode: 0}, nil
}

func TestGitInitAndAuthor(t *testing.T) {
	root := t.TempDir()
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if len(c.Args) >= 4 && c.Args[3] == "user.name" {
			return util.CommandOutput{Stdout: []byte("Alice\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte("alice@example.com\n")}, nil
	}}
	g := New(root, r)
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.calls[0], util.Command{Program: "git", Args: []string{"-C", root, "init"}}) {
		t.Fatalf("git init cmd = %+v", r.calls[0])
	}
	name, err := g.UserName()
	if err != nil || name != "Alice\n" {
		t.Fatalf("UserName = %q err %v", name, err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := len(r.calls)
	if err := g.Init(); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != before {
		t.Fatal("Init should not run git init when .git already exists")
	}
}

func TestEnsureLFSPresent(t *testing.T) {
	rMissing := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 1}, nil
	}}
	if err := EnsureLFSPresent(rMissing, "linux"); err == nil || !strings.Contains(err.Error(), "Git LFS isn't installed") {
		t.Fatalf("expected missing git-lfs error, got %v", err)
	}
	rOK := &fakeRunner{}
	if err := EnsureLFSPresent(rOK, "linux"); err != nil {
		t.Fatal(err)
	}
	want := []util.Command{
		{Program: "which", Args: []string{"git-lfs"}},
		{Program: "git", Args: []string{"lfs", "install"}, InheritStdio: true},
	}
	if !reflect.DeepEqual(rOK.calls, want) {
		t.Fatalf("calls = %+v, want %+v", rOK.calls, want)
	}
}

type rawExitRunner struct{ code int }

func (r rawExitRunner) Run(util.Command) (util.CommandOutput, error) {
	return util.CommandOutput{Stderr: []byte("fatal"), ExitCode: r.code}, nil
}

func TestRunnerExitCodeFailures(t *testing.T) {
	dir := t.TempDir()
	g := New(dir, rawExitRunner{code: 128})
	if err := g.Init(); err == nil {
		t.Fatal("git.Init must fail on exit 128")
	}
	if _, err := RepoFromPath(dir, rawExitRunner{code: 128}).Status(); err == nil {
		t.Fatal("Repo.Status must fail on exit 128")
	}
	if err := NewSubmodule("https://example.com/a.git", "sub").Init(g, nil, "linux"); err == nil {
		t.Fatal("Submodule.Init must fail on exit 128")
	}
	if err := RepoFromPath(filepath.Join(dir, "missing"), rawExitRunner{code: 128}).Update("https://example.com/a.git", "main"); err == nil {
		t.Fatal("Repo.Update clone must fail on exit 128")
	}
}

func TestRepoUpdatePreservesSpacesInArgv(t *testing.T) {
	parent := t.TempDir()
	dst := filepath.Join(parent, "my repo dir")
	r := &fakeRunner{}
	repo := RepoFromPath(dst, r)
	url := "https://example.com/my repo.git"
	if err := repo.Update(url, "main"); err != nil {
		t.Fatal(err)
	}
	want := util.Command{
		Program: "git",
		Args:    []string{"-C", parent, "clone", "--depth", "1", "--single-branch", url, dst},
	}
	if !reflect.DeepEqual(r.calls[0], want) {
		t.Fatalf("clone cmd = %+v, want %+v", r.calls[0], want)
	}

	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	r.calls = nil
	if err := repo.Update(url, "main"); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 3 || r.calls[1].Args[2] != "reset" || r.calls[2].Args[2] != "clean" {
		t.Fatalf("update calls = %+v", r.calls)
	}
}

func TestRepoStatus(t *testing.T) {
	dir := t.TempDir()
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if c.Args[2] == "rev-parse" && c.Args[3] == "HEAD" {
			return util.CommandOutput{Stdout: []byte("abc\n")}, nil
		}
		if c.Args[2] == "rev-parse" && c.Args[3] == "@{u}" {
			return util.CommandOutput{Stdout: []byte("def\n")}, nil
		}
		return util.CommandOutput{}, nil
	}}
	st, err := RepoFromPath(dir, r).Status()
	if err != nil || !st.IsStale() {
		t.Fatalf("expected stale, got %v err %v", st, err)
	}
	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) { return util.CommandOutput{}, errors.New("net") }}
	if _, err := RepoFromPath(dir, rFail).Status(); err == nil || !strings.Contains(err.Error(), "Failed to fetch repo") {
		t.Fatalf("expected fetch error, got %v", err)
	}
}

func TestSubmoduleInit(t *testing.T) {
	root := t.TempDir()
	r := &fakeRunner{}
	sub := NewSubmodule("https://example.com/my_pack.git", "packs/my_pack")
	name, ok := sub.Name()
	if !ok || name != "my_pack" {
		t.Fatalf("Name = %q ok=%v", name, ok)
	}
	commit := "deadbeef"
	if err := sub.Init(New(root, r), &commit, "linux"); err != nil {
		t.Fatal(err)
	}
	want := []util.Command{
		{Program: "git", Args: []string{"-C", root, "submodule", "add", "--name", "my_pack", "https://example.com/my_pack.git", "packs/my_pack"}},
		{Program: "git", Args: []string{"-C", root, "submodule", "update", "--init", "--recursive"}},
		{Program: "git", Args: []string{"-C", filepath.Join(root, "packs/my_pack"), "checkout", "deadbeef"}},
	}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("submodule calls = %+v, want %+v", r.calls, want)
	}
}

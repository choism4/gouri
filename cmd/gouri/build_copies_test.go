package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func init() { // the notes of the tests do not belong among those of the user
	dir := filepath.Join(os.TempDir(), "gouri-test-notes")
	buildNotesDir = func() (string, error) { return dir, nil }
}

func randomPage(t *testing.T) string {
	t.Helper()
	b := make([]byte, 1<<18)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// pageApp is an application whose compiled package contains its page.
func pageApp(t *testing.T, page string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":          "module example.com/pages\n\ngo 1.25.0\n",
		"main.go":         "package main\n\nimport \"embed\"\n\n//go:embed all:dist\nvar pages embed.FS\n\nfunc main() { _, _ = pages.ReadFile(\"dist/index.html\") }\n",
		"dist/index.html": page,
		"gouri.conf.json": `{"productName":"pages","version":"1.0.0","identifier":"org.example.pages","build":{"frontendDist":"dist"}}`,
	})
	return dir
}

// copyInCache returns the compiled package of the application in the cache.
func copyInCache(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("go", append(append([]string{"list", "-export", "-f", "{{.Export}}"}, goBuildFlags(dir, false)...), ".")...)
	cmd.Dir, cmd.Env = dir, goEnv()
	out, err := cmd.Output()
	path := strings.TrimSpace(string(out))
	if err != nil || !compiledCopy.MatchString(path) {
		t.Fatalf("%q, %v", path, err)
	}
	return path
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestASavedPageLeavesNoCopyBehind(t *testing.T) {
	first, second := randomPage(t), randomPage(t)
	dir := pageApp(t, first)
	bin := filepath.Join(t.TempDir(), "app"+hostExeSuffix())
	for _, tidying := range []*sync.WaitGroup{nil, new(sync.WaitGroup)} {
		p := devProject{dir: dir, tidying: tidying}
		build := func(page string) {
			t.Helper()
			writeFiles(t, dir, map[string]string{"dist/index.html": page})
			if _, err := p.build(bin, io.Discard); err != nil {
				t.Fatal(err)
			}
			if tidying != nil {
				tidying.Wait()
			}
			if body, _ := os.ReadFile(bin); !bytes.Contains(body, []byte(page)) {
				t.Fatal("the program does not contain the page")
			}
		}
		build(first)
		if resolveTargetOS() == "windows" {
			t.Skip("the package has resources that exist only during the build")
		}
		old := copyInCache(t, dir)
		build(first)
		if !exists(old) {
			t.Fatal("a build without a change removed the copy in use")
		}
		build(second)
		now := copyInCache(t, dir)
		if exists(old) || !exists(now) {
			t.Fatalf("the old copy is there: %t, the new one: %t", exists(old), exists(now))
		}
		build(first) // what was removed is built again
	}
}

func TestBuildAndDevCleanUpAfterEachOther(t *testing.T) {
	dir := pageApp(t, randomPage(t))
	dev := func() {
		t.Helper()
		if _, err := (devProject{dir: dir}).build(filepath.Join(t.TempDir(), "app"+hostExeSuffix()), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	dev()
	if resolveTargetOS() == "windows" {
		t.Skip("the package has resources that exist only during the build")
	}
	old := copyInCache(t, dir)
	writeFiles(t, dir, map[string]string{"dist/index.html": randomPage(t)})
	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{"build", "--dir", dir, "--out", filepath.Join(t.TempDir(), "out"), "--no-bundle"}, &stdout, &stderr); err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	if exists(old) {
		t.Error("gouri build left the copy of gouri dev")
	}
	old = copyInCache(t, dir)
	dev()
	if !exists(old) {
		t.Error("gouri dev compiled again what gouri build had compiled")
	}
}

func TestOnlyCompiledCopiesAreRemoved(t *testing.T) {
	notes := t.TempDir()
	was := buildNotesDir
	buildNotesDir = func() (string, error) { return notes, nil }
	defer func() { buildNotesDir = was }()
	dir := pageApp(t, "one")
	precious := filepath.Join(t.TempDir(), "precious.txt")
	writeFiles(t, filepath.Dir(precious), map[string]string{"precious.txt": "x"})
	dropReplacedCopies(dir, false)
	found, _ := filepath.Glob(filepath.Join(notes, "*.json"))
	if len(found) != 1 {
		t.Fatalf("notes: %v", found)
	}
	if err := os.WriteFile(found[0], []byte(`["`+filepath.ToSlash(precious)+`"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(notes, "stale.json")
	writeFiles(t, notes, map[string]string{"stale.json": "[]"})
	at := time.Now().Add(-buildNotesAge - time.Hour)
	if err := os.Chtimes(stale, at, at); err != nil {
		t.Fatal(err)
	}
	dropReplacedCopies(dir, false)
	if !exists(precious) {
		t.Error("removed a file that is not a compiled package")
	}
	if exists(stale) {
		t.Error("kept the note of an application that nobody builds")
	}
}

func TestDevelopmentBuildsShareTheirPackages(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	if got := goBuildFlags(t.TempDir(), false); strings.Join(got, " ") != "-trimpath" {
		t.Errorf("flags %q", got)
	}
	t.Setenv("GOFLAGS", "-trimpath=false")
	if got := goBuildFlags(t.TempDir(), false); len(got) != 0 {
		t.Errorf("flags %q although the user wants full paths", got)
	}
	if got := goBuildFlags(t.TempDir(), true); strings.Join(got, " ") != "-trimpath" {
		t.Errorf("release flags %q", got)
	}
}

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestInitProjectComesWithACapabilityThatWorks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	if err := RunInit([]string{dir}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	policy, err := ipc.LoadCapabilities(os.DirFS(dir), "capabilities", core.SecurityConfig{})
	if err != nil {
		t.Fatal(err)
	}
	const page = "gouri://localhost/index.html"
	if err := policy.Authorize("main", "", page, "plugin:event|listen"); err != nil {
		t.Errorf("a new project cannot listen to events: %v", err)
	}
	if err := policy.Authorize("main", "", page, "plugin:fs|read_text_file"); err == nil {
		t.Error("a new project may read files although nobody allowed it")
	}
	if err := policy.Authorize("main", "", "https://example.com/", "plugin:event|listen"); err == nil {
		t.Error("another site may use the core commands of a new project")
	}

	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"router.SetPolicy(ipcPolicy)", "gourirt.WithIPCPolicy(ipcPolicy)", "gourirt.IsDevelopment()"} {
		if !strings.Contains(string(src), want) {
			t.Errorf("main.go of a new project lacks %s", want)
		}
	}
	if strings.Contains(string(src), "WithLocalFileRoot") {
		t.Error("a new project serves local folders without being asked")
	}
}

func TestOnlyReleaseBuildsCarryTheProductionMark(t *testing.T) {
	for _, target := range []string{"darwin", "linux", "windows"} {
		t.Setenv("GOOS", target)
		if got := strings.Join(goBuildArgs(t.TempDir(), "out", true), " "); !strings.Contains(got, buildmode.LinkerFlag) {
			t.Errorf("%s release build is not marked: %s", target, got)
		}
		if got := strings.Join(goBuildArgs(t.TempDir(), "out", false), " "); strings.Contains(got, buildmode.LinkerFlag) {
			t.Errorf("%s development build is marked: %s", target, got)
		}
	}
}

func TestDevWatchesCapabilityFiles(t *testing.T) {
	for path, want := range map[string]bool{
		"capabilities/default.json":     true,
		"capabilities/desktop/a.toml":   true,
		"app/capabilities/default.json": true,
		"other/default.json":            false,
		"capabilities/notes.md":         false,
	} {
		if got := isWatchedFile(filepath.FromSlash(path)); got != want {
			t.Errorf("isWatchedFile(%s) = %v, want %v", path, got, want)
		}
	}
}

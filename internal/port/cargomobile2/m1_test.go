// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package cargomobile2

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/templates"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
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

func TestEnvUnixAndWindows(t *testing.T) {
	unixEnvMap := map[string]string{"HOME": "/u/home", "PATH": "/usr/bin", "TERM": "xterm-256color"}
	u, err := NewEnvForOS(func(k string) (string, bool) { v, ok := unixEnvMap[k]; return v, ok }, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if u.Path() != "/usr/bin" {
		t.Fatalf("unix path = %q", u.Path())
	}
	u2 := u.PrependToPathForOS("/opt/bin", "linux")
	if u2.Path() != "/opt/bin:/usr/bin" {
		t.Fatalf("unix prepend = %q", u2.Path())
	}
	if u.Path() != "/usr/bin" {
		t.Fatal("PrependToPath mutated receiver")
	}
	if _, err := NewEnvForOS(func(string) (string, bool) { return "", false }, "darwin"); err == nil || err.Error() != "The `HOME` environment variable isn't set, which is quite weird" {
		t.Fatalf("missing HOME err = %v", err)
	}

	winMap := map[string]string{
		"Path":        `C:\Windows\System32`,
		"PATHEXT":     ".COM;.EXE",
		"ProgramData": `C:\ProgramData`,
		"SystemRoot":  `C:\Windows`,
		"TEMP":        `C:\Temp`,
		"TMP":         `C:\Temp`,
		"USERPROFILE": `C:\Users\dev`,
	}
	w, err := NewEnvForOS(func(k string) (string, bool) { v, ok := winMap[k]; return v, ok }, "windows")
	if err != nil {
		t.Fatal(err)
	}
	w2 := w.PrependToPathForOS(`C:\Tools`, "windows")
	if w2.Path() != `C:\Tools;C:\Windows\System32` {
		t.Fatalf("win prepend = %q", w2.Path())
	}
	if _, err := NewEnvForOS(func(k string) (string, bool) {
		if k == "PATHEXT" {
			return "", false
		}
		v, ok := winMap[k]
		return v, ok
	}, "windows"); err == nil || !bytes.Contains([]byte(err.Error()), []byte("PATHEXT")) {
		t.Fatalf("missing PATHEXT err = %v", err)
	}
}

func TestPromptDevice(t *testing.T) {
	p := util.NewPrompter(bytes.NewBufferString("1\n"), &bytes.Buffer{})
	dev, err := PromptDevice("Android", p, func() ([]string, error) { return []string{"dev-0", "dev-1"}, nil }, func(s string) string { return s })
	if err != nil || dev != "dev-1" {
		t.Fatalf("multi got %q err %v", dev, err)
	}
	single, err := PromptDevice("Android", p, func() ([]string, error) { return []string{"only"}, nil }, func(s string) string { return s })
	if err != nil || single != "only" {
		t.Fatalf("single got %q err %v", single, err)
	}
	_, err = PromptDevice("Android", p, func() ([]string, error) { return nil, nil }, func(s string) string { return s })
	if err == nil || err.Error() != "Failed to prompt for Android device: No connected devices detected" {
		t.Fatalf("none err = %v", err)
	}
	_, err = PromptDevice("iOS", p, func() ([]string, error) { return nil, errors.New("boom") }, func(s string) string { return s })
	if err == nil || err.Error() != "boom" {
		t.Fatalf("det err = %v", err)
	}
}

func TestLazyRegex(t *testing.T) {
	re := NewLazyRegex(`^foo$`, true)
	if !re.Get().MatchString("a\nfoo\nb") {
		t.Fatal("multiline regex failed")
	}
}

func TestExecInitAndHooks(t *testing.T) {
	root := t.TempDir()
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "hello.txt.hbs"), []byte("hi {{name}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	bike := bicycle.New(nil, nil, nil)
	dataBike := bicycle.New(nil, nil, func() *bicycle.JsonMap {
		m := bicycle.NewJsonMap()
		m.Insert("name", "world")
		return m
	}())
	_ = bike

	var appleCalled, androidCalled, edited bool
	err := ExecInit(InitOptions{
		NonInteractive: true,
		SkipDevTools:   false,
		OpenInEditor:   true,
		Cwd:            root,
		GOOS:           "linux",
	}, InitHooks{
		RootDir:       root,
		AssetDir:      filepath.Join(root, "assets"),
		FreshlyMinted: true,
		Pack:          templating.Pack{Kind: templating.PackSimple, Path: packDir},
		Bike:          dataBike,
		Runner:        runner,
		AppleInit: func(f *templating.Filter, _ InitOptions) error {
			appleCalled = f.Kind == templating.FilterWildWest
			return nil
		},
		AndroidInit: func(f *templating.Filter, _ InitOptions) error {
			androidCalled = f.Kind == templating.FilterWildWest
			return nil
		},
		OpenEditor: func(cwd string) error {
			edited = cwd == root
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !appleCalled || !androidCalled || !edited {
		t.Fatalf("hooks: apple=%v android=%v editor=%v", appleCalled, androidCalled, edited)
	}
	if _, err := os.Stat(filepath.Join(root, DotFirstInitFileName)); !os.IsNotExist(err) {
		t.Fatal(".first-init should be deleted after successful ExecInit")
	}
	got, err := os.ReadFile(filepath.Join(root, "hello.txt"))
	if err != nil || string(got) != "hi world" {
		t.Fatalf("rendered = %q err %v", string(got), err)
	}
	if info, err := os.Stat(filepath.Join(root, "assets")); err != nil || !info.IsDir() {
		t.Fatal("asset dir missing")
	}
	// Verify exact external commands (no shell interpolation).
	wantCalls := []util.Command{
		{Program: "git", Args: []string{"-C", root, "init"}},
		{Program: "sh", Args: []string{"-c", `command -v "$1"`, "sh", "code"}},
		{Program: "code", Args: []string{"--install-extension", "vadimcn.vscode-lldb", "--force"}},
	}
	if !reflect.DeepEqual(runner.calls, wantCalls) {
		t.Fatalf("calls = %+v, want %+v", runner.calls, wantCalls)
	}
}

func TestEmbeddedTemplatesCount(t *testing.T) {
	count := 0
	if err := fs.WalkDir(templates.Templates, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && p != "ATTRIBUTION.md" && p != "embed.go" {
			count++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 79 {
		t.Fatalf("embedded template count = %d, want 79", count)
	}
	// Verify Install extracts all 79 templates and restores gradlew executable bit.
	dst := t.TempDir()
	if err := templates.Install(dst); err != nil {
		t.Fatal(err)
	}
	gradlewInfo, err := os.Stat(filepath.Join(dst, "platforms", "android-studio", "gradlew"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && gradlewInfo.Mode()&0o111 == 0 {
		t.Fatalf("installed gradlew must be executable, mode=%v", gradlewInfo.Mode())
	}
}

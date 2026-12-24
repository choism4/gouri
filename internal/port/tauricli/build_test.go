// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeDirInfo struct{ dir bool }

func (f fakeDirInfo) Name() string       { return "fake" }
func (f fakeDirInfo) Size() int64        { return 0 }
func (f fakeDirInfo) Mode() os.FileMode  { return 0 }
func (f fakeDirInfo) ModTime() time.Time { return time.Time{} }
func (f fakeDirInfo) IsDir() bool        { return f.dir }
func (f fakeDirInfo) Sys() any           { return nil }

func TestSetupBuildCheckOrderAndSingleHook(t *testing.T) {
	var order []string
	var ran []util.Command
	opts := BuildSetupOptions{Target: "aarch64-apple-ios", Debug: true}
	cfg := BuildSetupConfig{
		Identifier:        "com.example.demo.app",
		ProductName:       "tauri-app",
		BeforeBuildScript: "echo build",
		BeforeBuildCWD:    "web",
		FrontendDistDir:   "/proj/dist",
		BuildRunner:       "custom-runner",
		BuildFeatures:     []string{"feat-a"},
	}
	dirs := Dirs{Frontend: "/proj", Tauri: "/proj/src"}
	var warns []string
	var buildOptsCalled bool
	err := SetupBuild(&opts, cfg, dirs, true, BuildSetupDeps{
		HostGOOS:        "darwin",
		PlatformVersion: "15.0",
		CheckMismatchedPackages: func(fe, ta string) error {
			order = append(order, "mismatch:"+fe+":"+ta)
			return nil
		},
		SetWorkingDir: func(d string) error {
			order = append(order, "chdir:"+d)
			return nil
		},
		Runner: util.NewRunnerFunc(func(cmd util.Command) (util.CommandOutput, error) {
			order = append(order, "hook")
			ran = append(ran, cmd)
			return util.CommandOutput{ExitCode: 0}, nil
		}),
		Stat: func(p string) (os.FileInfo, error) {
			order = append(order, "stat:"+filepath.ToSlash(p))
			if filepath.ToSlash(p) == "/proj/dist" {
				return fakeDirInfo{dir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		EvalSymlinks: func(p string) (string, error) { return p, nil },
		Warn:         func(m string) { warns = append(warns, m) },
		BuildOptions: func(args *[]string, features *[]string, mobile bool) {
			order = append(order, "build_options")
			buildOptsCalled = mobile
			*args = append(*args, "--lib")
		},
	})
	if err != nil {
		t.Fatalf("SetupBuild: %v", err)
	}
	if len(ran) != 1 {
		t.Fatalf("beforeBuildCommand ran %d times, want 1", len(ran))
	}
	if ran[0].Dir != filepath.Join("/proj/src", "web") {
		t.Fatalf("hook Dir = %q, want %q", ran[0].Dir, filepath.Join("/proj/src", "web"))
	}
	if ran[0].Stdout != util.Inherit || ran[0].Stderr != util.Inherit {
		t.Fatalf("hook streams = (%v, %v), want Inherit", ran[0].Stdout, ran[0].Stderr)
	}
	if ran[0].Env["TAURI_ENV_DEBUG"] != "true" || ran[0].Env["TAURI_ENV_PLATFORM_VERSION"] != "15.0" || ran[0].Env["TAURI_ENV_TARGET_TRIPLE"] != "aarch64-apple-ios" {
		t.Fatalf("hook env = %+v", ran[0].Env)
	}
	if len(warns) != 2 {
		t.Fatalf("expected 2 warnings (.app + tauri-app), got %v", warns)
	}
	if opts.Runner != "custom-runner" || !slices.Equal(opts.Features, []string{"feat-a"}) || !slices.Equal(opts.Args, []string{"--lib"}) || !buildOptsCalled {
		t.Fatalf("opts not updated as expected: %+v mobile=%v", opts, buildOptsCalled)
	}
	// Verify order: mismatch -> chdir -> hook -> stat(frontendDist) -> build_options
	if order[0] != "mismatch:/proj:/proj/src" || order[1] != "chdir:/proj/src" || order[2] != "hook" || order[len(order)-1] != "build_options" {
		t.Fatalf("unexpected order: %v", order)
	}
	if order[3] != "stat:/proj/dist" {
		t.Fatalf("expected frontendDist stat immediately after hook, got %v", order)
	}
}

func nativeAbs(unixAbs string) string {
	if runtime.GOOS == "windows" {
		return `C:` + strings.ReplaceAll(unixAbs, "/", `\`)
	}
	return unixAbs
}

func TestSetupBuildValidationErrors(t *testing.T) {
	opts := BuildSetupOptions{}
	dirs := Dirs{Frontend: nativeAbs("/proj"), Tauri: nativeAbs("/proj/src")}

	mismatchErr := errors.New("version mismatch")
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok"}, dirs, true, BuildSetupDeps{
		CheckMismatchedPackages: func(string, string) error { return mismatchErr },
	}); !errors.Is(err, mismatchErr) {
		t.Fatalf("expected mismatchErr, got %v", err)
	}

	var loggedErr string
	opts.IgnoreVersionMismatches = true
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok"}, dirs, true, BuildSetupDeps{
		CheckMismatchedPackages: func(string, string) error { return mismatchErr },
		Error:                   func(m string) { loggedErr = m },
	}); err != nil || loggedErr != mismatchErr.Error() {
		t.Fatalf("ignore mismatch: err=%v logged=%q", err, loggedErr)
	}

	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.tauri.dev"}, dirs, true, BuildSetupDeps{}); err == nil || !strings.Contains(err.Error(), "com.tauri.dev") {
		t.Fatalf("expected com.tauri.dev error, got %v", err)
	}
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.bad_id"}, dirs, true, BuildSetupDeps{}); err == nil || !strings.Contains(err.Error(), "must contain only alphanumeric") {
		t.Fatalf("expected bad char error, got %v", err)
	}

	// Hook exit error preserves exit code message.
	err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok", BeforeBuildScript: "false"}, dirs, true, BuildSetupDeps{
		Runner: util.NewRunnerFunc(func(util.Command) (util.CommandOutput, error) {
			return util.CommandOutput{ExitCode: 7}, &util.ExitError{ExitCode: 7}
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "failed with exit code 7") {
		t.Fatalf("expected exit code 7 error, got %v", err)
	}

	// Missing frontendDist, src-tauri, and nested node_modules/target folders.
	missingDist := nativeAbs("/missing")
	srcTauriDist := nativeAbs("/proj/src-tauri")
	nestedDist := nativeAbs("/proj/dist")
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok", FrontendDistDir: missingDist}, dirs, true, BuildSetupDeps{
		Stat: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
	}); err == nil || !strings.Contains(err.Error(), "Unable to find your web assets") {
		t.Fatalf("missing dist err = %v", err)
	}
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok", FrontendDistDir: srcTauriDist}, dirs, true, BuildSetupDeps{
		Stat:         func(string) (os.FileInfo, error) { return fakeDirInfo{dir: true}, nil },
		EvalSymlinks: func(p string) (string, error) { return p, nil },
	}); err == nil || !strings.Contains(err.Error(), "is the `src-tauri` folder") {
		t.Fatalf("src-tauri dist err = %v", err)
	}
	if err := SetupBuild(&opts, BuildSetupConfig{Identifier: "com.example.ok", FrontendDistDir: nestedDist}, dirs, true, BuildSetupDeps{
		Stat: func(p string) (os.FileInfo, error) {
			switch p {
			case nestedDist, filepath.Join(nestedDist, "node_modules"), filepath.Join(nestedDist, "src-tauri"):
				return fakeDirInfo{dir: true}, nil
			}
			return nil, os.ErrNotExist
		},
		EvalSymlinks: func(p string) (string, error) { return p, nil },
	}); err == nil || !strings.Contains(err.Error(), "folders") || !strings.Contains(err.Error(), "node_modules") || !strings.Contains(err.Error(), "src-tauri") {
		t.Fatalf("nested folders dist err = %v", err)
	}
}

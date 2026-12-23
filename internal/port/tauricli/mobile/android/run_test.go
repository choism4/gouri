// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

type fakeDevProcess struct {
	killed atomic.Bool
	onKill func()
	onWait func()
}

func (p *fakeDevProcess) Kill() error {
	p.killed.Store(true)
	if p.onKill != nil {
		p.onKill()
	}
	return nil
}

func (p *fakeDevProcess) Wait() (int, error) {
	if p.onWait != nil {
		p.onWait()
	}
	return 0, nil
}

func (p *fakeDevProcess) ManuallyKilledProcess() bool { return p.killed.Load() }

func testAndroidConfig(t *testing.T, root string) *cmandroid.Config {
	t.Helper()
	a, err := app.FromRaw(root, app.Raw{Name: "demo", Identifier: "com.example.demo"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cmandroid.FromRaw(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestParseRunArgs(t *testing.T) {
	opts, err := ParseRunArgs([]string{"-r", "--no-watch", "-o", "--ignore-version-mismatches", "-f", "a,b", "-c", "{}", "--additional-watch-folders", "extra", "Pixel_8", "--", "--foo"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Release || !opts.NoWatch || !opts.Open || !opts.IgnoreVersionMismatches {
		t.Fatalf("unexpected bool flags: %+v", opts)
	}
	if opts.Device == nil || *opts.Device != "Pixel_8" {
		t.Fatalf("device = %v", opts.Device)
	}
	if len(opts.Features) != 2 || len(opts.Config) != 1 || len(opts.AdditionalWatchFolders) != 1 || len(opts.Args) != 1 || opts.Args[0] != "--foo" {
		t.Fatalf("unexpected slices: %+v", opts)
	}
	if _, err := ParseRunArgs([]string{"a", "b"}); err == nil {
		t.Fatal("expected error for extra positional arg")
	}
	if _, err := ParseRunArgs([]string{"--bad-flag"}); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}

func TestRunCommandOpenAndWatchSingleChild(t *testing.T) {
	root := t.TempDir()
	cfg := testAndroidConfig(t, root)
	env := testScriptEnv(t)
	dev1 := testConnectedDevice(t, "emulator-5554", "Pixel_8", "arm64-v8a")

	// 1. --open skips device prompt and passes Open=true.
	promptCalled := false
	var gotBuild BuildOptions
	err := RunCommand(context.Background(), RunCommandOptions{Open: true}, cm.NoiseLevelPolite, RunCommandDeps{
		Env: env,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) {
				promptCalled = true
				return nil, nil
			},
		},
		Build: func(b BuildOptions, _ cm.NoiseLevel) (*BuiltApplication, *TauriConfig, error) {
			gotBuild = b
			return &BuiltApplication{Config: cfg}, &TauriConfig{}, nil
		},
	})
	if err != nil || promptCalled || !gotBuild.Open || !gotBuild.SkipBundle || !gotBuild.SplitPerABI {
		t.Fatalf("open run: err=%v promptCalled=%v build=%+v", err, promptCalled, gotBuild)
	}

	// 2. Prompt failure logs error and still calls Build with nil target device.
	var errLogs []string
	if err := RunCommand(context.Background(), RunCommandOptions{}, cm.NoiseLevelPolite, RunCommandDeps{
		Env: env,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return nil, errors.New("adb down") },
			AVDList:    func(*cmandroid.Env) ([]cmandroid.Emulator, error) { return nil, nil },
		},
		Build: func(b BuildOptions, _ cm.NoiseLevel) (*BuiltApplication, *TauriConfig, error) {
			if b.TargetDevice != nil {
				t.Fatalf("expected nil TargetDevice on prompt error, got %+v", b.TargetDevice)
			}
			return &BuiltApplication{Config: cfg}, &TauriConfig{}, nil
		},
		Error: func(s string) { errLogs = append(errLogs, s) },
	}); err != nil || len(errLogs) == 0 {
		t.Fatalf("prompt fail run: err=%v logs=%v", err, errLogs)
	}

	// 3. Connected device runs with matching target arch, restarts one child at a time, kills on exit.
	var running atomic.Int32
	var maxRunning atomic.Int32
	var started []*fakeDevProcess
	var gotFilter cm.FilterLevel
	err = RunCommand(context.Background(), RunCommandOptions{}, cm.NoiseLevelFranklyQuitePedantic, RunCommandDeps{
		Env: env,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1}, nil },
		},
		Build: func(b BuildOptions, _ cm.NoiseLevel) (*BuiltApplication, *TauriConfig, error) {
			if len(b.Targets) != 1 || b.Targets[0] != "aarch64" {
				t.Fatalf("unexpected build targets: %v", b.Targets)
			}
			return &BuiltApplication{Config: cfg}, &TauriConfig{}, nil
		},
		SyncSuffix: func(*cmandroid.Config, *TauriConfig) error { return nil },
		StartApp: func(_ cmandroid.Device, _ *cmandroid.Config, _ *cmandroid.Env, _ cm.NoiseLevel, _ cm.Profile, filter cm.FilterLevel, activity string, _ *string) (taurimobile.DevProcess, error) {
			gotFilter = filter
			if activity != "com.example.demo.MainActivity" {
				t.Fatalf("activity = %q", activity)
			}
			cur := running.Add(1)
			for {
				prev := maxRunning.Load()
				if cur <= prev || maxRunning.CompareAndSwap(prev, cur) {
					break
				}
			}
			p := &fakeDevProcess{onKill: func() { running.Add(-1) }}
			started = append(started, p)
			return p, nil
		},
		Watch: func(_ context.Context, _ []string, onReload func(*TauriConfig) error) error {
			return onReload(&TauriConfig{})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotFilter != cm.FilterLevelVerbose {
		t.Fatalf("filter = %v, want Verbose", gotFilter)
	}
	if len(started) != 2 || maxRunning.Load() != 1 || running.Load() != 0 {
		t.Fatalf("children=%d maxRunning=%d remaining=%d, want 2/1/0", len(started), maxRunning.Load(), running.Load())
	}
}

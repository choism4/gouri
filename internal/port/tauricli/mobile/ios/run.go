// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/run.rs.
//
// The build is the one of build.go. Its result stays open while the app is
// built for the device, as BuiltApplication does in run.rs.
// Nothing in cmd/gouri calls this package yet.

package ios

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// RunOptions mirrors struct Options in src/mobile/ios/run.rs.
type RunOptions struct {
	Release                 bool
	Features                []string
	Config                  []string
	NoWatch                 bool
	AdditionalWatchFolders  []string
	Open                    bool
	Device                  *string
	Args                    []string
	IgnoreVersionMismatches bool
}

// ParseRunArgs parses CLI arguments for `ios run` matching the clap attributes
// on src/mobile/ios/run.rs::Options.
func ParseRunArgs(args []string) (RunOptions, error) {
	var opts RunOptions
	err := parseOptions(args, nil, []*cliOption{
		{long: "release", short: 'r', flag: &opts.Release},
		{long: "features", short: 'f', set: appendSplit(&opts.Features), most: -1, repeat: true},
		{long: "config", short: 'c', set: appendTo(&opts.Config), least: 1, most: 1, repeat: true},
		{long: "no-watch", flag: &opts.NoWatch},
		{long: "additional-watch-folders", set: appendTo(&opts.AdditionalWatchFolders), least: 1, most: 1, repeat: true},
		{long: "open", short: 'o', flag: &opts.Open},
		{long: "ignore-version-mismatches", flag: &opts.IgnoreVersionMismatches},
	}, &opts.Device, &opts.Args)
	return opts, err
}

// WatcherOptions mirrors crate::interface::WatcherOptions.
type WatcherOptions struct {
	Config                 []string
	AdditionalWatchFolders []string
}

// RunDeps connects ios run to its host. RunCommand names each required part
// that is missing and starts nothing. BuildDeps is what RunBuild needs; its Env
// comes from LoadEnv. Optional are GOOS, Prompter, Confirm and Stdout, as in DevDeps.
type RunDeps struct {
	BuildDeps
	GOOS            string
	Dirs            Dirs
	Prompter        *cmutil.Prompter
	Confirm         mobile.ConfirmFunc
	LookupTarget    LookupTargetFunc
	TargetOps       device.TargetOps
	LoadEnv         func() (*cm.Env, error)
	LoadTauriConfig func(configArgs []string, tauriDir string) (DevTauriConfig, error)
	// Watch is AppInterface::watch (run.rs:130-140). It calls run once and again
	// for each change, and returns when ctx ends. run ends the previous app.
	Watch  func(ctx context.Context, tauriCfg *DevTauriConfig, opts WatcherOptions, run func(*DevTauriConfig) (mobile.DevProcess, error), dirs Dirs) error
	Stdout io.Writer
}

func (d RunDeps) check(opts RunOptions) error {
	return checkParts("ios run",
		commandPart{"Runner", d.Runner != nil},
		commandPart{"Dirs.Tauri", d.Dirs.Tauri != ""},
		commandPart{"LookupTarget", opts.Open || d.LookupTarget != nil},
		commandPart{"TargetOps", opts.Open || d.TargetOps != nil},
		commandPart{"LoadEnv", d.LoadEnv != nil},
		commandPart{"LoadTauriConfig", d.LoadTauriConfig != nil},
		commandPart{"Config or GetConfig", d.Config != nil || d.GetConfig != nil},
		commandPart{"EnsureInit", d.EnsureInit != nil},
		commandPart{"SetupBuild", d.SetupBuild != nil},
		commandPart{"OpenXcode", !opts.Open || d.OpenXcode != nil},
		commandPart{"Watch", opts.Open || opts.NoWatch || d.Watch != nil},
	)
}

// RunCommand mirrors run::command in src/mobile/ios/run.rs:63-144. When it
// returns, the log reader, the options server, the signing files and the lock
// are gone. With --open it lasts until ctx ends, as open_and_wait does.
func RunCommand(ctx context.Context, opts RunOptions, noise cm.NoiseLevel, deps RunDeps) (result error) {
	if ctx == nil {
		ctx = context.Background()
	}
	policy := newSigningPolicy(deps.BuildDeps)
	defer func() { result = policy.clean(result) }()
	if err := deps.check(opts); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if deps.GOOS == "" {
		deps.GOOS = runtime.GOOS
	}
	goarch := deps.HostGOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	deps.Prompter = contextPrompter(ctx, deps.Prompter)
	deps.Confirm = contextConfirm(ctx, deps.Confirm)
	config, err := resolveConfigs(opts.Config)
	if err != nil {
		return err
	}
	env, err := deps.LoadEnv()
	if err != nil {
		return fmt.Errorf("failed to load iOS environment: %w", err)
	}
	for k, v := range env.ExplicitEnv() {
		policy.observe(k, v)
	}
	deps.Env = env
	scopedEnv := map[string]string{}
	tools := &toolRunner{ctx: ctx, inner: deps.Runner, policy: policy, scoped: scopedEnv}

	var selected *device.Device
	var targetDevice *mobile.TargetDevice
	if !opts.Open {
		selected, err = selectDevice(ctx, policy, tools, deps.GOOS, env, goarch, deps.Prompter, deps.Confirm, deps.LookupTarget, opts.Device, deps.Stdout)
		if err != nil {
			return err
		}
	}
	if selected != nil {
		targetDevice = &mobile.TargetDevice{ID: selected.ID(), Name: selected.Name()}
	}

	if deps.EnsureRuntime == nil {
		deps.EnsureRuntime = func() error { return EnsureIOSRuntimeInstalled(tools, deps.Confirm) }
	}
	built, err := runBuild(ctx, BuildOptions{
		Debug:                   !opts.Release,
		HasTargets:              true, // and none: skips the IPA build
		Features:                append([]string(nil), opts.Features...),
		Config:                  config,
		Open:                    opts.Open,
		Args:                    append([]string(nil), opts.Args...),
		IgnoreVersionMismatches: opts.IgnoreVersionMismatches,
		TargetDevice:            targetDevice,
	}, noise, BuildDirs{Tauri: deps.Dirs.Tauri}, deps.BuildDeps, true)
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), built.Close())
	}
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, built.Close()) }()
	if opts.Open {
		<-ctx.Done()
		return ctx.Err()
	}
	scopedEnv["TAURI_IOS_PROJECT_PATH"] = built.Config.ProjectDir()
	scopedEnv["TAURI_IOS_APP_NAME"] = built.Config.App().Name()

	tauriCfg, err := deps.LoadTauriConfig(config, deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	if selected == nil {
		return ctx.Err() // selectDevice has logged why
	}

	var session mobile.DevSession
	defer func() { result = errors.Join(result, session.Close()) }()
	defer context.AfterFunc(ctx, func() { _ = session.Close() })()
	run := func(*DevTauriConfig) (mobile.DevProcess, error) {
		var app mobile.DevProcess
		err := session.Replace(ctx, func() (mobile.DevProcess, io.Closer, error) {
			var err error
			app, err = startApp(*selected, tools, deps.GOOS, deps.TargetOps, built.Config, env, noise, profileFor(!opts.Release), deps.Stdout)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to run iOS app: %w", err)
			}
			return app, nil, nil
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, policy.clean(err)
		}
		return app, nil
	}
	if opts.NoWatch {
		_, err = run(&tauriCfg)
	} else {
		err = deps.Watch(ctx, &tauriCfg, WatcherOptions{
			Config:                 append([]string(nil), config...),
			AdditionalWatchFolders: append([]string(nil), opts.AdditionalWatchFolders...),
		}, run, deps.Dirs)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

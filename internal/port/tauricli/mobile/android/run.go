// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/run.rs.
//
// Not connected to cmd/gouri (later integration slice).

package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// RunCommandOptions mirrors tauri-cli 2.12.6 src/mobile/android/run.rs::Options.
type RunCommandOptions struct {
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

// ParseRunArgs parses CLI arguments for `android run` matching clap definitions
// in src/mobile/android/run.rs.
func ParseRunArgs(args []string) (RunCommandOptions, error) {
	var opts RunCommandOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Args = append(opts.Args, args[i+1:]...)
			break
		}
		switch {
		case arg == "-r" || arg == "--release":
			opts.Release = true
		case arg == "--no-watch":
			opts.NoWatch = true
		case arg == "-o" || arg == "--open":
			opts.Open = true
		case arg == "--ignore-version-mismatches":
			opts.IgnoreVersionMismatches = true
		case arg == "-f" || arg == "--features":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				for _, f := range strings.Split(args[i], ",") {
					if f != "" {
						opts.Features = append(opts.Features, f)
					}
				}
			}
		case strings.HasPrefix(arg, "--features="):
			for _, f := range strings.Split(strings.TrimPrefix(arg, "--features="), ",") {
				if f != "" {
					opts.Features = append(opts.Features, f)
				}
			}
		case arg == "-c" || arg == "--config":
			if i+1 >= len(args) {
				return RunCommandOptions{}, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case strings.HasPrefix(arg, "--config="):
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
		case arg == "--additional-watch-folders":
			if i+1 >= len(args) {
				return RunCommandOptions{}, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, args[i])
		case strings.HasPrefix(arg, "--additional-watch-folders="):
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, strings.TrimPrefix(arg, "--additional-watch-folders="))
		case strings.HasPrefix(arg, "-"):
			return RunCommandOptions{}, fmt.Errorf("unexpected flag %q", arg)
		default:
			if opts.Device != nil {
				return RunCommandOptions{}, fmt.Errorf("unexpected argument %q", arg)
			}
			dev := arg
			opts.Device = &dev
		}
	}
	return opts, nil
}

// RunCommandDeps injects dependencies for RunCommand.
type RunCommandDeps struct {
	Environ    []string
	Env        *cmandroid.Env
	DeviceDeps DevicePromptDeps
	Build      func(buildOpts BuildOptions, noise cm.NoiseLevel) (*BuiltApplication, *TauriConfig, error)
	StartApp   func(dev cmandroid.Device, cfg *cmandroid.Config, env *cmandroid.Env, noise cm.NoiseLevel, profile cm.Profile, filter cm.FilterLevel, activity string, suffix *string) (taurimobile.DevProcess, error)
	SyncSuffix func(cfg *cmandroid.Config, tauriCfg *TauriConfig) error
	Watch      func(ctx context.Context, folders []string, onReload func(updated *TauriConfig) error) error
	Error      func(string)
}

func noiseFilterLevel(noise cm.NoiseLevel) cm.FilterLevel {
	switch noise {
	case cm.NoiseLevelPolite:
		return cm.FilterLevelInfo
	case cm.NoiseLevelLoudAndProud:
		return cm.FilterLevelDebug
	case cm.NoiseLevelFranklyQuitePedantic:
		return cm.FilterLevelVerbose
	default:
		return cm.FilterLevelInfo
	}
}

// RunCommand mirrors command in src/mobile/android/run.rs.
func RunCommand(ctx context.Context, opts RunCommandOptions, noiseLevel cm.NoiseLevel, deps RunCommandDeps) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	policy := newSigningPolicy(BuildDeps{Environ: deps.Environ})
	defer func() { err = policy.clean(err) }()
	deps.Error = policy.logger(deps.Error)
	deps.DeviceDeps.Info = policy.logger(deps.DeviceDeps.Info)
	deps.DeviceDeps.Error = policy.logger(deps.DeviceDeps.Error)
	if err := policy.checkInputs(opts); err != nil {
		return err
	}
	deps.DeviceDeps.Context = ctx
	var dev *cmandroid.Device
	if !opts.Open {
		d, err := DevicePrompt(deps.Env, opts.Device, deps.DeviceDeps)
		if err != nil {
			if deps.Error != nil {
				deps.Error(err.Error())
			}
		} else {
			dev = &d
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	var targets []string
	var targetDev *taurimobile.TargetDevice
	if dev != nil {
		arch := dev.Target().Arch
		for _, t := range cmandroid.All() {
			if t.Arch == arch {
				targets = []string{t.Key}
				break
			}
		}
		targetDev = &taurimobile.TargetDevice{
			ID:   dev.SerialNo(),
			Name: dev.Name(),
		}
	}

	buildOpts := BuildOptions{
		Debug:                   !opts.Release,
		Targets:                 targets,
		Features:                opts.Features,
		Config:                  opts.Config,
		SplitPerABI:             true,
		APK:                     false,
		AAB:                     false,
		SkipBundle:              true,
		Open:                    opts.Open,
		CI:                      false,
		Args:                    opts.Args,
		IgnoreVersionMismatches: opts.IgnoreVersionMismatches,
		TargetDevice:            targetDev,
	}

	if deps.Build == nil {
		return fmt.Errorf("RunCommand requires a Build callback")
	}
	if err := policy.checkInputs(buildOpts); err != nil {
		return err
	}
	built, tauriCfg, err := deps.Build(buildOpts, noiseLevel)
	if err != nil {
		return err
	}
	if dev == nil {
		return ctx.Err()
	}

	syncFn := deps.SyncSuffix
	if syncFn == nil {
		syncFn = func(c *cmandroid.Config, t *TauriConfig) error { return syncDebugSuffix(c, t, policy) }
	}

	profile := cm.ProfileDebug
	if opts.Release {
		profile = cm.ProfileRelease
	}

	var session taurimobile.DevSession
	defer context.AfterFunc(ctx, func() { _ = session.Close() })()
	defer func() { err = errors.Join(err, session.Close()) }()
	startOnce := func(cfgMeta *TauriConfig) error {
		return session.Replace(ctx, func() (taurimobile.DevProcess, io.Closer, error) {
			if err := policy.checkInputs(cfgMeta); err != nil {
				return nil, nil, err
			}
			if err := syncFn(built.Config, cfgMeta); err != nil {
				return nil, nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			var suffix *string
			if !opts.Release && cfgMeta != nil {
				suffix = cfgMeta.Bundle.Android.DebugApplicationIDSuffix
			}
			activity := fmt.Sprintf("%s.MainActivity", built.Config.App().Identifier())
			if deps.StartApp == nil {
				return nil, nil, fmt.Errorf("RunCommand requires a StartApp callback")
			}
			child, err := deps.StartApp(*dev, built.Config, deps.Env, noiseLevel, profile, noiseFilterLevel(noiseLevel), activity, suffix)
			if err != nil {
				return child, nil, fmt.Errorf("failed to run Android app: %w", err)
			}
			return child, nil, nil
		})
	}
	if opts.NoWatch || deps.Watch == nil {
		return startOnce(tauriCfg)
	}
	if err := startOnce(tauriCfg); err != nil {
		return err
	}
	err = deps.Watch(ctx, opts.AdditionalWatchFolders, func(updated *TauriConfig) error {
		if updated == nil {
			updated = tauriCfg
		}
		return policy.clean(startOnce(updated))
	})
	if err == nil {
		return ctx.Err()
	}
	return err
}

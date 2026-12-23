// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/run.rs.
//
// Calls the iOS build step (being translated concurrently on
// choism4/port-ios-build) through the small AppBuilder interface so neither
// branch edits build.rs/xcode_script.rs files owned by the other.
// Nothing in cmd/gouri calls this package yet.

package ios

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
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
	afterDash := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDash {
			opts.Args = append(opts.Args, arg)
			continue
		}
		if arg == "--" {
			afterDash = true
			continue
		}
		switch {
		case arg == "-r" || arg == "--release":
			opts.Release = true
		case arg == "-f" || arg == "--features":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				for _, part := range strings.Split(args[i], ",") {
					if part != "" {
						opts.Features = append(opts.Features, part)
					}
				}
			}
		case strings.HasPrefix(arg, "--features="):
			val := strings.TrimPrefix(arg, "--features=")
			for _, part := range strings.Split(val, ",") {
				if part != "" {
					opts.Features = append(opts.Features, part)
				}
			}
		case arg == "-c" || arg == "--config":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case strings.HasPrefix(arg, "--config="):
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
		case arg == "--no-watch":
			opts.NoWatch = true
		case arg == "--additional-watch-folders":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '--additional-watch-folders' but none was supplied")
			}
			i++
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, args[i])
		case strings.HasPrefix(arg, "--additional-watch-folders="):
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, strings.TrimPrefix(arg, "--additional-watch-folders="))
		case arg == "-o" || arg == "--open":
			opts.Open = true
		case arg == "--ignore-version-mismatches":
			opts.IgnoreVersionMismatches = true
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("unexpected argument %q found", arg)
		default:
			if opts.Device != nil {
				return opts, fmt.Errorf("unexpected argument %q found", arg)
			}
			d := arg
			opts.Device = &d
		}
	}
	return opts, nil
}

// BuildOptions mirrors the fields of super::build::Options constructed by run.rs:79-97.
type BuildOptions struct {
	Debug                   bool
	Targets                 []string // empty non-nil slice skips IPA build
	Features                []string
	Config                  []string
	BuildNumber             *uint32
	Open                    bool
	CI                      bool
	ExportMethod            *string
	Args                    []string
	IgnoreVersionMismatches bool
	NoSign                  bool
	ArchiveOnly             bool
	TargetDevice            *mobile.TargetDevice
}

// WatcherOptions mirrors crate::interface::WatcherOptions.
type WatcherOptions struct {
	Config                 []string
	AdditionalWatchFolders []string
}

// AppWatcher abstracts AppInterface::watch used by run.rs:130-140.
type AppWatcher interface {
	Watch(ctx context.Context, tauriCfg *DevTauriConfig, opts WatcherOptions, runner func(*DevTauriConfig) (DevProcess, error), dirs Dirs) error
}

// BuiltApplication mirrors the result of super::build::run consumed by run.rs.
type BuiltApplication struct {
	Config  *cmapplecfg.Config
	Watcher AppWatcher
}

// AppBuilder abstracts super::build::run (translated concurrently on choism4/port-ios-build).
type AppBuilder interface {
	Build(opts BuildOptions, noise cm.NoiseLevel, dirs Dirs) (BuiltApplication, error)
}

// RunDeps injects all external dependencies for ios run.
type RunDeps struct {
	Runner          cmutil.Runner
	GOOS            string
	GOARCH          string
	Dirs            Dirs
	Prompter        *cmutil.Prompter
	Confirm         mobile.ConfirmFunc
	LookupTarget    LookupTargetFunc
	TargetOps       device.TargetOps
	LoadEnv         func() (*cm.Env, error)
	Builder         AppBuilder
	LoadTauriConfig func(configArgs []string, tauriDir string) (DevTauriConfig, error)
	Stdout          io.Writer
}

// RunCommand mirrors run::command in src/mobile/ios/run.rs:63-144.
func RunCommand(ctx context.Context, opts RunOptions, noise cm.NoiseLevel, deps RunDeps) error {
	if deps.LoadEnv == nil {
		return errors.New("failed to load iOS environment: no env loader configured")
	}
	env, err := deps.LoadEnv()
	if err != nil {
		return fmt.Errorf("failed to load iOS environment: %w", err)
	}

	var selected *device.Device
	if !opts.Open {
		d, err := DevicePrompt(deps.Runner, deps.GOOS, env, deps.GOARCH, deps.Prompter, deps.Confirm, deps.LookupTarget, opts.Device, deps.Stdout)
		if err != nil {
			slog.Error(err.Error())
		} else {
			selected = &d
		}
	}

	if deps.Builder == nil {
		return errors.New("no iOS app builder configured")
	}
	var targetDev *mobile.TargetDevice
	if selected != nil {
		targetDev = &mobile.TargetDevice{
			ID:   selected.ID(),
			Name: selected.Name(),
		}
	}
	built, err := deps.Builder.Build(BuildOptions{
		Debug:                   !opts.Release,
		Targets:                 []string{}, // skips IPA build since there's no target
		Features:                append([]string(nil), opts.Features...),
		Config:                  append([]string(nil), opts.Config...),
		BuildNumber:             nil,
		Open:                    opts.Open,
		CI:                      false,
		ExportMethod:            nil,
		Args:                    append([]string(nil), opts.Args...),
		IgnoreVersionMismatches: opts.IgnoreVersionMismatches,
		NoSign:                  false,
		ArchiveOnly:             false,
		TargetDevice:            targetDev,
	}, noise, deps.Dirs)
	if err != nil {
		return err
	}

	if deps.LoadTauriConfig == nil {
		return errors.New("no Tauri config loader configured")
	}
	tauriCfg, err := deps.LoadTauriConfig(opts.Config, deps.Dirs.Tauri)
	if err != nil {
		return err
	}

	// options.open is handled by the build command; when a device is selected,
	// run the app on that device.
	if selected != nil {
		profile := cm.ProfileDebug
		if opts.Release {
			profile = cm.ProfileRelease
		}
		runner := func(_ *DevTauriConfig) (DevProcess, error) {
			h, err := selected.RunHandle(deps.Runner, deps.GOOS, deps.TargetOps, built.Config, env, noise, false, profile, deps.Stdout)
			if err != nil {
				return nil, fmt.Errorf("failed to run iOS app: %w", err)
			}
			return utilHandleProcess{h: h}, nil
		}
		if opts.NoWatch {
			proc, err := runner(&tauriCfg)
			if err != nil {
				return err
			}
			if proc != nil {
				_, err = proc.Wait()
				if err != nil {
					return fmt.Errorf("failed to run iOS app: %w", err)
				}
			}
		} else if built.Watcher != nil {
			return built.Watcher.Watch(ctx, &tauriCfg, WatcherOptions{
				Config:                 append([]string(nil), opts.Config...),
				AdditionalWatchFolders: append([]string(nil), opts.AdditionalWatchFolders...),
			}, runner, deps.Dirs)
		}
	}
	return nil
}

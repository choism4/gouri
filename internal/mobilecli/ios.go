// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Connects tauri-cli 2.12.6 src/mobile/ios/mod.rs::command and its
// build, dev, run, open, and xcode-script subcommands to internal/mobilecli.

package mobilecli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
)

type iosHooks struct {
	goos      string
	goarch    string
	runner    util.Runner
	environ   []string
	envLookup func(string) (string, bool)
	open      openDeps
	loadEnv   func() (*cm.Env, error)
	runInit   func(ios.InitCommandOptions) error
	runBuild  func(context.Context, ios.BuildOptions, cm.NoiseLevel, ios.BuildDirs, ios.BuildDeps) (*ios.BuiltApplication, error)
	runDev    func(context.Context, ios.DevOptions, cm.NoiseLevel, ios.DevDeps) error
	runApp    func(context.Context, ios.RunOptions, cm.NoiseLevel, ios.RunDeps) error
	runScript func(ios.XcodeScriptOptions, ios.XcodeScriptDeps) error
	openXcode func(projectDir string, env *cm.Env) error
}

func (h iosHooks) withDefaults() iosHooks {
	if h.goos == "" {
		h.goos = runtime.GOOS
	}
	if h.goarch == "" {
		h.goarch = runtime.GOARCH
	}
	if h.runner == nil {
		h.runner = util.Host{}
	}
	if h.environ == nil {
		h.environ = os.Environ()
	}
	if h.envLookup == nil {
		h.envLookup = os.LookupEnv
	}
	if h.loadEnv == nil {
		h.loadEnv = cm.NewEnv
	}
	if h.runInit == nil {
		h.runInit = ios.Init
	}
	if h.runBuild == nil {
		h.runBuild = ios.RunBuild
	}
	if h.runDev == nil {
		h.runDev = ios.DevCommand
	}
	if h.runApp == nil {
		h.runApp = ios.RunCommand
	}
	if h.runScript == nil {
		h.runScript = ios.RunXcodeScript
	}
	if h.openXcode == nil {
		runner, open := h.runner, h.open
		h.openXcode = func(projectDir string, env *cm.Env) error {
			return openIDE(runner, "Xcode", projectDir, env, open)
		}
	}
	return h
}

func runIOS(ctx context.Context, subcmd string, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	hooks = hooks.withDefaults()
	if hooks.goos != "darwin" {
		if subcmd == "init" {
			return errors.New("iOS project generation requires macOS and Xcode")
		}
		return errors.New("iOS commands require macOS and Xcode")
	}
	switch subcmd {
	case "init":
		opts, err := initArgs("ios", args)
		if err != nil {
			return err
		}
		p, err := load(root, "ios", opts.configs)
		if err != nil {
			return err
		}
		return hooks.runInit(ios.InitCommandOptions{
			App:                p.app,
			TauriConfig:        p.appleConfig(),
			Features:           p.Build.Features,
			TauriDir:           p.root,
			Runner:             hooks.runner,
			Wrapper:            util.DefaultTextWrapper(),
			EnvLookup:          hooks.envLookup,
			Out:                out,
			ErrOut:             diagnostics,
			GOOS:               hooks.goos,
			GOARCH:             hooks.goarch,
			CI:                 opts.ci,
			ReinstallDeps:      opts.reinstall,
			SkipTargetsInstall: true,
			BuildPhaseMode:     ios.BuildPhaseGoCArchive,
		})
	case "build":
		return runIOSBuild(ctx, args, root, noise, out, diagnostics, hooks)
	case "dev":
		return runIOSDev(ctx, args, root, noise, out, diagnostics, hooks)
	case "run":
		return runIOSRun(ctx, args, root, noise, out, diagnostics, hooks)
	case "xcode-script":
		return runIOSXcodeScript(args, root, out, hooks)
	case "open":
		return runIOSOpen(args, root, hooks)
	default:
		return fmt.Errorf("unknown ios command %q", subcmd)
	}
}

func (p *project) iosBuildDeps(out, diagnostics io.Writer, env *cm.Env, hooks iosHooks) ios.BuildDeps {
	return ios.BuildDeps{
		BeforeBuild: ios.BuildHook{
			Script:      p.beforeBuildScript,
			Cwd:         p.beforeBuildCWD,
			FrontendDir: p.root,
		},
		Runner:      hooks.runner,
		Env:         env,
		Environ:     hooks.environ,
		EnvLookup:   hooks.envLookup,
		HostGOARCH:  hooks.goarch,
		TauriConfig: p.appleConfig(),
		App:         p.app,
		GetConfig: func(a *app.App, cfg ios.TauriConfig, features []string, cliOpts mobile.CliOptions, tauriDir string) (*cmapplecfg.Config, cmapplecfg.Metadata, error) {
			return ios.GetConfig(a, cfg, features, cliOpts, tauriDir, ios.GetConfigEnv{
				Runner:    hooks.runner,
				EnvLookup: hooks.envLookup,
			})
		},
		EnsureInit: func(cfg ios.TauriConfig, a *app.App, tauriDir string, ci bool) error {
			return hooks.runInit(ios.InitCommandOptions{
				App:                a,
				TauriConfig:        cfg,
				Features:           p.Build.Features,
				TauriDir:           tauriDir,
				Runner:             hooks.runner,
				Wrapper:            util.DefaultTextWrapper(),
				EnvLookup:          hooks.envLookup,
				Out:                out,
				ErrOut:             diagnostics,
				GOOS:               hooks.goos,
				GOARCH:             hooks.goarch,
				CI:                 ci,
				SkipTargetsInstall: true,
				BuildPhaseMode:     ios.BuildPhaseGoCArchive,
			})
		},
		OpenXcode: hooks.openXcode,
		LogFinished: func(outputs []string, kind string) {
			fmt.Fprintf(out, "Finished %s: %v\n", kind, outputs)
		},
	}
}

func (p *project) iosDevTauriConfig() (ios.DevTauriConfig, error) {
	var devURL *url.URL
	if p.Build.DevURL != "" {
		u, err := url.Parse(p.Build.DevURL)
		if err != nil {
			return ios.DevTauriConfig{}, fmt.Errorf("parse build.devUrl %q: %w", p.Build.DevURL, err)
		}
		devURL = u
	}
	return ios.DevTauriConfig{
		TauriConfig: p.appleConfig(),
		DevURL:      devURL,
		Metadata:    ios.ConfigMetadata{ProductName: &p.ProductName},
	}, nil
}

func runIOSBuild(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	opts, err := ios.ParseBuildArgs(args, hooks.envLookup)
	if err != nil {
		return err
	}
	p, err := load(root, "ios", opts.Config)
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	built, err := hooks.runBuild(ctx, opts, noise, ios.BuildDirs{Tauri: p.root}, p.iosBuildDeps(out, diagnostics, env, hooks))
	if err != nil {
		return err
	}
	if built != nil {
		return built.Close()
	}
	return nil
}

func runIOSDev(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	opts, err := ios.ParseDevArgs(args, hooks.envLookup)
	if err != nil {
		return err
	}
	p, err := load(root, "ios", opts.Config)
	if err != nil {
		return err
	}
	deps := ios.DevDeps{
		Runner:    hooks.runner,
		GOOS:      hooks.goos,
		GOARCH:    hooks.goarch,
		Dirs:      ios.Dirs{Frontend: p.root, Tauri: p.root},
		LoadEnv:   hooks.loadEnv,
		OpenXcode: hooks.openXcode,
		Environ:   hooks.environ,
		EnvLookup: hooks.envLookup,
		Stdout:    out,
		LoadTauriConfig: func(configArgs []string, tauriDir string) (ios.DevTauriConfig, error) {
			reloaded, err := load(tauriDir, "ios", configArgs)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			return reloaded.iosDevTauriConfig()
		},
		EnsureInit: func(cfg ios.TauriConfig, _ string, tauriDir string, _ mobile.Target, ci bool) error {
			return hooks.runInit(ios.InitCommandOptions{
				App:                p.app,
				TauriConfig:        cfg,
				Features:           p.Build.Features,
				TauriDir:           tauriDir,
				Runner:             hooks.runner,
				Wrapper:            util.DefaultTextWrapper(),
				EnvLookup:          hooks.envLookup,
				Out:                out,
				ErrOut:             diagnostics,
				GOOS:               hooks.goos,
				GOARCH:             hooks.goarch,
				CI:                 ci,
				SkipTargetsInstall: true,
				BuildPhaseMode:     ios.BuildPhaseGoCArchive,
			})
		},
		SetWorkingDir: os.Chdir,
	}
	return hooks.runDev(ctx, opts, noise, deps)
}

func runIOSRun(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	opts, err := ios.ParseRunArgs(args)
	if err != nil {
		return err
	}
	p, err := load(root, "ios", opts.Config)
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	deps := ios.RunDeps{
		BuildDeps: p.iosBuildDeps(out, diagnostics, env, hooks),
		GOOS:      hooks.goos,
		Dirs:      ios.Dirs{Frontend: p.root, Tauri: p.root},
		LoadEnv:   hooks.loadEnv,
		Stdout:    out,
		LoadTauriConfig: func(configArgs []string, tauriDir string) (ios.DevTauriConfig, error) {
			reloaded, err := load(tauriDir, "ios", configArgs)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			return reloaded.iosDevTauriConfig()
		},
	}
	return hooks.runApp(ctx, opts, noise, deps)
}

func runIOSXcodeScript(args []string, root string, out io.Writer, hooks iosHooks) error {
	opts, err := ios.ParseXcodeScriptArgs(args)
	if err != nil {
		return err
	}
	tauriDir := resolveScriptRoot(root, "gen/apple")
	p, err := load(tauriDir, "ios", nil)
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	ciVal, _ := hooks.envLookup("CI")
	deps := ios.XcodeScriptDeps{
		TauriDir:   p.root,
		CI:         ciVal == "true",
		HostGOARCH: hooks.goarch,
		App:        p.app,
		Env:        env,
		GetConfig: func(cliOpts mobile.CliOptions) (*cmapplecfg.Config, cmapplecfg.Metadata, error) {
			return ios.GetConfig(p.app, p.appleConfig(), p.Build.Features, cliOpts, p.root, ios.GetConfigEnv{
				Runner:    hooks.runner,
				EnvLookup: hooks.envLookup,
			})
		},
		ValidateLib: ios.ValidateStaticLib,
		Info:        func(msg string) { fmt.Fprintln(out, msg) },
	}
	return hooks.runScript(opts, deps)
}

func runIOSOpen(args []string, root string, hooks iosHooks) error {
	opts, err := initArgs("ios", args)
	if err != nil {
		return err
	}
	p, err := load(root, "ios", opts.configs)
	if err != nil {
		return err
	}
	cfg, _, err := ios.GetConfig(p.app, p.appleConfig(), p.Build.Features, mobile.CliOptions{}, p.root, ios.GetConfigEnv{
		Runner:    hooks.runner,
		EnvLookup: hooks.envLookup,
	})
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	return ios.OpenAndWait(cfg, env, hooks.openXcode)
}

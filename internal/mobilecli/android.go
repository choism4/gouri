// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Connects tauri-cli 2.12.6 src/mobile/android/mod.rs::command and its
// build, dev, run, open, and android-studio-script subcommands to internal/mobilecli.

package mobilecli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
)

type androidHooks struct {
	runner      util.Runner
	environ     []string
	envLookup   func(string) (string, bool)
	open        openDeps
	validateEnv func(ci bool, base *cm.Env, opts android.EnvOpts) (*cmandroid.Env, map[string]string, error)
	runBuild    func(android.BuildOptions, cm.NoiseLevel, android.BuildDirs, android.BuildConfigMeta, android.BuildDeps) (*android.BuiltApplication, error)
	runDev      func(context.Context, android.DevOptions, cm.NoiseLevel, android.DevDeps) (android.DevRunState, error)
	runApp      func(context.Context, android.RunCommandOptions, cm.NoiseLevel, android.RunCommandDeps) error
	runScript   func(android.AndroidStudioScriptOptions, android.AndroidStudioScriptDeps) error
	openStudio  func(cfg *cmandroid.Config, env *cmandroid.Env) error
}

func (h androidHooks) withDefaults() androidHooks {
	if h.runner == nil {
		h.runner = util.Host{}
	}
	if h.environ == nil {
		h.environ = os.Environ()
	}
	if h.envLookup == nil {
		h.envLookup = os.LookupEnv
	}
	if h.validateEnv == nil {
		h.validateEnv = android.ValidateEnv
	}
	if h.runBuild == nil {
		h.runBuild = android.RunBuild
	}
	if h.runDev == nil {
		h.runDev = android.RunDevCommand
	}
	if h.runApp == nil {
		h.runApp = android.RunCommand
	}
	if h.runScript == nil {
		h.runScript = android.RunAndroidStudioScript
	}
	if h.openStudio == nil {
		runner, open := h.runner, h.open
		h.openStudio = func(cfg *cmandroid.Config, env *cmandroid.Env) error {
			var base *cm.Env
			if env != nil {
				base = env.Base
			}
			return openIDE(runner, "Android Studio", cfg.ProjectDir(), base, open)
		}
	}
	return h
}

func (p *project) androidBuildMeta() android.BuildConfigMeta {
	var beforeCmd []string
	if p.beforeBuildScript != "" {
		beforeCmd = []string{p.beforeBuildScript}
	}
	return android.BuildConfigMeta{
		TauriConfig:        p.androidConfig(),
		Identifier:         p.Identifier,
		ProductName:        p.ProductName,
		BeforeBuildCommand: beforeCmd,
		BeforeBuildCWD:     p.beforeBuildCWD,
		BuildFeatures:      p.Build.Features,
		FrontendDistDir:    p.Build.FrontendDist,
		RawConfigJSON:      p.raw,
	}
}

func runAndroid(ctx context.Context, subcmd string, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	hooks = hooks.withDefaults()
	switch subcmd {
	case "init":
		opts, err := initArgs("android", args)
		if err != nil {
			return err
		}
		p, err := load(root, "android", opts.configs)
		if err != nil {
			return err
		}
		base, err := cm.NewEnv()
		if err != nil {
			return err
		}
		if _, _, err = hooks.validateEnv(opts.ci, base, android.EnvOpts{}); err != nil {
			return err
		}
		return p.initAndroid(out)
	case "build":
		return runAndroidBuild(args, root, noise, out, diagnostics, hooks)
	case "dev":
		return runAndroidDev(ctx, args, root, noise, out, diagnostics, hooks)
	case "run":
		return runAndroidRun(ctx, args, root, noise, out, diagnostics, hooks)
	case "android-studio-script":
		return runAndroidStudioScript(args, root, out, diagnostics, hooks)
	case "open":
		return runAndroidOpen(args, root, hooks)
	default:
		return fmt.Errorf("unknown android command %q", subcmd)
	}
}

func runAndroidBuild(args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	opts, err := android.ParseBuildArgs(args, hooks.envLookup)
	if err != nil {
		return err
	}
	p, err := load(root, "android", opts.Config)
	if err != nil {
		return err
	}
	dirs := android.BuildDirs{Tauri: p.root, Frontend: p.root}
	deps := android.BuildDeps{
		Runner:            hooks.runner,
		Environ:           hooks.environ,
		OpenAndroidStudio: hooks.openStudio,
		GoBin:             "go",
		GoSrcDir:          p.root,
		HostGOOS:          runtime.GOOS,
		HostGOARCH:        runtime.GOARCH,
		ParseExtra:        extraConfig,
		WriteOptions: func(target mobile.Target, tauriDir string, cliOpts mobile.CliOptions) (func(), error) {
			h, err := mobile.WriteOptions(target, tauriDir, cliOpts, hooks.environ)
			if err != nil {
				return nil, err
			}
			return func() { _ = h.Close() }, nil
		},
		LogFinished: func(outputs []string, kind string) {
			fmt.Fprintln(out, android.FormatFinished(outputs, kind))
		},
		Info:  func(msg string) { fmt.Fprintln(out, msg) },
		Warn:  func(msg string) { fmt.Fprintln(diagnostics, msg) },
		Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	_, err = hooks.runBuild(opts, noise, dirs, p.androidBuildMeta(), deps)
	return err
}

func runAndroidDev(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	opts, err := android.ParseDevArgs(args, hooks.envLookup)
	if err != nil {
		return err
	}
	p, err := load(root, "android", opts.Config)
	if err != nil {
		return err
	}
	cfg := p.androidConfig()
	res, err := android.GetConfig(p.app, &cfg, p.Build.Features, &mobile.CliOptions{}, android.EnvOpts{})
	if err != nil {
		return err
	}
	var devURL *url.URL
	if p.Build.DevURL != "" {
		devURL, err = url.Parse(p.Build.DevURL)
		if err != nil {
			return fmt.Errorf("parse build.devUrl %q: %w", p.Build.DevURL, err)
		}
	}
	deps := android.DevDeps{
		TauriDir:          p.root,
		Environ:           hooks.environ,
		Config:            res.Config,
		Metadata:          res.Metadata,
		TauriConfig:       &cfg,
		RawConfigJSON:     p.raw,
		DevURL:            devURL,
		OpenAndroidStudio: hooks.openStudio,
		EnsureInit: func() error {
			return p.initAndroid(out)
		},
		ReloadConfig: func(overlays []string) (*android.TauriConfig, []byte, error) {
			reloaded, err := load(p.root, "android", overlays)
			if err != nil {
				return nil, nil, err
			}
			rc := reloaded.androidConfig()
			return &rc, reloaded.raw, nil
		},
		Info:  func(msg string) { fmt.Fprintln(out, msg) },
		Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	_, err = hooks.runDev(ctx, opts, noise, deps)
	return err
}

func runAndroidRun(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	opts, err := android.ParseRunArgs(args)
	if err != nil {
		return err
	}
	if _, err := load(root, "android", opts.Config); err != nil {
		return err
	}
	deps := android.RunCommandDeps{
		Environ: hooks.environ,
		Build: func(buildOpts android.BuildOptions, n cm.NoiseLevel) (*android.BuiltApplication, *android.TauriConfig, error) {
			bp, err := load(root, "android", buildOpts.Config)
			if err != nil {
				return nil, nil, err
			}
			built, err := hooks.runBuild(buildOpts, n, android.BuildDirs{Tauri: bp.root, Frontend: bp.root}, bp.androidBuildMeta(), android.BuildDeps{
				Runner:            hooks.runner,
				Environ:           hooks.environ,
				OpenAndroidStudio: hooks.openStudio,
				GoBin:             "go",
				GoSrcDir:          bp.root,
				HostGOOS:          runtime.GOOS,
				HostGOARCH:        runtime.GOARCH,
				ParseExtra:        extraConfig,
				LogFinished:       func(outputs []string, kind string) { fmt.Fprintln(out, android.FormatFinished(outputs, kind)) },
				Info:              func(msg string) { fmt.Fprintln(out, msg) },
				Warn:              func(msg string) { fmt.Fprintln(diagnostics, msg) },
				Error:             func(msg string) { fmt.Fprintln(diagnostics, msg) },
			})
			if err != nil {
				return nil, nil, err
			}
			ac := bp.androidConfig()
			return built, &ac, nil
		},
		SyncSuffix: func(cfg *cmandroid.Config, tauriCfg *android.TauriConfig) error {
			return android.SyncDebugApplicationIDSuffix(cfg, tauriCfg)
		},
		Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	return hooks.runApp(ctx, opts, noise, deps)
}

func runAndroidStudioScript(args []string, root string, out, diagnostics io.Writer, hooks androidHooks) error {
	opts, err := android.ParseAndroidStudioScriptArgs(args)
	if err != nil {
		return err
	}
	tauriDir := resolveScriptRoot(root, "gen/android")
	p, err := load(tauriDir, "android", nil)
	if err != nil {
		return err
	}
	cfg := p.androidConfig()
	res, err := android.GetConfig(p.app, &cfg, p.Build.Features, &mobile.CliOptions{}, android.EnvOpts{})
	if err != nil {
		return err
	}
	var devURL *url.URL
	if p.Build.DevURL != "" {
		devURL, err = url.Parse(p.Build.DevURL)
		if err != nil {
			return fmt.Errorf("parse build.devUrl %q: %w", p.Build.DevURL, err)
		}
	}
	deps := android.AndroidStudioScriptDeps{
		Environ:     hooks.environ,
		TauriDir:    p.root,
		CI:          hooks.envLookup != nil && func() bool { v, _ := hooks.envLookup("CI"); return v == "true" }(),
		Identifier:  p.Identifier,
		DevURL:      devURL,
		App:         p.app,
		Config:      res.Config,
		Metadata:    res.Metadata,
		ValidateLib: android.ValidateLib,
		Info:        func(msg string) { fmt.Fprintln(out, msg) },
		Warn:        func(msg string) { fmt.Fprintln(diagnostics, msg) },
		Debug:       func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	return hooks.runScript(opts, deps)
}

func runAndroidOpen(args []string, root string, hooks androidHooks) error {
	opts, err := initArgs("android", args)
	if err != nil {
		return err
	}
	p, err := load(root, "android", opts.configs)
	if err != nil {
		return err
	}
	cfg := p.androidConfig()
	res, err := android.GetConfig(p.app, &cfg, p.Build.Features, &mobile.CliOptions{}, android.EnvOpts{})
	if err != nil {
		return err
	}
	base, err := cm.NewEnv()
	if err != nil {
		return err
	}
	env, _, err := hooks.validateEnv(opts.ci, base, android.EnvOpts{})
	if err != nil {
		return err
	}
	return hooks.openStudio(res.Config, env)
}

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
	"path/filepath"
	"runtime"
	"slices"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/info"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type iosHooks struct {
	goos        string
	goarch      string
	runner      util.Runner
	environ     []string
	envLookup   func(string) (string, bool)
	hookProcess hookProcessFn
	open        openDeps
	loadEnv     func() (*cm.Env, error)
	runInit     func(ios.InitCommandOptions) error
	runBuild    func(context.Context, ios.BuildOptions, cm.NoiseLevel, ios.BuildDirs, ios.BuildDeps) (*ios.BuiltApplication, error)
	runDev      func(context.Context, ios.DevOptions, cm.NoiseLevel, ios.DevDeps) error
	runApp      func(context.Context, ios.RunOptions, cm.NoiseLevel, ios.RunDeps) error
	runScript   func(ios.XcodeScriptOptions, ios.XcodeScriptDeps) error
	openXcode   func(projectDir string, env *cm.Env) error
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
	if h.hookProcess == nil {
		h.hookProcess = defaultHookProcess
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
	if ctx == nil {
		ctx = context.Background()
	}
	hooks = hooks.withDefaults()
	if hasHelpFlag(args) {
		return printSubcommandHelp("ios", subcmd, out)
	}
	if hooks.goos != "darwin" && slices.Contains([]string{"init", "build", "dev", "run", "xcode-script", "open"}, subcmd) {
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
		resolved, err := resolveOverlays(invokingDir(root), opts.configs)
		if err != nil {
			return err
		}
		p, err := loadResolved(root, "ios", resolved)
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
		return runIOSXcodeScript(ctx, args, root, out, hooks)
	case "open":
		return runIOSOpen(ctx, args, root, hooks)
	default:
		return usageErrorf("unknown ios command %q", subcmd)
	}
}

// Migrated paths are rebased onto the generated config directory.
func (p *project) iosPath(path *string) *string {
	if path == nil || *path == "" || filepath.IsAbs(*path) {
		return path
	}
	value := filepath.Join(p.root, filepath.FromSlash(*path))
	return &value
}

func (p *project) iosPlists() (ios.PlistInputs, error) {
	inputs := ios.PlistInputs{SourceDir: *p.iosPath(&p.Bundle.IOSPlistDir), InfoPlistPath: p.iosPath(p.Bundle.IOS.InfoPlist)}
	entries, err := tauriutils.UnmarshalFileAssociationsJSON(p.Bundle.FileAssociations)
	if err != nil {
		return inputs, fmt.Errorf("bundle.fileAssociations: %w", err)
	}
	if entries != nil {
		inputs.FileAssociationsPlist = tauriutils.FileAssociationsPlist(*entries)
	}
	return inputs, nil
}

func (p *project) iosBuildDeps(out, diagnostics io.Writer, env *cm.Env, hooks iosHooks) (ios.BuildDeps, error) {
	resources, err := resolveIOSResources(p.root, p.resources.toIOS())
	if err != nil {
		return ios.BuildDeps{}, err
	}
	platformVersion := helpers.HostVersion()
	if platformVersion == "" {
		platformVersion = "Unknown"
	}
	productName := p.ProductName
	plists, err := p.iosPlists()
	if err != nil {
		return ios.BuildDeps{}, err
	}
	return ios.BuildDeps{
		PlistInputs: plists,
		BeforeBuild: ios.BuildHook{
			Script:          p.beforeBuildScript,
			Cwd:             p.beforeBuildCWD,
			FrontendDir:     p.root,
			PlatformVersion: platformVersion,
		},
		SetupRunsBeforeBuild: true,
		SetupBuild: func(buildOpts *ios.RootBuildOptions, _ ios.TauriConfig, dirs ios.BuildDirs) error {
			triple := ""
			if buildOpts != nil && buildOpts.Target != nil {
				triple = *buildOpts.Target
			}
			if triple == "" {
				triple = ios.DefaultIOSTargetTriple
			}
			setupOpts := tauricli.BuildSetupOptions{
				Target: triple,
			}
			if buildOpts != nil {
				setupOpts.Debug = buildOpts.Debug
				setupOpts.Features = append([]string(nil), buildOpts.Features...)
				setupOpts.Args = append([]string(nil), buildOpts.Args...)
				setupOpts.IgnoreVersionMismatches = buildOpts.IgnoreVersionMismatches
			}
			setupCfg := tauricli.BuildSetupConfig{
				Identifier:        p.Identifier,
				ProductName:       p.ProductName,
				BeforeBuildScript: p.beforeBuildScript,
				BeforeBuildCWD:    p.beforeBuildCWD,
				FrontendDistDir:   p.Build.FrontendDist,
				BuildFeatures:     p.Build.Features,
			}
			setupDirs := tauricli.Dirs{Frontend: p.root, Tauri: dirs.Tauri}
			if err := tauricli.SetupBuild(&setupOpts, setupCfg, setupDirs, true, tauricli.BuildSetupDeps{
				Runner:          hooks.runner,
				HostGOOS:        hooks.goos,
				PlatformVersion: platformVersion,
				TargetTriple:    triple,
				CheckMismatchedPackages: func(frontendDir, _ string) error {
					return info.CheckMismatchedPackages(frontendDir, info.CheckOptions{
						IgnoreVersionMismatches: setupOpts.IgnoreVersionMismatches,
						Warn:                    func(msg string) { fmt.Fprintln(diagnostics, msg) },
					})
				},
				Info:  func(msg string) { fmt.Fprintln(out, msg) },
				Warn:  func(msg string) { fmt.Fprintln(diagnostics, msg) },
				Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
			}); err != nil {
				return err
			}
			if buildOpts != nil {
				buildOpts.Features = setupOpts.Features
				buildOpts.Args = setupOpts.Args
			}
			return nil
		},
		Runner:         hooks.runner,
		Env:            env,
		Environ:        hooks.environ,
		EnvLookup:      hooks.envLookup,
		HostGOARCH:     hooks.goarch,
		TauriConfig:    p.appleConfig(),
		ConfigMetadata: ios.ConfigMetadata{ProductName: &productName},
		Resources:      resources,
		App:            p.app,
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
			fmt.Fprint(out, android.FormatFinished(outputs, kind))
		},
	}, nil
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
	plists, err := p.iosPlists()
	if err != nil {
		return ios.DevTauriConfig{}, err
	}
	return ios.DevTauriConfig{
		Raw:         mobile.TauriConfig{Identifier: p.Identifier, ProductName: &p.ProductName},
		PlistInputs: plists,
		TauriConfig: p.appleConfig(),
		DevURL:      devURL,
		Metadata:    ios.ConfigMetadata{ProductName: &p.ProductName},
	}, nil
}

func runIOSBuild(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := ios.ParseBuildArgs(args, hooks.envLookup)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	p, err := loadResolved(root, "ios", resolved)
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	deps, err := p.iosBuildDeps(out, diagnostics, env, hooks)
	if err != nil {
		return err
	}
	built, err := hooks.runBuild(ctx, opts, noise, ios.BuildDirs{Tauri: p.root}, deps)
	if err != nil {
		return err
	}
	if built != nil {
		return built.Close()
	}
	return nil
}

func runIOSDev(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := ios.ParseDevArgs(args, hooks.envLookup)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	p, err := loadResolved(root, "ios", resolved)
	if err != nil {
		return err
	}
	current := p
	deps := ios.DevDeps{
		Runner:       hooks.runner,
		GOOS:         hooks.goos,
		GOARCH:       hooks.goarch,
		Dirs:         ios.Dirs{Frontend: p.root, Tauri: p.root},
		LookupTarget: cmapple.LookupTargetInfo,
		TargetOps:    cmapple.NewTargetOps(hooks.goarch),
		LoadEnv:      hooks.loadEnv,
		OpenXcode:    hooks.openXcode,
		Environ:      hooks.environ,
		EnvLookup:    hooks.envLookup,
		Stdout:       out,
		LoadTauriConfig: func(configArgs []string, tauriDir string) (ios.DevTauriConfig, error) {
			resOverlays, err := resolveOverlays(tauriDir, configArgs)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			reloaded, err := loadResolved(tauriDir, "ios", resOverlays)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			current = reloaded
			return reloaded.iosDevTauriConfig()
		},
		Resources: func(cfg ios.DevTauriConfig) ([]ios.ResourceEntry, error) {
			return resolveIOSResources(current.root, cfg.Bundle.Resources)
		},
		EnsureInit: func(cfg ios.TauriConfig, _ string, tauriDir string, _ mobile.Target, ci bool) error {
			return hooks.runInit(ios.InitCommandOptions{
				App:                current.app,
				TauriConfig:        cfg,
				Features:           current.Build.Features,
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
		// Upstream calls set_current_dir(dirs.tauri) at tauri-cli 2.12.6 src/mobile/ios/dev.rs:212.
		SetWorkingDir: os.Chdir,
	}
	return hooks.runDev(ctx, opts, noise, deps)
}

func runIOSRun(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks iosHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := ios.ParseRunArgs(args)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	p, err := loadResolved(root, "ios", resolved)
	if err != nil {
		return err
	}
	env, err := hooks.loadEnv()
	if err != nil {
		return err
	}
	buildDeps, err := p.iosBuildDeps(out, diagnostics, env, hooks)
	if err != nil {
		return err
	}
	deps := ios.RunDeps{
		BuildDeps:    buildDeps,
		GOOS:         hooks.goos,
		Dirs:         ios.Dirs{Frontend: p.root, Tauri: p.root},
		LookupTarget: cmapple.LookupTargetInfo,
		TargetOps:    cmapple.NewTargetOps(hooks.goarch),
		LoadEnv:      hooks.loadEnv,
		Stdout:       out,
		LoadTauriConfig: func(configArgs []string, tauriDir string) (ios.DevTauriConfig, error) {
			resOverlays, err := resolveOverlays(tauriDir, configArgs)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			reloaded, err := loadResolved(tauriDir, "ios", resOverlays)
			if err != nil {
				return ios.DevTauriConfig{}, err
			}
			return reloaded.iosDevTauriConfig()
		},
	}
	return hooks.runApp(ctx, opts, noise, deps)
}

func runIOSXcodeScript(ctx context.Context, args []string, root string, out io.Writer, hooks iosHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := ios.ParseXcodeScriptArgs(args)
	if err != nil {
		return argError{err: err}
	}
	tauriDir := resolveScriptRoot(root, "gen/apple")
	p, err := loadResolved(tauriDir, "ios", nil)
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
		ReadOptions: func(dir string) (mobile.CliOptions, map[string]string, error) {
			return mobile.ReadOptions(mobile.TargetIos, dir)
		},
		ReloadConfig: func(overlays []string) error {
			resolved, err := resolveOverlays(p.root, overlays)
			if err != nil {
				return err
			}
			reloaded, err := loadResolved(p.root, "ios", resolved)
			if err != nil {
				return err
			}
			p = reloaded
			return nil
		},
		MergeConfig: func(overlays []string) error {
			resolved, err := resolveOverlays(p.root, overlays)
			if err != nil {
				return err
			}
			reloaded, err := loadResolved(p.root, "ios", resolved)
			if err != nil {
				return err
			}
			p = reloaded
			return nil
		},
		EnsureInit: func(_ *cmapplecfg.Config) error {
			return hooks.runInit(ios.InitCommandOptions{
				App:                p.app,
				TauriConfig:        p.appleConfig(),
				Features:           p.Build.Features,
				TauriDir:           p.root,
				Runner:             hooks.runner,
				Wrapper:            util.DefaultTextWrapper(),
				EnvLookup:          hooks.envLookup,
				Out:                out,
				GOOS:               hooks.goos,
				GOARCH:             hooks.goarch,
				CI:                 ciVal == "true",
				SkipTargetsInstall: true,
				BuildPhaseMode:     ios.BuildPhaseGoCArchive,
			})
		},
		GetConfig: func(cliOpts mobile.CliOptions) (*cmapplecfg.Config, cmapplecfg.Metadata, error) {
			return ios.GetConfig(p.app, p.appleConfig(), p.Build.Features, cliOpts, p.root, ios.GetConfigEnv{
				Runner:    hooks.runner,
				EnvLookup: hooks.envLookup,
			})
		},
		BuildGoLib: func(req ios.XcodeScriptBuildRequest) error {
			_, err := util.RunCommand(hooks.runner, req.GoCommand)
			return err
		},
		ValidateLib: ios.ValidateStaticLib,
		Info:        func(msg string) { fmt.Fprintln(out, msg) },
	}
	return hooks.runScript(opts, deps)
}

func runIOSOpen(ctx context.Context, args []string, root string, hooks iosHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := openArgs("ios", args, hooks.envLookup)
	if err != nil {
		return err
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.configs)
	if err != nil {
		return err
	}
	p, err := loadResolved(root, "ios", resolved)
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
	if err := ctx.Err(); err != nil {
		return err
	}
	return ios.OpenAndWait(cfg, env, hooks.openXcode)
}

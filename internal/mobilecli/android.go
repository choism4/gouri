// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Connects tauri-cli 2.12.6 src/mobile/android/mod.rs::command and its
// build, dev, run, open, and android-studio-script subcommands to internal/mobilecli.

package mobilecli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
)

type androidHooks struct {
	runner      util.Runner
	environ     []string
	envLookup   func(string) (string, bool)
	hookProcess hookProcessFn
	open        openDeps
	validateEnv func(ci bool, base *cm.Env, opts android.EnvOpts) (*cmandroid.Env, map[string]string, error)
	runBuild    func(android.BuildOptions, cm.NoiseLevel, android.BuildDirs, android.BuildConfigMeta, android.BuildDeps) (*android.BuiltApplication, error)
	runDev      func(context.Context, android.DevOptions, cm.NoiseLevel, android.DevDeps) (android.DevRunState, error)
	runApp      func(context.Context, android.RunCommandOptions, cm.NoiseLevel, android.RunCommandDeps) error
	runScript   func(android.AndroidStudioScriptOptions, android.AndroidStudioScriptDeps) error
	openStudio  func(cfg *cmandroid.Config, env *cmandroid.Env) error
	watch       func(context.Context, android.DevWatchRequest, func(android.DevWatchBatch) error) error
	watchRun    func(context.Context, []string, func(*android.TauriConfig) error) error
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
	if h.hookProcess == nil {
		h.hookProcess = defaultHookProcess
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

func androidWriteOptionsFn(environ []string) func(mobile.Target, string, mobile.CliOptions) (func(), error) {
	return func(target mobile.Target, tauriDir string, cliOpts mobile.CliOptions) (func(), error) {
		h, err := mobile.WriteOptions(target, tauriDir, cliOpts, environ)
		if err != nil {
			return nil, err
		}
		return func() { _ = h.Close() }, nil
	}
}

func androidStartAppFn(runner util.Runner, out io.Writer) func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (mobile.DevProcess, error) {
	return func(dev cmandroid.Device, cfg *cmandroid.Config, env *cmandroid.Env, noise cm.NoiseLevel, profile cm.Profile, filter cm.FilterLevel, buildAppBundle bool, activity string, suffix *string) (mobile.DevProcess, error) {
		ex, ok := runner.(util.Executor)
		if !ok {
			return nil, errors.New("android app launch requires a util.Executor runner")
		}
		h, err := dev.StartRunWithApplicationIDSuffix(ex, cfg, env, cmandroid.RunOptions{
			NoiseLevel:          noise,
			Profile:             profile,
			FilterLevel:         &filter,
			BuildAppBundle:      buildAppBundle,
			Activity:            activity,
			ApplicationIDSuffix: suffix,
			GOOS:                runtime.GOOS,
		})
		if err != nil {
			return nil, err
		}
		return mobile.NewDevChild(handleDevChild{h}), nil
	}
}

func runAndroid(ctx context.Context, subcmd string, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	if ctx == nil {
		ctx = context.Background()
	}
	hooks = hooks.withDefaults()
	if hasHelpFlag(args) {
		return printSubcommandHelp("android", subcmd, out)
	}
	switch subcmd {
	case "init":
		opts, err := initArgs("android", args)
		if err != nil {
			return err
		}
		resolved, err := resolveOverlays(invokingDir(root), opts.configs)
		if err != nil {
			return err
		}
		p, err := loadResolved(root, "android", resolved)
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
		return p.initAndroid(out, diagnostics)
	case "build":
		return runAndroidBuild(ctx, args, root, noise, out, diagnostics, hooks)
	case "dev":
		return runAndroidDev(ctx, args, root, noise, out, diagnostics, hooks)
	case "run":
		return runAndroidRun(ctx, args, root, noise, out, diagnostics, hooks)
	case "android-studio-script":
		return runAndroidStudioScript(ctx, args, root, out, diagnostics, hooks)
	case "open":
		return runAndroidOpen(ctx, args, root, hooks)
	default:
		return usageErrorf("unknown android command %q", subcmd)
	}
}

func runAndroidBuild(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := android.ParseBuildArgs(args, hooks.envLookup)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	p, err := loadResolved(root, "android", resolved)
	if err != nil {
		return err
	}
	dirs := android.BuildDirs{Tauri: p.root, Frontend: p.root}
	deps := android.BuildDeps{
		Runner:            hooks.runner,
		Environ:           hooks.environ,
		Resources:         tauriResourceResolver{},
		OpenAndroidStudio: hooks.openStudio,
		GoBin:             "go",
		GoSrcDir:          p.root,
		HostGOOS:          runtime.GOOS,
		HostGOARCH:        runtime.GOARCH,
		PlatformVersion:   helpers.HostVersion(),
		ParseExtra:        extraConfig,
		WriteOptions:      androidWriteOptionsFn(hooks.environ),
		LogFinished: func(outputs []string, kind string) {
			fmt.Fprint(out, android.FormatFinished(outputs, kind))
		},
		Info:  func(msg string) { fmt.Fprintln(out, msg) },
		Warn:  func(msg string) { fmt.Fprintln(diagnostics, msg) },
		Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	_, err = hooks.runBuild(opts, noise, dirs, p.androidBuildMeta(), deps)
	return err
}

func runAndroidDev(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := android.ParseDevArgs(args, hooks.envLookup)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	p, err := loadResolved(root, "android", resolved)
	if err != nil {
		return err
	}
	if !opts.Open && !opts.NoWatch && hooks.watch == nil {
		return errors.New("android dev cannot start, not connected: Watch (file watcher)")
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
	base, err := cm.NewEnvForOS(hooks.envLookup, runtime.GOOS)
	if err != nil {
		return err
	}
	aenv, _, err := hooks.validateEnv(false, base, android.EnvOpts{LookupEnv: hooks.envLookup})
	if err != nil {
		return err
	}
	var (
		hookMu   sync.Mutex
		stopHook func()
	)
	killBeforeDev := func() {
		hookMu.Lock()
		fn := stopHook
		stopHook = nil
		hookMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	deps := android.DevDeps{
		TauriDir:          p.root,
		Environ:           hooks.environ,
		Env:               aenv,
		Config:            res.Config,
		Metadata:          res.Metadata,
		TauriConfig:       &cfg,
		RawConfigJSON:     p.raw,
		DevURL:            devURL,
		DeviceDeps:        android.DevicePromptDeps{Runner: hooks.runner, Context: ctx},
		ResourceResolver:  tauriResourceResolver{},
		OpenAndroidStudio: hooks.openStudio,
		EnsureInit: func() error {
			return p.initAndroid(out, diagnostics)
		},
		ReloadConfig: func(overlays []string) (*android.TauriConfig, []byte, error) {
			reloaded, err := loadResolved(p.root, "android", overlays)
			if err != nil {
				return nil, nil, err
			}
			rc := reloaded.androidConfig()
			return &rc, reloaded.raw, nil
		},
		SetupDev: func(devOpts *android.RootDevOptions, _ *android.TauriConfig, envAdd map[string]string) error {
			if p.beforeDevScript == "" {
				return nil
			}
			cwd := p.beforeDevCWD
			if cwd == "" {
				cwd = p.root
			} else if !filepath.IsAbs(cwd) {
				cwd = filepath.Join(p.root, cwd)
			}
			triple := ""
			if devOpts != nil && devOpts.Target != nil {
				triple = *devOpts.Target
			}
			cmd := helpers.HookCommand(runtime.GOOS, p.beforeDevScript, cwd, triple, helpers.HostVersion(), devOpts == nil || !devOpts.ReleaseMode)
			// Match upstream src/dev.rs:162 (env.extend(interface.env())): envAdd overrides HookCommand defaults.
			// util.Command.Vars follows duct's inner-wins ordering, so copy envAdd on top explicitly.
			if len(envAdd) > 0 {
				if cmd.Env == nil {
					cmd.Env = make(map[string]string, len(envAdd))
				}
				maps.Copy(cmd.Env, envAdd)
			}
			stop, err := hooks.hookProcess(ctx, hooks.runner, cmd, p.beforeDevWait, out, diagnostics)
			if err != nil {
				return fmt.Errorf("beforeDevCommand failed: %w", err)
			}
			if stop != nil {
				hookMu.Lock()
				stopHook = stop
				hookMu.Unlock()
			}
			return nil
		},
		KillBeforeDevProcess: killBeforeDev,
		BuildTarget: func(target cmandroid.Target, profile cm.Profile, scopedEnv map[string]string) error {
			if aenv == nil || aenv.NDK == nil {
				return errors.New("android dev Go build requires a validated Android NDK environment")
			}
			soPath := filepath.Join(res.Config.ProjectDir(), "app", "src", "main", "jniLibs", target.ABI, res.Config.SoName())
			existingLdflags, _ := hooks.envLookup("CGO_LDFLAGS")
			cmd, err := android.GoBuildCommand("go", p.root, soPath, target, res.Config.MinSDKVersion(), profile, p.Build.Features, opts.Args, aenv.NDK.Home(), existingLdflags, runtime.GOOS, runtime.GOARCH)
			if err != nil {
				return err
			}
			cmd = cmd.Vars(scopedEnv)
			_, err = util.RunCommand(hooks.runner, cmd)
			return err
		},
		StartApp: androidStartAppFn(hooks.runner, out),
		Watch:    hooks.watch,
		Info:     func(msg string) { fmt.Fprintln(out, msg) },
		Error:    func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	_, err = hooks.runDev(ctx, opts, noise, deps)
	return err
}

func runAndroidRun(ctx context.Context, args []string, root string, noise cm.NoiseLevel, out, diagnostics io.Writer, hooks androidHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := android.ParseRunArgs(args)
	if err != nil {
		return argError{err: err}
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.Config)
	if err != nil {
		return err
	}
	opts.Config = resolved
	if _, err := loadResolved(root, "android", resolved); err != nil {
		return err
	}
	if !opts.Open && !opts.NoWatch && hooks.watchRun == nil {
		return errors.New("android run cannot start, not connected: Watch (file watcher)")
	}
	base, err := cm.NewEnvForOS(hooks.envLookup, runtime.GOOS)
	if err != nil {
		return err
	}
	aenv, _, err := hooks.validateEnv(false, base, android.EnvOpts{LookupEnv: hooks.envLookup})
	if err != nil {
		return err
	}
	startWithBundle := androidStartAppFn(hooks.runner, out)
	deps := android.RunCommandDeps{
		Environ:    hooks.environ,
		Env:        aenv,
		DeviceDeps: android.DevicePromptDeps{Runner: hooks.runner, Context: ctx},
		Build: func(buildOpts android.BuildOptions, n cm.NoiseLevel) (*android.BuiltApplication, *android.TauriConfig, error) {
			bp, err := loadResolved(root, "android", buildOpts.Config)
			if err != nil {
				return nil, nil, err
			}
			built, err := hooks.runBuild(buildOpts, n, android.BuildDirs{Tauri: bp.root, Frontend: bp.root}, bp.androidBuildMeta(), android.BuildDeps{
				Runner:            hooks.runner,
				Environ:           hooks.environ,
				Resources:         tauriResourceResolver{},
				OpenAndroidStudio: hooks.openStudio,
				GoBin:             "go",
				GoSrcDir:          bp.root,
				HostGOOS:          runtime.GOOS,
				HostGOARCH:        runtime.GOARCH,
				PlatformVersion:   helpers.HostVersion(),
				ParseExtra:        extraConfig,
				WriteOptions:      androidWriteOptionsFn(hooks.environ),
				LogFinished:       func(outputs []string, kind string) { fmt.Fprint(out, android.FormatFinished(outputs, kind)) },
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
		StartApp: func(dev cmandroid.Device, cfg *cmandroid.Config, env *cmandroid.Env, noise cm.NoiseLevel, profile cm.Profile, filter cm.FilterLevel, activity string, suffix *string) (mobile.DevProcess, error) {
			return startWithBundle(dev, cfg, env, noise, profile, filter, false, activity, suffix)
		},
		SyncSuffix: func(cfg *cmandroid.Config, tauriCfg *android.TauriConfig) error {
			return android.SyncDebugApplicationIDSuffix(cfg, tauriCfg)
		},
		Watch: hooks.watchRun,
		Error: func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	return hooks.runApp(ctx, opts, noise, deps)
}

func runAndroidStudioScript(ctx context.Context, args []string, root string, out, diagnostics io.Writer, hooks androidHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := android.ParseAndroidStudioScriptArgs(args)
	if err != nil {
		return argError{err: err}
	}
	tauriDir := resolveScriptRoot(root, "gen/android")
	p, err := loadResolved(tauriDir, "android", nil)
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
	ciVal, _ := hooks.envLookup("CI")
	base, err := cm.NewEnvForOS(hooks.envLookup, runtime.GOOS)
	if err != nil {
		return err
	}
	aenv, _, err := hooks.validateEnv(ciVal == "true", base, android.EnvOpts{LookupEnv: hooks.envLookup})
	if err != nil {
		return err
	}
	deps := android.AndroidStudioScriptDeps{
		Environ:     hooks.environ,
		TauriDir:    p.root,
		CI:          ciVal == "true",
		Identifier:  p.Identifier,
		DevURL:      devURL,
		App:         p.app,
		Config:      res.Config,
		Metadata:    res.Metadata,
		Env:         aenv,
		ForwardDeps: android.ADBForwardDeps{Runner: hooks.runner},
		ReloadConfig: func(overlays []string, _ mobile.CliOptions) (*url.URL, error) {
			resolved, err := resolveOverlays(p.root, overlays)
			if err != nil {
				return nil, err
			}
			reloaded, err := loadResolved(p.root, "android", resolved)
			if err != nil {
				return nil, err
			}
			p = reloaded
			if reloaded.Build.DevURL == "" {
				return nil, nil
			}
			return url.Parse(reloaded.Build.DevURL)
		},
		MergeConfig: func(overlays []string) error {
			resolved, err := resolveOverlays(p.root, overlays)
			if err != nil {
				return err
			}
			reloaded, err := loadResolved(p.root, "android", resolved)
			if err != nil {
				return err
			}
			p = reloaded
			return nil
		},
		BuildTarget: func(target cmandroid.Target, profile cm.Profile, cliOpts mobile.CliOptions) error {
			if aenv == nil || aenv.NDK == nil {
				return errors.New("android-studio-script Go build requires a validated Android NDK environment")
			}
			soPath := filepath.Join(res.Config.ProjectDir(), "app", "src", "main", "jniLibs", target.ABI, res.Config.SoName())
			existingLdflags, _ := hooks.envLookup("CGO_LDFLAGS")
			features := append(append([]string(nil), p.Build.Features...), cliOpts.Features...)
			cmd, err := android.GoBuildCommand("go", p.root, soPath, target, res.Config.MinSDKVersion(), profile, features, cliOpts.Args, aenv.NDK.Home(), existingLdflags, runtime.GOOS, runtime.GOARCH)
			if err != nil {
				return err
			}
			_, err = util.RunCommand(hooks.runner, cmd)
			return err
		},
		TargetLibPath: func(target cmandroid.Target, _ cm.Profile) string {
			return filepath.Join(res.Config.ProjectDir(), "app", "src", "main", "jniLibs", target.ABI, res.Config.SoName())
		},
		ValidateLib: android.ValidateLib,
		Info:        func(msg string) { fmt.Fprintln(out, msg) },
		Warn:        func(msg string) { fmt.Fprintln(diagnostics, msg) },
		Debug:       func(msg string) { fmt.Fprintln(diagnostics, msg) },
	}
	return hooks.runScript(opts, deps)
}

func runAndroidOpen(ctx context.Context, args []string, root string, hooks androidHooks) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	opts, err := openArgs("android", args, hooks.envLookup)
	if err != nil {
		return err
	}
	resolved, err := resolveOverlays(invokingDir(root), opts.configs)
	if err != nil {
		return err
	}
	p, err := loadResolved(root, "android", resolved)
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
	if err := ctx.Err(); err != nil {
		return err
	}
	return hooks.openStudio(res.Config, env)
}

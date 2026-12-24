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
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/info"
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

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	if s.w == nil {
		return len(p), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func acquireAndroidLock(diagnostics io.Writer) func(string) (func(), error) {
	return func(lockPath string) (func(), error) {
		lk, err := helpers.OpenRWWithLog(lockPath, "Android", func(msg string) {
			fmt.Fprintln(diagnostics, msg)
		})
		if err != nil {
			return nil, err
		}
		return func() { _ = lk.Close() }, nil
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
		AcquireLock:       acquireAndroidLock(diagnostics),
		CheckMismatchedPackages: func(frontendDir, _ string) error {
			return info.CheckMismatchedPackages(frontendDir, info.CheckOptions{
				IgnoreVersionMismatches: opts.IgnoreVersionMismatches,
				Warn:                    func(msg string) { fmt.Fprintln(diagnostics, msg) },
			})
		},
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
		hookMu     sync.Mutex
		devSession *tauricli.DevSession
	)
	diag := &syncWriter{w: diagnostics}
	killBeforeDev := func() {
		hookMu.Lock()
		s := devSession
		devSession = nil
		hookMu.Unlock()
		if s != nil {
			s.Stop()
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
		AcquireLock:       acquireAndroidLock(diag),
		DeviceDeps:        android.DevicePromptDeps{Runner: hooks.runner, Context: ctx},
		ResourceResolver:  tauriResourceResolver{},
		OpenAndroidStudio: hooks.openStudio,
		EnsureInit: func() error {
			return mobile.EnsureInit(p.Identifier, p.app, res.Config.ProjectDir(), mobile.TargetAndroid, false, nil)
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
			setupOpts := tauricli.DevSetupOptions{
				Features:               append([]string(nil), opts.Features...),
				ExitOnPanic:            opts.ExitOnPanic,
				Config:                 append([]string(nil), opts.Config...),
				ReleaseMode:            opts.ReleaseMode,
				Args:                   append([]string(nil), opts.Args...),
				NoDevServerWait:        opts.NoDevServerWait,
				NoWatch:                opts.NoWatch,
				AdditionalWatchFolders: append([]string(nil), opts.AdditionalWatchFolders...),
				NoDevServer:            opts.NoDevServer,
				Port:                   opts.Port,
			}
			if devOpts != nil {
				if devOpts.Target != nil {
					setupOpts.Target = *devOpts.Target
				}
				if devOpts.Host != nil {
					setupOpts.Host = append(setupOpts.Host, devOpts.Host...)
				}
				setupOpts.Config = append([]string(nil), devOpts.Config...)
			}
			distDir := p.Build.FrontendDist
			if distDir != "" && !filepath.IsAbs(distDir) {
				distDir = filepath.Join(p.root, distDir)
			}
			setupCfg := tauricli.DevSetupConfig{
				BeforeDevScript: p.beforeDevScript,
				BeforeDevCWD:    p.beforeDevCWD,
				BeforeDevWait:   p.beforeDevWait,
				DevURL:          devURL,
				FrontendDistDir: distDir,
			}
			session, err := tauricli.SetupDev(ctx, &setupOpts, setupCfg, tauricli.DevSetupDeps{
				Dirs:            tauricli.Dirs{Frontend: p.root, Tauri: p.root},
				Env:             envAdd,
				HostGOOS:        runtime.GOOS,
				PlatformVersion: helpers.HostVersion(),
				CheckMismatchedPackages: func(frontendDir, _ string) error {
					return info.CheckMismatchedPackages(frontendDir, info.CheckOptions{
						Warn: func(msg string) { fmt.Fprintln(diag, msg) },
					})
				},
				StartHook: func(hctx context.Context, cmd util.Command, wait bool) (func(), error) {
					return hooks.hookProcess(hctx, hooks.runner, cmd, wait, out, diag)
				},
				ReloadConfig: func(overlays []string) error {
					reloaded, err := loadResolved(p.root, "android", overlays)
					if err != nil {
						return err
					}
					p = reloaded
					if devOpts != nil {
						devOpts.Config = append([]string(nil), overlays...)
					}
					return nil
				},
				Info:  func(msg string) { fmt.Fprintln(out, msg) },
				Warn:  func(msg string) { fmt.Fprintln(diag, msg) },
				Error: func(msg string) { fmt.Fprintln(diag, msg) },
			})
			if err != nil {
				return err
			}
			hookMu.Lock()
			devSession = session
			hookMu.Unlock()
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
		Error:    func(msg string) { fmt.Fprintln(diag, msg) },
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
				AcquireLock:       acquireAndroidLock(diagnostics),
				CheckMismatchedPackages: func(frontendDir, _ string) error {
					return info.CheckMismatchedPackages(frontendDir, info.CheckOptions{
						IgnoreVersionMismatches: buildOpts.IgnoreVersionMismatches,
						Warn:                    func(msg string) { fmt.Fprintln(diagnostics, msg) },
					})
				},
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
	opts, err := android.ParseAndroidStudioScriptArgsWithEnv(args, hooks.envLookup)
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
		EnsureInit: func(identifier string, a *app.App, projectDir string) error {
			return mobile.EnsureInit(identifier, a, projectDir, mobile.TargetAndroid, ciVal == "true", nil)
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

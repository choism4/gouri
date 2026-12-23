// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/dev.rs.
//
// Explicit Go adaptations:
//   - Rust target installation (`rustup target add`) and `target.build` are
//     replaced by GoBuildCommand / injectable BuildTarget hooks.
//   - Global env mutation (`set_var` for TAURI_DEV_ROOT_CERTIFICATE,
//     TAURI_DEV_HOST, TRUNK_SERVE_ADDRESS) is returned in scoped maps instead
//     of mutating process state.
//   - Not connected to cmd/gouri (later integration slice).

package android

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// DevOptions mirrors tauri-cli 2.12.6 src/mobile/android/dev.rs::Options.
type DevOptions struct {
	Features               []string
	ExitOnPanic            bool
	Config                 []string
	ReleaseMode            bool
	NoDevServerWait        bool
	NoWatch                bool
	AdditionalWatchFolders []string
	Open                   bool
	Device                 *string
	ForceIPPrompt          bool
	Host                   taurimobile.DevHost
	NoDevServer            bool
	Port                   *uint16
	Args                   []string
	RootCertificatePath    *string
}

// RootDevOptions mirrors the subset of crate::dev::Options produced by
// From<android::dev::Options> for crate::dev::Options.
type RootDevOptions struct {
	Target                 *string
	Features               []string
	ExitOnPanic            bool
	Config                 []string
	Args                   []string
	NoWatch                bool
	AdditionalWatchFolders []string
	NoDevServerWait        bool
	NoDevServer            bool
	Port                   *uint16
	ReleaseMode            bool
	Host                   net.IP
}

// ToRootDevOptions mirrors impl From<Options> for crate::dev::Options in dev.rs.
func (o DevOptions) ToRootDevOptions() RootDevOptions {
	var host net.IP
	if o.Host.HasOuter && o.Host.IP != nil {
		host = append(net.IP(nil), o.Host.IP...)
	}
	return RootDevOptions{
		Features:               append([]string(nil), o.Features...),
		ExitOnPanic:            o.ExitOnPanic,
		Config:                 append([]string(nil), o.Config...),
		Args:                   append([]string(nil), o.Args...),
		NoWatch:                o.NoWatch,
		AdditionalWatchFolders: append([]string(nil), o.AdditionalWatchFolders...),
		NoDevServerWait:        o.NoDevServerWait,
		NoDevServer:            o.NoDevServer,
		Port:                   o.Port,
		ReleaseMode:            o.ReleaseMode,
		Host:                   host,
	}
}

// ParseDevArgs parses CLI arguments for `android dev` matching clap definitions
// in src/mobile/android/dev.rs.
func ParseDevArgs(args []string, lookupEnv func(string) (string, bool)) (DevOptions, error) {
	opts := DevOptions{
		Host: taurimobile.DefaultDevHost(),
	}
	if lookupEnv != nil {
		if v, ok := lookupEnv("TAURI_CLI_NO_DEV_SERVER_WAIT"); ok && v != "" && v != "false" && v != "0" {
			opts.NoDevServerWait = true
		}
		if v, ok := lookupEnv("TAURI_CLI_PORT"); ok && v != "" {
			p, err := strconv.ParseUint(v, 10, 16)
			if err != nil {
				return DevOptions{}, fmt.Errorf("invalid TAURI_CLI_PORT %q: %w", v, err)
			}
			port := uint16(p)
			opts.Port = &port
		}
		if v, ok := lookupEnv("TAURI_DEV_ROOT_CERTIFICATE_PATH"); ok && v != "" {
			cert := v
			opts.RootCertificatePath = &cert
		}
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Args = append(opts.Args, args[i+1:]...)
			break
		}
		switch {
		case arg == "-e" || arg == "--exit-on-panic":
			opts.ExitOnPanic = true
		case arg == "--release":
			opts.ReleaseMode = true
		case arg == "--no-dev-server-wait":
			opts.NoDevServerWait = true
		case arg == "--no-watch":
			opts.NoWatch = true
		case arg == "-o" || arg == "--open":
			opts.Open = true
		case arg == "--force-ip-prompt":
			opts.ForceIPPrompt = true
		case arg == "--no-dev-server":
			opts.NoDevServer = true
		case arg == "--host":
			// num_args(0..=1), default_missing_value("")
			val := ""
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				val = args[i]
			}
			h, err := taurimobile.ParseDevHost(val)
			if err != nil {
				return DevOptions{}, fmt.Errorf("invalid --host value %q: %w", val, err)
			}
			opts.Host = h
		case strings.HasPrefix(arg, "--host="):
			val := strings.TrimPrefix(arg, "--host=")
			h, err := taurimobile.ParseDevHost(val)
			if err != nil {
				return DevOptions{}, fmt.Errorf("invalid --host value %q: %w", val, err)
			}
			opts.Host = h
		case arg == "--port":
			if i+1 >= len(args) {
				return DevOptions{}, fmt.Errorf("a value is required for '--port' but none was supplied")
			}
			i++
			p, err := strconv.ParseUint(args[i], 10, 16)
			if err != nil {
				return DevOptions{}, fmt.Errorf("invalid --port %q: %w", args[i], err)
			}
			port := uint16(p)
			opts.Port = &port
		case strings.HasPrefix(arg, "--port="):
			val := strings.TrimPrefix(arg, "--port=")
			p, err := strconv.ParseUint(val, 10, 16)
			if err != nil {
				return DevOptions{}, fmt.Errorf("invalid --port %q: %w", val, err)
			}
			port := uint16(p)
			opts.Port = &port
		case arg == "--root-certificate-path":
			if i+1 >= len(args) {
				return DevOptions{}, fmt.Errorf("a value is required for '--root-certificate-path' but none was supplied")
			}
			i++
			cert := args[i]
			opts.RootCertificatePath = &cert
		case strings.HasPrefix(arg, "--root-certificate-path="):
			cert := strings.TrimPrefix(arg, "--root-certificate-path=")
			opts.RootCertificatePath = &cert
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
				return DevOptions{}, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case strings.HasPrefix(arg, "--config="):
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
		case arg == "--additional-watch-folders":
			if i+1 >= len(args) {
				return DevOptions{}, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, args[i])
		case strings.HasPrefix(arg, "--additional-watch-folders="):
			opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, strings.TrimPrefix(arg, "--additional-watch-folders="))
		case strings.HasPrefix(arg, "-"):
			return DevOptions{}, fmt.Errorf("unexpected flag %q", arg)
		default:
			if opts.Device != nil {
				return DevOptions{}, fmt.Errorf("unexpected argument %q", arg)
			}
			dev := arg
			opts.Device = &dev
		}
	}
	return opts, nil
}

// WatchEventKind classifies a file change received during `android dev`.
type WatchEventKind int

const (
	// WatchEventGoSource indicates a Go source / go.mod / go.sum change:
	// kills the active child, rebuilds the Android Go library, and restarts.
	WatchEventGoSource WatchEventKind = iota
	// WatchEventConfig indicates a Tauri configuration change:
	// reloads config, re-injects resources, refreshes the options server, and restarts the child.
	WatchEventConfig
	// WatchEventManifest indicates a generated Android manifest change (e.g. AndroidManifest.xml):
	// upstream does NOT watch gen/android manifests, so no rebuild or restart occurs.
	WatchEventManifest
)

// ClassifyWatchPath mirrors upstream tauri-cli watcher rules for Android dev:
//   - `.go`, `go.mod`, `go.sum` -> WatchEventGoSource (triggers rebuild + restart)
//   - `tauri.conf.json`, `tauri.android.conf.json` -> WatchEventConfig (re-inject + restart, no Go rebuild)
//   - `AndroidManifest.xml` (under gen/android) -> WatchEventManifest (ignored; no rebuild/restart)
func ClassifyWatchPath(p string) WatchEventKind {
	norm := strings.ToLower(filepath.ToSlash(p))
	base := filepath.Base(norm)
	if base == "androidmanifest.xml" || strings.Contains(norm, "/gen/android/") {
		return WatchEventManifest
	}
	if base == "tauri.conf.json" || base == "tauri.android.conf.json" {
		return WatchEventConfig
	}
	if strings.HasSuffix(base, ".go") || base == "go.mod" || base == "go.sum" {
		return WatchEventGoSource
	}
	return WatchEventManifest
}

// DevRunState reports the outcomes and scoped environment produced by RunDevCommand.
type DevRunState struct {
	TargetTriple string
	DevURL       *url.URL
	DevURLConfig taurimobile.DevURLConfig
	ScopedEnv    map[string]string
	Rebuilds     int
	Restarts     int
}

// DevDeps injects dependencies for RunDevCommand so headless tests never touch
// real devices, SDKs, or global process state.
type DevDeps struct {
	OutDir               string
	AcquireLock          func(string) (func(), error)
	TauriDir             string
	Environ              []string
	Env                  *cmandroid.Env
	Config               *cmandroid.Config
	Metadata             cmandroid.Metadata
	TauriConfig          *TauriConfig
	RawConfigJSON        []byte
	DevURL               *url.URL
	DeviceDeps           DevicePromptDeps
	LocalIPDeps          taurimobile.LocalIPDeps
	ResourceResolver     ResourceResolver
	ReadFile             func(string) ([]byte, error)
	EnsureInit           func() error
	ReloadConfig         func(overlays []string) (*TauriConfig, []byte, error)
	SetupDev             func(devOpts *RootDevOptions, tauriCfg *TauriConfig, envAdd map[string]string) error
	KillBeforeDevProcess func()
	BuildTarget          func(target cmandroid.Target, profile cm.Profile, scopedEnv map[string]string) error
	OpenAndroidStudio    func(cfg *cmandroid.Config, env *cmandroid.Env) error
	StartApp             func(dev cmandroid.Device, cfg *cmandroid.Config, env *cmandroid.Env, noise cm.NoiseLevel, profile cm.Profile, filter cm.FilterLevel, buildAppBundle bool, activity string, suffix *string) (taurimobile.DevProcess, error)
	Watch                func(ctx context.Context, folders []string, onEvent func(path string, updatedCfg *TauriConfig, updatedRaw []byte) error) error
	Info                 func(string)
	Error                func(string)
}

// RunDevCommand mirrors command + run_command + run_dev in src/mobile/android/dev.rs.
// Ensures at most one running app child process exists at any time, and on
// interruption (ctx cancellation) or error kills the active child, stops the
// before-dev process, and closes the loopback options server.
func RunDevCommand(ctx context.Context, opts DevOptions, noiseLevel cm.NoiseLevel, deps DevDeps) (state DevRunState, err error) {
	if ctx == nil {
		ctx = context.Background()
	}

	state.ScopedEnv = make(map[string]string)

	cleanupBeforeDev := func() {
		if deps.KillBeforeDevProcess != nil {
			deps.KillBeforeDevProcess()
		}
	}

	defer cleanupBeforeDev()
	if err := ctx.Err(); err != nil {
		return state, err
	}
	readFile := deps.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}

	// delete_codegen_vars (scoped instead of mutating process env).
	filteredEnv := DeleteCodegenVars(deps.Environ)
	if opts.RootCertificatePath != nil {
		certBytes, err := readFile(*opts.RootCertificatePath)
		if err != nil {
			return state, fmt.Errorf("failed to read certificate file %s: %w", *opts.RootCertificatePath, err)
		}
		state.ScopedEnv["TAURI_DEV_ROOT_CERTIFICATE"] = string(certBytes)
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
		return state, err
	}
	devOpts := opts.ToRootDevOptions()
	devOpts.Config, err = taurimobile.ResolveDevConfig(devOpts.Config, readFile)
	if err != nil {
		return state, err
	}
	var target cmandroid.Target
	if dev != nil {
		target = dev.Target()
	} else {
		all := cmandroid.All()
		if len(all) > 0 {
			target = all[0]
		}
	}
	targetTriple := target.Triple
	devOpts.Target = &targetTriple
	devOpts.Args = append(devOpts.Args, "--lib")
	state.TargetTriple = targetTriple

	if deps.EnsureInit != nil {
		if err := deps.EnsureInit(); err != nil {
			return state, err
		}
	}

	// Clone devURL so caller's URL isn't mutated unexpectedly.
	if deps.DevURL != nil {
		cloned := *deps.DevURL
		state.DevURL = &cloned
	}

	// Trigger network IP replacement when --host is set, running on a physical
	// device (!emulator*), or devUrl host is 0.0.0.0.
	isPhysicalDevice := dev != nil && !strings.HasPrefix(dev.SerialNo(), "emulator")
	isUnspecifiedIPv4 := taurimobile.IsUnspecifiedIPv4(state.DevURL)
	if opts.Host.HasOuter || isPhysicalDevice || isUnspecifiedIPv4 {
		hostIP := devOpts.Host
		urlCfg, envAdd, err := taurimobile.UseNetworkAddressForDevURL(
			state.DevURL,
			&hostIP,
			devOpts.NoDevServer,
			opts.ForceIPPrompt,
			deps.LocalIPDeps,
			func(u *url.URL) error {
				devOpts.Config = append(devOpts.Config, taurimobile.DevURLOverlay(u))
				if deps.ReloadConfig != nil {
					var err error
					deps.TauriConfig, deps.RawConfigJSON, err = deps.ReloadConfig(devOpts.Config)
					return err
				}
				return nil
			},
		)
		if err != nil {
			return state, err
		}
		devOpts.Host = hostIP
		state.DevURLConfig = urlCfg
		for k, v := range envAdd {
			state.ScopedEnv[k] = v
		}
	}

	if err := ctx.Err(); err != nil {
		return state, err
	}
	if deps.SetupDev != nil {
		if err := deps.SetupDev(&devOpts, deps.TauriConfig, state.ScopedEnv); err != nil {
			return state, err
		}
	}

	overlays := make([]json.RawMessage, 0, len(devOpts.Config))
	for _, raw := range devOpts.Config {
		if !json.Valid([]byte(raw)) {
			return state, fmt.Errorf("invalid configuration overlay")
		}
		overlays = append(overlays, json.RawMessage(raw))
	}
	if deps.AcquireLock != nil {
		dir := deps.OutDir
		if dir == "" {
			dir = deps.TauriDir
		}
		release, err := deps.AcquireLock(filepath.Join(dir, "lock.android"))
		if err != nil {
			return state, err
		}
		if release != nil {
			defer release()
		}
	}
	profile := cm.ProfileDebug
	if opts.ReleaseMode {
		profile = cm.ProfileRelease
	}

	if deps.Config != nil && deps.TauriConfig != nil {
		if err := GenerateTauriProperties(deps.Config, deps.TauriConfig, true); err != nil {
			return state, err
		}
		if err := SyncDebugApplicationIDSuffix(deps.Config, deps.TauriConfig); err != nil {
			return state, err
		}
	}

	if err := ctx.Err(); err != nil {
		return state, err
	}
	// Initial Go build (replaces rustup target add + target.build).
	if deps.BuildTarget != nil {
		if err := deps.BuildTarget(target, profile, state.ScopedEnv); err != nil {
			return state, fmt.Errorf("failed to build Android app: %w", err)
		}
		state.Rebuilds++
	}

	var session taurimobile.DevSession
	defer context.AfterFunc(ctx, func() { _ = session.Close() })()
	defer func() { err = errors.Join(err, session.Close()) }()
	mergedEnviron := append([]string(nil), filteredEnv...)
	for k, v := range state.ScopedEnv {
		mergedEnviron = append(mergedEnviron, k+"="+v)
	}

	const initialLaunch WatchEventKind = -1
	currentCfg, currentRaw := deps.TauriConfig, deps.RawConfigJSON
	replace := func(kind WatchEventKind, updatedCfg *TauriConfig, updatedRaw []byte) error {
		return session.Replace(ctx, func() (taurimobile.DevProcess, io.Closer, error) {
			if updatedCfg != nil {
				currentCfg = updatedCfg
			}
			if updatedRaw != nil {
				currentRaw = updatedRaw
			}
			tauriCfg, rawJSON := currentCfg, currentRaw
			if kind == WatchEventGoSource || kind == WatchEventConfig {
				if deps.Config != nil && tauriCfg != nil {
					if kind == WatchEventGoSource {
						if err := GenerateTauriProperties(deps.Config, tauriCfg, true); err != nil {
							return nil, nil, err
						}
					}
					if err := SyncDebugApplicationIDSuffix(deps.Config, tauriCfg); err != nil {
						return nil, nil, err
					}
				}
				if kind == WatchEventGoSource && deps.BuildTarget != nil {
					if err := deps.BuildTarget(target, profile, state.ScopedEnv); err != nil {
						return nil, nil, fmt.Errorf("failed to build Android app: %w", err)
					}
					state.Rebuilds++
				}
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			var targetDev *taurimobile.TargetDevice
			if dev != nil {
				targetDev = &taurimobile.TargetDevice{ID: dev.SerialNo(), Name: dev.Name()}
			}
			cliOpts := taurimobile.CliOptions{
				Dev:          true,
				Config:       overlays,
				Features:     opts.Features,
				Args:         opts.Args,
				NoiseLevel:   noiseLevel,
				Vars:         map[string]string{},
				TargetDevice: targetDev,
			}
			oh, err := taurimobile.WriteOptions(taurimobile.TargetAndroid, deps.TauriDir, cliOpts, mergedEnviron)
			if err != nil {
				return nil, nil, err
			}
			if deps.Config != nil && tauriCfg != nil {
				if err := InjectResources(deps.Config, tauriCfg, rawJSON, deps.ResourceResolver); err != nil {
					return nil, oh, err
				}
			}
			if err := ctx.Err(); err != nil {
				return nil, oh, err
			}
			if opts.Open || dev == nil {
				if deps.OpenAndroidStudio != nil {
					return nil, oh, deps.OpenAndroidStudio(deps.Config, deps.Env)
				}
				return nil, oh, nil
			}
			if deps.StartApp == nil {
				return nil, oh, nil
			}
			var suffix *string
			if !opts.ReleaseMode && tauriCfg != nil {
				suffix = tauriCfg.Bundle.Android.DebugApplicationIDSuffix
			}
			activity := fmt.Sprintf("%s.MainActivity", deps.Config.App().Identifier())
			child, err := deps.StartApp(*dev, deps.Config, deps.Env, noiseLevel, profile, noiseFilterLevel(noiseLevel), deps.Metadata.GetAssetPacks() != nil, activity, suffix)
			if err != nil {
				return child, oh, fmt.Errorf("failed to run Android app: %w", err)
			}
			state.Restarts++
			return child, oh, nil
		})
	}
	if err := replace(initialLaunch, nil, nil); err != nil {
		return state, err
	}
	if opts.NoWatch || deps.Watch == nil {
		return state, ctx.Err()
	}
	err = deps.Watch(ctx, opts.AdditionalWatchFolders, func(path string, cfg *TauriConfig, raw []byte) error {
		kind := ClassifyWatchPath(path)
		if kind == WatchEventManifest {
			return ctx.Err()
		}
		return replace(kind, cfg, raw)
	})
	if err == nil {
		err = ctx.Err()
	}
	return
}

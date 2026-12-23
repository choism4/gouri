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
	"slices"
	"strconv"
	"strings"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/gitignore"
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

// ClassifyWatchPath includes all Android configuration formats recognized by
// tauri-utils config/parse.rs. Generated Android files cannot trigger a loop.
func ClassifyWatchPath(p string) WatchEventKind {
	norm := filepath.ToSlash(filepath.Clean(p))
	if strings.Contains("/"+norm+"/", "/gen/android/") {
		return WatchEventManifest
	}
	base := filepath.Base(norm)
	switch base {
	case "tauri.conf.json", "tauri.android.conf.json", "tauri.conf.json5", "tauri.android.conf.json5", "Tauri.toml", "Tauri.android.toml":
		return WatchEventConfig
	case "go.mod", "go.sum":
		return WatchEventGoSource
	}
	if strings.HasSuffix(base, ".go") {
		return WatchEventGoSource
	}
	return WatchEventManifest
}

// DevWatchRequest describes the native adapter contract from interface/rust.rs
// 534–602. Watch Root and Additional using upstream watch_targets. Coalesce
// changes for Debounce before calling the handler once per batch. The adapter
// supplies the common workspace ancestor as IgnoreRoot for external folders.
// Return only after all handlers finish, including on cancellation.
type DevWatchRequest struct {
	Root           string
	Additional     []string
	Debounce       time.Duration
	IgnoreFilename string
}

// DevWatchEvent is one path in a native watcher notification.
type DevWatchEvent struct {
	Path   string
	Access bool
	IsDir  bool
}

// DevWatchBatch may carry an already reloaded configuration for this batch.
type DevWatchBatch struct {
	Events     []DevWatchEvent
	IgnoreRoot string
	Config     *TauriConfig
	Raw        []byte
}

// Match against each ancestor's ignore files independently, as in
// interface/rust.rs::IgnoreMatcher. Cache only for the duration of this batch.
func (r DevWatchRequest) classify(batch DevWatchBatch) (source, config bool, err error) {
	root, err := filepath.Abs(r.Root)
	if err != nil {
		return false, false, err
	}
	ancestor := root
	if batch.IgnoreRoot != "" {
		ancestor, err = filepath.Abs(batch.IgnoreRoot)
		if err != nil {
			return false, false, err
		}
	}
	cache := map[string][]*gitignore.Gitignore{}
	for _, event := range batch.Events {
		if event.Access {
			continue
		}
		path := event.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		path = filepath.Clean(path)
		if rel, e := filepath.Rel(ancestor, path); e != nil || !filepath.IsLocal(rel) {
			return false, false, fmt.Errorf("watch path outside common ancestor: %s", path)
		}
		if path == ancestor {
			continue
		}
		ignored := false
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			rules, ok := cache[dir]
			if !ok {
				for _, name := range []string{".taurignore", r.IgnoreFilename} {
					if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
						continue
					}
					file := filepath.Join(dir, name)
					if info, e := os.Stat(file); e != nil || !info.Mode().IsRegular() {
						continue
					}
					builder := gitignore.NewBuilder(dir).WindowsSeparators(filepath.Separator == '\\')
					builder.AddFile(file)
					for _, pattern := range []string{"node_modules/", "target/", "gen/", "Cargo.lock", ".DS_Store"} {
						_ = builder.AddLine("", pattern)
					}
					matcher, e := builder.Build()
					if e != nil {
						return false, false, e
					}
					rules = append(rules, matcher)
				}
				cache[dir] = rules
			}
			for _, matcher := range rules {
				match, e := matcher.MatchedPathOrAnyParentsChecked(path, event.IsDir)
				if e != nil {
					return false, false, e
				}
				if match.IsIgnore() {
					ignored = true
					break
				}
			}
			if ignored || dir == ancestor || filepath.Dir(dir) == dir {
				break
			}
		}
		if ignored {
			continue
		}
		switch ClassifyWatchPath(path) {
		case WatchEventConfig:
			config = true
		case WatchEventGoSource:
			source = true
		}
	}
	return source, config, nil
}

// mobileDevOptions adapts interface/rust.rs::dev_options for the wire only.
// Arguments after the delimiter are for the app, never the build.
func mobileDevOptions(opts DevOptions, manifest map[string][]string) ([]string, []string) {
	args := slices.Clone(opts.Args)
	if i := slices.Index(args, "--"); i >= 0 {
		args = args[:i]
	}
	features := slices.Clone(opts.Features)
	if !slices.Contains(args, "--lib") {
		args = append(args, "--lib")
	}
	if !slices.Contains(args, "--no-default-features") {
		args = append(args, "--no-default-features")
		for _, feature := range manifest["default"] {
			links, ok := manifest[feature]
			if (ok && slices.Contains(links, "tauri/custom-protocol")) || (!ok && feature == "tauri/custom-protocol") {
				continue
			}
			features = append(features, feature)
		}
	}
	return args, features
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
	Watch                func(context.Context, DevWatchRequest, func(DevWatchBatch) error) error
	ManifestFeatures     map[string][]string
	Info                 func(string)
	Error                func(string)
}

// Use the same environment snapshot for preflight and publication. Vars are
// encoded as native integer arrays on the wire, so inspect the original text.
func devOptionVars(env []string) map[string]string {
	vars := taurimobile.EnvVars(env)
	for key := range vars {
		if IsSigningSecretKey(key) {
			delete(vars, key)
		}
	}
	return vars
}

// RunDevCommand mirrors command + run_command + run_dev in src/mobile/android/dev.rs.
// Ensures at most one running app child process exists at any time, and on
// interruption (ctx cancellation) or error kills the active child, stops the
// before-dev process, and closes the loopback options server.
func RunDevCommand(ctx context.Context, opts DevOptions, noiseLevel cm.NoiseLevel, deps DevDeps) (state DevRunState, err error) {
	if ctx == nil {
		ctx = context.Background()
	}

	policy := newSigningPolicy(BuildDeps{Environ: deps.Environ})
	defer func() { err = policy.clean(err) }()
	deps.Error = policy.logger(deps.Error)
	deps.Info = policy.logger(deps.Info)
	deps.DeviceDeps.Info = policy.logger(deps.DeviceDeps.Info)
	deps.DeviceDeps.Error = policy.logger(deps.DeviceDeps.Error)
	deps.LocalIPDeps.Log = policy.logger(deps.LocalIPDeps.Log)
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
	wireArgs, wireFeatures := mobileDevOptions(opts, deps.ManifestFeatures)
	if err := policy.checkInputs(opts, wireFeatures, deps.TauriDir, deps.OutDir, deps.TauriConfig); err != nil {
		return state, err
	}
	if err := policy.checkDevConfig(deps.RawConfigJSON); err != nil {
		return state, err
	}
	if deps.DevURL != nil {
		if err := policy.checkArgs(deps.DevURL.String()); err != nil {
			return state, err
		}
	}
	readFile := deps.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}

	// delete_codegen_vars (scoped instead of mutating process env).
	filteredEnv := DeleteCodegenVars(deps.Environ)
	if err := policy.checkInputs(devOptionVars(filteredEnv)); err != nil {
		return state, err
	}
	if opts.RootCertificatePath != nil {
		certBytes, err := readFile(*opts.RootCertificatePath)
		if err != nil {
			return state, fmt.Errorf("failed to read certificate file %s: %w", *opts.RootCertificatePath, err)
		}
		if err := policy.checkFile(*opts.RootCertificatePath, certBytes); err != nil {
			return state, err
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
	for _, overlay := range devOpts.Config {
		if err := policy.checkJSON("--config", []byte(overlay)); err != nil {
			return state, err
		}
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
	if err := policy.checkInputs(devOpts, deps.TauriConfig, state.ScopedEnv); err != nil {
		return state, err
	}
	if err := policy.checkDevConfig(deps.RawConfigJSON); err != nil {
		return state, err
	}
	if deps.SetupDev != nil {
		if err := deps.SetupDev(&devOpts, deps.TauriConfig, state.ScopedEnv); err != nil {
			return state, err
		}
	}

	if err := ctx.Err(); err != nil {
		return state, err
	}
	if err := policy.checkInputs(devOpts, deps.TauriConfig, state.ScopedEnv); err != nil {
		return state, err
	}
	overlays := make([]json.RawMessage, 0, len(devOpts.Config))
	for _, raw := range devOpts.Config {
		if err := policy.checkJSON("--config", []byte(raw)); err != nil {
			return state, err
		}
		if !json.Valid([]byte(raw)) {
			return state, fmt.Errorf("invalid configuration overlay")
		}
		overlays = append(overlays, json.RawMessage(raw))
	}
	// Production adapters must share the build command lock. Headless callers
	// with an isolated project can omit the lock.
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
	if err := ctx.Err(); err != nil {
		return state, err
	}
	var targetDev *taurimobile.TargetDevice
	if dev != nil {
		targetDev = &taurimobile.TargetDevice{ID: dev.SerialNo(), Name: dev.Name()}
	}
	cliOpts := taurimobile.CliOptions{Dev: true, Config: overlays, Features: wireFeatures, Args: wireArgs, NoiseLevel: noiseLevel, TargetDevice: targetDev}
	scoped := make([]string, 0, len(state.ScopedEnv))
	for key, value := range state.ScopedEnv {
		if IsSigningSecretKey(key) {
			return state, errors.New("refusing signing variable in development environment")
		}
		scoped = append(scoped, key+"="+value)
	}
	cliOpts.Vars = devOptionVars(append(filteredEnv, scoped...))
	if err := policy.checkInputs(cliOpts, cliOpts.Vars); err != nil {
		return state, err
	}
	profile := cm.ProfileDebug
	if opts.ReleaseMode {
		profile = cm.ProfileRelease
	}

	if deps.Config != nil && deps.TauriConfig != nil {
		if err := generateTauriProperties(deps.Config, deps.TauriConfig, true, policy); err != nil {
			return state, err
		}
		if err := syncDebugSuffix(deps.Config, deps.TauriConfig, policy); err != nil {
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
	const initialLaunch WatchEventKind = -1
	currentCfg, currentRaw := deps.TauriConfig, deps.RawConfigJSON
	replace := func(kind WatchEventKind, reload bool, updatedCfg *TauriConfig, updatedRaw []byte) error {
		return session.Replace(ctx, func() (taurimobile.DevProcess, io.Closer, error) {
			if reload && updatedCfg == nil && updatedRaw == nil && deps.ReloadConfig != nil {
				var err error
				updatedCfg, updatedRaw, err = deps.ReloadConfig(devOpts.Config)
				if err != nil {
					return nil, nil, err
				}
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			if err := policy.checkInputs(updatedCfg, state.ScopedEnv); err != nil {
				return nil, nil, err
			}
			if err := policy.checkDevConfig(updatedRaw); err != nil {
				return nil, nil, err
			}
			if updatedCfg != nil {
				currentCfg = updatedCfg
				currentRaw = updatedRaw
			}
			if updatedRaw != nil {
				currentRaw = updatedRaw
			}
			tauriCfg, rawJSON := currentCfg, currentRaw
			if kind == WatchEventGoSource || kind == WatchEventConfig {
				if deps.Config != nil && tauriCfg != nil {
					if kind == WatchEventGoSource {
						if err := generateTauriProperties(deps.Config, tauriCfg, true, policy); err != nil {
							return nil, nil, err
						}
					}
					if err := syncDebugSuffix(deps.Config, tauriCfg, policy); err != nil {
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
			oh, err := taurimobile.WriteOptions(taurimobile.TargetAndroid, deps.TauriDir, cliOpts, nil)
			if err != nil {
				return nil, nil, err
			}
			// A blocked launcher must not keep serving after cancellation.
			stopClose := context.AfterFunc(ctx, func() { _ = oh.Close() })
			defer stopClose()
			if deps.Config != nil && tauriCfg != nil {
				if err := injectResources(deps.Config, tauriCfg, rawJSON, deps.ResourceResolver, policy); err != nil {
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
				return nil, oh, errors.New("Android Studio opener is required")
			}
			// A device needs the endpoint only during synchronous launch (dev.rs 338).
			if deps.StartApp == nil {
				return nil, nil, oh.Close()
			}
			if deps.Config == nil || deps.Config.App() == nil {
				return nil, oh, errors.New("device launch requires an Android application configuration")
			}
			var suffix *string
			if !opts.ReleaseMode && tauriCfg != nil {
				suffix = tauriCfg.Bundle.Android.DebugApplicationIDSuffix
			}
			activity := fmt.Sprintf("%s.MainActivity", deps.Config.App().Identifier())
			child, err := deps.StartApp(*dev, deps.Config, deps.Env, noiseLevel, profile, noiseFilterLevel(noiseLevel), deps.Metadata.GetAssetPacks() != nil, activity, suffix)
			if err != nil {
				return child, nil, errors.Join(fmt.Errorf("failed to run Android app: %w", err), oh.Close())
			}
			state.Restarts++
			return child, nil, oh.Close()
		})
	}
	if err := replace(initialLaunch, false, nil, nil); err != nil {
		return state, err
	}
	// open_and_wait owns one server until shutdown, including prompt fallback.
	if opts.Open || dev == nil {
		<-ctx.Done()
		return state, ctx.Err()
	}
	if opts.NoWatch || deps.Watch == nil {
		return state, ctx.Err()
	}
	req := DevWatchRequest{Root: deps.TauriDir, Additional: opts.AdditionalWatchFolders, Debounce: time.Second, IgnoreFilename: policy.host["TAURI_CLI_WATCHER_IGNORE_FILENAME"]}
	err = deps.Watch(ctx, req, func(batch DevWatchBatch) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		source, config, err := req.classify(batch)
		if err != nil {
			return policy.clean(err)
		}
		if !source && !config {
			return ctx.Err()
		}
		if !config {
			batch.Config = nil
			batch.Raw = nil
		}
		kind := WatchEventConfig
		if source {
			kind = WatchEventGoSource
		}
		return policy.clean(replace(kind, config, batch.Config, batch.Raw))
	})
	if err == nil {
		err = ctx.Err()
	}
	return
}

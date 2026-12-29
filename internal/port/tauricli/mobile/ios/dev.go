// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/dev.rs.
//
// The network address, the options server, the configuration overlays and the
// owner of the running app are those of package mobile. The lock, the property
// list, the resources and the rules for private values are those of build.go.
// Variables that dev.rs sets for the whole process are kept in a map instead.
// It goes to Setup, to every tool, and to the options for the Xcode script.
// Nothing in cmd/gouri calls this package yet.

package ios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// PhysicalIPhoneDevWarning mirrors PHYSICAL_IPHONE_DEV_WARNING in dev.rs.
const PhysicalIPhoneDevWarning = "To develop on physical phones you need the `--host` option (not required for Simulators). See the documentation for more information: https://v2.tauri.app/develop/#development-server"

// DefaultIOSTargetTriple is the fallback target triple when no device is selected.
const DefaultIOSTargetTriple = "aarch64-apple-ios"

// DevOptions mirrors struct Options in src/mobile/ios/dev.rs.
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
	Host                   mobile.DevHost
	NoDevServer            bool
	Port                   *uint16
	Args                   []string
	RootCertificatePath    *string
}

// RootDevOptions mirrors crate::dev::Options fields populated by
// From<ios::dev::Options> for crate::dev::Options.
type RootDevOptions struct {
	Target                 *string
	Features               []string
	ExitOnPanic            bool
	Config                 []string
	ReleaseMode            bool
	Args                   []string
	NoWatch                bool
	AdditionalWatchFolders []string
	NoDevServer            bool
	NoDevServerWait        bool
	Port                   *uint16
	Host                   net.IP
}

// ToRootDevOptions mirrors impl From<Options> for DevOptions in dev.rs:117-135.
func (o DevOptions) ToRootDevOptions() RootDevOptions {
	var host net.IP
	if o.Host.HasOuter && o.Host.IP != nil {
		host = append(net.IP(nil), o.Host.IP...)
	}
	return RootDevOptions{
		Features:               append([]string(nil), o.Features...),
		ExitOnPanic:            o.ExitOnPanic,
		Config:                 append([]string(nil), o.Config...),
		ReleaseMode:            o.ReleaseMode,
		Args:                   append([]string(nil), o.Args...),
		NoWatch:                o.NoWatch,
		AdditionalWatchFolders: append([]string(nil), o.AdditionalWatchFolders...),
		NoDevServer:            o.NoDevServer,
		NoDevServerWait:        o.NoDevServerWait,
		Port:                   o.Port,
		Host:                   host,
	}
}

// ParseDevArgs parses CLI arguments for `ios dev` matching the clap attributes
// on src/mobile/ios/dev.rs::Options.
func ParseDevArgs(args []string, lookupEnv func(string) (string, bool)) (DevOptions, error) {
	opts := DevOptions{Host: mobile.DefaultDevHost()}
	err := parseOptions(args, lookupEnv, []*cliOption{
		{long: "features", short: 'f', set: appendSplit(&opts.Features), most: -1, repeat: true},
		{long: "exit-on-panic", short: 'e', flag: &opts.ExitOnPanic},
		{long: "config", short: 'c', set: appendTo(&opts.Config), least: 1, most: 1, repeat: true},
		{long: "release", flag: &opts.ReleaseMode},
		{long: "no-dev-server-wait", env: "TAURI_CLI_NO_DEV_SERVER_WAIT", flag: &opts.NoDevServerWait},
		{long: "no-watch", flag: &opts.NoWatch},
		{long: "additional-watch-folders", set: appendTo(&opts.AdditionalWatchFolders), least: 1, most: 1, repeat: true},
		{long: "open", short: 'o', flag: &opts.Open},
		{long: "force-ip-prompt", flag: &opts.ForceIPPrompt},
		{long: "host", most: 1, set: func(v string) (err error) { opts.Host, err = mobile.ParseDevHost(v); return }},
		{long: "no-dev-server", flag: &opts.NoDevServer},
		{long: "port", env: "TAURI_CLI_PORT", set: setPort(&opts.Port), least: 1, most: 1},
		{long: "root-certificate-path", env: "TAURI_DEV_ROOT_CERTIFICATE_PATH", least: 1, most: 1,
			set: func(v string) error { opts.RootCertificatePath = &v; return nil }},
	}, &opts.Device, &opts.Args)
	return opts, err
}

// Dirs mirrors crate::helpers::app_paths::Dirs.
type Dirs struct {
	Frontend string
	Tauri    string
}

// DevTauriConfig extends TauriConfig with dev/bundle metadata fields read by
// ios/dev.rs and ios/run.rs.
type DevTauriConfig struct {
	TauriConfig
	DevURL *url.URL
	PlistInputs
	Metadata ConfigMetadata
	Raw      mobile.TauriConfig
}

// MobileOptions mirrors crate::interface::MobileOptions.
type MobileOptions struct {
	Debug                  bool
	Features               []string
	Args                   []string
	Config                 []string
	NoWatch                bool
	AdditionalWatchFolders []string
}

// DevCoordinator stands for crate::dev::{setup, kill_before_dev_process} and
// AppInterface::mobile_dev. Setup and MobileDev return when ctx ends.
type DevCoordinator interface {
	// Setup may change devOpts, as setup does with the port of the built-in
	// server. New entries in Config are JSON. scopedEnv is for beforeDevCommand.
	Setup(ctx context.Context, devOpts *RootDevOptions, tauriCfg *DevTauriConfig, dirs Dirs, scopedEnv map[string]string) error
	// KillBeforeDevProcess can be called more than once.
	KillBeforeDevProcess()
	// MobileDev calls run once, or again for each change unless opts.NoWatch.
	// run ends the previous app itself, and the command ends the last one.
	MobileDev(ctx context.Context, tauriCfg *DevTauriConfig, opts MobileOptions, dirs Dirs, run func(MobileOptions, *DevTauriConfig) (mobile.DevProcess, error)) error
}

// DevInterface abstracts the AppInterface calls made by dev.rs.
type DevInterface interface {
	AppSettings() mobile.AppSettings
	OutDir(debug bool, target string, tauriDir string) (string, error)
}

// DevDeps connects ios dev to its host. DevCommand names each required part
// that is missing and starts nothing. Optional are GOOS and GOARCH (the running
// host), XcodeDeveloperDir, Prompter and Confirm (without them a question is an
// error or a no), OpenXcode, Environ and EnvLookup (the process), Stdout and ReadFile.
type DevDeps struct {
	Runner            cmutil.Runner
	GOOS              string
	GOARCH            string
	XcodeDeveloperDir string
	Dirs              Dirs
	Prompter          *cmutil.Prompter
	Confirm           mobile.ConfirmFunc
	LookupTarget      LookupTargetFunc
	TargetOps         device.TargetOps
	LoadEnv           func() (*cm.Env, error)
	// LoadTauriConfig gets the overlays as JSON. It is called again when the
	// network address replaces the host of devUrl.
	LoadTauriConfig func(configArgs []string, tauriDir string) (DevTauriConfig, error)
	NewInterface    func(cfg DevTauriConfig, target string, tauriDir string) (DevInterface, error)
	SetWorkingDir   func(dir string) error
	EnsureInit      func(cfg TauriConfig, appName, projectDir string, target mobile.Target, ci bool) error
	Resources       func(cfg DevTauriConfig) ([]ResourceEntry, error)
	LocalIP         mobile.LocalIPDeps
	Coordinator     DevCoordinator
	OpenXcode       func(projectDir string, env *cm.Env) error
	Environ         []string
	EnvLookup       func(string) (string, bool)
	Stdout          io.Writer
	ReadFile        func(path string) ([]byte, error)
}

func (d DevDeps) check(open bool) error {
	return checkParts("ios dev",
		commandPart{"Runner", d.Runner != nil},
		commandPart{"Dirs.Tauri", d.Dirs.Tauri != ""},
		commandPart{"LookupTarget", open || d.LookupTarget != nil},
		commandPart{"TargetOps", open || d.TargetOps != nil},
		commandPart{"LoadEnv", d.LoadEnv != nil},
		commandPart{"LoadTauriConfig", d.LoadTauriConfig != nil},
		commandPart{"NewInterface", d.NewInterface != nil},
		commandPart{"SetWorkingDir", d.SetWorkingDir != nil},
		commandPart{"EnsureInit", d.EnsureInit != nil},
		commandPart{"Resources", d.Resources != nil},
		commandPart{"Coordinator", d.Coordinator != nil},
	)
}

// ShouldUseNetworkAddress mirrors the exact condition in dev.rs:285-296.
func ShouldUseNetworkAddress(opts DevOptions, selected *device.Device, devURL *url.URL) bool {
	if opts.Host.HasOuter {
		return true
	}
	if selected != nil && selected.Kind() != device.DeviceKindSimulator {
		return true
	}
	return mobile.IsUnspecifiedIPv4(devURL)
}

// PlistInputs describes configuration files merged after the generated
// project settings. SourceDir is only needed for a migrated configuration.
type PlistInputs struct {
	SourceDir             string
	InfoPlistPath         *string
	FileAssociationsPlist map[string]any
}

// SourcePlistPaths collects the exact plist merge order in dev.rs:220-237.
func SourcePlistPaths(infoPlistPath string, tauriDir string, cfg DevTauriConfig, exists func(string) bool) []string {
	return append([]string{infoPlistPath}, cfg.PlistInputs.paths(tauriDir, exists)...)
}

func (cfg PlistInputs) paths(tauriDir string, exists func(string) bool) []string {
	if exists == nil {
		exists = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}
	var src []string
	if cfg.SourceDir != "" {
		tauriDir = cfg.SourceDir
	}
	for _, name := range []string{"Info.plist", "Info.ios.plist"} {
		candidate := filepath.Join(tauriDir, name)
		if exists(candidate) {
			src = append(src, candidate)
		}
	}
	if cfg.InfoPlistPath != nil && *cfg.InfoPlistPath != "" {
		src = append(src, *cfg.InfoPlistPath)
	}
	return src
}

// ShouldRestartForChange reports whether a modified file path should trigger
// an ios dev rebuild/restart (Go sources, Tauri/iOS configuration files,
// Info.plist/Info.ios.plist, or additional watch folders). Generated files
// under gen/apple are excluded to avoid self-restart loops.
func ShouldRestartForChange(changedPath, tauriDir string, configFiles, additionalWatchFolders []string) bool {
	clean := filepath.Clean(changedPath)
	genApple := filepath.Clean(filepath.Join(tauriDir, "gen", "apple"))
	if clean == genApple || strings.HasPrefix(clean, genApple+string(filepath.Separator)) {
		// Allow explicit Info.plist edits only inside tauriDir, never gen/apple output.
		return false
	}
	base := filepath.Base(clean)
	if base == "Info.plist" || base == "Info.ios.plist" || base == "tauri.conf.json" || base == "tauri.ios.conf.json" {
		return true
	}
	for _, cf := range configFiles {
		if cf != "" && clean == filepath.Clean(cf) {
			return true
		}
	}
	if strings.HasSuffix(clean, ".go") || base == "go.mod" || base == "go.sum" {
		return true
	}
	for _, wf := range additionalWatchFolders {
		if wf == "" {
			continue
		}
		w := filepath.Clean(wf)
		if clean == w || strings.HasPrefix(clean, w+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// DevCommand mirrors dev::command in src/mobile/ios/dev.rs:137-146. It returns
// the error of ctx when that ends. By then the app, its log reader, the options
// server and the lock are gone, and KillBeforeDevProcess has been called. As
// upstream, a successful --no-watch run leaves beforeDevCommand to the
// Coordinator, since the app on the device still loads from it.
func DevCommand(ctx context.Context, opts DevOptions, noise cm.NoiseLevel, deps DevDeps) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	policy := newSigningPolicy(BuildDeps{Environ: deps.Environ, EnvLookup: deps.EnvLookup})
	defer func() { err = policy.clean(err) }()
	if err := deps.check(opts.Open); err != nil {
		return err
	}
	if err = runDevCommand(ctx, opts, noise, deps, policy); err != nil {
		deps.Coordinator.KillBeforeDevProcess()
	}
	return err
}

func runDevCommand(ctx context.Context, opts DevOptions, noise cm.NoiseLevel, deps DevDeps, policy *signingPolicy) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deps.ReadFile == nil {
		deps.ReadFile = os.ReadFile
	}
	if deps.GOOS == "" {
		deps.GOOS = runtime.GOOS
	}
	if deps.GOARCH == "" {
		deps.GOARCH = runtime.GOARCH
	}
	deps.Prompter = contextPrompter(ctx, deps.Prompter)
	deps.Confirm = contextConfirm(ctx, deps.Confirm)

	// clap reads the configuration files before the command starts.
	config, err := mobile.ResolveDevConfig(opts.Config, deps.ReadFile)
	if err != nil {
		return err
	}
	opts.Config = config

	scopedEnv := map[string]string{}
	if opts.RootCertificatePath != nil {
		data, err := deps.ReadFile(*opts.RootCertificatePath)
		if err != nil {
			return fmt.Errorf("failed to read root certificate file %s: %w", *opts.RootCertificatePath, err)
		}
		if err := policy.check("TAURI_DEV_ROOT_CERTIFICATE", string(data)); err != nil {
			return err
		}
		scopedEnv["TAURI_DEV_ROOT_CERTIFICATE"] = string(data)
	}

	env, err := deps.LoadEnv()
	if err != nil {
		return fmt.Errorf("failed to load iOS environment: %w", err)
	}
	for k, v := range env.ExplicitEnv() {
		policy.observe(k, v)
	}
	// From here on every tool has an owner.
	deps.Runner = &toolRunner{ctx: ctx, inner: deps.Runner, policy: policy, scoped: scopedEnv}

	var selected *device.Device
	if !opts.Open {
		selected, err = selectDevice(ctx, policy, deps.Runner, deps.GOOS, env, deps.GOARCH, deps.Prompter, deps.Confirm, deps.LookupTarget, opts.Device, deps.Stdout)
		if err != nil {
			return err
		}
	}
	if selected != nil {
		err := EnsureIOSRuntimeInstalled(deps.Runner, deps.Confirm)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
	}

	devOpts := opts.ToRootDevOptions()
	targetTriple := DefaultIOSTargetTriple
	if selected != nil {
		targetTriple = selected.Target().Triple
	}
	devOpts.Target = &targetTriple
	devOpts.Args = append(devOpts.Args, "--lib")

	tauriCfg, err := deps.LoadTauriConfig(devOpts.Config, deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	iface, err := deps.NewInterface(tauriCfg, targetTriple, deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	appCfg, err := mobile.GetApp(mobile.TargetIos, tauriCfg.Raw, iface.AppSettings(), deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	lookupEnv := deps.EnvLookup
	if lookupEnv == nil {
		lookupEnv = func(k string) (string, bool) { v, ok := policy.host[k]; return v, ok }
	}
	cfg, _, err := GetConfig(appCfg, tauriCfg.TauriConfig, devOpts.Features, mobile.CliOptions{
		Dev:        true,
		Features:   append([]string(nil), devOpts.Features...),
		Args:       append([]string(nil), devOpts.Args...),
		NoiseLevel: noise,
		Config:     stringsToRawJSON(devOpts.Config),
	}, deps.Dirs.Tauri, GetConfigEnv{
		Runner:    deps.Runner,
		EnvLookup: lookupEnv,
		EnvSetter: func(k, v string) { scopedEnv[k] = v },
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}

	if err := deps.SetWorkingDir(deps.Dirs.Tauri); err != nil {
		return fmt.Errorf("failed to set current directory to Tauri directory: %w", err)
	}
	if err := deps.EnsureInit(tauriCfg.TauriConfig, cfg.App().Name(), cfg.ProjectDir(), mobile.TargetIos, false); err != nil {
		return err
	}
	if err := writeDevProject(cfg, tauriCfg, !opts.ReleaseMode, deps, policy); err != nil {
		return err
	}
	return runDev(ctx, iface, opts, devOpts, &tauriCfg, selected, env, cfg, noise, deps, policy, scopedEnv)
}

// selectDevice is the start of dev.rs and run.rs: an error of the prompt is
// logged and the command goes on without a device.
func selectDevice(ctx context.Context, policy *signingPolicy, runner cmutil.Runner, goos string, env *cm.Env, goarch string, prompter *cmutil.Prompter, confirm mobile.ConfirmFunc, lookup LookupTargetFunc, name *string, stdout io.Writer) (*device.Device, error) {
	d, err := DevicePrompt(runner, goos, env, goarch, prompter, confirm, lookup, name, stdout)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Error(policy.redact(err.Error()))
		return nil, nil
	}
	return &d, nil
}

// writeDevProject mirrors dev.rs:213-268: resources, Info.plist, project.pbxproj.
func writeDevProject(cfg *cmapplecfg.Config, tauriCfg DevTauriConfig, debug bool, deps DevDeps, policy *signingPolicy) error {
	resources, err := deps.Resources(tauriCfg)
	if err != nil {
		return err
	}
	contents, err := readResources(policy, resources)
	if err != nil {
		return err
	}
	if err := injectResources(cfg, resources, contents); err != nil {
		return err
	}

	infoPlistPath := filepath.Join(cfg.ProjectDir(), cfg.Scheme(), "Info.plist")
	var sources []helpers.PlistKind
	for _, p := range SourcePlistPaths(infoPlistPath, deps.Dirs.Tauri, tauriCfg, nil) {
		sources = append(sources, helpers.PlistPath(p))
	}
	if len(tauriCfg.FileAssociationsPlist) > 0 {
		sources = append(sources, helpers.PlistDict(tauriCfg.FileAssociationsPlist))
	}
	merged, err := helpers.MergePlist(sources)
	if err != nil {
		return err
	}
	if err := policy.checkJSON(infoPlistPath, merged); err != nil {
		return err
	}
	data, err := helpers.MarshalPlistXML(merged)
	if err == nil {
		err = os.WriteFile(infoPlistPath, data, 0o644)
	}
	if err != nil {
		return fmt.Errorf("failed to save merged Info.plist file %s: %w", infoPlistPath, err)
	}

	pbx, err := LoadPbxproj(cfg)
	if err != nil {
		return err
	}
	SynchronizeProjectConfig(cfg, tauriCfg.Metadata, pbx, map[string]any{}, ProjectConfig{}, debug)
	if !pbx.HasChanges() {
		return nil
	}
	if err := policy.check(pbx.Path, pbx.Serialize()); err != nil {
		return err
	}
	if err := pbx.Save(); err != nil {
		return fmt.Errorf("failed to save pbxproj file %s: %w", pbx.Path, err)
	}
	return nil
}

func runDev(
	ctx context.Context,
	iface DevInterface,
	opts DevOptions,
	devOpts RootDevOptions,
	tauriCfg *DevTauriConfig,
	selected *device.Device,
	env *cm.Env,
	cfg *cmapplecfg.Config,
	noise cm.NoiseLevel,
	deps DevDeps,
	policy *signingPolicy,
	scopedEnv map[string]string,
) (result error) {
	if ShouldUseNetworkAddress(opts, selected, tauriCfg.DevURL) {
		if err := useNetworkAddress(ctx, opts, &devOpts, tauriCfg, deps, policy, scopedEnv); err != nil {
			return err
		}
	}

	err := deps.Coordinator.Setup(ctx, &devOpts, tauriCfg, deps.Dirs, scopedEnv)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	for _, overlay := range devOpts.Config {
		if !json.Valid([]byte(overlay)) {
			return errors.New("the dev server setup returned a configuration that is not JSON")
		}
	}

	outDir, err := iface.OutDir(!devOpts.ReleaseMode, *devOpts.Target, deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	optionsDir := filepath.Dir(mobile.OptionsServerFile(mobile.TargetIos, deps.Dirs.Tauri))
	lockDirs := []string{optionsDir}
	if filepath.Clean(outDir) != optionsDir {
		lockDirs = append(lockDirs, outDir)
	}
	for _, dir := range lockDirs {
		lock, err := lockDir(dir)
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, unlockBuild(lock)) }()
	}

	var session mobile.DevSession
	defer func() { result = errors.Join(result, session.Close()) }()
	defer context.AfterFunc(ctx, func() { _ = session.Close() })()

	opener := deps.OpenXcode
	if opener == nil {
		opener = func(dir string, env *cm.Env) error {
			return cmos.MacOSOpenFileWith(deps.Runner, "Xcode", dir, env.ExplicitEnv(), deps.XcodeDeveloperDir)
		}
	}
	// OpenAndWait logs an error of the opener. Like open_and_wait, dev then goes
	// on serving, so that the project can be opened by hand.
	openXcode := func() {
		if !opts.Host.HasOuter {
			slog.Warn(PhysicalIPhoneDevWarning)
		}
		_ = OpenAndWait(cfg, env, func(dir string, env *cm.Env) error { return policy.clean(opener(dir, env)) })
	}

	run := func(cur MobileOptions, _ *DevTauriConfig) (mobile.DevProcess, error) {
		var app mobile.DevProcess
		waiting := false
		err := session.Replace(ctx, func() (mobile.DevProcess, io.Closer, error) {
			options, err := serveDevOptions(cur, devOpts, noise, deps, policy, scopedEnv)
			if err != nil {
				return nil, nil, err
			}
			// Replace holds the session, so a build that is cancelled needs
			// its own way to stop the server.
			defer context.AfterFunc(ctx, func() { _ = options.Close() })()

			if !opts.Open && selected != nil {
				app, err = startApp(*selected, deps.Runner, deps.GOOS, deps.TargetOps, cfg, env, noise, profileFor(cur.Debug), deps.Stdout)
				if err == nil {
					return app, options, options.Close() // used only while the app is built
				}
				var runErr *device.RunError
				var sdkErr *cmapple.SdkError
				if !errors.As(err, &runErr) || runErr.Kind != device.ErrBuildFailed || !errors.As(runErr, &sdkErr) || ctx.Err() != nil {
					return nil, options, fmt.Errorf("failed to run iOS app: %w", err)
				}
				slog.Warn(policy.redact(sdkErr.Error()))
			}
			openXcode()
			waiting = true
			return nil, options, nil
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			deps.Coordinator.KillBeforeDevProcess()
			return nil, policy.clean(err)
		}
		if waiting {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return app, nil
	}

	err = deps.Coordinator.MobileDev(ctx, tauriCfg, MobileOptions{
		Debug:                  !opts.ReleaseMode,
		Features:               append([]string(nil), opts.Features...),
		Args:                   append([]string(nil), opts.Args...),
		Config:                 append([]string(nil), devOpts.Config...),
		NoWatch:                opts.NoWatch,
		AdditionalWatchFolders: append([]string(nil), opts.AdditionalWatchFolders...),
	}, deps.Dirs, run)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// useNetworkAddress keeps all results of use_network_address_for_dev_url: the
// host for the built-in server, the overlay with the new devUrl, and the two
// variables that tell the frontend where to listen.
func useNetworkAddress(ctx context.Context, opts DevOptions, devOpts *RootDevOptions, tauriCfg *DevTauriConfig, deps DevDeps, policy *signingPolicy, scopedEnv map[string]string) error {
	local := deps.LocalIP
	if ask := local.SelectIP; ask != nil {
		local.SelectIP = func(prompt string, addresses []net.IP) (int, error) {
			return await(ctx, func() (int, error) { return ask(prompt, addresses) })
		}
	}
	if local.Log != nil {
		local.Log = policy.logger(local.Log)
	}
	var devURL *url.URL
	if tauriCfg.DevURL != nil {
		clone := *tauriCfg.DevURL
		devURL = &clone
	}
	_, vars, err := mobile.UseNetworkAddressForDevURL(devURL, &devOpts.Host, devOpts.NoDevServer, opts.ForceIPPrompt, local, func(u *url.URL) error {
		devOpts.Config = append(devOpts.Config, mobile.DevURLOverlay(u))
		reloaded, err := deps.LoadTauriConfig(devOpts.Config, deps.Dirs.Tauri)
		if err == nil {
			*tauriCfg = reloaded
		}
		return err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	tauriCfg.DevURL = devURL
	for k, v := range vars {
		scopedEnv[k] = v
	}
	return nil
}

func serveDevOptions(cur MobileOptions, devOpts RootDevOptions, noise cm.NoiseLevel, deps DevDeps, policy *signingPolicy, scopedEnv map[string]string) (*mobile.OptionsHandle, error) {
	options := mobile.CliOptions{
		Dev:        true,
		Features:   append([]string(nil), cur.Features...),
		Args:       append([]string(nil), cur.Args...),
		NoiseLevel: noise,
		Vars:       map[string]string{},
		Config:     stringsToRawJSON(devOpts.Config),
	}
	if err := policy.checkJSON("cli-options-server.json response", options); err != nil {
		return nil, err
	}
	environ, err := policy.publishedEnv(scopedEnv)
	if err != nil {
		return nil, err
	}
	return mobile.WriteOptions(mobile.TargetIos, deps.Dirs.Tauri, options, environ)
}

func profileFor(debug bool) cm.Profile {
	if debug {
		return cm.ProfileDebug
	}
	return cm.ProfileRelease
}

// startApp builds and launches the app. The process is its log reader.
func startApp(d device.Device, runner cmutil.Runner, goos string, ops device.TargetOps, cfg *cmapplecfg.Config, env *cm.Env, noise cm.NoiseLevel, profile cm.Profile, stdout io.Writer) (mobile.DevProcess, error) {
	h, err := d.RunHandle(runner, goos, ops, cfg, env, noise, false, profile, stdout)
	if err != nil {
		return nil, err
	}
	if h == nil {
		return nil, errors.New("the launch returned no process")
	}
	return mobile.NewDevChild(appChild{h}), nil
}

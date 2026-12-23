// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/dev.rs.
//
// Shared dev infrastructure from PR #211 (choism4/port-c4-android-dev) is
// consumed through interfaces matching its exact contract (09cc3ff1 + DevSession):
//   - DevProcess (Kill, Wait, ManuallyKilledProcess)
//   - OptionsServer (WriteOptions returning io.Closer; *mobile.OptionsHandle satisfies it)
//   - NetworkAddrResolver (UseNetworkAddressForDevURL, DevURLOverlay)
//   - DevSession (Replace(ctx, launch) returning (DevProcess, optionsHandle, error), Close)
//   - DevCoordinator (Setup, KillBeforeDevProcess, AcquireLock, MobileDev)
//
// External slices consumed through small interfaces:
//   - ResourceInjector (tauri-utils ResourcePaths, PR #183)
//   - PlistMerger (helpers/plist.rs merge_plist)
//
// Global env mutation (`set_var("TAURI_DEV_ROOT_CERTIFICATE", ...)`) is kept
// in a scoped map returned via DevContext/Deps instead of mutating process state.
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
	"strconv"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	appletarget "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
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
func ParseDevArgs(args []string, getenv func(string) string) (DevOptions, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	opts := DevOptions{
		Host: mobile.DefaultDevHost(),
	}
	if v := getenv("TAURI_CLI_NO_DEV_SERVER_WAIT"); v != "" && v != "false" && v != "0" {
		opts.NoDevServerWait = true
	}
	if v := getenv("TAURI_CLI_PORT"); v != "" {
		p, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return opts, fmt.Errorf("invalid TAURI_CLI_PORT %q: %w", v, err)
		}
		pu := uint16(p)
		opts.Port = &pu
	}
	if v := getenv("TAURI_DEV_ROOT_CERTIFICATE_PATH"); v != "" {
		cp := v
		opts.RootCertificatePath = &cp
	}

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
		case arg == "-e" || arg == "--exit-on-panic":
			opts.ExitOnPanic = true
		case arg == "-c" || arg == "--config":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case strings.HasPrefix(arg, "--config="):
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
		case arg == "--release":
			opts.ReleaseMode = true
		case arg == "--no-dev-server-wait":
			opts.NoDevServerWait = true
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
		case arg == "--force-ip-prompt":
			opts.ForceIPPrompt = true
		case arg == "--host":
			raw := ""
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				raw = args[i]
			}
			h, err := mobile.ParseDevHost(raw)
			if err != nil {
				return opts, fmt.Errorf("invalid value %q for '--host': %w", raw, err)
			}
			opts.Host = h
		case strings.HasPrefix(arg, "--host="):
			raw := strings.TrimPrefix(arg, "--host=")
			h, err := mobile.ParseDevHost(raw)
			if err != nil {
				return opts, fmt.Errorf("invalid value %q for '--host': %w", raw, err)
			}
			opts.Host = h
		case arg == "--no-dev-server":
			opts.NoDevServer = true
		case arg == "--port":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '--port' but none was supplied")
			}
			i++
			p, err := strconv.ParseUint(args[i], 10, 16)
			if err != nil {
				return opts, fmt.Errorf("invalid value %q for '--port': %w", args[i], err)
			}
			pu := uint16(p)
			opts.Port = &pu
		case strings.HasPrefix(arg, "--port="):
			raw := strings.TrimPrefix(arg, "--port=")
			p, err := strconv.ParseUint(raw, 10, 16)
			if err != nil {
				return opts, fmt.Errorf("invalid value %q for '--port': %w", raw, err)
			}
			pu := uint16(p)
			opts.Port = &pu
		case arg == "--root-certificate-path":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '--root-certificate-path' but none was supplied")
			}
			i++
			cp := args[i]
			opts.RootCertificatePath = &cp
		case strings.HasPrefix(arg, "--root-certificate-path="):
			cp := strings.TrimPrefix(arg, "--root-certificate-path=")
			opts.RootCertificatePath = &cp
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

// Dirs mirrors crate::helpers::app_paths::Dirs.
type Dirs struct {
	Frontend string
	Tauri    string
}

// DevTauriConfig extends TauriConfig with dev/bundle metadata fields read by
// ios/dev.rs and ios/run.rs.
type DevTauriConfig struct {
	TauriConfig
	DevURL           *url.URL
	InfoPlistPath    *string
	FileAssociations []string
	Metadata         ConfigMetadata
	Raw              mobile.TauriConfig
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

// DevProcess abstracts crate::interface::DevProcess (shared with PR #211).
type DevProcess interface {
	Kill() error
	Wait() (int, error)
	ManuallyKilledProcess() bool
}

// OptionsServer abstracts write_options / OptionsHandle (shared with PR #211).
type OptionsServer interface {
	WriteOptions(target mobile.Target, tauriDir string, opts mobile.CliOptions) (io.Closer, error)
}

// NetworkAddrResolver abstracts use_network_address_for_dev_url and DevURLOverlay (shared with PR #211).
type NetworkAddrResolver interface {
	UseNetworkAddressForDevURL(devURL *url.URL, host *mobile.DevHost, forceIPPrompt bool, tauriDir string) (*url.URL, string, error)
	DevURLOverlay(u *url.URL) string
}

// DevSession abstracts mobile.DevSession (zero value ready; Replace runs reload,
// build, WriteOptions, and launch under one child at a time, cleaning up the
// returned options handle even on failure).
type DevSession interface {
	Replace(ctx context.Context, launch func() (DevProcess, io.Closer, error)) error
	Close() error
}

// DevCoordinator abstracts crate::dev::{setup, kill_before_dev_process}, flock,
// and AppInterface::mobile_dev (shared with PR #211).
type DevCoordinator interface {
	Setup(devOpts *RootDevOptions, tauriCfg *DevTauriConfig, dirs Dirs, scopedEnv map[string]string) error
	KillBeforeDevProcess()
	AcquireLock(lockPath, label string) (io.Closer, error)
	MobileDev(ctx context.Context, tauriCfg *DevTauriConfig, opts MobileOptions, dirs Dirs, run func(MobileOptions, *DevTauriConfig) (DevProcess, error)) error
}

// ResourceInjector abstracts inject_resources (tauri-utils ResourcePaths, PR #183).
type ResourceInjector interface {
	InjectResources(cfg *cmapplecfg.Config, tauriCfg TauriConfig) error
}

// PlistMerger abstracts helpers::plist::merge_plist.
type PlistMerger interface {
	MergeAndWriteXML(srcPaths []string, destPath string, fileAssociations []string) error
}

// DevInterface abstracts the AppInterface calls made by dev.rs.
type DevInterface interface {
	AppSettings() mobile.AppSettings
	OutDir(debug bool, target string, tauriDir string) (string, error)
}

// DevDeps injects all host/environment/shared-dev dependencies for ios dev.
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
	LoadTauriConfig   func(configArgs []string, tauriDir string) (DevTauriConfig, error)
	NewInterface      func(cfg DevTauriConfig, target string, tauriDir string) (DevInterface, error)
	SetWorkingDir     func(dir string) error
	EnsureInit        func(cfg TauriConfig, appName, projectDir string, target mobile.Target, ci bool) error
	Resources         ResourceInjector
	Plists            PlistMerger
	OptionsServer     OptionsServer
	Network           NetworkAddrResolver
	ResolveDevConfig  func(config []string, readFile func(string) ([]byte, error)) ([]string, error)
	Session           DevSession
	Coordinator       DevCoordinator
	OpenAndWait       func(cfg *cmapplecfg.Config, env *cm.Env) error
	Stdout            io.Writer
	Stderr            io.Writer
	ReadFile          func(path string) ([]byte, error)
	FileExists        func(path string) bool
	WriteFile         func(path string, data []byte, perm os.FileMode) error
}

// ShouldUseNetworkAddress mirrors the exact condition in dev.rs:285-296.
func ShouldUseNetworkAddress(opts DevOptions, selected *device.Device, devURL *url.URL) bool {
	if opts.Host.HasOuter {
		return true
	}
	if selected != nil && selected.Kind() != device.DeviceKindSimulator {
		return true
	}
	if devURL != nil {
		host := devURL.Hostname()
		if ip := net.ParseIP(host); ip != nil && ip.To4() != nil && ip.Equal(net.IPv4zero) {
			return true
		}
	}
	return false
}

// SourcePlistPaths collects the exact plist merge order in dev.rs:220-237.
func SourcePlistPaths(infoPlistPath string, tauriDir string, cfg DevTauriConfig, exists func(string) bool) []string {
	if exists == nil {
		exists = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}
	src := []string{infoPlistPath}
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

// DevCommand mirrors dev::command in src/mobile/ios/dev.rs:137-146.
func DevCommand(ctx context.Context, opts DevOptions, noise cm.NoiseLevel, deps DevDeps) error {
	err := runDevCommand(ctx, opts, noise, deps)
	if err != nil && deps.Coordinator != nil {
		deps.Coordinator.KillBeforeDevProcess()
	}
	return err
}

func runDevCommand(ctx context.Context, opts DevOptions, noise cm.NoiseLevel, deps DevDeps) error {
	readFile := deps.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	scopedEnv := map[string]string{}
	if opts.RootCertificatePath != nil {
		data, err := readFile(*opts.RootCertificatePath)
		if err != nil {
			return fmt.Errorf("failed to read root certificate file %s: %w", *opts.RootCertificatePath, err)
		}
		scopedEnv["TAURI_DEV_ROOT_CERTIFICATE"] = string(data)
	}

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

	if selected != nil {
		if err := EnsureIOSRuntimeInstalled(deps.Runner, deps.Confirm); err != nil {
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

	if deps.LoadTauriConfig == nil {
		return errors.New("no Tauri config loader configured")
	}
	tauriCfg, err := deps.LoadTauriConfig(opts.Config, deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	if deps.NewInterface == nil {
		return errors.New("no dev interface factory configured")
	}
	iface, err := deps.NewInterface(tauriCfg, targetTriple, deps.Dirs.Tauri)
	if err != nil {
		return err
	}

	appCfg, err := mobile.GetApp(mobile.TargetIos, tauriCfg.Raw, iface.AppSettings(), deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	cfg, _, err := GetConfig(appCfg, tauriCfg.TauriConfig, devOpts.Features, mobile.CliOptions{
		Dev:      true,
		Features: append([]string(nil), devOpts.Features...),
		Args:     append([]string(nil), devOpts.Args...),
		Config:   configRawMessages(devOpts.Config),
	}, deps.Dirs.Tauri, GetConfigEnv{
		Runner: deps.Runner,
		EnvSetter: func(k, v string) {
			scopedEnv[k] = v
		},
	})
	if err != nil {
		return err
	}

	if deps.SetWorkingDir != nil {
		if err := deps.SetWorkingDir(deps.Dirs.Tauri); err != nil {
			return fmt.Errorf("failed to set current directory to Tauri directory: %w", err)
		}
	}

	if deps.EnsureInit != nil {
		if err := deps.EnsureInit(tauriCfg.TauriConfig, cfg.App().Name(), cfg.ProjectDir(), mobile.TargetIos, false); err != nil {
			return err
		}
	}
	if deps.Resources != nil {
		if err := deps.Resources.InjectResources(cfg, tauriCfg.TauriConfig); err != nil {
			return err
		}
	}

	infoPlistPath := filepath.Join(cfg.ProjectDir(), cfg.Scheme(), "Info.plist")
	if deps.Plists != nil {
		srcPlists := SourcePlistPaths(infoPlistPath, deps.Dirs.Tauri, tauriCfg, deps.FileExists)
		if err := deps.Plists.MergeAndWriteXML(srcPlists, infoPlistPath, tauriCfg.FileAssociations); err != nil {
			return fmt.Errorf("failed to save merged Info.plist file %s: %w", infoPlistPath, err)
		}
	}

	pbxPath := filepath.Join(cfg.ProjectDir(), fmt.Sprintf("%s.xcodeproj", cfg.App().Name()), "project.pbxproj")
	if deps.FileExists == nil || deps.FileExists(pbxPath) {
		pbx, err := LoadPbxproj(cfg)
		if err == nil {
			entitlements := map[string]any{}
			SynchronizeProjectConfig(cfg, tauriCfg.Metadata, pbx, entitlements, ProjectConfig{}, !opts.ReleaseMode)
			if pbx.HasChanges() {
				if err := pbx.Save(); err != nil {
					return fmt.Errorf("failed to save pbxproj file %s: %w", pbx.Path, err)
				}
			}
		}
	}

	return runDev(ctx, iface, opts, devOpts, &tauriCfg, selected, env, cfg, noise, deps, scopedEnv)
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
	scopedEnv map[string]string,
) error {
	if ShouldUseNetworkAddress(opts, selected, tauriCfg.DevURL) && deps.Network != nil {
		updated, devHost, err := deps.Network.UseNetworkAddressForDevURL(tauriCfg.DevURL, &opts.Host, opts.ForceIPPrompt, deps.Dirs.Tauri)
		if err != nil {
			return err
		}
		tauriCfg.DevURL = updated
		if devHost != "" {
			scopedEnv["TAURI_DEV_HOST"] = devHost
		}
	}

	if deps.Coordinator != nil {
		if err := deps.Coordinator.Setup(&devOpts, tauriCfg, deps.Dirs, scopedEnv); err != nil {
			return err
		}
	}

	outDir, err := iface.OutDir(!devOpts.ReleaseMode, derefString(devOpts.Target), deps.Dirs.Tauri)
	if err != nil {
		return err
	}
	if deps.Coordinator != nil {
		lock, err := deps.Coordinator.AcquireLock(filepath.Join(outDir, "lock.ios"), "iOS")
		if err != nil {
			return err
		}
		defer lock.Close()
	}

	setHost := opts.Host.HasOuter
	open := opts.Open
	openXcode := func() (DevProcess, error) {
		if !setHost {
			slog.Warn(PhysicalIPhoneDevWarning)
		}
		if deps.OpenAndWait != nil {
			return nil, deps.OpenAndWait(cfg, env)
		}
		return nil, OpenAndWait(deps.Runner, cfg, env, deps.XcodeDeveloperDir, nil)
	}

	mobOpts := MobileOptions{
		Debug:                  !opts.ReleaseMode,
		Features:               append([]string(nil), opts.Features...),
		Args:                   append([]string(nil), opts.Args...),
		Config:                 append([]string(nil), devOpts.Config...),
		NoWatch:                opts.NoWatch,
		AdditionalWatchFolders: append([]string(nil), opts.AdditionalWatchFolders...),
	}

	callback := func(cur MobileOptions, curCfg *DevTauriConfig) (DevProcess, error) {
		var launchedProc DevProcess
		launch := func() (DevProcess, io.Closer, error) {
			cfgList := append([]string(nil), devOpts.Config...)
			if deps.ResolveDevConfig != nil {
				rf := deps.ReadFile
				if rf == nil {
					rf = os.ReadFile
				}
				resolved, err := deps.ResolveDevConfig(cfgList, rf)
				if err != nil {
					return nil, nil, err
				}
				cfgList = resolved
			}
			if curCfg != nil && curCfg.DevURL != nil && deps.Network != nil {
				if overlay := deps.Network.DevURLOverlay(curCfg.DevURL); overlay != "" {
					cfgList = append(cfgList, overlay)
				}
			}
			var optHandle io.Closer
			if deps.OptionsServer != nil {
				cliOpts := mobile.CliOptions{
					Dev:      true,
					Features: append([]string(nil), cur.Features...),
					Args:     append([]string(nil), cur.Args...),
					Config:   configRawMessages(cfgList),
				}
				h, err := deps.OptionsServer.WriteOptions(mobile.TargetIos, deps.Dirs.Tauri, cliOpts)
				if err != nil {
					return nil, h, err
				}
				optHandle = h
			}

			if open || selected == nil {
				proc, err := openXcode()
				return proc, optHandle, err
			}

			proc, err := runDevice(selected, cur, cfg, noise, env, deps)
			if err == nil {
				return proc, optHandle, nil
			}
			var runErr *device.RunError
			var sdkErr *appletarget.SdkError
			if errors.As(err, &runErr) && runErr.Kind == device.ErrBuildFailed && errors.As(runErr, &sdkErr) {
				slog.Warn(sdkErr.Error())
				xproc, xerr := openXcode()
				return xproc, optHandle, xerr
			}
			if deps.Coordinator != nil {
				deps.Coordinator.KillBeforeDevProcess()
			}
			// Return optHandle even on failure so DevSession.Replace cleans it up.
			return nil, optHandle, fmt.Errorf("failed to run iOS app: %w", err)
		}

		if deps.Session != nil {
			err := deps.Session.Replace(ctx, func() (DevProcess, io.Closer, error) {
				p, h, err := launch()
				launchedProc = p
				return p, h, err
			})
			return launchedProc, err
		}
		p, h, err := launch()
		if err != nil && h != nil {
			_ = h.Close()
		} else if h != nil {
			defer h.Close()
		}
		return p, err
	}

	if deps.Coordinator == nil {
		proc, err := callback(mobOpts, tauriCfg)
		if err != nil {
			return err
		}
		if proc != nil {
			_, err = proc.Wait()
		}
		return err
	}
	return deps.Coordinator.MobileDev(ctx, tauriCfg, mobOpts, deps.Dirs, callback)
}

func runDevice(
	selected *device.Device,
	opts MobileOptions,
	cfg *cmapplecfg.Config,
	noise cm.NoiseLevel,
	env *cm.Env,
	deps DevDeps,
) (DevProcess, error) {
	profile := cm.ProfileRelease
	if opts.Debug {
		profile = cm.ProfileDebug
	}
	h, err := selected.RunHandle(deps.Runner, deps.GOOS, deps.TargetOps, cfg, env, noise, false, profile, deps.Stdout)
	if err != nil {
		return nil, err
	}
	return utilHandleProcess{h: h}, nil
}

type utilHandleProcess struct {
	h *cmutil.Handle
}

func (p utilHandleProcess) Kill() error {
	if p.h == nil {
		return nil
	}
	return p.h.Kill()
}

func (p utilHandleProcess) Wait() (int, error) {
	if p.h == nil {
		return 0, nil
	}
	out, err := p.h.Wait()
	return out.ExitCode, err
}

func (p utilHandleProcess) ManuallyKilledProcess() bool {
	return false
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func configRawMessages(vals []string) []json.RawMessage {
	if len(vals) == 0 {
		return nil
	}
	out := make([]json.RawMessage, len(vals))
	for i, v := range vals {
		if json.Valid([]byte(v)) {
			out[i] = json.RawMessage(v)
		} else {
			b, _ := json.Marshal(v)
			out[i] = json.RawMessage(b)
		}
	}
	return out
}

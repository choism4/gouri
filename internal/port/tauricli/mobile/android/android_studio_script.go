// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/android_studio_script.rs.
//
// Explicit Go adaptations:
//   - Rust target installation (`rustup target add`) and `target.build` are
//     replaced by injectable Go build hooks (GoBuildCommand / BuildTarget).
//   - Not connected to cmd/gouri (later integration slice).

package android

import (
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// RequiredMobileRuntimeSymbol is the JNI symbol checked by validate_lib.
const RequiredMobileRuntimeSymbol = "Java_app_tauri_plugin_PluginManager_handlePluginResponse"

// AndroidStudioScriptOptions mirrors Options in android_studio_script.rs.
type AndroidStudioScriptOptions struct {
	Targets []string
	Release bool
}

// ParseAndroidStudioScriptArgs parses CLI arguments for `android android-studio-script`.
func ParseAndroidStudioScriptArgs(args []string) (AndroidStudioScriptOptions, error) {
	return ParseAndroidStudioScriptArgsWithEnv(args, nil)
}

// ParseAndroidStudioScriptArgsWithEnv parses CLI arguments for
// `android android-studio-script`, falling back to GOURI_ANDROID_TARGET,
// GOURI_ANDROID_ABI, and GOURI_ANDROID_RELEASE when the corresponding CLI flags
// are not passed. Explicit flags always take precedence.
//
// Gradle invocation comparison:
//   - Upstream tauri-cli 2.12.6 (BuildTask.kt): passes -v/-vv, optional --release,
//     and --target <target>.
//   - Go BuildTask.kt (project.go): passes the same CLI flags plus
//     GOURI_ANDROID_TARGET, GOURI_ANDROID_ABI, and GOURI_ANDROID_RELEASE.
func ParseAndroidStudioScriptArgsWithEnv(args []string, lookupEnv func(string) (string, bool)) (AndroidStudioScriptOptions, error) {
	opts := AndroidStudioScriptOptions{
		Targets: []string{cmandroid.DefaultTargetKey},
	}
	possible := cmandroid.NameList()
	sawTarget := false
	sawRelease := false
	parseTarget := func(raw string) (string, error) {
		if t, ok := cmandroid.ForName(raw); ok {
			return t.Key, nil
		}
		for _, t := range cmandroid.All() {
			if t.Triple == raw {
				return t.Key, nil
			}
		}
		return "", fmt.Errorf("invalid target %q; possible targets are %s", raw, strings.Join(possible, ", "))
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-v" || arg == "-vv" || arg == "-vvv" || arg == "--verbose":
			// Generated Gradle BuildTask.kt passes verbosity flags after the subcommand.
			continue
		case arg == "-r" || arg == "--release":
			opts.Release = true
			sawRelease = true
		case arg == "-t" || arg == "--target":
			if !sawTarget {
				opts.Targets = []string{}
				sawTarget = true
			}
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				key, err := parseTarget(args[i])
				if err != nil {
					return AndroidStudioScriptOptions{}, err
				}
				opts.Targets = append(opts.Targets, key)
			}
		case strings.HasPrefix(arg, "--target="):
			key, err := parseTarget(strings.TrimPrefix(arg, "--target="))
			if err != nil {
				return AndroidStudioScriptOptions{}, err
			}
			if !sawTarget {
				opts.Targets = []string{}
				sawTarget = true
			}
			opts.Targets = append(opts.Targets, key)
		default:
			return AndroidStudioScriptOptions{}, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	if lookupEnv != nil {
		if !sawTarget {
			if raw, ok := lookupEnv("GOURI_ANDROID_TARGET"); ok && strings.TrimSpace(raw) != "" {
				key, err := parseTarget(strings.TrimSpace(raw))
				if err != nil {
					return AndroidStudioScriptOptions{}, err
				}
				opts.Targets = []string{key}
			} else if abi, ok := lookupEnv("GOURI_ANDROID_ABI"); ok && strings.TrimSpace(abi) != "" {
				abi = strings.TrimSpace(abi)
				var matched string
				for _, t := range cmandroid.All() {
					if t.ABI == abi {
						matched = t.Key
						break
					}
				}
				if matched == "" {
					return AndroidStudioScriptOptions{}, fmt.Errorf("invalid GOURI_ANDROID_ABI %q", abi)
				}
				opts.Targets = []string{matched}
			}
		}
		if !sawRelease {
			if raw, ok := lookupEnv("GOURI_ANDROID_RELEASE"); ok && strings.TrimSpace(raw) != "" {
				switch strings.TrimSpace(raw) {
				case "true":
					opts.Release = true
				case "false":
					opts.Release = false
				default:
					return AndroidStudioScriptOptions{}, fmt.Errorf("invalid GOURI_ANDROID_RELEASE %q: expected true or false", raw)
				}
			}
		}
	}
	return opts, nil
}

// ADBForwardDeps injects runner, device listing, sleep, and logging for ADBForwardPort.
type ADBForwardDeps struct {
	Runner     util.Runner
	DeviceList func(env *cmandroid.Env) ([]cmandroid.Device, error)
	Sleep      func(time.Duration)
	Info       func(string)
	Warn       func(string)
	Debug      func(string)
}

func (d ADBForwardDeps) withDefaults() ADBForwardDeps {
	if d.DeviceList == nil && d.Runner != nil {
		d.DeviceList = func(env *cmandroid.Env) ([]cmandroid.Device, error) {
			return cmandroid.DeviceList(d.Runner, env, nil)
		}
	}
	if d.Sleep == nil {
		d.Sleep = time.Sleep
	}
	return d
}

// AndroidStudioScriptDeps injects dependencies for RunAndroidStudioScript.
type AndroidStudioScriptDeps struct {
	Environ       []string
	TauriDir      string
	CI            bool
	Identifier    string
	DevURL        *url.URL
	App           *app.App
	Config        *cmandroid.Config
	Metadata      cmandroid.Metadata
	Env           *cmandroid.Env
	CLIOptions    *taurimobile.CliOptions
	ReadOptions   func(tauriDir string) (taurimobile.CliOptions, map[string]string, error)
	ReloadConfig  func(overlays []string, options taurimobile.CliOptions) (*url.URL, error)
	MergeConfig   func(overlays []string) error
	EnsureInit    func(identifier string, a *app.App, projectDir string) error
	BuildTarget   func(target cmandroid.Target, profile cm.Profile, options taurimobile.CliOptions) error
	ValidateLib   func(libPath string) error
	DetectTarget  func(env *cmandroid.Env) (cmandroid.Target, bool)
	ForwardDeps   ADBForwardDeps
	Info          func(string)
	Warn          func(string)
	Debug         func(string)
	TargetLibPath func(target cmandroid.Target, profile cm.Profile) string
}

// RunAndroidStudioScript mirrors command in src/mobile/android/android_studio_script.rs.
func RunAndroidStudioScript(opts AndroidStudioScriptOptions, deps AndroidStudioScriptDeps) (resultErr error) {
	policy := newSigningPolicy(BuildDeps{Environ: deps.Environ})
	defer func() { resultErr = policy.clean(resultErr) }()
	deps.Info = policy.logger(deps.Info)
	deps.Warn = policy.logger(deps.Warn)
	deps.Debug = policy.logger(deps.Debug)
	if deps.ForwardDeps.Info != nil {
		deps.ForwardDeps.Info = policy.logger(deps.ForwardDeps.Info)
	}
	if deps.ForwardDeps.Warn != nil {
		deps.ForwardDeps.Warn = policy.logger(deps.ForwardDeps.Warn)
	}
	if deps.ForwardDeps.Debug != nil {
		deps.ForwardDeps.Debug = policy.logger(deps.ForwardDeps.Debug)
	}
	if err := policy.checkInputs(opts, deps.Identifier, deps.TauriDir); err != nil {
		return err
	}
	profile := cm.ProfileDebug
	if opts.Release {
		profile = cm.ProfileRelease
	}

	var cliOpts taurimobile.CliOptions
	if deps.CLIOptions != nil {
		cliOpts = *deps.CLIOptions
	} else {
		readOptions := deps.ReadOptions
		if readOptions == nil {
			readOptions = func(dir string) (taurimobile.CliOptions, map[string]string, error) {
				return taurimobile.ReadOptions(taurimobile.TargetAndroid, dir)
			}
		}
		read, vars, err := readOptions(deps.TauriDir)
		if err != nil {
			return err
		}
		cliOpts = read
		cliOpts.Vars = maps.Clone(read.Vars)
		if cliOpts.Vars == nil {
			cliOpts.Vars = map[string]string{}
		}
		maps.Copy(cliOpts.Vars, vars)
	}

	for k := range cliOpts.Vars {
		if IsSigningSecretKey(k) {
			return errors.New("refusing signing variable in Studio options")
		}
	}
	if err := policy.checkInputs(cliOpts, cliOpts.Vars); err != nil {
		return err
	}
	overlays := make([]string, len(cliOpts.Config))
	for i, c := range cliOpts.Config {
		overlays[i] = string(c)
	}
	if deps.ReloadConfig != nil {
		u, err := deps.ReloadConfig(overlays, cliOpts)
		if err != nil {
			return err
		}
		deps.DevURL = u
	} else {
		// A caller with an already resolved config can still receive the URL
		// overlay written by dev. A null devUrl removes the previous address.
		for _, c := range cliOpts.Config {
			var overlay struct {
				Build struct {
					DevURL json.RawMessage `json:"devUrl"`
				} `json:"build"`
			}
			if err := json.Unmarshal(c, &overlay); err != nil {
				return err
			}
			if raw := overlay.Build.DevURL; raw != nil {
				var value *string
				if err := json.Unmarshal(raw, &value); err != nil {
					return err
				}
				deps.DevURL = nil
				if value != nil {
					u, err := url.Parse(*value)
					if err != nil {
						return err
					}
					deps.DevURL = u
				}
			}
		}
	}
	if deps.EnsureInit != nil {
		projectDir := ""
		if deps.Config != nil {
			projectDir = deps.Config.ProjectDir()
		}
		if err := deps.EnsureInit(deps.Identifier, deps.App, projectDir); err != nil {
			return err
		}
	} else if deps.App != nil && deps.Config != nil {
		if err := taurimobile.EnsureInit(deps.Identifier, deps.App, deps.Config.ProjectDir(), taurimobile.TargetAndroid, deps.CI, nil); err != nil {
			return err
		}
	}

	if len(cliOpts.Config) > 0 && deps.MergeConfig != nil {
		if err := deps.MergeConfig(overlays); err != nil {
			return err
		}
	}

	// Exact upstream check (android_studio_script.rs:99-111): only "localhost"
	// domain or IPv4 127.0.0.1 (on a special scheme where url::Url parses Host::Ipv4)
	// trigger adb_forward_port (0.0.0.0 and [::1] do not).
	if cliOpts.Dev && deps.DevURL != nil {
		if isAndroidStudioForwardHost(deps.DevURL) {
			if port, ok := urlPortOrKnownDefault(deps.DevURL); ok {
				fwdDeps := deps.ForwardDeps
				if fwdDeps.Info == nil {
					fwdDeps.Info = deps.Info
				}
				if fwdDeps.Warn == nil {
					fwdDeps.Warn = deps.Warn
				}
				if fwdDeps.Debug == nil {
					fwdDeps.Debug = deps.Debug
				}
				if err := ADBForwardPort(port, deps.Env, &cliOpts, fwdDeps); err != nil {
					return err
				}
			}
		}
	}

	validateFn := deps.ValidateLib
	if validateFn == nil {
		validateFn = ValidateLib
	}

	targets, err := resolveScriptTargets(opts.Targets, deps.Env, deps.DetectTarget)
	if err != nil {
		return err
	}

	validatedLib := false
	for _, target := range targets {
		if err := policy.checkInputs(cliOpts, cliOpts.Vars); err != nil {
			return err
		}
		if deps.BuildTarget != nil {
			if err := deps.BuildTarget(target, profile, cliOpts); err != nil {
				return fmt.Errorf("failed to build Android app: %w", err)
			}
		}
		if !validatedLib {
			validatedLib = true
			var libPath string
			if deps.TargetLibPath != nil {
				libPath = deps.TargetLibPath(target, profile)
			} else if deps.Config != nil && deps.App != nil {
				libPath = filepath.Join(deps.App.TargetDir(target.Triple, profile), deps.Config.SoName())
			}
			if libPath != "" {
				if err := validateFn(libPath); err != nil {
					return fmt.Errorf("failed to validate library: %w", err)
				}
			}
		}
	}
	return nil
}

func isAndroidStudioForwardHost(u *url.URL) bool { return taurimobile.IsForwardHost(u) }

func resolveScriptTargets(requested []string, env *cmandroid.Env, detect func(*cmandroid.Env) (cmandroid.Target, bool)) ([]cmandroid.Target, error) {
	if len(requested) > 0 {
		return ResolveBuildTargets(requested)
	}
	if detect != nil {
		if t, ok := detect(env); ok {
			return []cmandroid.Target{t}, nil
		}
	}
	return SupportedGoTargets(), nil
}

func urlPortOrKnownDefault(u *url.URL) (uint16, bool) {
	if u == nil {
		return 0, false
	}
	if p := u.Port(); p != "" {
		var port uint64
		for i := 0; i < len(p); i++ {
			c := p[i]
			if c < '0' || c > '9' {
				return 0, false
			}
			port = port*10 + uint64(c-'0')
			if port > 65535 {
				return 0, false
			}
		}
		return uint16(port), true
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		return 80, true
	case "https", "wss":
		return 443, true
	case "ftp":
		return 21, true
	default:
		return 0, false
	}
}

// ValidateLib mirrors validate_lib in src/mobile/android/android_studio_script.rs.
func ValidateLib(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to read library %s: %w", path, err)
	}
	defer f.Close()

	ef, err := elf.NewFile(f)
	if err != nil {
		return fmt.Errorf("failed to parse ELF: %w", err)
	}
	syms, err := ef.DynamicSymbols()
	if err != nil {
		if errors.Is(err, elf.ErrNoSymbols) {
			return errors.New("missing dynsym tables")
		}
		return fmt.Errorf("failed to read dynsym section: %w", err)
	}
	for _, s := range syms {
		if s.Name == RequiredMobileRuntimeSymbol {
			return nil
		}
	}
	return fmt.Errorf(
		"Library from %s does not include required runtime symbols. This means you are likely missing the tauri::mobile_entry_point macro usage, see the documentation for more information: https://v2.tauri.app/start/migrate/from-tauri-1",
		path,
	)
}

// ADBForwardPort mirrors adb_forward_port in src/mobile/android/android_studio_script.rs.
func ADBForwardPort(port uint16, env *cmandroid.Env, cliOpts *taurimobile.CliOptions, deps ADBForwardDeps) error {
	d := deps.withDefaults()
	forward := fmt.Sprintf("tcp:%d", port)
	if d.Info != nil {
		d.Info(fmt.Sprintf("Forwarding port %d with adb", port))
	}

	connectedDevices := func() []cmandroid.Device {
		if d.DeviceList == nil {
			return nil
		}
		all, err := d.DeviceList(env)
		if err != nil {
			return nil
		}
		var out []cmandroid.Device
		for _, dev := range all {
			if dev.Status() == cmandroid.StatusConnected {
				out = append(out, dev)
			}
		}
		return out
	}

	devices := connectedDevices()
	if len(devices) == 0 {
		if d.Warn != nil {
			d.Warn("ADB device list is empty, waiting a few seconds to see if there's any booting device...")
		}
		const maxWait = 5
		for count := 0; count < maxWait; count++ {
			d.Sleep(1 * time.Second)
			devices = connectedDevices()
			if len(devices) > 0 {
				break
			}
		}
	}

	var targetSerial, targetName string
	hasTarget := false
	if cliOpts != nil && cliOpts.TargetDevice != nil {
		targetSerial = cliOpts.TargetDevice.ID
		targetName = cliOpts.TargetDevice.Name
		hasTarget = true
	} else if len(devices) == 1 {
		targetSerial = devices[0].SerialNo()
		targetName = devices[0].Name()
		hasTarget = true
	} else if len(devices) > 1 {
		names := make([]string, len(devices))
		for i, dev := range devices {
			names[i] = dev.Name()
		}
		return fmt.Errorf(
			"Multiple Android devices are connected (%s), please disconnect devices you do not intend to use so Tauri can determine which to use",
			strings.Join(names, ", "),
		)
	}

	if !hasTarget {
		if d.Warn != nil {
			d.Warn("no running devices detected with ADB; skipping port forwarding")
		}
		return nil
	}

	alreadyForwarded := false
	for _, dev := range devices {
		out, err := ADBReverseList(d.Runner, env, dev.SerialNo())
		if err != nil {
			return fmt.Errorf("adb reverse --list failed: %w", err)
		}
		if !ReverseListHasForward(string(out.Stdout), forward) {
			continue
		}
		if dev.SerialNo() == targetSerial {
			if d.Debug != nil {
				d.Debug(fmt.Sprintf("device %s already has the forward for %s", dev.Name(), forward))
			}
			alreadyForwarded = true
		} else if _, err := ADBReverseRemove(d.Runner, env, dev.SerialNo(), forward); err != nil {
			if d.Warn != nil {
				d.Warn(fmt.Sprintf("failed to remove the %s forward from device %s: %v", forward, dev.Name(), err))
			}
		}
	}

	if alreadyForwarded {
		if d.Info != nil {
			d.Info(fmt.Sprintf("%s already forwarded to %s", forward, targetName))
		}
		return nil
	}

	const maxAttempts = 5
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if _, err := RunADBReverse(d.Runner, env, targetSerial, forward, forward); err != nil {
			return fmt.Errorf("adb reverse %s %s failed: %w", forward, forward, err)
		}
		listOut, err := ADBReverseList(d.Runner, env, targetSerial)
		if err != nil {
			return fmt.Errorf("adb reverse --list failed: %w", err)
		}
		if ReverseListHasForward(string(listOut.Stdout), forward) {
			break
		}
		if attempt >= maxAttempts {
			if d.Warn != nil {
				d.Warn(fmt.Sprintf("could not verify that %s was forwarded to %s after %d attempts; the app might not be able to reach the dev server", forward, targetName, maxAttempts))
			}
			break
		}
		if d.Warn != nil {
			d.Warn(fmt.Sprintf("waiting for the port to be forwarded to %s...", targetName))
		}
		d.Sleep(1 * time.Second)
	}
	return nil
}

// RunADBReverse mirrors run_adb_reverse in android_studio_script.rs.
func RunADBReverse(runner util.Runner, env *cmandroid.Env, serialNo, remote, local string) (util.CommandOutput, error) {
	cmd := cmandroid.ADBCommand(env, "-s", serialNo, "reverse", remote, local)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = util.Duplicate, util.Duplicate, util.ParentStdout
	return util.RunCommand(runner, cmd)
}

// ADBReverseList mirrors adb_reverse_list in android_studio_script.rs.
func ADBReverseList(runner util.Runner, env *cmandroid.Env, serialNo string) (util.CommandOutput, error) {
	cmd := cmandroid.ADBCommand(env, "-s", serialNo, "reverse", "--list")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = util.Duplicate, util.Capture, util.Capture
	return util.RunCommand(runner, cmd)
}

// ADBReverseRemove mirrors adb_reverse_remove in android_studio_script.rs.
func ADBReverseRemove(runner util.Runner, env *cmandroid.Env, serialNo, remote string) (util.CommandOutput, error) {
	cmd := cmandroid.ADBCommand(env, "-s", serialNo, "reverse", "--remove", remote)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = util.Duplicate, util.Capture, util.Capture
	return util.RunCommand(runner, cmd)
}

// ReverseListHasForward mirrors reverse_list_has_forward in android_studio_script.rs.
// Each line has the format `<serial> <remote> <local>`, so we compare the
// remote column exactly to avoid e.g. `tcp:80` matching `tcp:8080`.
func ReverseListHasForward(output, forward string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == forward {
			return true
		}
	}
	return false
}

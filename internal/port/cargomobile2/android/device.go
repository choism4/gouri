// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/device.rs.
//
// Explicitly retired:
//   - bundletool::install inside run_with_application_id_suffix (no downloads or installers)

package android

import (
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// ApksBuildError mirrors cargo_mobile2::android::device::ApksBuildError.
type ApksBuildError struct {
	Err error
}

func (e *ApksBuildError) Error() string {
	return fmt.Sprintf("Failed to build APKS from AAB: %v", e.Err)
}

func (e *ApksBuildError) Unwrap() error { return e.Err }

func (e *ApksBuildError) Report() util.Report {
	return util.ReportError("Failed to build APKS from AAB", e.Err)
}

// ApkInstallErrorKind tags ApkInstallError.
type ApkInstallErrorKind int

const (
	ApkInstallErrInstallFailed ApkInstallErrorKind = iota
	ApkInstallErrInstallFromAABFailed
)

// ApkInstallError mirrors cargo_mobile2::android::device::ApkInstallError.
type ApkInstallError struct {
	Kind    ApkInstallErrorKind
	Command string
	Err     error
}

func (e *ApkInstallError) Error() string {
	if e.Kind == ApkInstallErrInstallFailed {
		return fmt.Sprintf("failed to install APK with %s: %v", e.Command, e.Err)
	}
	return fmt.Sprintf("failed to install APK from AAB with %s: %v", e.Command, e.Err)
}

func (e *ApkInstallError) Unwrap() error { return e.Err }

func (e *ApkInstallError) Report() util.Report {
	if e.Kind == ApkInstallErrInstallFailed {
		return util.ReportError(fmt.Sprintf("Failed to install APK with %s", e.Command), e.Err)
	}
	return util.ReportError(fmt.Sprintf("Failed to install APK from AAB with %s", e.Command), e.Err)
}

// RunErrorKind tags RunError.
type RunErrorKind int

const (
	RunErrApk RunErrorKind = iota
	RunErrAab
	RunErrApkInstallFailed
	RunErrWakeScreenFailed
	RunErrApksFromAABBuildFailed
	RunErrCommandFailed
)

// RunError mirrors cargo_mobile2::android::device::RunError.
type RunError struct {
	Kind    RunErrorKind
	Command string
	Err     error
}

func (e *RunError) Error() string {
	switch e.Kind {
	case RunErrApk, RunErrAab, RunErrApkInstallFailed, RunErrApksFromAABBuildFailed:
		return e.Err.Error()
	case RunErrWakeScreenFailed:
		return fmt.Sprintf("Failed to wake device screen: %v", e.Err)
	default:
		return fmt.Sprintf("failed to run %s: %v", e.Command, e.Err)
	}
}

func (e *RunError) Unwrap() error { return e.Err }

func (e *RunError) Report() util.Report {
	switch e.Kind {
	case RunErrApk, RunErrAab, RunErrApkInstallFailed, RunErrApksFromAABBuildFailed:
		if r, ok := e.Err.(util.Reportable); ok {
			return r.Report()
		}
		return util.ReportError("Run failed", e.Err)
	case RunErrWakeScreenFailed:
		return util.ReportError("Failed to wake device screen", e.Err)
	default:
		return util.ReportError(fmt.Sprintf("Command failed with %s", e.Command), e.Err)
	}
}

// StacktraceError mirrors cargo_mobile2::android::device::StacktraceError.
type StacktraceError struct {
	Command string
	Err     error
}

func (e *StacktraceError) Error() string {
	return fmt.Sprintf("failed to run %s: %v", e.Command, e.Err)
}

func (e *StacktraceError) Unwrap() error { return e.Err }

func (e *StacktraceError) Report() util.Report {
	return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Err)
}

// ConnectionStatus mirrors cargo_mobile2::android::device::ConnectionStatus.
type ConnectionStatus int

const (
	StatusConnected ConnectionStatus = iota
	StatusOffline
	StatusUnauthorized
	StatusAuthorizing
)

// Device mirrors cargo_mobile2::android::device::Device.
type Device struct {
	serialNo string
	name     string
	model    string
	target   Target
	status   ConnectionStatus
}

func newDevice(serialNo, name, model string, target Target, status ConnectionStatus) Device {
	return Device{
		serialNo: serialNo,
		name:     name,
		model:    model,
		target:   target,
		status:   status,
	}
}

// Target mirrors Device::target.
func (d Device) Target() Target { return d.target }

// Name mirrors Device::name.
func (d Device) Name() string { return d.name }

// Model mirrors Device::model.
func (d Device) Model() string { return d.model }

// SerialNo mirrors Device::serial_no.
func (d Device) SerialNo() string { return d.serialNo }

// Status mirrors Device::status.
func (d Device) Status() ConnectionStatus { return d.status }

// String mirrors Display for Device.
func (d Device) String() string {
	if d.model != d.name {
		return fmt.Sprintf("%s (%s)", d.name, d.model)
	}
	return d.name
}

// Equal matches Rust PartialEq derived field order.
func (d Device) Equal(other Device) bool {
	return d.serialNo == other.serialNo &&
		d.name == other.name &&
		d.model == other.model &&
		d.target == other.target &&
		d.status == other.status
}

// Less matches Rust Ord derived field order (serial_no, name, model, target, status).
func (d Device) Less(other Device) bool {
	if d.serialNo != other.serialNo {
		return d.serialNo < other.serialNo
	}
	if d.name != other.name {
		return d.name < other.name
	}
	if d.model != other.model {
		return d.model < other.model
	}
	if d.target.Key != other.target.Key {
		return d.target.Key < other.target.Key
	}
	return d.status < other.status
}

func (d Device) adb(env *Env, args ...string) util.Command {
	all := make([]string, 0, 2+len(args))
	all = append(all, "-s", d.serialNo)
	all = append(all, args...)
	return ADBCommand(env, all...)
}

// AllAPKsPaths mirrors Device::all_apks_paths.
func AllAPKsPaths(cfg *Config, profile cm.Profile, flavor, goos string) []string {
	suffixes := profile.Suffixes()
	out := make([]string, len(suffixes))
	for i, suffix := range suffixes {
		rel := fmt.Sprintf("app/build/outputs/apk/%s/%s/app-%s-%s.apk",
			flavor, profile.String(), flavor, suffix)
		out[i] = util.PrefixPathForOS(cfg.ProjectDir(), rel, goos)
	}
	return out
}

// ResolveApplicationID mirrors Device::resolve_application_id.
func ResolveApplicationID(appIdentifier string, suffix *string) string {
	if suffix != nil {
		return appIdentifier + *suffix
	}
	return appIdentifier
}

// ResolveActivityName mirrors Device::resolve_activity_name.
func ResolveActivityName(appIdentifier, activity string) string {
	return appIdentifier + "/" + activity
}

// LogcatFilter computes the `<app-name>:<level>` logcat filter expression matching Device::run_with_application_id_suffix.
func LogcatFilter(appName string, noiseLevel cm.NoiseLevel, filterLevel *cm.FilterLevel) string {
	var fl cm.FilterLevel
	if filterLevel != nil {
		fl = *filterLevel
	} else {
		switch noiseLevel {
		case cm.NoiseLevelPolite:
			fl = cm.FilterLevelWarn
		case cm.NoiseLevelLoudAndProud:
			fl = cm.FilterLevelInfo
		default:
			fl = cm.FilterLevelVerbose
		}
	}
	return fmt.Sprintf("%s:%s", appName, fl.Logcat())
}

// LogcatArgs builds the `adb logcat` argv matching Device::run_with_application_id_suffix.
func LogcatArgs(filter, pid string, extraFilterSpecs []string) []string {
	args := []string{"logcat", "-v", "color", "-s", filter}
	if pid != "" {
		args = append(args, "--pid", pid)
	}
	args = append(args, extraFilterSpecs...)
	return args
}

// BuildAPKsFromAABArgs builds bundletool `build-apks` arguments (including signing args when provided).
func BuildAPKsFromAABArgs(aabPath, outputPath string) []string {
	return []string{
		"build-apks",
		"--bundle=" + aabPath,
		"--output=" + outputPath,
		"--connected-device",
	}
}

// WaitDeviceBoot mirrors Device::wait_device_boot using runner and sleepFn.
// Uses a 3s timeout when runner implements util.Executor and stops immediately
// when getprop returns a non-zero exit (e.g. emulator closed) or times out.
func (d Device) WaitDeviceBoot(runner util.Runner, env *Env, sleepFn func(time.Duration)) {
	if sleepFn == nil {
		sleepFn = time.Sleep
	}
	for {
		cmd := d.adb(env, "shell", "getprop", "init.svc.bootanim")
		cmd.Stdin = util.Inherit
		cmd.Stdout = util.Capture
		cmd.Stderr = util.Capture
		cmd.Unchecked = true
		out, err := runTimed(runner, cmd, adbQueryTimeout)
		if err != nil || out.ExitCode != 0 {
			break
		}
		if strings.TrimSpace(string(out.Stdout)) == "stopped" {
			break
		}
		sleepFn(2 * time.Second)
	}
}

// InstallAPK mirrors Device::install_apk using runner.
func (d Device) InstallAPK(runner util.Runner, cfg *Config, env *Env, profile cm.Profile, goos string) error {
	apkPath := latestModified(APKsPaths(cfg, profile, d.target.Arch, goos))
	cmd := d.adb(env, "install", "-r", apkPath).DupStdio()
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return &ApkInstallError{Kind: ApkInstallErrInstallFailed, Command: cmdStr, Err: err}
	}
	if out.ExitCode != 0 {
		return &ApkInstallError{Kind: ApkInstallErrInstallFailed, Command: cmdStr, Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}
	return nil
}

// BuildAPKsFromAAB mirrors Device::build_apks_from_aab using runner.
func (d Device) BuildAPKsFromAAB(runner util.Runner, cfg *Config, profile cm.Profile, toolsDir, goos string) error {
	flavor := d.target.Arch
	allApksPath := AllAPKsPaths(cfg, profile, flavor, goos)[0]
	aabPath := AABPath(cfg, profile, flavor, goos)
	cmd := BundletoolCommandForOS(toolsDir, goos).DupStdio()
	cmd.Args = append(cmd.Args, BuildAPKsFromAABArgs(aabPath, allApksPath)...)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return &ApksBuildError{Err: err}
	}
	if out.ExitCode != 0 {
		return &ApksBuildError{Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}
	return nil
}

// InstallAPKFromAAB mirrors Device::install_apk_from_aab using runner.
func (d Device) InstallAPKFromAAB(runner util.Runner, cfg *Config, profile cm.Profile, toolsDir, goos string) error {
	apksPath := latestModified(AllAPKsPaths(cfg, profile, d.target.Arch, goos))
	cmd := BundletoolCommandForOS(toolsDir, goos).DupStdio()
	cmd.Args = append(cmd.Args, "install-apks", "--apks="+apksPath)
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return &ApkInstallError{Kind: ApkInstallErrInstallFromAABFailed, Command: cmdStr, Err: err}
	}
	if out.ExitCode != 0 {
		return &ApkInstallError{Kind: ApkInstallErrInstallFromAABFailed, Command: cmdStr, Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}
	return nil
}

// WakeScreen mirrors Device::wake_screen using runner (3s timeout via Executor).
func (d Device) WakeScreen(runner util.Runner, env *Env) error {
	cmd := d.adb(env, "shell", "input", "keyevent", "KEYCODE_WAKEUP").DupStdio()
	out, err := runTimed(runner, cmd, adbQueryTimeout)
	if err != nil {
		return err
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("exit status %d", out.ExitCode)
	}
	return nil
}

// RunOptions configures RunWithApplicationIDSuffix.
type RunOptions struct {
	NoiseLevel          cm.NoiseLevel
	Profile             cm.Profile
	FilterLevel         *cm.FilterLevel
	BuildAppBundle      bool
	Activity            string
	ApplicationIDSuffix *string
	ToolsDir            string
	GOOS                string
	Exists              func(string) bool
	SleepFn             func(time.Duration)
}

func (d Device) prepareRunLogcat(runner util.Runner, cfg *Config, env *Env, opts RunOptions) (util.Command, error) {
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.SleepFn == nil {
		opts.SleepFn = time.Sleep
	}
	if opts.BuildAppBundle {
		if _, err := BuildAAB(runner, cfg, env, opts.NoiseLevel, opts.Profile, []Target{d.target}, false, opts.Exists, opts.GOOS); err != nil {
			return util.Command{}, &RunError{Kind: RunErrAab, Err: err}
		}
		if err := d.BuildAPKsFromAAB(runner, cfg, opts.Profile, opts.ToolsDir, opts.GOOS); err != nil {
			return util.Command{}, &RunError{Kind: RunErrApksFromAABBuildFailed, Err: err}
		}
		if strings.HasPrefix(d.serialNo, "emulator") {
			d.WaitDeviceBoot(runner, env, opts.SleepFn)
		}
		if err := d.InstallAPKFromAAB(runner, cfg, opts.Profile, opts.ToolsDir, opts.GOOS); err != nil {
			return util.Command{}, &RunError{Kind: RunErrApkInstallFailed, Err: err}
		}
	} else {
		if _, err := BuildAPK(runner, cfg, env, opts.NoiseLevel, opts.Profile, []Target{d.target}, true, opts.Exists, opts.GOOS); err != nil {
			return util.Command{}, &RunError{Kind: RunErrApk, Err: err}
		}
		if strings.HasPrefix(d.serialNo, "emulator") {
			d.WaitDeviceBoot(runner, env, opts.SleepFn)
		}
		if err := d.InstallAPK(runner, cfg, env, opts.Profile, opts.GOOS); err != nil {
			return util.Command{}, &RunError{Kind: RunErrApkInstallFailed, Err: err}
		}
	}

	appID := ResolveApplicationID(cfg.App().Identifier(), opts.ApplicationIDSuffix)
	activity := ResolveActivityName(appID, opts.Activity)
	startCmd := d.adb(env, "shell", "am", "start", "-n", activity).DupStdio()
	startCmdStr := fmt.Sprintf("%s %v", startCmd.Program, startCmd.Args)
	if _, err := util.RunCommand(runner, startCmd); err != nil {
		return util.Command{}, &RunError{Kind: RunErrCommandFailed, Command: startCmdStr, Err: err}
	}

	_ = d.WakeScreen(runner, env)

	filter := LogcatFilter(cfg.App().Name(), opts.NoiseLevel, opts.FilterLevel)
	var pid string
	for {
		pidCmd := ADBCommand(env, "shell", "pidof", "-s", appID)
		pidCmd.Stdout = util.Capture
		pidCmd.Stderr = util.Capture
		pidCmd.Unchecked = true
		pidCmdStr := fmt.Sprintf("%s %v", pidCmd.Program, pidCmd.Args)
		out, err := runAllowExit(runner, pidCmd)
		if err != nil {
			return util.Command{}, &RunError{Kind: RunErrCommandFailed, Command: pidCmdStr, Err: err}
		}
		if out.ExitCode == 0 {
			pid = strings.TrimSpace(string(out.Stdout))
			break
		}
		opts.SleepFn(2 * time.Second)
	}

	return ADBCommand(env, LogcatArgs(filter, pid, cfg.LogcatFilterSpecs())...).DupStdio(), nil
}

// StartRunWithApplicationIDSuffix mirrors Device::run_with_application_id_suffix,
// returning the live *util.Handle for logcat immediately while it runs.
func (d Device) StartRunWithApplicationIDSuffix(ex util.Executor, cfg *Config, env *Env, opts RunOptions) (*util.Handle, error) {
	logcatCmd, err := d.prepareRunLogcat(ex, cfg, env, opts)
	if err != nil {
		return nil, err
	}
	logcatCmdStr := fmt.Sprintf("%s %v", logcatCmd.Program, logcatCmd.Args)
	h, err := ex.Start(logcatCmd)
	if err != nil {
		return nil, &RunError{Kind: RunErrCommandFailed, Command: logcatCmdStr, Err: err}
	}
	return h, nil
}

// RunWithApplicationIDSuffix mirrors Device::run_with_application_id_suffix
// (without retired bundletool::install). Callers that need the live logcat handle
// should call StartRunWithApplicationIDSuffix.
func (d Device) RunWithApplicationIDSuffix(runner util.Runner, cfg *Config, env *Env, opts RunOptions) (util.CommandOutput, error) {
	if ex, ok := runner.(util.Executor); ok {
		h, err := d.StartRunWithApplicationIDSuffix(ex, cfg, env, opts)
		if err != nil {
			return util.CommandOutput{}, err
		}
		return h.Wait()
	}
	logcatCmd, err := d.prepareRunLogcat(runner, cfg, env, opts)
	if err != nil {
		return util.CommandOutput{}, err
	}
	logcatCmdStr := fmt.Sprintf("%s %v", logcatCmd.Program, logcatCmd.Args)
	out, err := util.RunCommand(runner, logcatCmd)
	if err != nil {
		return util.CommandOutput{}, &RunError{Kind: RunErrCommandFailed, Command: logcatCmdStr, Err: err}
	}
	return out, nil
}

// StacktraceCommands returns the logcat and ndk-stack commands for Device::stacktrace.
// Intended difference from upstream cargo-mobile2 0.22.5: `-sym <jnilibs>` is passed
// to `ndk-stack` (where it belongs) instead of `adb logcat -d`, and the two commands
// use a real pipe (logcat stdout -> ndk-stack stdin) instead of duplicating both endpoints.
func (d Device) StacktraceCommands(cfg *Config, env *Env) (logcatCmd util.Command, stackCmd util.Command, err error) {
	jnilibPath, err := util.UnprefixPathForOS(cfg.App().RootDir(), JniLibsPath(cfg, d.target), env.goos)
	if err != nil {
		return util.Command{}, util.Command{}, fmt.Errorf("developer error: jnilibs subdir not prefixed: %w", err)
	}
	logcatCmd = d.adb(env, "logcat", "-d")
	stackEnv := env.ExplicitEnv()
	sep := ":"
	if env.goos == "windows" {
		sep = ";"
	}
	stackEnv["PATH"] = env.NDK.Home() + sep + env.Path()
	stackCmd = util.Cmd(
		util.AddEnv(stackEnv),
		filepath.Join(env.NDK.Home(), OSConstsForOS(env.goos).NdkStack),
		"-sym", jnilibPath,
	)
	return logcatCmd, stackCmd, nil
}

// Stacktrace runs `adb logcat -d | ndk-stack -sym <jnilibs>` using a real duct pipe.
// Start failures return *StacktraceError; non-zero exit from either side prints
// "  -- no stacktrace --" and returns nil (matching upstream).
func (d Device) Stacktrace(runner util.Runner, cfg *Config, env *Env, out io.Writer) error {
	logcatCmd, stackCmd, err := d.StacktraceCommands(cfg, env)
	if err != nil {
		return err
	}
	pipeCmd := logcatCmd.Pipe(stackCmd)
	if ex, ok := runner.(util.Executor); ok {
		h, err := ex.Start(pipeCmd)
		if err != nil {
			return &StacktraceError{
				Command: fmt.Sprintf("%s %v | %s %v", logcatCmd.Program, logcatCmd.Args, stackCmd.Program, stackCmd.Args),
				Err:     err,
			}
		}
		if _, err := h.Wait(); err != nil && out != nil {
			fmt.Fprintln(out, "  -- no stacktrace --")
		}
		return nil
	}
	if stackOut, err := util.RunCommand(runner, pipeCmd); err != nil {
		if out != nil {
			fmt.Fprintln(out, "  -- no stacktrace --")
		}
	} else if out != nil && len(stackOut.Stdout) > 0 {
		_, _ = out.Write(stackOut.Stdout)
	}
	return nil
}

// PromptDevice wraps cargomobile2.PromptDevice for Android devices.
func PromptDevice(runner util.Runner, env *Env, prompter *util.Prompter, consoleFn EmulatorConsoleFn) (Device, error) {
	return cm.PromptDevice(
		"Android",
		prompter,
		func() ([]Device, error) {
			return DeviceList(runner, env, consoleFn)
		},
		func(d Device) string {
			return d.String()
		},
	)
}

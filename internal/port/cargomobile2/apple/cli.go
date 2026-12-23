// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/cli.rs.
//
// Not translated: structopt/clap CLI flag parsing (Input, Command structs) —
// same convention as M1; cmd/gouri owns CLI parsing.
// Explicitly retired (Rust-only):
//   - Command::Check (`cargo check`)
//   - Command::XcodeScript (`cargo build` staticlib invocation from Xcode build phase)
//     — note: pure helper functions (MacOSFromPlatform, ProfileFromConfiguration,
//     XcodeScriptTargetEnv / arch mapping) are translated for faithful coverage.

package apple

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	osutil "github.com/choism4/gouri/internal/port/cargomobile2/os"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// MacOSFromPlatform mirrors macos_from_platform.
func MacOSFromPlatform(platform string) bool {
	return platform == "macOS"
}

// ProfileFromConfiguration mirrors profile_from_configuration.
func ProfileFromConfiguration(configuration string) cm.Profile {
	if configuration == "release" {
		return cm.ProfileRelease
	}
	return cm.ProfileDebug
}

// CLIErrorKind tags CLIError.
type CLIErrorKind int

const (
	CLIErrEnvInitFailed CLIErrorKind = iota
	CLIErrRustVersionCheckFailed
	CLIErrDevicePromptFailed
	CLIErrTargetInvalid
	CLIErrConfigFailed
	CLIErrMetadataFailed
	CLIErrUnsupported
	CLIErrProjectDirAbsent
	CLIErrOpenFailed
	CLIErrCheckFailed
	CLIErrBuildFailed
	CLIErrArchiveFailed
	CLIErrExportFailed
	CLIErrRunFailed
	CLIErrListFailed
	CLIErrNoHomeDir
	CLIErrSdkRootInvalid
	CLIErrIncludeDirInvalid
	CLIErrMacosSdkRootInvalid
	CLIErrArchInvalid
	CLIErrCompileLibFailed
	CLIErrPodCommandFailed
	CLIErrCopyLibraryFailed
	CLIErrLibNotFound
)

// CLIError mirrors cargo_mobile2::apple::cli::Error.
type CLIError struct {
	Kind  CLIErrorKind
	Path  string
	Arch  string
	Msg   string
	Cause error
}

func (e *CLIError) Error() string {
	return e.Report().Format(util.DefaultTextWrapper())
}

func (e *CLIError) Unwrap() error { return e.Cause }

func (e *CLIError) Report() util.Report {
	switch e.Kind {
	case CLIErrEnvInitFailed, CLIErrRustVersionCheckFailed, CLIErrDevicePromptFailed,
		CLIErrConfigFailed, CLIErrMetadataFailed, CLIErrCheckFailed, CLIErrBuildFailed,
		CLIErrArchiveFailed, CLIErrExportFailed, CLIErrRunFailed, CLIErrCompileLibFailed:
		if r, ok := e.Cause.(util.Reportable); ok {
			return r.Report()
		}
		return util.ReportError("apple command failed", e.Cause)
	case CLIErrTargetInvalid:
		return util.ReportError("Specified target was invalid", e.Cause)
	case CLIErrUnsupported:
		// Upstream copy-paste quirk preserved verbatim (says "support Android").
		return util.ReportError(
			"iOS is marked as unsupported in your Cargo.toml metadata",
			"If your project should support Android, modify your Cargo.toml, then run `cargo mobile init` and try again.",
		)
	case CLIErrProjectDirAbsent:
		return util.ReportActionRequest(
			"Please run `cargo mobile init` and try again!",
			fmt.Sprintf("Xcode project directory %q doesn't exist.", e.Path),
		)
	case CLIErrOpenFailed:
		return util.ReportError("Failed to open project in Xcode", e.Cause)
	case CLIErrListFailed:
		return util.ReportError("Failed to list devices", e.Msg)
	case CLIErrNoHomeDir:
		return util.ReportError("Failed to load cargo env profile", e.Cause)
	case CLIErrSdkRootInvalid:
		return util.ReportError("SDK root provided by Xcode was invalid", fmt.Sprintf("%q doesn't exist or isn't a directory", e.Path))
	case CLIErrIncludeDirInvalid:
		return util.ReportError("Include dir was invalid", fmt.Sprintf("%q doesn't exist or isn't a directory", e.Path))
	case CLIErrMacosSdkRootInvalid:
		return util.ReportError("macOS SDK root was invalid", fmt.Sprintf("%q doesn't exist or isn't a directory", e.Path))
	case CLIErrArchInvalid:
		return util.ReportError("Arch specified by Xcode was invalid", fmt.Sprintf("%q isn't a known arch", e.Arch))
	case CLIErrPodCommandFailed:
		return util.ReportError("pod command failed", e.Cause)
	case CLIErrCopyLibraryFailed:
		return util.ReportError("Failed to copy static library to Xcode Project", e.Cause)
	case CLIErrLibNotFound:
		return util.ReportError(
			"Library artifact not found",
			fmt.Sprintf("Library not found at %s. Make sure your Cargo.toml file has a [lib] block with `crate-type = [\"staticlib\", \"cdylib\", \"rlib\"]`", e.Path),
		)
	default:
		return util.ReportError("apple command failed", e.Error())
	}
}

// EnsureInit mirrors ensure_init in src/apple/cli.rs.
func EnsureInit(cfg *config.Config) error {
	if !cfg.ProjectDirExists() {
		return &CLIError{Kind: CLIErrProjectDirAbsent, Path: cfg.ProjectDir()}
	}
	return nil
}

// OpenInXcode mirrors Command::Open (after config/init checks) using runner.
func OpenInXcode(runner util.Runner, cfg *config.Config) error {
	if err := EnsureInit(cfg); err != nil {
		return err
	}
	if err := osutil.OpenInXcode(runner, cfg.ProjectDir()); err != nil {
		return &CLIError{Kind: CLIErrOpenFailed, Cause: err}
	}
	return nil
}

// RunCheck mirrors Command::Check. Explicitly retired (Rust-only `cargo check`).
func RunCheck() error {
	return &CLIError{
		Kind: CLIErrCheckFailed,
		Cause: &CheckError{
			Retired: &deps.RetiredError{
				Step:   "apple check (cargo check)",
				Reason: "checks Rust compilation for iOS targets; a Go project runs go vet or go build for the target GOOS/GOARCH instead",
			},
		},
	}
}

// RunBuild mirrors Command::Build using runner.
func RunBuild(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, targets []string, goarch string, fallback func() (Target, bool)) error {
	if err := EnsureInit(cfg); err != nil {
		return err
	}
	resolved, err := cm.GetTargets(TargetSet{}, targets, fallback)
	if err != nil {
		return &CLIError{Kind: CLIErrTargetInvalid, Cause: err}
	}
	for _, t := range resolved {
		if err := t.Build(runner, nil, cfg, env, noiseLevel, profile, NewBuildConfig().AllowProvisioningUpdates(), goarch); err != nil {
			return &CLIError{Kind: CLIErrBuildFailed, Cause: err}
		}
	}
	return nil
}

// RunArchive mirrors Command::Archive using runner.
func RunArchive(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, buildNumber *uint32, targets []string, goarch string, fallback func() (Target, bool)) error {
	if err := EnsureInit(cfg); err != nil {
		return err
	}
	resolved, err := cm.GetTargets(TargetSet{}, targets, fallback)
	if err != nil {
		return &CLIError{Kind: CLIErrTargetInvalid, Cause: err}
	}
	for _, t := range resolved {
		appVersion := cfg.BundleVersion()
		if buildNumber != nil {
			appVersion = fmt.Sprintf("%s.%d", appVersion, *buildNumber)
		}
		if err := t.Build(runner, nil, cfg, env, noiseLevel, profile, NewBuildConfig().AllowProvisioningUpdates(), goarch); err != nil {
			return &CLIError{Kind: CLIErrBuildFailed, Cause: err}
		}
		if err := t.Archive(runner, cfg, env, noiseLevel, profile, &appVersion, NewArchiveConfig().AllowProvisioningUpdates(), goarch); err != nil {
			return &CLIError{Kind: CLIErrArchiveFailed, Cause: err}
		}
	}
	return nil
}

// RunList mirrors Command::List using runner.
func RunList(runner util.Runner, goos string, env *cm.Env, out io.Writer) error {
	devices, err := device.ListDevices(runner, goos, env, LookupTargetInfo)
	if err != nil {
		return &CLIError{Kind: CLIErrListFailed, Msg: err.Error()}
	}
	choices := make([]string, len(devices))
	for i, d := range devices {
		choices[i] = d.String()
	}
	util.NewPrompter(strings.NewReader(""), out).ListDisplayOnly(choices)
	return nil
}

// RunDeploy mirrors Command::Run using runner and prompter.
func RunDeploy(runner util.Runner, goos, goarch string, cfg *config.Config, env *cm.Env, prompter *util.Prompter, noiseLevel cm.NoiseLevel, nonInteractive bool, profile cm.Profile, out io.Writer) error {
	if err := EnsureInit(cfg); err != nil {
		return err
	}
	picked, err := cm.PromptDevice("iOS", prompter, func() ([]device.Device, error) {
		return device.ListDevices(runner, goos, env, LookupTargetInfo)
	}, func(d device.Device) string {
		return d.String()
	})
	if err != nil {
		return &CLIError{Kind: CLIErrDevicePromptFailed, Cause: err}
	}
	h, err := picked.RunHandle(runner, goos, targetOpsAdapter{target: TargetFromInfo(picked.Target()), goarch: goarch}, cfg, env, noiseLevel, nonInteractive, profile, out)
	if err != nil {
		return &CLIError{Kind: CLIErrRunFailed, Cause: err}
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &CLIError{Kind: CLIErrRunFailed, Cause: &device.RunError{Kind: device.ErrDeployFailed, Msg: err.Error(), Cause: err}}
		}
	}
	return nil
}

// RunPod mirrors Command::Pod using runner.
func RunPod(runner util.Runner, cfg *config.Config, args []string) error {
	podArgs := make([]string, 0, len(args)+1)
	podArgs = append(podArgs, args...)
	podArgs = append(podArgs, fmt.Sprintf("--project-directory=%s", cfg.ProjectDir()))
	// Inherit stdio (matching cli.rs:395-398).
	if _, err := util.RunCommand(runner, util.Cmd(util.AddEnv(nil), "pod", podArgs...)); err != nil {
		return &CLIError{Kind: CLIErrPodCommandFailed, Cause: err}
	}
	return nil
}

// XcodeScriptArgs holds inputs mirroring Command::XcodeScript.
type XcodeScriptArgs struct {
	Platform                   string
	SDKRoot                    string
	FrameworkSearchPaths       string
	GCCPreprocessorDefinitions string
	HeaderSearchPaths          string
	Profile                    cm.Profile
	ForceColor                 bool
	Arches                     []string
}

// XcodeScriptTargetTriple maps an Xcode arch + simulator flag to (ccTriple, rustTriple).
func XcodeScriptTargetTriple(arch string, simulator bool) (string, string, error) {
	switch arch {
	case "arm64":
		if !simulator {
			return "aarch64_apple_ios", "aarch64-apple-ios", nil
		}
		return "aarch64_apple_ios_sim", "aarch64-apple-ios-sim", nil
	case "x86_64":
		return "x86_64_apple_ios", "x86_64-apple-ios", nil
	default:
		return "", "", &CLIError{Kind: CLIErrArchInvalid, Arch: arch}
	}
}

// BuildXcodeScriptEnv validates SDK paths and constructs the host/target env maps
// mirroring Command::XcodeScript (including the upstream CFLAGS_/CXXFLAGS_ quirk).
func BuildXcodeScriptEnv(args XcodeScriptArgs, goarch string) (string, []string, []map[string]string, error) {
	if info, err := os.Stat(args.SDKRoot); err != nil || !info.IsDir() {
		return "", nil, nil, &CLIError{Kind: CLIErrSdkRootInvalid, Path: args.SDKRoot}
	}
	includeDir := filepath.Join(args.SDKRoot, "usr/include")
	if info, err := os.Stat(includeDir); err != nil || !info.IsDir() {
		return "", nil, nil, &CLIError{Kind: CLIErrIncludeDirInvalid, Path: includeDir}
	}
	// Retain parent components verbatim (matching Rust PathBuf::join in cli.rs:433-446),
	// so symlinked SDK roots resolve the same way as upstream.
	macosSDKRoot := util.PrefixPath(args.SDKRoot, "../../../../MacOSX.platform/Developer/SDKs/MacOSX.sdk")
	if info, err := os.Stat(macosSDKRoot); err != nil || !info.IsDir() {
		return "", nil, nil, &CLIError{Kind: CLIErrMacosSdkRootInvalid, Path: macosSDKRoot}
	}
	macosIsysroot := fmt.Sprintf("-isysroot %s", macosSDKRoot)
	libraryPath := fmt.Sprintf("%s/usr/lib", macosSDKRoot)
	hostEnv := map[string]string{
		"MAC_FLAGS":                             macosIsysroot,
		"CFLAGS_x86_64_apple_darwin":            macosIsysroot,
		"CXXFLAGS_x86_64_apple_darwin":          macosIsysroot,
		"OBJC_INCLUDE_PATH_x86_64_apple_darwin": includeDir,
		"RUST_BACKTRACE":                        "1",
		"FRAMEWORK_SEARCH_PATHS":                args.FrameworkSearchPaths,
		"GCC_PREPROCESSOR_DEFINITIONS":          args.GCCPreprocessorDefinitions,
		"HEADER_SEARCH_PATHS":                   args.HeaderSearchPaths,
	}

	isysroot := fmt.Sprintf("-isysroot %s", args.SDKRoot)
	simulator := strings.Contains(args.Platform, "Simulator")
	if !simulator {
		for _, a := range args.Arches {
			if a == "Simulator" {
				simulator = true
				break
			}
		}
	}
	arches := args.Arches
	if simulator {
		if goarch == "arm64" {
			arches = []string{"arm64"}
		} else {
			arches = []string{"x86_64"}
		}
	}

	envs := make([]map[string]string, 0, len(arches))
	for _, arch := range arches {
		ccTriple, _, err := XcodeScriptTargetTriple(arch, simulator)
		if err != nil {
			return "", nil, nil, err
		}
		targetEnv := make(map[string]string, len(hostEnv)+4)
		for k, v := range hostEnv {
			targetEnv[k] = v
		}
		// Upstream quirk preserved: both cflags and cxxflags format `CFLAGS_{triple}`.
		cflagsKey := fmt.Sprintf("CFLAGS_%s", ccTriple)
		cxxflagsKey := fmt.Sprintf("CFLAGS_%s", ccTriple)
		targetEnv[cflagsKey] = isysroot
		targetEnv[cxxflagsKey] = isysroot
		targetEnv[fmt.Sprintf("OBJC_INCLUDE_PATH_%s", ccTriple)] = includeDir
		if MacOSFromPlatform(args.Platform) {
			targetEnv["LIBRARY_PATH"] = libraryPath
		}
		envs = append(envs, targetEnv)
	}
	return macosSDKRoot, arches, envs, nil
}

// RunXcodeScript mirrors Command::XcodeScript. Explicitly retired because it
// compiles a Rust staticlib (.a) via `cargo build` and copies it from `../../target/`.
func RunXcodeScript() error {
	return &CLIError{
		Kind: CLIErrCompileLibFailed,
		Cause: &CompileLibError{
			Retired: &deps.RetiredError{
				Step:   "xcode-script (cargo build staticlib)",
				Reason: "invokes cargo build from an Xcode build phase and copies ../../target/<triple>/<profile>/lib<name>.a; a Go project compiles its Go archive/library from the build phase instead",
			},
		},
	}
}

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/build.rs (plus the
// build-setup checks from src/build.rs:150-275 and open_and_wait /
// configure_cargo notes from src/mobile/android/mod.rs).
//
// Explicit Go adaptations:
//   - Rust target installation (`rustup target add`) is retired.
//   - `configure_cargo` and `first_target.build` are replaced by Go
//     `go build -buildmode=c-shared` invocations per Go ABI target using
//     GoBuildEnvForTarget (GOOS=android, GOARCH, mobile cgo, CGO_LDFLAGS
//     with -Wl,-z,max-page-size=16384) and NDK clang CC scoped strictly to the
//     Go build subprocess. Supported Go ABIs are aarch64 (arm64-v8a) and x86_64.
//   - `open_and_wait` invokes the injectable OpenAndroidStudio callback and
//     returns instead of sleeping for 24 hours in an infinite loop.
//   - Not connected to cmd/gouri (later integration slice).

// Package android applies one signing policy per RunBuild. Snapshot process and
// supplied environment values before parsing overlays, including overridden
// values. SigningEnv declares credentials by default, except known aliases,
// keystore paths and Go cross-build settings. Check caller arguments, options and file inputs before handoff.
// Generated paths, template text and JSON field names are not credentials.
// Remove only named signing variables from hooks and Go, never value matches.
// Capture subprocess output and filter it, callbacks and errors before release.
// Only Gradle receives signing variables. The policy matches nonempty literal
// values and their JSON spellings, including short values. A short match may
// refuse an unrelated build or suppress a whole diagnostic. This cannot detect
// arbitrary transformations or fragments split across separate outputs, or
// control files and logs written independently by external programs.
package android

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// BuildOptions mirrors tauri-cli 2.12.6 src/mobile/android/build.rs::Options.
type BuildOptions struct {
	Debug                   bool
	Targets                 []string
	Features                []string
	Config                  []string
	SplitPerABI             bool
	APK                     bool
	AAB                     bool
	SkipBundle              bool
	Open                    bool
	CI                      bool
	Args                    []string
	IgnoreVersionMismatches bool
	TargetDevice            *taurimobile.TargetDevice
}

// RootBuildOptions mirrors the subset of crate::build::Options created by
// From<android::build::Options> for crate::build::Options.
type RootBuildOptions struct {
	Debug                   bool
	Target                  string
	Features                []string
	Config                  []string
	Args                    []string
	CI                      bool
	IgnoreVersionMismatches bool
}

// ToRootBuildOptions mirrors impl From<Options> for BuildOptions in build.rs.
func (o BuildOptions) ToRootBuildOptions() RootBuildOptions {
	return RootBuildOptions{
		Debug:                   o.Debug,
		Features:                append([]string(nil), o.Features...),
		Config:                  append([]string(nil), o.Config...),
		Args:                    append([]string(nil), o.Args...),
		CI:                      o.CI,
		IgnoreVersionMismatches: o.IgnoreVersionMismatches,
	}
}

// ParseBuildArgs parses CLI arguments for `android build` matching clap's
// definitions in src/mobile/android/build.rs. lookupEnv supplies the CI default.
func ParseBuildArgs(args []string, lookupEnv func(string) (string, bool)) (parsed BuildOptions, resultErr error) {
	policy := newSigningPolicy(BuildDeps{})
	defer func() { resultErr = policy.clean(resultErr) }()
	var opts BuildOptions
	// Expand stacked short booleans and let a value-taking option consume
	// the remainder. Everything after -- is passed through literally.
	var expanded []string
	for i, arg := range args {
		if arg == "--" {
			expanded = append(expanded, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 {
			for tail := arg[1:]; len(tail) > 0; {
				flag := tail[:1]
				tail = tail[1:]
				switch flag {
				case "d", "o":
					expanded = append(expanded, "-"+flag)
				case "f", "t", "c":
					if tail == "" {
						expanded = append(expanded, "-"+flag)
					} else {
						expanded = append(expanded, "--"+map[string]string{"t": "target", "f": "features", "c": "config"}[flag]+"="+strings.TrimPrefix(tail, "="))
					}
					tail = ""
				default:
					return BuildOptions{}, errors.New("unexpected short option")
				}
			}
		} else {
			expanded = append(expanded, arg)
		}
	}
	args = expanded
	possibleTargets := cmandroid.NameList()
	validTarget := func(name string) bool {
		_, ok := cmandroid.ForName(name)
		return ok
	}

	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Args = append(opts.Args, args[i+1:]...)
			break
		}
		if arg == "-d" {
			arg = "--debug"
		} else if arg == "-o" {
			arg = "--open"
		}
		switch arg {
		case "--debug", "--open", "--ci", "--aab", "--apk", "--split-per-abi", "--ignore-version-mismatches":
			if seen[arg] {
				return BuildOptions{}, fmt.Errorf("duplicate option %s", arg)
			}
			seen[arg] = true
		}
		switch {
		case arg == "-d" || arg == "--debug":
			opts.Debug = true
		case arg == "--split-per-abi":
			opts.SplitPerABI = true
		case arg == "--apk":
			opts.APK = true
		case arg == "--aab":
			opts.AAB = true
		case arg == "-o" || arg == "--open":
			opts.Open = true
		case arg == "--ci":
			opts.CI = true
		case arg == "--ignore-version-mismatches":
			opts.IgnoreVersionMismatches = true
		case arg == "-t" || arg == "--target":
			// num_args(0..), repeatable, stops at next flag or "--".
			if opts.Targets == nil {
				opts.Targets = []string{}
			}
			for i+1 < len(args) && (!strings.HasPrefix(args[i+1], "-") || args[i+1] == "-") {
				i++
				if !validTarget(args[i]) {
					return BuildOptions{}, fmt.Errorf("Target %s is invalid; the possible targets are %s", args[i], strings.Join(possibleTargets, ","))
				}
				opts.Targets = append(opts.Targets, args[i])
			}
		case strings.HasPrefix(arg, "--target="):
			val := strings.TrimPrefix(arg, "--target=")
			if !validTarget(val) {
				return BuildOptions{}, fmt.Errorf("Target %s is invalid; the possible targets are %s", val, strings.Join(possibleTargets, ","))
			}
			opts.Targets = append(opts.Targets, val)
		case arg == "-f" || arg == "--features":
			for i+1 < len(args) && (!strings.HasPrefix(args[i+1], "-") || args[i+1] == "-") {
				i++
				opts.Features = append(opts.Features, strings.Split(args[i], ",")...)
			}
		case strings.HasPrefix(arg, "--features="):
			opts.Features = append(opts.Features, strings.Split(strings.TrimPrefix(arg, "--features="), ",")...)
		case arg == "-c" || arg == "--config":
			if i+1 >= len(args) || (strings.HasPrefix(args[i+1], "-") && args[i+1] != "-") {
				return BuildOptions{}, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case strings.HasPrefix(arg, "--config="):
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
		default:
			return BuildOptions{}, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	if !opts.CI && lookupEnv != nil {
		if v, ok := lookupEnv("CI"); ok {
			switch v {
			case "true":
				opts.CI = true
			case "false":
			default:
				return BuildOptions{}, errors.New("invalid CI value: expected true or false")
			}
		}
	}
	return opts, nil
}

// ResolveBuildTargets resolves requested Android targets into Go-supported
// cmandroid.Target values. Empty input returns SupportedGoTargets (aarch64, x86_64).
// Invalid names use the exact upstream error message; Rust-only ABIs (armv7, i686)
// return an explicit Go-support error.
func ResolveBuildTargets(requested []string) ([]cmandroid.Target, error) {
	if len(requested) == 0 {
		return SupportedGoTargets(), nil
	}
	possible := strings.Join(cmandroid.NameList(), ",")
	out := make([]cmandroid.Target, 0, len(requested))
	for _, name := range requested {
		t, ok := cmandroid.ForName(name)
		if !ok {
			return nil, fmt.Errorf("Target %s is invalid; the possible targets are %s", name, possible)
		}
		if _, err := GoArchForTarget(t.Key); err != nil {
			return nil, fmt.Errorf("target %s (%s) is not supported by Go Android builds; supported targets are aarch64,x86_64", t.Key, t.ABI)
		}
		out = append(out, t)
	}
	return out, nil
}

// BuildDirs holds the Tauri and frontend project directories (crate::helpers::app_paths::Dirs).
type BuildDirs struct {
	Tauri    string
	Frontend string
}

// BuildConfigMeta carries the Tauri configuration metadata needed by android build.
type BuildConfigMeta struct {
	TauriConfig            TauriConfig
	Identifier             string
	BundleIdentifierSource string
	ProductName            string
	BeforeBuildCommand     []string // fragments of a shell script, joined with spaces
	BeforeBuildCWD         string
	BuildFeatures          []string
	FrontendDistDir        string
	RawConfigJSON          []byte
}

// BuildDeps injects external runners, SDK/NDK lookup, locking, options server,
// resource resolution, and logging so tests compare exact call order, argv, dir,
// and env without executing real tools or mutating global state.
type BuildDeps struct {
	Runner                  util.Runner
	EnvOpts                 EnvOpts
	Resources               ResourceResolver
	AcquireLock             func(lockPath string) (func(), error)
	WriteOptions            func(target taurimobile.Target, tauriDir string, opts taurimobile.CliOptions) (func(), error)
	CheckMismatchedPackages func(frontendDir, tauriDir string) error
	OpenAndroidStudio       func(cfg *cmandroid.Config, env *cmandroid.Env) error
	LogFinished             func(outputs []string, kind string)
	Stat                    func(string) (os.FileInfo, error)
	Exists                  func(string) bool
	ReadDir                 func(string) ([]os.DirEntry, error)
	GoBin                   string
	GoSrcDir                string
	HostGOOS                string
	HostGOARCH              string
	Environ                 []string
	SigningEnv              map[string]string
	OutDir                  string
	PlatformVersion         string
	ReadFile                func(string) ([]byte, error)
	ParseExtra              func(string, []byte) ([]byte, error)
	Info                    func(string)
	Warn                    func(string)
	Error                   func(string)
}

// BuiltApplication mirrors crate::mobile::android::build::BuiltApplication.
type BuiltApplication struct {
	Config     *cmandroid.Config
	APKOutputs []string
	AABOutputs []string
	Targets    []cmandroid.Target
	Profile    cm.Profile
}

// SetupAndroidBuild translates the Android-relevant checks and beforeBuildCommand
// hook from tauri-cli 2.12.6 src/build.rs::setup (lines 150-275).
func SetupAndroidBuild(opts BuildOptions, dirs BuildDirs, meta BuildConfigMeta, deps BuildDeps) error {
	policy := newSigningPolicy(deps)
	deps = policy.callbacks(deps)
	if deps.Runner != nil {
		deps.Runner = policy.protect(deps, false)
	}
	return policy.clean(setupAndroidBuild(opts, dirs, meta, deps))
}

func setupAndroidBuild(opts BuildOptions, dirs BuildDirs, meta BuildConfigMeta, deps BuildDeps) error {
	info, warn, errLog := deps.Info, deps.Warn, deps.Error
	stat := deps.Stat
	if stat == nil {
		stat = os.Stat
	}

	if info != nil {
		info("Looking up installed tauri packages to check mismatched versions...")
	}
	if deps.CheckMismatchedPackages != nil {
		if err := deps.CheckMismatchedPackages(dirs.Frontend, dirs.Tauri); err != nil {
			if opts.IgnoreVersionMismatches {
				if errLog != nil {
					errLog(err.Error())
				}
			} else {
				return err
			}
		}
	}

	source := meta.BundleIdentifierSource
	if source == "" {
		source = "tauri.conf.json"
	}

	if meta.Identifier == "com.tauri.dev" {
		return fmt.Errorf(
			"You must change the bundle identifier in `%s identifier`. The default value `com.tauri.dev` is not allowed as it must be unique across applications.",
			source,
		)
	}
	for _, ch := range meta.Identifier {
		isAlphaNum := unicode.IsLetter(ch) || unicode.IsNumber(ch) || unicode.Is(unicode.Other_Alphabetic, ch)
		if !isAlphaNum && ch != '-' && ch != '.' {
			return fmt.Errorf(
				"The bundle identifier %q set in `%q identifier`. The bundle identifier string must contain only alphanumeric characters (A-Z, a-z, and 0-9), hyphens (-), and periods (.).",
				meta.Identifier,
				source,
			)
		}
	}
	if strings.HasSuffix(meta.Identifier, ".app") && warn != nil {
		warn(fmt.Sprintf(
			"The bundle identifier %q set in `%q identifier` ends with `.app`. This is not recommended because it conflicts with the application bundle extension on macOS.",
			meta.Identifier,
			source,
		))
	}
	if meta.ProductName == "tauri-app" && warn != nil {
		warn("The `productName` is still set to the default value `tauri-app`, it must be unique across applications since it is written into install paths and platform metadata that are expected to be unique to your application, like the Windows installer upgrade code.")
	}

	if script := strings.Join(meta.BeforeBuildCommand, " "); script != "" {
		if deps.Runner == nil {
			return errors.New("android build: Runner is required to execute beforeBuildCommand")
		}
		targets, err := ResolveBuildTargets(opts.Targets)
		if err != nil {
			return err
		}
		cwd := meta.BeforeBuildCWD
		if cwd == "" {
			cwd = dirs.Frontend
		} else if !filepath.IsAbs(cwd) {
			cwd = filepath.Join(dirs.Tauri, cwd)
		}
		host := deps.HostGOOS
		if host == "" {
			host = deps.EnvOpts.GOOS
		}
		if host == "" {
			host = runtime.GOOS
		}
		if info != nil {
			info("Running beforeBuildCommand " + script)
		}
		cmd := helpers.HookCommand(host, script, cwd, targets[0].Triple, deps.PlatformVersion, opts.Debug)
		if _, err := util.RunCommand(deps.Runner, cmd); err != nil {
			return fmt.Errorf("beforeBuildCommand failed: %w", err)
		}
	}

	if meta.FrontendDistDir != "" {
		if _, err := stat(meta.FrontendDistDir); err != nil {
			return fmt.Errorf(
				"Unable to find your web assets, did you forget to build your web app? Your frontendDist is set to %q (which is `%s`).",
				meta.FrontendDistDir,
				meta.FrontendDistDir,
			)
		}
		dist := meta.FrontendDistDir
		if real, err := filepath.EvalSymlinks(dist); err == nil {
			dist = real
		} else if deps.Stat == nil {
			return fmt.Errorf("failed to canonicalize path: %w", err)
		}
		if filepath.Base(filepath.Clean(dist)) == "src-tauri" {
			return errors.New("The configured frontendDist is the `src-tauri` folder. Please isolate your web assets on a separate folder and update `tauri.conf.json > build > frontendDist`.")
		}
		var badFolders []string
		target := deps.OutDir
		if target == "" {
			target = filepath.Join(dirs.Tauri, "target")
		}
		for i, a := range opts.Args {
			if a == "--target-dir" && i+1 < len(opts.Args) {
				target = opts.Args[i+1]
				break
			}
			if v, ok := strings.CutPrefix(a, "--target-dir="); ok {
				target = v
				break
			}
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dirs.Tauri, target)
		}
		if real, err := filepath.EvalSymlinks(target); err == nil {
			target = real
		}
		if rel, err := filepath.Rel(dist, target); err == nil && rel != "." && filepath.IsLocal(rel) {
			badFolders = append(badFolders, rel)
		}
		for _, folder := range []string{"node_modules", "src-tauri"} {
			if fi, err := stat(filepath.Join(dist, folder)); err == nil && fi != nil && fi.IsDir() {
				badFolders = append(badFolders, folder)
			}
		}

		if len(badFolders) > 0 {
			noun := "folder"
			if len(badFolders) != 1 {
				noun = "folders"
			}
			for i, name := range badFolders {
				badFolders[i] = fmt.Sprintf("%q", name)
			}
			return fmt.Errorf(
				"The configured frontendDist includes the `[%s]` %s. Please isolate your web assets on a separate folder and update `tauri.conf.json > build > frontendDist`.",
				strings.Join(badFolders, ", "),
				noun,
			)
		}
	}

	return nil
}

// NDKClangPath computes the NDK clang wrapper path for the given target and API level.
func NDKClangPath(ndkHome string, target cmandroid.Target, minSDK uint32, hostGOOS, hostGOARCH string) string {
	_ = hostGOARCH
	var prebuiltHost string
	var ext string
	switch hostGOOS {
	case "darwin":
		prebuiltHost = "darwin-x86_64"
	case "windows":
		prebuiltHost = "windows-x86_64"
		ext = ".cmd"
	default:
		prebuiltHost = "linux-x86_64"
	}
	clangTriple := target.Triple
	if clangTriple == "arm-linux-androideabi" {
		clangTriple = "armv7a-linux-androideabi"
	}
	name := fmt.Sprintf("%s%d-clang%s", clangTriple, minSDK, ext)
	if hostGOOS == "windows" {
		return joinWinPath(ndkHome, "toolchains", "llvm", "prebuilt", prebuiltHost, "bin", name)
	}
	return joinUnixPath(ndkHome, "toolchains", "llvm", "prebuilt", prebuiltHost, "bin", name)
}

func joinUnixPath(parts ...string) string {
	var clean []string
	for i, p := range parts {
		if p == "" {
			continue
		}
		if i > 0 {
			p = strings.TrimLeft(p, "/")
		}
		if i < len(parts)-1 {
			p = strings.TrimRight(p, "/")
		}
		if p != "" {
			clean = append(clean, p)
		}
	}
	return strings.Join(clean, "/")
}

func joinWinPath(parts ...string) string {
	var clean []string
	for i, p := range parts {
		if p == "" {
			continue
		}
		if i > 0 {
			p = strings.TrimLeft(p, `\/`)
		}
		if i < len(parts)-1 {
			p = strings.TrimRight(p, `\/`)
		}
		if p != "" {
			clean = append(clean, p)
		}
	}
	return strings.Join(clean, `\`)
}

// GoBuildCommand builds the `go build -buildmode=c-shared` subprocess command
// for a single Go Android ABI target. Cross-compile env vars and CC are scoped
// strictly to this subprocess command.
func GoBuildCommand(
	goBin string,
	srcDir string,
	outPath string,
	target cmandroid.Target,
	minSDK uint32,
	profile cm.Profile,
	features []string,
	extraArgs []string,
	ndkHome string,
	existingCgoLdflags string,
	hostGOOS string,
	hostGOARCH string,
) (util.Command, error) {
	if goBin == "" {
		goBin = "go"
	}
	env, err := GoBuildEnvForTarget(target.Key, existingCgoLdflags)
	if err != nil {
		return util.Command{}, err
	}
	env["CC"] = NDKClangPath(ndkHome, target, minSDK, hostGOOS, hostGOARCH)

	args := []string{"build", "-buildmode=c-shared"}
	if len(features) > 0 {
		args = append(args, "-tags", strings.Join(features, ","))
	}
	if profile == cm.ProfileRelease {
		args = append(args, "-trimpath")
	}
	args = append(args, "-o", outPath)
	args = append(args, extraArgs...)
	args = append(args, ".")

	return util.Command{
		Program: goBin,
		Args:    args,
		Dir:     srcDir,
		Env:     env,
	}, nil
}

// Enumerate only signing credentials. LookupEnv cannot enumerate its keys.
var signingCredentials = []string{
	"ANDROID_KEY_PASSWORD", "ANDROID_KEYSTORE_PASSWORD", "ANDROID_STORE_PASSWORD", "ANDROID_SIGNING_KEY_PASSWORD", "ANDROID_SIGNING_STORE_PASSWORD", "ANDROID_SIGNING_KEY", "ANDROID_KEYSTORE_BASE64", "ANDROID_KEY_BASE64", "ANDROID_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD", "TAURI_SIGNING_PASSWORD", "KEY_PASSWORD", "STORE_PASSWORD", "KEYSTORE_PASSWORD", "SIGNING_KEY",
}

func IsSigningSecretKey(name string) bool {
	for _, key := range signingCredentials {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

func signingMetadata(name string) bool {
	switch strings.ToUpper(name) {
	case "ANDROID_KEY_ALIAS", "ANDROID_KEYSTORE", "ANDROID_KEYSTORE_PATH", "ANDROID_KEYSTORE_FILE", "ANDROID_SIGNING_KEY_ALIAS", "ANDROID_SIGNING_STORE_FILE", "KEY_ALIAS", "KEYSTORE_PATH", "STORE_FILE":
		return true
	}
	return false
}

func signingVariable(name string) bool {
	return signingMetadata(name) || IsSigningSecretKey(name)
}

func FormatFinished(outputs []string, kind string) string {
	if len(outputs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range outputs {
		fmt.Fprintf(&b, "        %s\n", p)
	}
	plural := ""
	if len(outputs) != 1 {
		plural = "s"
	}
	return fmt.Sprintf("Finished %d %s%s at:\n%s", len(outputs), kind, plural, b.String())
}

// RunBuild translates tauri-cli 2.12.6 src/mobile/android/build.rs::run and run_build.
// All external commands go through deps.Runner; no global process environment or
// working directory is mutated.
func RunBuild(
	opts BuildOptions,
	noiseLevel cm.NoiseLevel,
	dirs BuildDirs,
	meta BuildConfigMeta,
	deps BuildDeps,
) (built *BuiltApplication, resultErr error) {
	policy := newSigningPolicy(deps)
	defer func() { resultErr = policy.clean(resultErr) }()
	deps = policy.callbacks(deps)
	if deps.Runner == nil {
		return nil, errors.New("android build: nil Runner")
	}
	hostGOOS := deps.HostGOOS
	if hostGOOS == "" {
		hostGOOS = deps.EnvOpts.GOOS
	}
	if hostGOOS == "" {
		hostGOOS = runtime.GOOS
	}
	hostGOARCH := deps.HostGOARCH
	if hostGOARCH == "" {
		hostGOARCH = deps.EnvOpts.GOARCH
	}
	if hostGOARCH == "" {
		hostGOARCH = runtime.GOARCH
	}

	safeInfo, safeWarn, safeErr := deps.Info, deps.Warn, deps.Error
	gradleRunner := policy.protect(deps, true)
	deps.Runner = policy.protect(deps, false)
	deps.HostGOOS = hostGOOS
	configs, err := applyBuildConfig(&meta, opts, dirs, deps)
	if err != nil {
		return nil, err
	}
	opts.Features = append(append([]string{}, opts.Features...), meta.BuildFeatures...)
	if err := policy.checkArgs(opts.Args...); err != nil {
		return nil, err
	}
	if err := policy.checkArgs(opts.Features...); err != nil {
		return nil, err
	}

	// 1. Strip WRY_*CLASS_EXTENSION / WRY_*CLASS_INIT without mutating globals.

	envOpts := deps.EnvOpts
	if envOpts.GOOS == "" {
		envOpts.GOOS = hostGOOS
	}
	if envOpts.GOARCH == "" {
		envOpts.GOARCH = hostGOARCH
	}
	if envOpts.LookupEnv == nil {
		envMap := policy.host
		envOpts.LookupEnv = func(k string) (string, bool) {
			v, ok := envMap[k]
			if !ok && hostGOOS == "windows" {
				for key, val := range envMap {
					if strings.EqualFold(key, k) {
						return val, true
					}
				}
			}
			return v, ok
		}
	}
	envOpts.Info = safeInfo
	envOpts.Warn = safeWarn
	envOpts.Error = safeErr

	// 2. Resolve targets and validate Go ABI support.
	targets, err := ResolveBuildTargets(opts.Targets)
	if err != nil {
		return nil, err
	}

	// 3. Build app + config + metadata (dev=false).
	a, err := app.FromRaw(dirs.Tauri, app.Raw{
		Name:       meta.ProductName,
		Identifier: meta.Identifier,
	})
	if err != nil {
		return nil, err
	}
	cliOpts := &taurimobile.CliOptions{
		Dev: false, Config: configs,
		Features:     append([]string(nil), opts.Features...),
		Args:         append([]string(nil), opts.Args...),
		NoiseLevel:   noiseLevel,
		Vars:         map[string]string{},
		TargetDevice: opts.TargetDevice,
	}
	optionBytes, err := json.Marshal(cliOpts)
	if err != nil {
		return nil, err
	}
	if err := policy.checkJSON("IDE options", optionBytes); err != nil {
		return nil, err
	}
	cfgRes, err := GetConfig(a, &meta.TauriConfig, opts.Features, cliOpts, envOpts)
	if err != nil {
		return nil, err
	}
	cfg := cfgRes.Config

	profile := cm.ProfileRelease
	if opts.Debug {
		profile = cm.ProfileDebug
	}

	// 4. Ensure Android project is initialized.
	if err := taurimobile.EnsureInit(meta.Identifier, a, cfg.ProjectDir(), taurimobile.TargetAndroid, opts.CI, nil); err != nil {
		return nil, err
	}

	// 5. Discover and validate JAVA_HOME / ANDROID_HOME / NDK_HOME (>= r19).
	baseEnv, err := cm.NewEnvForOS(envOpts.LookupEnv, hostGOOS)
	if err != nil {
		return nil, err
	}
	aenv, overrides, err := ValidateEnv(opts.CI, baseEnv, envOpts)
	if err != nil {
		return nil, err
	}
	if len(overrides) > 0 {
		aenv.Base = aenv.Base.ExplicitEnvVars(overrides)
	}
	// Never leak GOOS=android / GOARCH / CGO_ENABLED / CGO_LDFLAGS into Gradle env.
	gradleEnv := sanitizeGradleEnv(aenv, deps.SigningEnv)

	// 6. Validate the exact generated bytes before any write.
	if err := generateTauriProperties(cfg, &meta.TauriConfig, false, policy); err != nil {
		return nil, err
	}

	// 7. Sync debug applicationIdSuffix.
	if err := syncDebugSuffix(cfg, &meta.TauriConfig, policy); err != nil {
		return nil, err
	}

	// 8. Run build setup checks (identifier, beforeBuildCommand, frontendDist).
	if err := setupAndroidBuild(opts, dirs, meta, deps); err != nil {
		return nil, err
	}

	// 9. Compile Go shared libraries for each target ABI (replacing configure_cargo +
	//    rustup target add + first_target.build). Cross-compile env vars and CC are
	//    scoped strictly to each `go build -buildmode=c-shared` subprocess.
	goSrcDir := deps.GoSrcDir
	if goSrcDir == "" {
		goSrcDir = dirs.Tauri
	}
	existingLdflags, _ := envOpts.LookupEnv("CGO_LDFLAGS")
	for _, target := range targets {
		soPath := jniLibOutputPath(cfg.ProjectDir(), target.ABI, cfg.SoName(), hostGOOS)
		cmd, err := GoBuildCommand(
			deps.GoBin,
			goSrcDir,
			soPath,
			target,
			cfg.MinSDKVersion(),
			profile,
			opts.Features,
			opts.Args,
			aenv.NDK.Home(),
			existingLdflags,
			hostGOOS,
			hostGOARCH,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to prepare Go Android build for %s: %w", target.Key, err)
		}
		if _, err := util.RunCommand(deps.Runner, cmd); err != nil {
			return nil, fmt.Errorf("failed to build Android app: %w", err)
		}
	}

	// 10. Default to both APK and AAB when neither SkipBundle, APK, nor AAB is set.
	if !(opts.SkipBundle || opts.APK || opts.AAB) {
		opts.APK = true
		opts.AAB = true
	}

	// 11. Acquire Android build lock.
	if deps.AcquireLock != nil {
		outDir := deps.OutDir
		if outDir == "" {
			outDir = dirs.Tauri
		}
		lockPath := filepath.Join(outDir, "lock.android")
		if err := policy.checkFile("lock.android", []byte(deps.OutDir)); err != nil {
			return nil, err
		}
		release, err := deps.AcquireLock(lockPath)
		if err != nil {
			return nil, err
		}
		if release != nil {
			defer release()
		}
	}

	// 12. Write IDE options handle.
	if deps.WriteOptions != nil {
		release, err := deps.WriteOptions(taurimobile.TargetAndroid, dirs.Tauri, *cliOpts)
		if err != nil {
			return nil, err
		}
		if release != nil {
			defer release()
		}
	}

	// 13. Inject tauri.conf.json and resources, verifying no signing secrets leaked.
	if err := injectResources(cfg, &meta.TauriConfig, meta.RawConfigJSON, deps.Resources, policy); err != nil {
		return nil, err
	}

	// 14. Build APK and/or AAB via GradlewCommand.
	exists := deps.Exists
	if exists == nil {
		exists = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}

	var apkOutputs, aabOutputs []string
	if opts.APK {
		apkOutputs, err = cmandroid.BuildAPK(gradleRunner, cfg, gradleEnv, noiseLevel, profile, targets, opts.SplitPerABI, exists, hostGOOS)
		if err != nil {
			return nil, fmt.Errorf("failed to build APK: %w", err)
		}
	}
	if opts.AAB {
		aabOutputs, err = cmandroid.BuildAAB(gradleRunner, cfg, gradleEnv, noiseLevel, profile, targets, opts.SplitPerABI, exists, hostGOOS)
		if err != nil {
			return nil, fmt.Errorf("failed to build AAB: %w", err)
		}
	}

	logFinished := deps.LogFinished
	if logFinished == nil {
		logFinished = func(outputs []string, kind string) {
			if msg := FormatFinished(outputs, kind); msg != "" {
				safeInfo(msg)
			}
		}
	}
	if len(apkOutputs) > 0 {
		redacted := make([]string, len(apkOutputs))
		for i, p := range apkOutputs {
			redacted[i] = policy.redact(p)
		}
		logFinished(redacted, "APK")
	}
	if len(aabOutputs) > 0 {
		redacted := make([]string, len(aabOutputs))
		for i, p := range aabOutputs {
			redacted[i] = policy.redact(p)
		}
		logFinished(redacted, "AAB")
	}

	// 15. Optional Android Studio launch (no infinite 24h sleep in Go).
	if opts.Open && deps.OpenAndroidStudio != nil {
		safeInfo("Opening Android Studio")
		if err := deps.OpenAndroidStudio(cfg, sanitizeGradleEnv(aenv, nil)); err != nil {
			safeErr(err.Error())
		}
	}

	return &BuiltApplication{
		Config:     cfg,
		APKOutputs: apkOutputs,
		AABOutputs: aabOutputs,
		Targets:    targets,
		Profile:    profile,
	}, nil
}

func jniLibOutputPath(projectDir, abi, soName, hostGOOS string) string {
	if hostGOOS == "windows" {
		return joinWinPath(projectDir, "app", "src", "main", "jniLibs", abi, soName)
	}
	return joinUnixPath(projectDir, "app", "src", "main", "jniLibs", abi, soName)
}

func sanitizeGradleEnv(aenv *cmandroid.Env, signingEnv map[string]string) *cmandroid.Env {
	cp := *aenv
	// Ensure Go cross-compile variables never reach Gradle or host tools spawned by Gradle.
	base := new(cm.Env).ExplicitEnvVars(nil)
	for _, vars := range []map[string]string{aenv.ExplicitEnv(), signingEnv} {
		for k, v := range vars {
			if !crossVariable(k) {
				base.InsertEnvVar(k, v)
			}
		}
	}
	cp.Base = base
	return &cp
}

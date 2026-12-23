// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/mod.rs.
//
// Partially translated in slice C2 and extended in slice C4 (dev/run device prompting):
//   - Commands::{Dev,Build,Run,AndroidStudioScript} (in dev.go, build.go, run.go, android_studio_script.go)
//   - adb_device_prompt, emulator_prompt, device_prompt, restart_emulator,
//     detect_target_ok (slice C4)
// Not translated / retired:
//   - download_cmdline_tools and interactive sdkmanager installation prompts
//     (retired for Go CLI; callers install SDK/NDK externally or pass CI mode)
//   - configure_cargo (Rust/Cargo-only; replaced by GoBuildEnvForTarget with
//     16 KiB ELF alignment via -Wl,-z,max-page-size=16384)
//   - Not connected to cmd/gouri (later integration slice).

package android

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/sublimefuzzy"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

const (
	// NDKVersion mirrors NDK_VERSION in tauri-cli 2.12.6 src/mobile/android/mod.rs.
	NDKVersion = "29.0.13846066"
	// SDKVersion mirrors SDK_VERSION in tauri-cli 2.12.6 src/mobile/android/mod.rs.
	SDKVersion = 37

	// PageSize16KLDFlag enforces 16 KiB ELF PT_LOAD alignment on both supported Android ABIs.
	PageSize16KLDFlag = "-Wl,-z,max-page-size=16384"

	maxVersionCode = uint64(2100000000)
)

// CmdlineToolsURLForOS mirrors CMDLINE_TOOLS_URL per target OS.
func CmdlineToolsURLForOS(goos string) string {
	switch goos {
	case "darwin":
		return "https://dl.google.com/android/repository/commandlinetools-mac-13114758_latest.zip"
	case "linux":
		return "https://dl.google.com/android/repository/commandlinetools-linux-13114758_latest.zip"
	case "windows":
		return "https://dl.google.com/android/repository/commandlinetools-win-13114758_latest.zip"
	default:
		return ""
	}
}

// SupportedGoTargets returns the two Android targets supported by the Go build
// hooks with 16 KiB ELF page alignment (arm64-v8a and x86_64).
func SupportedGoTargets() []cmandroid.Target {
	var out []cmandroid.Target
	for _, key := range []string{"aarch64", "x86_64"} {
		if t, ok := cmandroid.ForName(key); ok {
			out = append(out, t)
		}
	}
	return out
}

// GoArchForTarget maps an Android target key or triple to its Go GOARCH value.
func GoArchForTarget(target string) (string, error) {
	switch target {
	case "aarch64", "aarch64-linux-android":
		return "arm64", nil
	case "x86_64", "x86_64-linux-android":
		return "amd64", nil
	default:
		return "", fmt.Errorf("unsupported Go Android target %q (supported: aarch64/arm64-v8a, x86_64)", target)
	}
}

// GoBuildEnvForTarget returns the Go cross-compile environment overrides for the
// given Android target, always preserving existing CGO_LDFLAGS and ensuring
// -Wl,-z,max-page-size=16384 for 16 KiB page alignment.
// Callers (the android build / android-studio-script CLI command, slices C4/C6)
// must apply these variables only to the `go build -buildmode=c-shared`
// subprocess — never to the CLI process itself or host tools — and must also
// set CC to $NDK_HOME/toolchains/llvm/prebuilt/<host>/bin/<triple><minSdk>-clang.
func GoBuildEnvForTarget(target, existingCgoLdflags string) (map[string]string, error) {
	goarch, err := GoArchForTarget(target)
	if err != nil {
		return nil, err
	}
	ldflags := existingCgoLdflags
	if !containsFlag(ldflags, PageSize16KLDFlag) {
		if strings.TrimSpace(ldflags) == "" {
			ldflags = PageSize16KLDFlag
		} else {
			ldflags = ldflags + " " + PageSize16KLDFlag
		}
	}
	return map[string]string{
		"GOOS":        "android",
		"GOARCH":      goarch,
		"CGO_ENABLED": "1",
		"CGO_LDFLAGS": ldflags,
	}, nil
}

func containsFlag(flags, target string) bool {
	for _, f := range strings.Fields(flags) {
		if f == target {
			return true
		}
	}
	return false
}

// BundleResources mirrors crate::helpers::config::BundleResources.
type BundleResources struct {
	List []string
	Map  map[string]string
}

// AndroidBundleConfig mirrors the Android subset of tauri_utils::config::AndroidConfig.
type AndroidBundleConfig struct {
	MinSDKVersion            uint32
	VersionCode              *uint32
	AutoIncrementVersionCode bool
	DebugApplicationIDSuffix *string
}

// BundleConfig mirrors the subset of tauri_utils::config::BundleConfig used by android init.
type BundleConfig struct {
	Android   AndroidBundleConfig
	Resources *BundleResources
}

// TauriConfig mirrors the subset of crate::helpers::config::Config used by
// src/mobile/android/mod.rs.
type TauriConfig struct {
	Version *string
	Bundle  BundleConfig
}

// EnvOpts injects OS, environment, filesystem, and logging hooks so GetConfig
// and EnsureEnv never mutate global process state.
type EnvOpts struct {
	LookupEnv func(string) (string, bool)
	Stat      func(string) (os.FileInfo, error)
	ReadDir   func(string) ([]os.DirEntry, error)
	LookPath  func(string) (string, error)
	Mkdir     func(string, os.FileMode) error
	HomeDir   func() (string, error)
	LocalData func() (string, error)
	ReadFile  func(string) ([]byte, error)
	EvalLinks func(string) (string, error)
	MacJava   func() (string, bool)
	ReadVer   func(string) (cmandroid.Revision, error)
	Info      func(string)
	Warn      func(string)
	Error     func(string)
	GOOS      string
	GOARCH    string
}

func (o EnvOpts) withDefaults() EnvOpts {
	if o.LookupEnv == nil {
		o.LookupEnv = os.LookupEnv
	}
	if o.Stat == nil {
		o.Stat = os.Stat
	}
	if o.ReadDir == nil {
		o.ReadDir = os.ReadDir
	}
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.Mkdir == nil {
		o.Mkdir = os.Mkdir
	}
	if o.HomeDir == nil {
		o.HomeDir = os.UserHomeDir
	}
	if o.LocalData == nil {
		o.LocalData = defaultLocalDataDir
	}
	if o.ReadFile == nil {
		o.ReadFile = os.ReadFile
	}
	if o.EvalLinks == nil {
		o.EvalLinks = filepath.EvalSymlinks
	}
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.GOARCH == "" {
		o.GOARCH = runtime.GOARCH
	}
	return o
}

func defaultLocalDataDir() (string, error) {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "AppData", "Local"), nil
}

func pathExists(o EnvOpts, p string) bool {
	_, err := o.Stat(p)
	return err == nil
}

func pathIsDir(o EnvOpts, p string) bool {
	info, err := o.Stat(p)
	return err == nil && info.IsDir()
}

func pathIsFile(o EnvOpts, p string) bool {
	info, err := o.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// GetConfigResult carries the config, metadata, and environment variables
// produced by GetConfig without mutating global process state.
type GetConfigResult struct {
	Config   *cmandroid.Config
	Metadata cmandroid.Metadata
	Env      map[string]string
	Warning  string
}

// GetConfig translates tauri-cli 2.12.6 src/mobile/android/mod.rs::get_config.
// Instead of calling set_var/exit(1), it returns the computed env map and any error.
func GetConfig(
	a *app.App,
	tauriCfg *TauriConfig,
	features []string,
	cliOptions *taurimobile.CliOptions,
	opts EnvOpts,
) (*GetConfigResult, error) {
	o := opts.withDefaults()
	var optsCopy taurimobile.CliOptions
	if cliOptions != nil {
		optsCopy = *cliOptions
		optsCopy.Features = append([]string(nil), cliOptions.Features...)
		optsCopy.Args = append([]string(nil), cliOptions.Args...)
	}
	optsCopy.Features = append(optsCopy.Features, features...)

	var filter cm.FilterLevel
	switch optsCopy.NoiseLevel {
	case cm.NoiseLevelPolite:
		filter = cm.FilterLevelInfo
	case cm.NoiseLevelLoudAndProud:
		filter = cm.FilterLevelDebug
	case cm.NoiseLevelFranklyQuitePedantic:
		filter = cm.FilterLevelVerbose
	default:
		filter = cm.FilterLevelInfo
	}

	minSDK := tauriCfg.Bundle.Android.MinSDKVersion
	raw := &cmandroid.Raw{
		Features: append([]string(nil), optsCopy.Features...),
		LogcatFilterSpecs: []string{
			"RustStdoutStderr",
			"*:" + filter.Logcat(),
		},
		MinSDKVersion: &minSDK,
	}
	cfg, err := cmandroid.FromRaw(a, raw)
	if err != nil {
		return nil, err
	}

	meta := cmandroid.Metadata{
		Supported: true,
		CargoArgs: optsCopy.Args,
		Features:  optsCopy.Features,
	}

	envMap := map[string]string{
		"WRY_ANDROID_PACKAGE":             a.AndroidIdentifierEscapeKotlinKeyword(),
		"TAURI_ANDROID_PACKAGE_UNESCAPED": a.Identifier(),
		"WRY_ANDROID_LIBRARY":             a.LibName(),
		"TAURI_ANDROID_PROJECT_PATH":      cfg.ProjectDir(),
	}

	srcMainDir := filepath.Join(
		cfg.ProjectDir(),
		"app/src/main",
		"java/"+strings.ReplaceAll(a.Identifier(), ".", "/"),
	)
	if pathExists(o, cfg.ProjectDir()) {
		if pathExists(o, srcMainDir) {
			_ = o.Mkdir(filepath.Join(srcMainDir, "generated"), 0o755)
		} else {
			msg := fmt.Sprintf(
				"Project directory %s does not exist. Did you update the package name in `Cargo.toml` or the bundle identifier in `tauri.conf.json > identifier`? Save your changes, delete the `gen/android` folder and run `tauri android init` to recreate the Android project.",
				srcMainDir,
			)
			if o.Error != nil {
				o.Error(msg)
			}
			return nil, errors.New(msg)
		}
	}
	envMap["WRY_ANDROID_KOTLIN_FILES_OUT_DIR"] = filepath.Join(srcMainDir, "generated")

	// Layer computed envMap over caller lookup for the Java/Gradle compatibility check.
	layeredLookup := func(k string) (string, bool) {
		if v, ok := envMap[k]; ok {
			return v, true
		}
		return o.LookupEnv(k)
	}
	warning, _ := CheckJavaGradleVersions(VersionCheckDeps{
		LookupEnv:     layeredLookup,
		ReadFile:      o.ReadFile,
		LookPath:      o.LookPath,
		EvalSymlinks:  o.EvalLinks,
		Stat:          o.Stat,
		MacOSJavaHome: o.MacJava,
		Warn:          o.Warn,
		GOOS:          o.GOOS,
	})

	return &GetConfigResult{
		Config:   cfg,
		Metadata: meta,
		Env:      envMap,
		Warning:  warning,
	}, nil
}

// EnsureEnv translates ensure_env from tauri-cli 2.12.6 src/mobile/android/mod.rs.
// Returns env overrides (JAVA_HOME, ANDROID_HOME, NDK_HOME) instead of mutating
// process globals. Interactive sdkmanager installation prompts are retired.
func EnsureEnv(nonInteractive bool, opts EnvOpts) (map[string]string, error) {
	o := opts.withDefaults()
	overrides := make(map[string]string)

	layeredLookup := func(k string) (string, bool) {
		if v, ok := overrides[k]; ok {
			return v, true
		}
		return o.LookupEnv(k)
	}
	oLayered := o
	oLayered.LookupEnv = layeredLookup

	if err := ensureJava(oLayered, overrides); err != nil {
		return nil, err
	}
	if err := ensureSDK(nonInteractive, oLayered, overrides); err != nil {
		return nil, err
	}
	if err := ensureNDK(nonInteractive, oLayered, overrides); err != nil {
		return nil, err
	}
	return overrides, nil
}

// ValidateEnv runs EnsureEnv and then validates ANDROID_HOME, NDK_HOME, and NDK
// minimum version via cargomobile2/android.FromEnvWith without mutating globals.
func ValidateEnv(nonInteractive bool, base *cm.Env, opts EnvOpts) (*cmandroid.Env, map[string]string, error) {
	o := opts.withDefaults()
	overrides, err := EnsureEnv(nonInteractive, o)
	if err != nil {
		return nil, nil, err
	}
	layeredLookup := func(k string) (string, bool) {
		if v, ok := overrides[k]; ok {
			return v, true
		}
		return o.LookupEnv(k)
	}
	env, err := cmandroid.FromEnvWith(
		base,
		layeredLookup,
		func(p string) bool { return pathIsDir(o, p) },
		func(p string) bool { return pathIsFile(o, p) },
		o.ReadVer,
		o.GOOS,
		o.GOARCH,
	)
	if err != nil {
		return nil, overrides, err
	}
	return env, overrides, nil
}

func defaultJavaHome(goos string) string {
	switch goos {
	case "windows":
		return `C:\Program Files\Android\Android Studio\jbr`
	case "darwin":
		return "/Applications/Android Studio.app/Contents/jbr/Contents/Home"
	default:
		return "/opt/android-studio/jbr"
	}
}

func ensureJava(o EnvOpts, overrides map[string]string) error {
	if _, ok := o.LookupEnv("JAVA_HOME"); !ok {
		def := defaultJavaHome(o.GOOS)
		if pathExists(o, def) {
			if o.Info != nil {
				o.Info("Using Android Studio's default Java installation: " + def)
			}
			overrides["JAVA_HOME"] = def
		} else if _, err := o.LookPath("java"); err != nil {
			return fmt.Errorf(
				"Java not found in PATH, default Android Studio Java installation not found at %s and JAVA_HOME environment variable not set. Please install Java before proceeding",
				def,
			)
		}
	}
	return nil
}

func defaultAndroidHome(o EnvOpts) (string, error) {
	switch o.GOOS {
	case "darwin":
		home, err := o.HomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library/Android/sdk"), nil
	case "windows":
		local, err := o.LocalData()
		if err != nil {
			return "", err
		}
		return filepath.Join(local, "Android/Sdk"), nil
	default:
		home, err := o.HomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Android/Sdk"), nil
	}
}

func androidHomeFromEnv(o EnvOpts) (string, bool) {
	if v, ok := o.LookupEnv("ANDROID_HOME"); ok {
		return v, true
	}
	return o.LookupEnv("ANDROID_SDK_ROOT")
}

func ensureSDK(nonInteractive bool, o EnvOpts, overrides map[string]string) error {
	androidHome, hasAndroidHome := androidHomeFromEnv(o)
	if !hasAndroidHome || !pathExists(o, androidHome) {
		if o.Info != nil {
			if hasAndroidHome {
				o.Info(fmt.Sprintf("ANDROID_HOME not found at %s, trying to locate Android SDK...", androidHome))
			} else {
				o.Info("ANDROID_HOME not set, trying to locate Android SDK...")
			}
		}
		def, err := defaultAndroidHome(o)
		if err != nil {
			return fmt.Errorf("Android SDK not found. Make sure the SDK and NDK are installed and the ANDROID_HOME and NDK_HOME environment variables are set.")
		}
		if pathExists(o, def) {
			if o.Info != nil {
				o.Info("Using installed Android SDK: " + def)
			}
		} else if nonInteractive {
			return fmt.Errorf("Android SDK not found. Make sure the SDK and NDK are installed and the ANDROID_HOME and NDK_HOME environment variables are set.")
		} else {
			return fmt.Errorf(
				"Android SDK not found at %s. Automatic sdkmanager installation is not supported here; please install platform-tools, platforms;android-%d and ndk;%s manually and set ANDROID_HOME and NDK_HOME.",
				def, SDKVersion, NDKVersion,
			)
		}
		overrides["ANDROID_HOME"] = def
	}
	return nil
}

func ensureNDK(nonInteractive bool, o EnvOpts, overrides map[string]string) error {
	androidHome, ok := androidHomeFromEnv(o)
	if !ok {
		return fmt.Errorf("Failed to locate Android SDK")
	}

	var installedNDKs []string
	if ndkHome, hasNDK := o.LookupEnv("NDK_HOME"); hasNDK {
		if pathIsDir(o, ndkHome) {
			installedNDKs = []string{ndkHome}
		} else {
			return fmt.Errorf("Android NDK invalid. Make sure the NDK_HOME environment variable has correct value.")
		}
	} else {
		ndkDir := filepath.Join(androidHome, "ndk")
		entries, err := o.ReadDir(ndkDir)
		if err == nil {
			for _, e := range entries {
				installedNDKs = append(installedNDKs, filepath.Join(ndkDir, e.Name()))
			}
		}
	}
	sort.Strings(installedNDKs)

	if len(installedNDKs) > 0 {
		ndk := installedNDKs[len(installedNDKs)-1]
		if o.Info != nil {
			o.Info("Using installed NDK: " + ndk)
		}
		overrides["NDK_HOME"] = ndk
		return nil
	}
	if nonInteractive {
		return fmt.Errorf("Android NDK not found. Make sure the NDK is installed and the NDK_HOME environment variable is set.")
	}
	return fmt.Errorf(
		"Android NDK not found under %s. Automatic sdkmanager installation is not supported here; please install ndk;%s manually and set NDK_HOME.",
		androidHome, NDKVersion,
	)
}

// DeleteCodegenVars mirrors delete_codegen_vars, returning a filtered copy of
// environ with WRY_*CLASS_EXTENSION and WRY_*CLASS_INIT removed.
func DeleteCodegenVars(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(k, "WRY_") && (strings.HasSuffix(k, "CLASS_EXTENSION") || strings.HasSuffix(k, "CLASS_INIT")) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// GenerateTauriProperties translates generate_tauri_properties from
// tauri-cli 2.12.6 src/mobile/android/mod.rs.
func GenerateTauriProperties(cfg *cmandroid.Config, tauriCfg *TauriConfig, dev bool) error {
	return generateTauriProperties(cfg, tauriCfg, dev, signingPolicy{})
}

func generateTauriProperties(cfg *cmandroid.Config, tauriCfg *TauriConfig, dev bool, policy signingPolicy) error {
	propPath := filepath.Join(cfg.ProjectDir(), "app", "tauri.properties")

	var lines []string
	if tauriCfg.Version != nil {
		version := *tauriCfg.Version
		lines = append(lines, "tauri.android.versionName="+version)
		if tauriCfg.Bundle.Android.AutoIncrementVersionCode && !dev {
			var last uint32
			haveLast := false
			if raw, err := os.ReadFile(propPath); err == nil {
				for _, line := range strings.Split(string(raw), "\n") {
					line = strings.TrimSuffix(line, "\r")
					if strings.HasPrefix(line, "tauri.android.versionCode=") {
						parts := strings.SplitN(line, "=", 3)
						if len(parts) >= 2 {
							if v, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 32); err == nil {
								last = uint32(v)
								haveLast = true
							}
						}
						break
					}
				}
			}
			newCode := uint32(1)
			if haveLast {
				if last == math.MaxUint32 {
					newCode = math.MaxUint32
				} else {
					newCode = last + 1
				}
			}
			lines = append(lines, fmt.Sprintf("tauri.android.versionCode=%d", newCode))
		} else if tauriCfg.Bundle.Android.VersionCode != nil {
			lines = append(lines, fmt.Sprintf("tauri.android.versionCode=%d", *tauriCfg.Bundle.Android.VersionCode))
		} else if maj, min, patch, ok := parseSemverTriplet(version); ok {
			code := maj*1000000 + min*1000 + patch
			if dev {
				if code < 1 {
					code = 1
				} else if code > maxVersionCode {
					code = maxVersionCode
				}
			}
			if code == 0 {
				return fmt.Errorf("You must change the `version` in `tauri.conf.json`. The default value `0.0.0` is not allowed for Android package and must be at least `0.0.1`.")
			}
			if code > maxVersionCode {
				return fmt.Errorf("Invalid version code %d. Version code must be between 1 and 2100000000. You must change the `version` in `tauri.conf.json`.", code)
			}
			lines = append(lines, fmt.Sprintf("tauri.android.versionCode=%d", code))
		}
	}

	if len(lines) > 0 {
		// Upstream omits a trailing newline: format!("...\n{}", lines.join("\n")).
		content := "// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n" + strings.Join(lines, "\n")
		if err := policy.checkFile(propPath, []byte(*tauriCfg.Version)); err != nil {
			return err
		}
		if _, err := WriteIfChanged(propPath, []byte(content), 0o644); err != nil {
			return fmt.Errorf("failed to write tauri.properties: %w", err)
		}
	}
	return nil
}

// parseSemverTriplet parses the major.minor.patch core of a strict SemVer 2.0.0
// version string (matching semver::Version::parse used in Rust).
func parseSemverTriplet(s string) (uint64, uint64, uint64, bool) {
	core := s
	if i := strings.IndexByte(core, '+'); i >= 0 {
		build := core[i+1:]
		if !validSemverIdentList(build, false) {
			return 0, 0, 0, false
		}
		core = core[:i]
	}
	if i := strings.IndexByte(core, '-'); i >= 0 {
		pre := core[i+1:]
		if !validSemverIdentList(pre, true) {
			return 0, 0, 0, false
		}
		core = core[:i]
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var vals [3]uint64
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return 0, 0, 0, false
		}
		for j := 0; j < len(p); j++ {
			if p[j] < '0' || p[j] > '9' {
				return 0, 0, 0, false
			}
		}
		v, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return 0, 0, 0, false
		}
		vals[i] = v
	}
	return vals[0], vals[1], vals[2], true
}

func validSemverIdentList(s string, rejectLeadingZeroNumeric bool) bool {
	if s == "" {
		return false
	}
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return false
		}
		allDigits := true
		for i := 0; i < len(id); i++ {
			c := id[i]
			isDigit := c >= '0' && c <= '9'
			isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			if !isDigit && !isAlpha && c != '-' {
				return false
			}
			if !isDigit {
				allDigits = false
			}
		}
		if rejectLeadingZeroNumeric && allDigits && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// ResourceEntry pairs a source path with its normalized target path relative to
// app/src/main/assets (matching tauri_utils::resources::ResourcePaths).
type ResourceEntry struct {
	Src    string
	Target string
}

// ResourceResolver resolves bundle.resources patterns (list or map) into
// source/target pairs using tauri_utils::resources::ResourcePaths semantics.
// Because PR #183 (internal/port/tauriutils/resources.go) is not yet merged on
// this base branch, the default mapping helper is omitted until it lands.
type ResourceResolver interface {
	Resolve(root string, resources *BundleResources) ([]ResourceEntry, error)
}

// InjectResources translates inject_resources from tauri-cli 2.12.6
// src/mobile/android/mod.rs. rawConfigJSON supplies the serialized tauri.conf.json
// payload (if nil, json.Marshal of tauriCfg is used). When bundle.resources is
// non-nil, resolver must be supplied (ResourcePaths is pending PR #183); a nil
// resolver returns an error rather than writing files to wrong paths.
func InjectResources(cfg *cmandroid.Config, tauriCfg *TauriConfig, rawConfigJSON []byte, resolver ResourceResolver) error {
	return injectResources(cfg, tauriCfg, rawConfigJSON, resolver, signingPolicy{})
}

func injectResources(cfg *cmandroid.Config, tauriCfg *TauriConfig, rawConfigJSON []byte, resolver ResourceResolver, policy signingPolicy) error {
	assetDir := filepath.Join(cfg.ProjectDir(), "app/src/main", app.DefaultAssetDir)
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return fmt.Errorf("failed to create asset directory %s: %w", assetDir, err)
	}
	if rawConfigJSON == nil {
		var err error
		rawConfigJSON, err = json.Marshal(tauriCfg)
		if err != nil {
			return fmt.Errorf("failed to serialize tauri config: %w", err)
		}
	}
	confPath := filepath.Join(assetDir, "tauri.conf.json")
	if len(policy.values) > 0 {
		if err := policy.checkJSON("tauri.conf.json", rawConfigJSON); err != nil {
			return err
		}
	}
	if err := writeFileAtomic(confPath, rawConfigJSON, 0o644); err != nil {
		return fmt.Errorf("failed to write tauri config %s: %w", confPath, err)
	}

	if tauriCfg.Bundle.Resources == nil {
		return nil
	}
	if resolver == nil {
		return errors.New("bundle.resources resolution requires a ResourceResolver (tauriutils.ResourcePaths, pending PR #183)")
	}
	root := cfg.App().RootDir()
	entries, err := resolver.Resolve(root, tauriCfg.Bundle.Resources)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src := e.Src
		if !filepath.IsAbs(src) {
			src = filepath.Join(root, src)
		}
		dest := filepath.Join(assetDir, filepath.FromSlash(e.Target))
		if err := copyResourceFile(src, dest, policy); err != nil {
			return fmt.Errorf("failed to copy resource %q: %w", e.Src, err)
		}
	}
	return nil
}

func copySingleFile(src, dest string) error {
	return copyResourceFile(src, dest, signingPolicy{})
}

func copyResourceFile(src, dest string, policy signingPolicy) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(src); err == nil {
		mode = info.Mode().Perm()
	}
	if err := policy.checkFile(dest, data); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(dest, data, mode)
}

var (
	buildTypesRe              = regexp.MustCompile(`\bbuildTypes\s*\{`)
	debugBuildTypeRe          = regexp.MustCompile(`(?m)(?:\bgetByName\(\s*"debug"\s*\)|\bdebug\b)\s*\{`)
	applicationIDSuffixRe     = regexp.MustCompile(`(?m)^[ \t]*applicationIdSuffix\s*=.*(?:\r?\n)?`)
	applicationIDSuffixStmtRe = regexp.MustCompile(`^applicationIdSuffix\s*=`)
)

// SyncDebugApplicationIDSuffix translates sync_debug_application_id_suffix from
// tauri-cli 2.12.6 src/mobile/android/mod.rs.
func SyncDebugApplicationIDSuffix(cfg *cmandroid.Config, tauriCfg *TauriConfig) error {
	return syncDebugSuffix(cfg, tauriCfg, signingPolicy{})
}

func syncDebugSuffix(cfg *cmandroid.Config, tauriCfg *TauriConfig, policy signingPolicy) error {
	buildGradlePath := filepath.Join(cfg.ProjectDir(), "app", "build.gradle.kts")
	raw, err := os.ReadFile(buildGradlePath)
	if err != nil {
		return fmt.Errorf("failed to read Android Gradle build file %s: %w", buildGradlePath, err)
	}
	buildGradle := string(raw)
	updated, ok := SetDebugApplicationIDSuffix(buildGradle, tauriCfg.Bundle.Android.DebugApplicationIDSuffix)
	if !ok {
		return fmt.Errorf(
			"Could not find the Android debug build type in %s. Add a `getByName(\"debug\")` build type or run `tauri android init` to regenerate the Android project.",
			buildGradlePath,
		)
	}
	if updated != buildGradle {
		suffix := ""
		if v := tauriCfg.Bundle.Android.DebugApplicationIDSuffix; v != nil {
			suffix = *v
		}
		if err := policy.checkFile(buildGradlePath, []byte(suffix)); err != nil {
			return err
		}
		if err := writeFileAtomic(buildGradlePath, []byte(updated), 0o644); err != nil {
			return fmt.Errorf("failed to write Android Gradle build file %s: %w", buildGradlePath, err)
		}
	}
	return nil
}

// SetDebugApplicationIDSuffix translates set_debug_application_id_suffix.
func SetDebugApplicationIDSuffix(buildGradle string, suffix *string) (string, bool) {
	searchStart, searchEnd := 0, len(buildGradle)
	if m := buildTypesRe.FindStringIndex(buildGradle); m != nil {
		openingBrace := m[1] - 1
		if closingBrace, ok := FindMatchingBrace(buildGradle, openingBrace); ok {
			searchStart = openingBrace + 1
			searchEnd = closingBrace
		}
	}

	matches := debugBuildTypeRe.FindAllStringIndex(buildGradle[searchStart:searchEnd], -1)
	for _, m := range matches {
		openingBrace := searchStart + m[1] - 1
		closingBrace, ok := FindMatchingBrace(buildGradle, openingBrace)
		if !ok {
			continue
		}
		closingIndent := lineIndentation(buildGradle, openingBrace)
		debugBlock := buildGradle[openingBrace:closingBrace]
		updatedBlock := setApplicationIDSuffixInBlock(debugBlock, suffix, closingIndent)
		return buildGradle[:openingBrace] + updatedBlock + buildGradle[closingBrace:], true
	}
	return "", false
}

func lineIndentation(content string, index int) string {
	lineStart := 0
	if nl := strings.LastIndexByte(content[:index], '\n'); nl >= 0 {
		lineStart = nl + 1
	}
	line := content[lineStart:index]
	trimmed := strings.TrimLeft(line, " \t\r\n")
	return line[:len(line)-len(trimmed)]
}

func setApplicationIDSuffixInBlock(debugBlock string, suffix *string, closingIndent string) string {
	if !strings.ContainsRune(debugBlock, '\n') {
		return setApplicationIDSuffixInSingleLineBlock(debugBlock, suffix, closingIndent)
	}
	if m := applicationIDSuffixRe.FindStringIndex(debugBlock); m != nil {
		var b strings.Builder
		b.WriteString(debugBlock[:m[0]])
		if suffix != nil {
			matched := debugBlock[m[0]:m[1]]
			indentEnd := 0
			for indentEnd < len(matched) && (matched[indentEnd] == ' ' || matched[indentEnd] == '\t') {
				indentEnd++
			}
			b.WriteString(matched[:indentEnd])
			b.WriteString(`applicationIdSuffix = "`)
			b.WriteString(escapeKotlinString(*suffix))
			b.WriteString("\"\n")
		}
		b.WriteString(debugBlock[m[1]:])
		return b.String()
	}
	if suffix == nil {
		return debugBlock
	}
	indent := debugBlockIndentation(debugBlock)
	line := indent + `applicationIdSuffix = "` + escapeKotlinString(*suffix) + "\"\n"
	firstNL := strings.IndexByte(debugBlock, '\n')
	if firstNL < 0 {
		firstNL = len(debugBlock) - 1
	}
	return debugBlock[:firstNL+1] + line + debugBlock[firstNL+1:]
}

func setApplicationIDSuffixInSingleLineBlock(debugBlock string, suffix *string, closingIndent string) string {
	stmts := splitKotlinStatements(debugBlock[1:])
	hasSuffix := false
	for _, s := range stmts {
		if applicationIDSuffixStmtRe.MatchString(s) {
			hasSuffix = true
			break
		}
	}
	if suffix == nil && !hasSuffix {
		return debugBlock
	}
	indent := closingIndent + "    "
	var b strings.Builder
	b.WriteString("{\n")
	if suffix != nil {
		b.WriteString(indent)
		b.WriteString(`applicationIdSuffix = "`)
		b.WriteString(escapeKotlinString(*suffix))
		b.WriteString("\"\n")
	}
	for _, s := range stmts {
		if !applicationIDSuffixStmtRe.MatchString(s) {
			b.WriteString(indent)
			b.WriteString(s)
			b.WriteByte('\n')
		}
	}
	b.WriteString(closingIndent)
	return b.String()
}

func splitKotlinStatements(content string) []string {
	var stmts []string
	inString := false
	escaped := false
	start := 0
	for i := 0; i < len(content); i++ {
		c := content[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
		} else if c == '"' {
			inString = true
		} else if c == ';' {
			if s := strings.TrimSpace(content[start:i]); s != "" {
				stmts = append(stmts, s)
			}
			start = i + 1
		}
	}
	if s := strings.TrimSpace(content[start:]); s != "" {
		stmts = append(stmts, s)
	}
	return stmts
}

func debugBlockIndentation(debugBlock string) string {
	lines := strings.Split(debugBlock, "\n")
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSuffix(lines[i], "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmedEnd := strings.TrimRight(line, " \t")
		trimmedStart := strings.TrimLeft(line, " \t")
		return strings.TrimSuffix(trimmedEnd, trimmedStart)
	}
	return "            "
}

// FindMatchingBrace translates find_matching_brace, skipping comments, quoted
// strings, and Kotlin raw triple-quoted strings.
func FindMatchingBrace(content string, openingBrace int) (int, bool) {
	depth := 0
	inLineComment := false
	inBlockComment := false
	inString := false
	inRawString := false
	var stringQuote byte
	escaped := false
	var prev byte

	for i := openingBrace; i < len(content); i++ {
		ch := content[i]

		if inLineComment {
			if ch == '\n' {
				inLineComment = false
			}
			prev = ch
			continue
		}
		if inBlockComment {
			if prev == '*' && ch == '/' {
				inBlockComment = false
			}
			prev = ch
			continue
		}
		if inRawString {
			if strings.HasPrefix(content[i:], `"""`) {
				i += 2
				inRawString = false
			}
			prev = ch
			continue
		}
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == stringQuote {
				inString = false
			}
			prev = ch
			continue
		}

		if ch == '/' && i+1 < len(content) && content[i+1] == '/' {
			inLineComment = true
			prev = ch
			continue
		}
		if ch == '/' && i+1 < len(content) && content[i+1] == '*' {
			inBlockComment = true
			prev = ch
			continue
		}
		if strings.HasPrefix(content[i:], `"""`) {
			i += 2
			inRawString = true
			prev = ch
			continue
		}
		if ch == '"' || ch == '\'' {
			inString = true
			stringQuote = ch
			prev = ch
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return i, true
			}
		}
		prev = ch
	}
	return 0, false
}

func escapeKotlinString(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '$':
			b.WriteString(`\$`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// resolveSymlinkTarget follows symbolic links (including dangling links, unlike
// filepath.EvalSymlinks) so writes create or replace the target file while
// keeping the symlink intact.
func resolveSymlinkTarget(path string) (string, error) {
	const maxLinks = 40
	cur := path
	for i := 0; i < maxLinks; i++ {
		linfo, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return cur, nil
			}
			return "", err
		}
		if linfo.Mode()&os.ModeSymlink == 0 {
			return cur, nil
		}
		link, err := os.Readlink(cur)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(cur), link)
		}
		cur = link
	}
	return "", fmt.Errorf("too many levels of symbolic links resolving %s", path)
}

// writeFileAtomic resolves symlinks (writing beside the real target so links
// stay intact and dangling links create their target), refuses read-only
// existing files via O_WRONLY without O_TRUNC, writes to a temporary file in
// the target directory, sets mode (or preserves existing permissions), and
// renames into place.
func writeFileAtomic(path string, content []byte, mode os.FileMode) error {
	target, err := resolveSymlinkTarget(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	writeMode := mode
	if info, err := os.Stat(target); err == nil {
		writeMode = info.Mode().Perm()
		f, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = f.Close()
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".gouri-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(writeMode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteIfChanged writes content to path only when the file does not exist or its
// bytes differ, returning true if the file was written.
func WriteIfChanged(path string, content []byte, mode os.FileMode) (bool, error) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return false, nil
	}
	if err := writeFileAtomic(path, content, mode); err != nil {
		return false, err
	}
	return true, nil
}

const minDeviceMatchScore = 0

// DevicePromptDeps injects adb, emulator, prompt, sleep, and logging hooks for
// ADBDevicePrompt, EmulatorPrompt, DevicePrompt, and RestartEmulator.
type DevicePromptDeps struct {
	Runner                util.Runner
	DeviceList            func(env *cmandroid.Env) ([]cmandroid.Device, error)
	AVDList               func(env *cmandroid.Env) ([]cmandroid.Emulator, error)
	DeviceName            func(env *cmandroid.Env, serialNo string) (string, error)
	PromptList            func(title string, items []string, kind string, defaultIdx *int, label string) (int, error)
	Confirm               func(prompt string, defaultYes bool) bool
	StartDetached         func(env *cmandroid.Env, emu cmandroid.Emulator) error
	StartDetachedFullBoot func(env *cmandroid.Env, emu cmandroid.Emulator) error
	KillEmulator          func(env *cmandroid.Env, serialNo string) error
	Sleep                 func(time.Duration)
	Info                  func(string)
	Error                 func(string)
	FuzzyScore            func(query, target string) (int, bool)
	Context               context.Context
	// MaxPollTries bounds DevicePrompt's polling loop when non-zero (tests use
	// this instead of looping forever if an emulator never becomes connected).
	MaxPollTries int
	// MaxExitPolls bounds RestartEmulator's exit-wait loop when non-zero.
	MaxExitPolls int
}

func (d DevicePromptDeps) withDefaults() DevicePromptDeps {
	if d.DeviceList == nil && d.Runner != nil {
		d.DeviceList = func(env *cmandroid.Env) ([]cmandroid.Device, error) {
			return cmandroid.DeviceList(d.Runner, env, nil)
		}
	}
	if d.AVDList == nil && d.Runner != nil {
		d.AVDList = func(env *cmandroid.Env) ([]cmandroid.Emulator, error) {
			return cmandroid.AVDList(d.Runner, env)
		}
	}
	if d.DeviceName == nil && d.Runner != nil {
		d.DeviceName = func(env *cmandroid.Env, serialNo string) (string, error) {
			return cmandroid.DeviceName(d.Runner, env, serialNo, nil)
		}
	}
	if d.StartDetached == nil && d.Runner != nil {
		d.StartDetached = func(env *cmandroid.Env, emu cmandroid.Emulator) error {
			return emu.StartDetached(d.Runner, env)
		}
	}
	if d.StartDetachedFullBoot == nil && d.Runner != nil {
		d.StartDetachedFullBoot = func(env *cmandroid.Env, emu cmandroid.Emulator) error {
			return emu.StartDetachedWithOptions(d.Runner, env, cmandroid.NewStartOptions().FullBoot())
		}
	}
	if d.KillEmulator == nil && d.Runner != nil {
		d.KillEmulator = func(env *cmandroid.Env, serialNo string) error {
			_, err := util.RunCommand(d.Runner, cmandroid.ADBCommand(env, "-s", serialNo, "emu", "kill"))
			return err
		}
	}
	if d.Sleep == nil {
		d.Sleep = func(delay time.Duration) {
			if d.Context == nil {
				time.Sleep(delay)
				return
			}
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-d.Context.Done():
			}
		}
	}
	if d.FuzzyScore == nil {
		d.FuzzyScore = BestMatchScore
	}
	return d
}

func (d DevicePromptDeps) info(msg string) {
	if d.Info != nil {
		d.Info(msg)
	}
}

func (d DevicePromptDeps) errLog(msg string) {
	if d.Error != nil {
		d.Error(msg)
	}
}

// BestMatchScore uses the pinned case-insensitive device scorer.
func BestMatchScore(query, target string) (int, bool) {
	return sublimefuzzy.BestMatchScore(query, target)
}

// ADBDevicePrompt mirrors adb_device_prompt in src/mobile/android/mod.rs.
func ADBDevicePrompt(env *cmandroid.Env, target *string, deps DevicePromptDeps) (cmandroid.Device, error) {
	d := deps.withDefaults()
	if d.DeviceList == nil {
		return cmandroid.Device{}, errors.New("failed to detect connected Android devices: no device list provider")
	}
	all, err := d.DeviceList(env)
	if err != nil {
		return cmandroid.Device{}, fmt.Errorf("failed to detect connected Android devices: %w", err)
	}
	var connected []cmandroid.Device
	for _, dev := range all {
		if dev.Status() == cmandroid.StatusConnected {
			connected = append(connected, dev)
		}
	}
	if len(connected) == 0 {
		return cmandroid.Device{}, errors.New("No connected Android devices detected")
	}

	var picked cmandroid.Device
	switch {
	case target != nil:
		bestScore := 0
		hasBest := false
		// Reverse order matches upstream `.into_iter().rev().max_by_key(...)`
		// so ties pick the earliest device in the original list (max_by_key
		// keeps the last equal maximum in the reversed iterator).
		for i := len(connected) - 1; i >= 0; i-- {
			dev := connected[i]
			score := 0
			if s, ok := d.FuzzyScore(*target, dev.Name()); ok {
				score = s
			}
			if !hasBest || score >= bestScore {
				bestScore = score
				picked = dev
				hasBest = true
			}
		}
		if bestScore <= minDeviceMatchScore {
			return cmandroid.Device{}, fmt.Errorf("Could not find an Android device matching %s", *target)
		}
	case len(connected) > 1:
		if d.PromptList == nil {
			return cmandroid.Device{}, errors.New("failed to prompt for device: not a terminal")
		}
		items := make([]string, len(connected))
		for i, dev := range connected {
			items[i] = dev.String()
		}
		idx, err := d.PromptList("Detected Android devices", items, "device", nil, "Device")
		if err != nil {
			return cmandroid.Device{}, fmt.Errorf("failed to prompt for device: %w", err)
		}
		if idx < 0 || idx >= len(connected) {
			return cmandroid.Device{}, fmt.Errorf("selected device index %d out of range", idx)
		}
		picked = connected[idx]
	default:
		picked = connected[0]
	}

	d.info(fmt.Sprintf("Detected connected device: %s with target %q", picked.String(), picked.Target().Triple))
	return picked, nil
}

// EmulatorPrompt mirrors emulator_prompt in src/mobile/android/mod.rs.
func EmulatorPrompt(env *cmandroid.Env, target *string, deps DevicePromptDeps) (cmandroid.Emulator, error) {
	d := deps.withDefaults()
	var list []cmandroid.Emulator
	if d.AVDList != nil {
		if l, err := d.AVDList(env); err == nil {
			list = l
		}
	}
	if len(list) == 0 {
		return cmandroid.Emulator{}, errors.New("No available Android Emulator detected")
	}

	switch {
	case target != nil:
		var picked cmandroid.Emulator
		bestScore := 0
		hasBest := false
		for i := len(list) - 1; i >= 0; i-- {
			emu := list[i]
			score := 0
			if s, ok := d.FuzzyScore(*target, emu.Name()); ok {
				score = s
			}
			if !hasBest || score >= bestScore {
				bestScore = score
				picked = emu
				hasBest = true
			}
		}
		if bestScore <= minDeviceMatchScore {
			return cmandroid.Emulator{}, fmt.Errorf("Could not find an Android Emulator matching %s", *target)
		}
		return picked, nil
	case len(list) > 1:
		if d.PromptList == nil {
			return cmandroid.Emulator{}, errors.New("failed to prompt for emulator: not a terminal")
		}
		items := make([]string, len(list))
		for i, emu := range list {
			items[i] = emu.String()
		}
		idx, err := d.PromptList("Detected Android emulators", items, "emulator", nil, "Emulator")
		if err != nil {
			return cmandroid.Emulator{}, fmt.Errorf("failed to prompt for emulator: %w", err)
		}
		if idx < 0 || idx >= len(list) {
			return cmandroid.Emulator{}, fmt.Errorf("selected emulator index %d out of range", idx)
		}
		return list[idx], nil
	default:
		return list[0], nil
	}
}

type emulatorStatusKind int

const (
	emulatorStatusNone emulatorStatusKind = iota
	emulatorStatusOffline
	emulatorStatusConnected
)

type emulatorStatus struct {
	kind     emulatorStatusKind
	serialNo string
}

func isTimeoutDeviceListErr(err error) (serialNo string, cause error, ok bool) {
	var dlErr *cmandroid.DeviceListError
	if !errors.As(err, &dlErr) {
		return "", nil, false
	}
	if dlErr.Kind != cmandroid.DeviceListErrModelFailed && dlErr.Kind != cmandroid.DeviceListErrABIFailed {
		return "", nil, false
	}
	if dlErr.Err == nil {
		return "", nil, false
	}
	if !errors.Is(dlErr.Err, context.DeadlineExceeded) && !os.IsTimeout(dlErr.Err) && !strings.Contains(strings.ToLower(dlErr.Err.Error()), "timed out") {
		return "", nil, false
	}
	return dlErr.SerialNo, dlErr.Err, true
}

// DevicePrompt mirrors device_prompt in src/mobile/android/mod.rs.
func DevicePrompt(env *cmandroid.Env, target *string, deps DevicePromptDeps) (cmandroid.Device, error) {
	d := deps.withDefaults()
	if dev, err := ADBDevicePrompt(env, target, d); err == nil {
		return dev, nil
	}
	if d.Context != nil && d.Context.Err() != nil {
		return cmandroid.Device{}, d.Context.Err()
	}
	emu, err := EmulatorPrompt(env, target, d)
	if err != nil {
		return cmandroid.Device{}, err
	}

	var status emulatorStatus
	if d.DeviceList != nil {
		devices, dlErr := d.DeviceList(env)
		if dlErr == nil {
			for _, dev := range devices {
				if dev.Name() != emu.Name() {
					continue
				}
				switch dev.Status() {
				case cmandroid.StatusOffline, cmandroid.StatusUnauthorized:
					status = emulatorStatus{kind: emulatorStatusOffline, serialNo: dev.SerialNo()}
				case cmandroid.StatusConnected:
					status = emulatorStatus{kind: emulatorStatusConnected}
				}
				break
			}
		} else if serial, _, ok := isTimeoutDeviceListErr(dlErr); ok && d.DeviceName != nil {
			if name, nerr := d.DeviceName(env, serial); nerr == nil && name == emu.Name() {
				status = emulatorStatus{kind: emulatorStatusOffline, serialNo: serial}
			}
		}
	}

	if d.Context != nil && d.Context.Err() != nil {
		return cmandroid.Device{}, d.Context.Err()
	}
	emulatorAlreadyRunning := status.kind != emulatorStatusNone
	switch status.kind {
	case emulatorStatusOffline:
		d.info("Emulator is not connected, we need to restart it")
		if err := RestartEmulator(env, status.serialNo, emu, d); err != nil {
			return cmandroid.Device{}, err
		}
	case emulatorStatusConnected:
		// Already connected (technically unreachable after ADBDevicePrompt).
	default:
		d.info("Starting emulator " + emu.Name())
		if d.StartDetached == nil {
			return cmandroid.Device{}, errors.New("failed to start emulator: no StartDetached hook")
		}
		if err := d.StartDetached(env, emu); err != nil {
			return cmandroid.Device{}, fmt.Errorf("failed to start emulator: %w", err)
		}
	}

	tries := 0
	for polls := 1; ; polls++ {
		if d.Context != nil && d.Context.Err() != nil {
			return cmandroid.Device{}, d.Context.Err()
		}
		d.Sleep(2 * time.Second)
		if d.Context != nil && d.Context.Err() != nil {
			return cmandroid.Device{}, d.Context.Err()
		}
		devices, dlErr := d.DeviceList(env)
		if dlErr == nil {
			for _, dev := range devices {
				if dev.Name() == emu.Name() {
					if dev.Status() == cmandroid.StatusConnected {
						return dev, nil
					}
					break
				}
			}
			if tries >= 3 {
				d.info("Waiting for emulator to start... (maybe the emulator is unauthorized or offline, run `adb devices` to check)")
			} else {
				d.info("Waiting for emulator to start...")
			}
			tries++
		} else if serial, cause, ok := isTimeoutDeviceListErr(dlErr); ok {
			if emulatorAlreadyRunning {
				d.info("Emulator is not responding, we need to restart it")
				if err := RestartEmulator(env, serial, emu, d); err != nil {
					return cmandroid.Device{}, err
				}
				tries = 0
			} else {
				d.errLog(fmt.Sprintf("failed to get properties for device %s: %v", serial, cause))
			}
		} else {
			var prop *cmandroid.DeviceListError
			if errors.As(dlErr, &prop) && (prop.Kind == cmandroid.DeviceListErrModelFailed || prop.Kind == cmandroid.DeviceListErrABIFailed) {
				d.errLog(fmt.Sprintf("failed to get properties for device %s: %v", prop.SerialNo, prop.Err))
			} else {
				d.errLog(fmt.Sprintf("failed to list devices with adb: %v", dlErr))
				tries++
			}
		}
		if d.MaxPollTries > 0 && polls >= d.MaxPollTries {
			return cmandroid.Device{}, fmt.Errorf("timed out waiting for emulator %s to start", emu.Name())
		}
	}
}

// RestartEmulator mirrors restart_emulator in src/mobile/android/mod.rs.
func RestartEmulator(env *cmandroid.Env, serialNo string, emu cmandroid.Emulator, deps DevicePromptDeps) error {
	d := deps.withDefaults()
	granted := false
	if d.Confirm != nil {
		granted = d.Confirm("Do you want to restart the emulator?", true)
	}
	if !granted {
		return errors.New("Cannot connect to the emulator, please restart it manually (a full boot might be required)")
	}
	if d.Context != nil && d.Context.Err() != nil {
		return d.Context.Err()
	}
	if d.KillEmulator == nil {
		return errors.New("failed to reboot emulator: no KillEmulator hook")
	}
	if err := d.KillEmulator(env, serialNo); err != nil {
		return fmt.Errorf("failed to reboot emulator: %w", err)
	}
	d.info("Waiting for emulator to exit...")
	exitPolls := 0
	for {
		if d.Context != nil && d.Context.Err() != nil {
			return d.Context.Err()
		}
		var devices []cmandroid.Device
		if d.DeviceList != nil {
			if list, err := d.DeviceList(env); err == nil {
				devices = list
			}
		}
		stillPresent := false
		for _, dev := range devices {
			if dev.SerialNo() == serialNo {
				stillPresent = true
				break
			}
		}
		if !stillPresent {
			break
		}
		exitPolls++
		if d.MaxExitPolls > 0 && exitPolls >= d.MaxExitPolls {
			return fmt.Errorf("timed out waiting for emulator %s to exit", serialNo)
		}
		d.Sleep(1 * time.Second)
	}

	d.info("Restarting emulator with full boot")
	tries := 0
	for {
		if d.Context != nil && d.Context.Err() != nil {
			return d.Context.Err()
		}
		d.Sleep(2 * time.Second)
		if d.Context != nil && d.Context.Err() != nil {
			return d.Context.Err()
		}
		if d.StartDetachedFullBoot == nil {
			return errors.New("failed to start emulator: no StartDetachedFullBoot hook")
		}
		err := d.StartDetachedFullBoot(env, emu)
		if err == nil {
			return nil
		}
		tries++
		if tries >= 3 {
			return fmt.Errorf("failed to start emulator: %w", err)
		}
		d.errLog("failed to start emulator, retrying...")
	}
}

// DetectTargetOK mirrors detect_target_ok in src/mobile/android/mod.rs.
func DetectTargetOK(env *cmandroid.Env, deps DevicePromptDeps) (cmandroid.Target, bool) {
	dev, err := DevicePrompt(env, nil, deps)
	if err != nil {
		return cmandroid.Target{}, false
	}
	return dev.Target(), true
}

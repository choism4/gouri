// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/build.rs.

package ios

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// ExportMethod mirrors enum ExportMethod in src/mobile/ios/build.rs.
type ExportMethod int

const (
	ExportMethodAppStoreConnect ExportMethod = iota
	ExportMethodReleaseTesting
	ExportMethodDebugging
)

// String mirrors Display for ExportMethod (Xcode >= 15.4 names).
func (m ExportMethod) String() string {
	switch m {
	case ExportMethodAppStoreConnect:
		return "app-store-connect"
	case ExportMethodReleaseTesting:
		return "release-testing"
	case ExportMethodDebugging:
		return "debugging"
	default:
		return ""
	}
}

// PreXcode154Name mirrors ExportMethod::pre_xcode_15_4_name.
func (m ExportMethod) PreXcode154Name() string {
	switch m {
	case ExportMethodAppStoreConnect:
		return "app-store"
	case ExportMethodReleaseTesting:
		return "ad-hoc"
	case ExportMethodDebugging:
		return "development"
	default:
		return ""
	}
}

// ParseExportMethod mirrors FromStr for ExportMethod.
func ParseExportMethod(s string) (ExportMethod, error) {
	switch s {
	case "app-store-connect":
		return ExportMethodAppStoreConnect, nil
	case "release-testing":
		return ExportMethodReleaseTesting, nil
	case "debugging":
		return ExportMethodDebugging, nil
	default:
		return 0, errors.New("unknown ios target")
	}
}

// BuildOptions mirrors struct Options in src/mobile/ios/build.rs.
type BuildOptions struct {
	Debug                   bool
	Targets                 []string
	HasTargets              bool
	Features                []string
	Config                  []string
	BuildNumber             *uint32
	Open                    bool
	CI                      bool
	ExportMethod            *ExportMethod
	Args                    []string
	IgnoreVersionMismatches bool
	NoSign                  bool
	ArchiveOnly             bool
	TargetDevice            *mobile.TargetDevice
}

// RootBuildOptions mirrors the subset of crate::build::Options filled by From<Options>.
type RootBuildOptions struct {
	Runner                  *string
	Debug                   bool
	Target                  *string
	Features                []string
	NoBundle                bool
	Config                  []string
	Args                    []string
	CI                      bool
	SkipStapling            bool
	IgnoreVersionMismatches bool
	NoSign                  bool
	NoBinaryPatching        bool
}

// ToRootBuildOptions mirrors impl From<Options> for crate::build::Options.
func (o BuildOptions) ToRootBuildOptions() RootBuildOptions {
	return RootBuildOptions{
		Debug:                   o.Debug,
		Features:                append([]string(nil), o.Features...),
		Config:                  append([]string(nil), o.Config...),
		Args:                    append([]string(nil), o.Args...),
		CI:                      o.CI,
		IgnoreVersionMismatches: o.IgnoreVersionMismatches,
		NoSign:                  o.NoSign,
	}
}

// ParseBuildArgs parses CLI arguments matching clap definitions in src/mobile/ios/build.rs.
func ParseBuildArgs(args []string, lookupEnv func(string) (string, bool)) (BuildOptions, error) {
	var opts BuildOptions
	if lookupEnv != nil {
		if v, ok := lookupEnv("CI"); ok && v != "" && !strings.EqualFold(v, "false") && v != "0" {
			opts.CI = true
		}
	}
	validTargets := cmapple.NameList()
	isValidTarget := func(name string) bool { return slices.Contains(validTargets, name) }

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Args = append(opts.Args, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--target=") {
			v := strings.TrimPrefix(arg, "--target=")
			if !isValidTarget(v) {
				return opts, fmt.Errorf("invalid value %q for '--target [<TARGETS>...]' [possible values: %s]", v, strings.Join(validTargets, ", "))
			}
			opts.HasTargets = true
			opts.Targets = append(opts.Targets, v)
			continue
		}
		if strings.HasPrefix(arg, "--features=") {
			opts.Features = append(opts.Features, splitCommaNonEmpty(strings.TrimPrefix(arg, "--features="))...)
			continue
		}
		if strings.HasPrefix(arg, "--config=") {
			opts.Config = append(opts.Config, strings.TrimPrefix(arg, "--config="))
			continue
		}
		if strings.HasPrefix(arg, "--build-number=") {
			n, err := parseBuildNumber(strings.TrimPrefix(arg, "--build-number="))
			if err != nil {
				return opts, err
			}
			opts.BuildNumber = &n
			continue
		}
		if strings.HasPrefix(arg, "--export-method=") {
			m, err := ParseExportMethod(strings.TrimPrefix(arg, "--export-method="))
			if err != nil {
				return opts, fmt.Errorf("invalid value for '--export-method': %w", err)
			}
			opts.ExportMethod = &m
			continue
		}
		switch arg {
		case "-d", "--debug":
			opts.Debug = true
		case "-t", "--target":
			opts.HasTargets = true
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				if !isValidTarget(args[i]) {
					return opts, fmt.Errorf("invalid value %q for '--target [<TARGETS>...]' [possible values: %s]", args[i], strings.Join(validTargets, ", "))
				}
				opts.Targets = append(opts.Targets, args[i])
			}
		case "-f", "--features":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.Features = append(opts.Features, splitCommaNonEmpty(args[i])...)
			}
		case "-c", "--config":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("a value is required for '%s' but none was supplied", arg)
			}
			i++
			opts.Config = append(opts.Config, args[i])
		case "--build-number":
			if i+1 >= len(args) {
				return opts, errors.New("a value is required for '--build-number <BUILD_NUMBER>' but none was supplied")
			}
			i++
			n, err := parseBuildNumber(args[i])
			if err != nil {
				return opts, err
			}
			opts.BuildNumber = &n
		case "-o", "--open":
			opts.Open = true
		case "--ci":
			opts.CI = true
		case "--export-method":
			if i+1 >= len(args) {
				return opts, errors.New("a value is required for '--export-method <EXPORT_METHOD>' but none was supplied")
			}
			i++
			m, err := ParseExportMethod(args[i])
			if err != nil {
				return opts, fmt.Errorf("invalid value for '--export-method': %w", err)
			}
			opts.ExportMethod = &m
		case "--ignore-version-mismatches":
			opts.IgnoreVersionMismatches = true
		case "--no-sign":
			opts.NoSign = true
		case "--archive-only":
			opts.ArchiveOnly = true
		default:
			return opts, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	return opts, nil
}

func splitCommaNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseBuildNumber(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid value %q for '--build-number <BUILD_NUMBER>': %w", s, err)
	}
	return uint32(v), nil
}

// ExportMethodNameForXcode mirrors the Xcode 15.4 version comparison in src/mobile/ios/build.rs:294-314.
func ExportMethodNameForXcode(method ExportMethod, xcodeVersion string) (string, error) {
	parts := strings.Split(xcodeVersion, ".")
	if len(parts) < 2 {
		return "", fmt.Errorf("failed to parse Xcode version `%s` as semver", xcodeVersion)
	}
	major, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return "", fmt.Errorf("failed to parse Xcode version `%s` as semver: major is not a number", xcodeVersion)
	}
	minor, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return "", fmt.Errorf("failed to parse Xcode version `%s` as semver: minor is not a number", xcodeVersion)
	}
	if major < 15 || (major == 15 && minor < 4) {
		return method.PreXcode154Name(), nil
	}
	return method.String(), nil
}

// AuthCredentialsFromEnv mirrors auth_credentials_from_env in src/mobile/ios/build.rs.
func AuthCredentialsFromEnv(lookup func(string) (string, bool)) (*cmapple.AuthCredentials, error) {
	if lookup == nil {
		return nil, nil
	}
	keyID, hasKeyID := lookup("APPLE_API_KEY")
	issuer, hasIssuer := lookup("APPLE_API_ISSUER")
	keyPath, hasKeyPath := lookup("APPLE_API_KEY_PATH")
	switch {
	case hasKeyID && hasIssuer && hasKeyPath:
		return &cmapple.AuthCredentials{
			KeyPath:     keyPath,
			KeyID:       keyID,
			KeyIssuerID: issuer,
		}, nil
	case !hasKeyID && !hasIssuer && !hasKeyPath:
		return nil, nil
	default:
		return nil, errors.New("APPLE_API_KEY, APPLE_API_ISSUER and APPLE_API_KEY_PATH must be provided for code signing")
	}
}

// ResolveIOSTargets mirrors call_for_targets_with_fallback in src/mobile/ios/build.rs:424-436.
// An explicit empty list (Some(vec![]), used by run) builds nothing.
func ResolveIOSTargets(opts BuildOptions, env *cm.Env, hooks DeviceHooks) ([]cmapple.Target, error) {
	if opts.HasTargets {
		out := make([]cmapple.Target, 0, len(opts.Targets))
		for _, name := range opts.Targets {
			t, ok := cmapple.ForName(name)
			if !ok {
				return nil, fmt.Errorf("Target %q is invalid; valid targets are %s", name, strings.Join(cmapple.NameList(), ", "))
			}
			out = append(out, t)
		}
		return out, nil
	}
	// clap supplies the default device target when --target is omitted.
	return []cmapple.Target{cmapple.DefaultTarget()}, nil
}

// BuildDirs mirrors crate::helpers::app_paths::Dirs.
type BuildDirs struct {
	Tauri string
}

// BuiltApplication mirrors struct BuiltApplication in src/mobile/ios/build.rs.
// Call Close() to stop the options server and remove all temporary signing artifacts
// (ExportOptions.plist, temporary keychain, and decoded provisioning profile).
type BuiltApplication struct {
	policy              *signingPolicy
	mu                  sync.Mutex
	stop                func() bool
	locks               []*os.File
	session             *signingSession
	closeErr            error
	Config              *cmapplecfg.Config
	OutFiles            []string
	optionsHandle       *mobile.OptionsHandle
	exportOptionsTmp    string
	keychain            *Keychain
	provisioningProfile *ProvisioningProfile
}

func (b *BuiltApplication) closeOnCancel(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stop = context.AfterFunc(ctx, func() { _ = b.Close() })
}

// Close releases all temporary files, keychains, and the options server owned by this build.
func (b *BuiltApplication) Close() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		b.stop()
		b.stop = nil
	}
	var errs []error
	if b.optionsHandle != nil {
		errs = append(errs, b.optionsHandle.Close())
		b.optionsHandle = nil
	}
	if b.exportOptionsTmp != "" {
		if e := os.Remove(b.exportOptionsTmp); e != nil && !errors.Is(e, os.ErrNotExist) {
			errs = append(errs, e)
		}
		b.exportOptionsTmp = ""
	}
	if b.keychain != nil {
		errs = append(errs, b.keychain.Close())
		b.keychain = nil
	}
	if b.provisioningProfile != nil {
		errs = append(errs, b.provisioningProfile.Close())
		b.provisioningProfile = nil
	}
	if s := b.session; s != nil {
		errs = append(errs, s.recover(SigningDeps{}.withDefaults()), unlockBuild(s.lock))
		b.session = nil
	}
	for _, l := range b.locks {
		errs = append(errs, unlockBuild(l))
	}
	b.locks = nil
	if len(errs) > 0 {
		b.closeErr = errors.Join(errs...)
	}
	if b.policy != nil {
		b.closeErr = b.policy.clean(b.closeErr)
		b.policy = nil
	}
	return b.closeErr
}

// BuildDeps injects external collaborators for RunBuild so headless tests never
// invoke real Xcode, simctl, codesign, or the login keychain.
type BuildDeps struct {
	BeforeBuild           BuildHook
	Runner                cmutil.Runner
	Env                   *cm.Env
	Environ               []string
	EnvLookup             func(string) (string, bool)
	HostGOARCH            string
	TauriConfig           TauriConfig
	ConfigMetadata        ConfigMetadata
	InfoPlistPath         *string
	FileAssociationsPlist map[string]any
	Resources             []ResourceEntry
	App                   *app.App
	Config                *cmapplecfg.Config
	OutDir                string
	GetConfig             func(*app.App, TauriConfig, []string, mobile.CliOptions, string) (*cmapplecfg.Config, cmapplecfg.Metadata, error)
	EnsureInit            func(TauriConfig, *app.App, string, bool) error
	SetupBuild            func(*RootBuildOptions, TauriConfig, BuildDirs) error
	// SetupRunsBeforeBuild tells RunBuild that SetupBuild already executed
	// beforeBuildCommand so it is never run twice (while BeforeBuild remains
	// populated for signing-policy inspection).
	SetupRunsBeforeBuild  bool
	EnsureRuntime         func() error
	XcodeVersion          func() (string, error)
	SigningDeps           SigningDeps
	DeviceHooks           DeviceHooks
	OpenXcode             func(projectDir string, env *cm.Env) error
	GenerateSelfSignedP12 func(password string) ([]byte, error)
	ReadSDKSettings       func(string) ([]byte, error)
	LogFinished           func(outputs []string, kind string)
}

// RunBuild mirrors run + run_build in src/mobile/ios/build.rs.
// Ensures all temporary certificates, keychains, provisioning profiles,
// ExportOptions.plist files, and the options server are cleaned up on error
// or cancellation. Only --open transfers ownership until Close or cancellation.
func RunBuild(ctx context.Context, opts BuildOptions, noiseLevel cm.NoiseLevel, dirs BuildDirs, deps BuildDeps) (*BuiltApplication, error) {
	return runBuild(ctx, opts, noiseLevel, dirs, deps, false)
}

// With keep, the result owns everything until Close or cancellation, as run.rs
// holds the BuiltApplication of build::run while the app is built for a device:
// the Xcode script reads the options and the export reads the plist.
func runBuild(ctx context.Context, opts BuildOptions, noiseLevel cm.NoiseLevel, dirs BuildDirs, deps BuildDeps, keep bool) (result *BuiltApplication, resultErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	policy := newSigningPolicy(deps)
	built := &BuiltApplication{policy: policy}
	keepBuilt := false
	defer func() {
		if !keepBuilt {
			if e := built.Close(); e != nil {
				result = nil
				resultErr = errors.Join(resultErr, e)
			}
		}
		resultErr = policy.clean(resultErr)
	}()
	lookup := deps.EnvLookup
	if lookup == nil {
		lookup = func(k string) (string, bool) { v, ok := policy.host[k]; return v, ok && deps.Environ != nil }
	}
	envLookup := snapshotLookup(lookup, policy)
	if deps.SigningDeps.EnvLookup == nil {
		deps.SigningDeps.EnvLookup = envLookup
	} else {
		deps.SigningDeps.EnvLookup = snapshotLookup(deps.SigningDeps.EnvLookup, policy)
	}
	creds, err := AuthCredentialsFromEnv(envLookup)
	if err != nil {
		return nil, err
	}
	checkInputs := func() error {
		for _, entry := range []struct {
			destination string
			data        any
		}{
			{"cli-options-server.json response", opts},
			{"project.pbxproj", []any{dirs, deps.OutDir, deps.TauriConfig, deps.ConfigMetadata}},
			{"beforeBuildCommand", deps.BeforeBuild},
			{"resources", deps.Resources},
			{"Info.plist", []any{deps.FileAssociationsPlist, deps.InfoPlistPath}},
		} {
			if e := policy.checkJSON(entry.destination, entry.data); e != nil {
				return e
			}
		}
		return nil
	}
	if err = checkInputs(); err != nil {
		return nil, err
	}
	opts.Config, err = resolveConfigs(opts.Config)
	if err != nil {
		return nil, err
	}
	if err = policy.checkJSON("cli-options-server.json config", stringsToRawJSON(opts.Config)); err != nil {
		return nil, err
	}
	if dirs.Tauri == "" {
		return nil, errors.New("missing iOS project directory")
	}
	if !opts.Open && (deps.Runner == nil || deps.Env == nil) {
		return nil, errors.New("missing iOS runner or environment")
	}
	if opts.Open && deps.OpenXcode == nil {
		return nil, errors.New("missing Xcode opener")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = built.lock(filepath.Dir(mobile.OptionsServerFile(mobile.TargetIos, dirs.Tauri))); err != nil {
		return nil, err
	}
	if deps.OutDir != "" && filepath.Clean(deps.OutDir) != filepath.Dir(mobile.OptionsServerFile(mobile.TargetIos, dirs.Tauri)) {
		if err = built.lock(deps.OutDir); err != nil {
			return nil, err
		}
	}
	signingDeps, err := built.prepareSigning(ctx, deps, policy, creds)
	if err != nil {
		return nil, err
	}
	deps.Runner = policy.protect(ctx, deps.Runner)
	if deps.Env != nil {
		deps.Env = (&cm.Env{}).ExplicitEnvVars(policy.environment(deps.Env.ExplicitEnv(), true))
	}
	if err = checkInputs(); err != nil {
		return nil, err
	}
	goarch := deps.HostGOARCH
	if goarch == "" {
		goarch = "arm64"
	}

	buildOpts := opts.ToRootBuildOptions()
	firstTargetName := cmapple.DefaultTargetKey
	if len(opts.Targets) > 0 {
		firstTargetName = opts.Targets[0]
	}
	firstTarget, ok := cmapple.ForName(firstTargetName)
	if !ok {
		// Departure: upstream calls .unwrap() on Target::all().get(...).
		return nil, fmt.Errorf("Target %q is invalid; valid targets are %s", firstTargetName, strings.Join(cmapple.NameList(), ", "))
	}
	triple := firstTarget.Triple
	buildOpts.Target = &triple

	cliOptsInit := mobile.CliOptions{
		Dev:        false,
		Features:   append([]string(nil), buildOpts.Features...),
		Args:       append([]string(nil), buildOpts.Args...),
		NoiseLevel: noiseLevel,
		Vars:       map[string]string{},
		Config:     stringsToRawJSON(buildOpts.Config),
	}

	cfg := deps.Config
	if cfg == nil && deps.GetConfig != nil {
		c, _, err := deps.GetConfig(deps.App, deps.TauriConfig, buildOpts.Features, cliOptsInit, dirs.Tauri)
		if err != nil {
			return nil, err
		}
		cfg = c
	}
	if cfg == nil {
		return nil, errors.New("missing Apple config")
	}
	built.Config = cfg
	// Keep the temporary plist path out of the reusable caller configuration.
	copyConfig := *cfg
	cfg = &copyConfig
	if keep {
		built.Config = cfg
	}
	if err = policy.checkJSON("project.pbxproj", cfg); err != nil {
		return nil, err
	}
	if err = policy.check("project.pbxproj", cfg.ProjectDir(), cfg.Scheme(), cfg.App().Identifier(), cfg.App().StylizedName()); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}

	if deps.EnsureInit != nil {
		if err := deps.EnsureInit(deps.TauriConfig, deps.App, cfg.ProjectDir(), opts.CI); err != nil {
			return nil, err
		}
	}
	resources, err := readResources(policy, deps.Resources)
	if err != nil {
		return nil, err
	}
	// Merge Info.plist following build.rs:235-268.
	infoPlistPath := filepath.Join(cfg.ProjectDir(), cfg.Scheme(), "Info.plist")
	srcPlists := []helpers.PlistKind{
		helpers.PlistPath(infoPlistPath),
		helpers.PlistDict(map[string]any{
			"CFBundleShortVersionString": cfg.BundleVersionShort(),
		}),
	}
	if p := filepath.Join(dirs.Tauri, "Info.plist"); fileExists(p) {
		srcPlists = append(srcPlists, helpers.PlistPath(p))
	}
	if p := filepath.Join(dirs.Tauri, "Info.ios.plist"); fileExists(p) {
		srcPlists = append(srcPlists, helpers.PlistPath(p))
	}
	if deps.InfoPlistPath != nil {
		srcPlists = append(srcPlists, helpers.PlistPath(*deps.InfoPlistPath))
	}
	if len(deps.FileAssociationsPlist) > 0 {
		srcPlists = append(srcPlists, helpers.PlistDict(deps.FileAssociationsPlist))
	}
	mergedInfo, err := helpers.MergePlist(srcPlists)
	if err != nil {
		return nil, err
	}
	infoBytes, err := helpers.MarshalPlistXML(mergedInfo)
	if err != nil {
		return nil, fmt.Errorf("failed to save merged Info.plist file %s: %w", infoPlistPath, err)
	}
	if err = policy.checkJSON(infoPlistPath, mergedInfo); err != nil {
		return nil, err
	}
	if err = policy.check(infoPlistPath, infoPlistPath, string(infoBytes)); err != nil {
		return nil, err
	}
	// Start from user's ExportOptions.plist so inferred project settings never override it.
	exportOptionsPath := filepath.Join(cfg.ProjectDir(), "ExportOptions.plist")
	exportOptions := make(map[string]any)
	if fileExists(exportOptionsPath) {
		raw, err := os.ReadFile(exportOptionsPath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse plist from %s: %w", exportOptionsPath, err)
		}
		parsed, err := helpers.ParsePlistXML(raw)
		if err != nil {
			return nil, fmt.Errorf("failed to parse plist from %s: %w", exportOptionsPath, err)
		}
		exportOptions = parsed
	}
	if opts.ExportMethod != nil {
		if deps.XcodeVersion == nil {
			return nil, errors.New("failed to determine Xcode version")
		}
		xcodeVer, err := deps.XcodeVersion()
		if err != nil {
			return nil, fmt.Errorf("failed to determine Xcode version: %w", err)
		}
		methodName, err := ExportMethodNameForXcode(*opts.ExportMethod, xcodeVer)
		if err != nil {
			return nil, err
		}
		exportOptions["method"] = methodName
	}

	if err = policy.checkJSON(exportOptionsPath, exportOptions); err != nil {
		return nil, err
	}
	pbx, err := LoadPbxproj(cfg)
	if err != nil {
		return nil, err
	}
	if err = policy.check(pbx.Path, pbx.Path, pbx.Serialize()); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if !opts.Open {
		if deps.EnsureRuntime != nil {
			if err := deps.EnsureRuntime(); err != nil {
				return nil, err
			}
		} else if deps.Runner != nil {
			if err := EnsureIOSRuntimeInstalled(deps.Runner, nil); err != nil {
				return nil, err
			}
		}
	}

	kc, pp, err := SigningFromEnvWithDeps(signingDeps)
	if err != nil {
		return nil, err
	}
	built.keychain = kc
	built.provisioningProfile = pp

	if err = ctx.Err(); err != nil {
		return nil, err
	}
	pc := ProjectConfigFromSigning(kc, pp)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	SynchronizeProjectConfig(cfg, deps.ConfigMetadata, pbx, exportOptions, pc, opts.Debug)
	if err = policy.check(pbx.Path, pbx.Serialize()); err != nil {
		return nil, err
	}
	if err = policy.checkJSON(exportOptionsPath, exportOptions); err != nil {
		return nil, err
	}
	if len(exportOptions) > 0 {
		tmpDir := dirs.Tauri
		if built.session != nil {
			tmpDir = built.session.dir
		}
		tmpFile, err := os.CreateTemp(tmpDir, "tauri-export-options-*.plist")
		if err != nil {
			return nil, fmt.Errorf("failed to create temporary file: %w", err)
		}
		tmpPath := tmpFile.Name()
		built.exportOptionsTmp = tmpPath
		data, err := helpers.MarshalPlistXML(exportOptions)
		if err != nil {
			_ = tmpFile.Close()
			return nil, fmt.Errorf("failed to save export options plist file %s: %w", tmpPath, err)
		}
		if err = policy.check(exportOptionsPath, string(data)); err != nil {
			_ = tmpFile.Close()
			return nil, err
		}
		if _, err := tmpFile.Write(data); err != nil {
			_ = tmpFile.Close()
			return nil, fmt.Errorf("failed to save export options plist file %s: %w", tmpPath, err)
		}
		if err := tmpFile.Close(); err != nil {
			return nil, fmt.Errorf("failed to save export options plist file %s: %w", tmpPath, err)
		}
		cfg.SetExportOptionsPlistPath(tmpPath)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	profile := cm.ProfileRelease
	if opts.Debug {
		profile = cm.ProfileDebug
	}

	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if deps.SetupBuild != nil {
		if err := deps.SetupBuild(&buildOpts, deps.TauriConfig, dirs); err != nil {
			return nil, err
		}
	}

	cliOpts := mobile.CliOptions{
		Dev:          false,
		Features:     append([]string(nil), buildOpts.Features...),
		Args:         append([]string(nil), buildOpts.Args...),
		NoiseLevel:   noiseLevel,
		Vars:         map[string]string{},
		Config:       stringsToRawJSON(buildOpts.Config),
		TargetDevice: opts.TargetDevice,
	}
	if err = policy.checkJSON("cli-options-server.json response", cliOpts); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	environ, err := policy.publishedEnv(nil)
	if err != nil {
		return nil, err
	}
	if err = injectResources(cfg, deps.Resources, resources); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(infoPlistPath), 0o755); err != nil {
		return nil, fmt.Errorf("failed to save merged Info.plist file %s: %w", infoPlistPath, err)
	}
	if err := os.WriteFile(infoPlistPath, infoBytes, 0o644); err != nil {
		return nil, fmt.Errorf("failed to save merged Info.plist file %s: %w", infoPlistPath, err)
	}

	if pbx.HasChanges() {
		if err := pbx.Save(); err != nil {
			return nil, fmt.Errorf("failed to save pbxproj file %s: %w", pbx.Path, err)
		}
	}

	if !deps.SetupRunsBeforeBuild {
		if err = deps.BeforeBuild.run(deps.Runner, triple, opts.Debug); err != nil {
			return nil, err
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	// Refresh ignored input and output lists after the hook can generate sources,
	// before Xcode plans its build phases (including --open).
	useGo, err := goBuildPhase(cfg.ProjectDir())
	if err != nil {
		return nil, err
	}
	if useGo {
		if _, err = PrepareGoBuild(cfg.App().RootDir(), cfg.ProjectDir()); err != nil {
			return nil, err
		}
	}
	handle, err := mobile.WriteOptions(mobile.TargetIos, dirs.Tauri, cliOpts, environ)
	if err != nil {
		return nil, err
	}
	built.optionsHandle = handle

	if opts.Open {
		if err := OpenAndWait(cfg, deps.Env, func(dir string, env *cm.Env) error { return policy.clean(deps.OpenXcode(dir, env)) }); err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		keepBuilt = true
		built.closeOnCancel(ctx)
		return built, nil
	}

	targets, err := ResolveIOSTargets(opts, deps.Env, deps.DeviceHooks)
	if err != nil {
		return nil, err
	}

	readSDK := deps.ReadSDKSettings
	if readSDK == nil {
		readSDK = os.ReadFile
	}

	var outFiles []string
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		appVersion := cfg.BundleVersion()
		if opts.BuildNumber != nil {
			appVersion = fmt.Sprintf("%s.%d", appVersion, *opts.BuildNumber)
		}
		skipSigning := opts.NoSign || creds != nil

		if !(opts.ArchiveOnly || opts.NoSign) {
			buildCfg := cmapple.NewBuildConfig().AllowProvisioningUpdates()
			if creds != nil {
				buildCfg = buildCfg.AuthenticationCredentials(*creds)
			}
			if skipSigning {
				buildCfg = buildCfg.SkipCodesign()
			}
			if err := target.BuildWithReader(deps.Runner, readSDK, nil, cfg, deps.Env, profile, buildCfg, goarch); err != nil {
				return nil, fmt.Errorf("failed to build iOS app: %w", err)
			}
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		archiveCfg := cmapple.NewArchiveConfig().AllowProvisioningUpdates()
		if creds != nil {
			archiveCfg = archiveCfg.AuthenticationCredentials(*creds)
		}
		if skipSigning {
			archiveCfg = archiveCfg.SkipCodesign()
		}
		if err := target.ArchiveWithReader(deps.Runner, readSDK, cfg, deps.Env, noiseLevel, profile, &appVersion, archiveCfg, goarch); err != nil {
			return nil, fmt.Errorf("failed to archive iOS app: %w", err)
		}

		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if opts.ArchiveOnly {
			outFiles = append(outFiles, filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive"))
			continue
		}

		outDir := filepath.Join(cfg.ExportDir(), target.Arch)
		if target.SDK == "iphonesimulator" {
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create Xcode output directory %s: %w", outDir, err)
			}
			appPath := filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive", "Products", "Applications", cfg.App().StylizedName()+".app")
			dest := filepath.Join(outDir, filepath.Base(appPath))
			if fileExists(dest) {
				if err := os.RemoveAll(dest); err != nil {
					return nil, fmt.Errorf("failed to remove previous app %s: %w", dest, err)
				}
			}
			if err := os.Rename(appPath, dest); err != nil {
				return nil, fmt.Errorf("failed to rename app %s: %w", appPath, err)
			}
			outFiles = append(outFiles, dest)
		} else if opts.NoSign {
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create Xcode output directory %s: %w", outDir, err)
			}
			appPath := filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive", "Products", "Applications", cfg.App().StylizedName()+".app")
			ipaPath := filepath.Join(outDir, cfg.App().StylizedName()+".ipa")
			if err := CreateIPA(appPath, ipaPath); err != nil {
				return nil, err
			}
			outFiles = append(outFiles, ipaPath)
		} else {
			if skipSigning {
				if err := signWithDummyCert(cfg, signingDeps, deps.GenerateSelfSignedP12); err != nil {
					return nil, err
				}
			}
			exportCfg := cmapple.NewExportConfig().AllowProvisioningUpdates()
			if creds != nil {
				exportCfg = exportCfg.AuthenticationCredentials(*creds)
			}
			if err := target.Export(deps.Runner, cfg, deps.Env, noiseLevel, exportCfg); err != nil {
				return nil, fmt.Errorf("failed to export iOS app: %w", err)
			}
			if ipaPath, err := cfg.IpaPath(); err == nil {
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					return nil, fmt.Errorf("failed to create Xcode output directory %s: %w", outDir, err)
				}
				dest := filepath.Join(outDir, filepath.Base(ipaPath))
				if err := os.Rename(ipaPath, dest); err != nil {
					return nil, fmt.Errorf("failed to rename IPA %s: %w", ipaPath, err)
				}
				outFiles = append(outFiles, dest)
			}
		}
	}

	if err = policy.check("build output paths", outFiles...); err != nil {
		return nil, err
	}
	built.OutFiles = outFiles
	if len(outFiles) > 0 {
		if deps.LogFinished != nil {
			deps.LogFinished(outFiles, "iOS Bundle")
		} else {
			mobile.LogFinished(outFiles, "iOS Bundle")
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if keep {
		keepBuilt = true
		built.closeOnCancel(ctx)
	}
	return built, nil
}

func signWithDummyCert(cfg *cmapplecfg.Config, deps SigningDeps, genFn func(password string) ([]byte, error)) (result error) {
	d := deps.withDefaults()
	password, err := d.RandomID(16)
	if err != nil {
		return err
	}
	if d.policy != nil {
		d.policy.add("generated certificate password", password)
	}
	if genFn == nil {
		return errors.New("failed to create self signed certificate: no generator configured")
	}
	certBytes, err := genFn(password)
	if err != nil {
		return fmt.Errorf("failed to create self signed certificate: %w", err)
	}
	if d.policy != nil {
		d.policy.add("generated certificate", string(certBytes))
	}
	tmpDir, err := d.MkdirTemp("", "tauri-ios-dummy-cert-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	certPath := filepath.Join(tmpDir, "cert.p12")
	if err := privateFile(certPath, certBytes); err != nil {
		return fmt.Errorf("failed to write certificate %s: %w", certPath, err)
	}
	kc, err := NewKeychainWithCertificateFile(certPath, password, d)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, kc.Close()) }()

	appDir := filepath.Join(cfg.ExportDir(), cfg.Scheme()+".xcarchive", "Products", "Applications", cfg.App().StylizedName()+".app")
	entitlements := filepath.Join(cfg.ProjectDir(), cfg.Scheme(), cfg.Scheme()+".entitlements")
	return kc.Sign(filepath.Join(appDir, cfg.App().StylizedName()), entitlements, false)
}

// CreateIPA mirrors create_ipa in src/mobile/ios/build.rs.
func CreateIPA(appPath, ipaPath string) error {
	f, err := os.Create(ipaPath)
	if err != nil {
		return fmt.Errorf("failed to create IPA file %s: %w", ipaPath, err)
	}
	zw := zip.NewWriter(f)

	addDir := func(name string) error {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		hdr.SetMode(os.ModeDir | 0o755)
		_, err := zw.CreateHeader(hdr)
		return err
	}

	if err := addDir("Payload/"); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return fmt.Errorf("failed to add Payload directory to zip: %w", err)
	}

	var items []string
	stack := []string{appPath}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		info, err := os.Stat(cur)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return fmt.Errorf("failed to read directory %s: %w", cur, err)
		}
		items = append(items, cur)
		if info.IsDir() {
			entries, err := os.ReadDir(cur)
			if err != nil {
				_ = zw.Close()
				_ = f.Close()
				return fmt.Errorf("failed to read directory %s: %w", cur, err)
			}
			for _, e := range entries {
				stack = append(stack, filepath.Join(cur, e.Name()))
			}
		}
	}

	parent := filepath.Dir(appPath)
	for _, p := range items {
		rel, err := filepath.Rel(parent, p)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return err
		}
		nameInZip := "Payload/" + filepath.ToSlash(rel)
		info, err := os.Stat(p)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return err
		}
		if info.IsDir() {
			if err := addDir(nameInZip + "/"); err != nil {
				_ = zw.Close()
				_ = f.Close()
				return fmt.Errorf("failed to add directory to zip: %w", err)
			}
			continue
		}
		hdr := &zip.FileHeader{
			Name:   nameInZip,
			Method: zip.Deflate,
		}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return fmt.Errorf("failed to start file in zip: %w", err)
		}
		src, err := os.Open(p)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return fmt.Errorf("failed to open file %s: %w", p, err)
		}
		_, copyErr := io.Copy(w, src)
		_ = src.Close()
		if copyErr != nil {
			_ = zw.Close()
			_ = f.Close()
			return fmt.Errorf("failed to copy file to zip: %w", copyErr)
		}
	}

	if err := zw.Close(); err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to finish zip: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to finish zip: %w", err)
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func stringsToRawJSON(items []string) []json.RawMessage {
	if len(items) == 0 {
		return nil
	}
	out := make([]json.RawMessage, len(items))
	for i, s := range items {
		out[i] = json.RawMessage(s)
	}
	return out
}

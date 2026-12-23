// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/mod.rs.
//
// Scope (C3: "gouri ios init"):
//   - Constants, command structure (InitOptions, CommandKind, InitCommandSpec)
//   - GetConfig (semver prerelease stripping, bundle versions, development team
//     lookup, framework/vendor_framework classification, env var setup)
//   - SigningFromEnv / ProjectConfig (validation & warnings; Keychain/profile
//     parsing belongs to C7)
//   - LoadPbxproj / SynchronizeProjectConfig / SynchronizeExportOptions
//     (minimal faithful pbxproj section parser & plist dictionary merging)
//   - MergePlistDict / MergeEntitlements helpers
//   - EnsureIOSRuntimeInstalled (via util.RunCommand)
//   - Device/simulator prompt hooks (plugged in by C5 dev/run and C7 build)
//
// Resource injection (InjectResources) is intentionally omitted here because it
// depends on tauri-utils ResourcePaths (awaiting PR #183).
//
// Plug-in points left for later slices:
//   - C5 (ios dev, run, xcode-script): Dev/Run/XcodeScript commands,
//     ConnectedDevicePrompt, SimulatorPrompt, DevicePrompt, DetectTargetOK,
//     OpenAndWait.
//   - C7 (ios build, signing): Build command, Keychain/ProvisioningProfile
//     parsing inside SigningFromEnv and ProjectConfigFromSigning.
//
// No new command is wired into cmd/gouri in C3; call Init() from cmd/gouri later.

// Package ios implements the iOS project initialization port from tauri-cli 2.12.6.
package ios

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/teams"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

const (
	// AppleDevelopmentTeamEnvVarName mirrors APPLE_DEVELOPMENT_TEAM_ENV_VAR_NAME.
	AppleDevelopmentTeamEnvVarName = "APPLE_DEVELOPMENT_TEAM"
	// LibOutputFileName mirrors LIB_OUTPUT_FILE_NAME.
	LibOutputFileName = "libapp.a"
	// DefaultMinSystemVersion is tauri-utils' default bundle.iOS.minimumSystemVersion.
	DefaultMinSystemVersion = "15.0"
)

// CommandKind identifies the subcommands mirroring enum Commands in src/mobile/ios/mod.rs.
type CommandKind int

const (
	CommandInit CommandKind = iota
	CommandDev
	CommandBuild
	CommandRun
	CommandXcodeScript
)

// InitOptions mirrors struct InitOptions in src/mobile/ios/mod.rs.
type InitOptions struct {
	CI                 bool
	ReinstallDeps      bool
	SkipTargetsInstall bool
	Config             []string
}

// BundleResources mirrors crate::helpers::config::BundleResources.
type BundleResources struct {
	List []string
	Map  map[string]string
}

// IOSBundleConfig mirrors the iOS fields of crate::helpers::config::BundleConfig.
type IOSBundleConfig struct {
	BundleVersion        *string
	DevelopmentTeam      *string
	Frameworks           []string
	MinimumSystemVersion *string
	Template             *string
}

// BundleConfig mirrors the subset of crate::helpers::config::BundleConfig read by ios init.
type BundleConfig struct {
	IOS       IOSBundleConfig
	Resources *BundleResources
}

// TauriConfig mirrors the subset of crate::helpers::config::Config read by ios/mod.rs and project.rs.
type TauriConfig struct {
	Version *string
	Bundle  BundleConfig
}

// ConfigMetadata mirrors the subset of crate::helpers::config::ConfigMetadata read by synchronize_project_config.
type ConfigMetadata struct {
	ProductName *string
}

// semverVersion holds a parsed major.minor.patch[-pre][+build] version.
type semverVersion struct {
	major uint64
	minor uint64
	patch uint64
	pre   string
	build string
}

func isSemverIdent(s string, allowLeadingZero bool) bool {
	if s == "" {
		return false
	}
	if !allowLeadingZero && len(s) > 1 && s[0] == '0' {
		allDigits := true
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func parseSemverNum(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	return v, err == nil
}

func parseSemver(input string) (semverVersion, bool) {
	rest := input
	var build string
	if idx := strings.IndexByte(rest, '+'); idx >= 0 {
		build = rest[idx+1:]
		rest = rest[:idx]
		if build == "" {
			return semverVersion{}, false
		}
		for _, part := range strings.Split(build, ".") {
			if !isSemverIdent(part, true) {
				return semverVersion{}, false
			}
		}
	}
	var pre string
	if idx := strings.IndexByte(rest, '-'); idx >= 0 {
		pre = rest[idx+1:]
		rest = rest[:idx]
		if pre == "" {
			return semverVersion{}, false
		}
		for _, part := range strings.Split(pre, ".") {
			if !isSemverIdent(part, false) {
				return semverVersion{}, false
			}
		}
	}
	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return semverVersion{}, false
	}
	maj, ok := parseSemverNum(parts[0])
	if !ok {
		return semverVersion{}, false
	}
	min, ok := parseSemverNum(parts[1])
	if !ok {
		return semverVersion{}, false
	}
	pat, ok := parseSemverNum(parts[2])
	if !ok {
		return semverVersion{}, false
	}
	return semverVersion{major: maj, minor: min, patch: pat, pre: pre, build: build}, true
}

// stripSemverPrerelease mirrors crate::helpers::strip_semver_prerelease_tag.
func stripSemverPrerelease(v *semverVersion) error {
	if v.pre != "" {
		if _, number, ok := strings.Cut(v.pre, "."); ok {
			v.pre = ""
			prefix := ""
			if v.build != "" {
				// Upstream quirk preserved verbatim: formats `.{build}` instead of `{build}.`.
				prefix = "." + v.build
			}
			newBuild := prefix + number
			if newBuild == "" {
				return fmt.Errorf("failed to parse semver: bundle version %q prerelease is invalid", number)
			}
			for _, part := range strings.Split(newBuild, ".") {
				if !isSemverIdent(part, true) {
					return fmt.Errorf("failed to parse semver: bundle version %q prerelease is invalid", number)
				}
			}
			v.build = newBuild
		}
	}
	return nil
}

// formatBundleVersionFromSemver serializes major.minor.patch[.build].
func formatBundleVersionFromSemver(v semverVersion) string {
	if v.build == "" {
		return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch)
	}
	return fmt.Sprintf("%d.%d.%d.%s", v.major, v.minor, v.patch, v.build)
}

// StripSemverPrereleaseTag mirrors crate::helpers::strip_semver_prerelease_tag.
func StripSemverPrereleaseTag(version string) (string, error) {
	v, ok := parseSemver(version)
	if !ok {
		return "", fmt.Errorf("invalid semver %q", version)
	}
	if err := stripSemverPrerelease(&v); err != nil {
		return "", err
	}
	return formatBundleVersionFromSemver(v), nil
}

// GetConfigEnv provides injectable environment access for GetConfig.
type GetConfigEnv struct {
	Runner    cmutil.Runner
	EnvLookup func(string) (string, bool)
	EnvSetter func(key, value string)
}

// GetConfig mirrors crate::mobile::ios::get_config.
func GetConfig(
	a *app.App,
	tauriCfg TauriConfig,
	features []string,
	cliOpts mobile.CliOptions,
	tauriDir string,
	envHooks GetConfigEnv,
) (*cmapplecfg.Config, cmapplecfg.Metadata, error) {
	envLookup := envHooks.EnvLookup
	if envLookup == nil {
		envLookup = func(string) (string, bool) { return "", false }
	}

	iosFeatures := make([]string, 0, len(cliOpts.Features)+len(features))
	iosFeatures = append(iosFeatures, cliOpts.Features...)
	iosFeatures = append(iosFeatures, features...)

	var bundleVersion *string
	rawBundleSrc := tauriCfg.Bundle.IOS.BundleVersion
	if rawBundleSrc == nil {
		rawBundleSrc = tauriCfg.Version
	}
	if rawBundleSrc != nil {
		src := *rawBundleSrc
		if v, ok := parseSemver(src); ok {
			if v.pre != "" {
				slog.Warn("CFBundleVersion cannot have prerelease tag; stripping", "version", src)
				if err := stripSemverPrerelease(&v); err != nil {
					return nil, cmapplecfg.Metadata{}, err
				}
			}
			formatted := formatBundleVersionFromSemver(v)
			bundleVersion = &formatted
		} else {
			cp := src
			bundleVersion = &cp
		}
	}

	var fullShort *string
	if tauriCfg.Version != nil {
		src := *tauriCfg.Version
		if v, ok := parseSemver(src); ok {
			if v.pre != "" {
				slog.Warn("CFBundleShortVersionString cannot have prerelease tag; stripping", "version", src)
				if err := stripSemverPrerelease(&v); err != nil {
					return nil, cmapplecfg.Metadata{}, err
				}
			}
			formatted := formatBundleVersionFromSemver(v)
			fullShort = &formatted
		} else {
			cp := src
			fullShort = &cp
		}
	} else {
		fullShort = bundleVersion
	}

	var bundleVersionShort *string
	if fullShort != nil {
		full := *fullShort
		parts := strings.Split(full, ".")
		get := func(i int) string {
			if i < len(parts) {
				return parts[i]
			}
			return "0"
		}
		short := fmt.Sprintf("%s.%s.%s", get(0), get(1), get(2))
		if short != full {
			slog.Warn(
				"CFBundleShortVersionString must contain exactly three dot separated integers; normalizing",
				"from", full, "to", short,
			)
		}
		bundleVersionShort = &short
	}

	var devTeam *string
	if envTeam, ok := envLookup(AppleDevelopmentTeamEnvVarName); ok {
		cp := envTeam
		devTeam = &cp
	} else if tauriCfg.Bundle.IOS.DevelopmentTeam != nil {
		cp := *tauriCfg.Bundle.IOS.DevelopmentTeam
		devTeam = &cp
	} else if envHooks.Runner != nil {
		foundTeams, _ := teams.FindDevelopmentTeams(envHooks.Runner)
		switch len(foundTeams) {
		case 0:
			slog.Warn(
				"No code signing certificates found. Set `bundle > iOS > developmentTeam` or " +
					AppleDevelopmentTeamEnvVarName + ".",
			)
		case 1:
			// Upstream leaves development_team as None when 1 cert is present.
		default:
			names := make([]string, len(foundTeams))
			for i, tm := range foundTeams {
				names[i] = fmt.Sprintf("%s (ID: %s)", tm.Name, tm.ID)
			}
			slog.Warn(
				"Multiple code signing certificates found; set `bundle > iOS > developmentTeam` or "+
					AppleDevelopmentTeamEnvVarName+".",
				"available", strings.Join(names, ", "),
			)
		}
	}

	var minSysVer string
	if tauriCfg.Bundle.IOS.MinimumSystemVersion != nil {
		minSysVer = *tauriCfg.Bundle.IOS.MinimumSystemVersion
	} else {
		minSysVer = DefaultMinSystemVersion
	}

	raw := cmapplecfg.Raw{
		DevelopmentTeam:    devTeam,
		IOSFeatures:        iosFeatures,
		BundleVersion:      bundleVersion,
		BundleVersionShort: bundleVersionShort,
		IOSVersion:         &minSysVer,
	}
	cfg, err := cmapplecfg.FromRaw(a, &raw)
	if err != nil {
		return nil, cmapplecfg.Metadata{}, fmt.Errorf("failed to create Apple configuration: %w", err)
	}

	var vendorFrameworks []string
	var frameworks []string
	for _, fw := range tauriCfg.Bundle.IOS.Frameworks {
		// Match mod.rs:247-265 / std::path::Path component semantics:
		//   - extension absent or empty -> push original `fw` string verbatim (preserves parent dir)
		//   - extension == "framework" -> push file_stem (normalizes trailing "/." and "/")
		//   - otherwise -> push relativized vendor framework path
		stem, _, ext, hasExt := rustPathSplitStemExt(fw)
		if !hasExt || ext == "" {
			frameworks = append(frameworks, fw)
		} else if ext == "framework" {
			frameworks = append(frameworks, stem)
		} else {
			joined := cmutil.PrefixPath(tauriDir, fw)
			vendorFrameworks = append(vendorFrameworks, cmutil.RelativizePath(joined, cfg.ProjectDir()))
		}
	}

	var cargoArgs []string
	if cliOpts.Args != nil {
		cargoArgs = append([]string(nil), cliOpts.Args...)
	}
	meta := cmapplecfg.Metadata{
		Supported: true,
		IOS: cmapplecfg.Platform{
			CargoArgs:        cargoArgs,
			Features:         iosFeatures,
			Frameworks:       frameworks,
			VendorFrameworks: vendorFrameworks,
		},
	}

	if envHooks.EnvSetter != nil {
		envHooks.EnvSetter("TAURI_IOS_PROJECT_PATH", cfg.ProjectDir())
		envHooks.EnvSetter("TAURI_IOS_APP_NAME", cfg.App().Name())
	}

	return cfg, meta, nil
}

// SigningEnv holds raw signing env vars validated by SigningFromEnv.
// Real Keychain / ProvisioningProfile decoding belongs to slice C7.
type SigningEnv struct {
	HasCertificate         bool
	HasCertificatePassword bool
	HasMobileProvision     bool
}

// SigningFromEnv mirrors the env var checks and warnings of signing_from_env.
// Actual Keychain/ProvisioningProfile parsing belongs to slice C7.
func SigningFromEnv(envLookup func(string) (string, bool)) SigningEnv {
	_, hasCert := envLookup("IOS_CERTIFICATE")
	_, hasPass := envLookup("IOS_CERTIFICATE_PASSWORD")
	_, hasProv := envLookup("IOS_MOBILE_PROVISION")

	hasKeychain := false
	switch {
	case hasCert && hasPass:
		hasKeychain = true
		slog.Info("Reading iOS certificates from environment")
	case hasCert && !hasPass:
		slog.Warn("The IOS_CERTIFICATE environment variable is set but not IOS_CERTIFICATE_PASSWORD. Ignoring the certificate...")
	}
	if !hasProv && hasKeychain {
		slog.Warn("IOS_CERTIFICATE is set but IOS_MOBILE_PROVISION is not set. Signing will fail unless the profile is set in your Xcode project.")
	}
	return SigningEnv{
		HasCertificate:         hasKeychain,
		HasCertificatePassword: hasPass,
		HasMobileProvision:     hasProv,
	}
}

// ProjectConfig mirrors crate::mobile::ios::ProjectConfig.
type ProjectConfig struct {
	CodeSignIdentity        *string
	TeamID                  *string
	ProvisioningProfileUUID *string
}

// MergePlistDict merges keys from override into base, recursively merging nested
// map[string]any dictionaries while preserving keys only present in base.
func MergePlistDict(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for k, v := range base {
		out[k] = v
	}
	for k, ov := range override {
		if bv, exists := out[k]; exists {
			bm, bok := bv.(map[string]any)
			om, ook := ov.(map[string]any)
			if bok && ook {
				out[k] = MergePlistDict(bm, om)
				continue
			}
		}
		out[k] = ov
	}
	return out
}

// MergeEntitlements merges entitlement dictionaries (override wins on scalar
// keys; nested dictionaries merge recursively; existing keys are retained).
func MergeEntitlements(base, override map[string]any) map[string]any {
	return MergePlistDict(base, override)
}

// --- Minimal faithful pbxproj section parser & mutator (src/helpers/pbxproj.rs) ---

// PbxprojQuote mirrors pbxproj::quote.
func PbxprojQuote(value string) string {
	s := strings.ReplaceAll(value, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// PbxprojUnquote mirrors pbxproj::unquote.
func PbxprojUnquote(value string) string {
	if !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, `"`) || len(value) < 2 {
		return value
	}
	inner := value[1 : len(value)-1]
	var b strings.Builder
	b.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
			b.WriteByte(inner[i])
			continue
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}

type buildSettingLocation struct {
	added    bool
	line     int
	endLine  int
	anchor   int
	addIndex int
}

// BuildSetting mirrors pbxproj::BuildSettings.
type BuildSetting struct {
	indentation string
	loc         buildSettingLocation
	Key         string
	Value       string
}

// XCBuildConfiguration mirrors pbxproj::XCBuildConfiguration.
type XCBuildConfiguration struct {
	buildSettings       []BuildSetting
	buildSettingsEndSet bool
	buildSettingsEnd    int
}

// GetBuildSetting mirrors XCBuildConfiguration::get_build_setting.
func (c *XCBuildConfiguration) GetBuildSetting(key string) (BuildSetting, bool) {
	for _, s := range c.buildSettings {
		if s.Key == key {
			return s, true
		}
	}
	return BuildSetting{}, false
}

// BuildConfigurationRef mirrors pbxproj::BuildConfigurationRef.
type BuildConfigurationRef struct {
	ID       string
	Comments string
}

// XCConfigurationList mirrors pbxproj::XCConfigurationList.
type XCConfigurationList struct {
	Comment             string
	BuildConfigurations []BuildConfigurationRef
}

// Pbxproj mirrors crate::helpers::pbxproj::Pbxproj.
type Pbxproj struct {
	Path                 string
	rawLines             []string
	XCBuildConfiguration map[string]*XCBuildConfiguration
	XCConfigurationList  map[string]*XCConfigurationList
	additions            map[int][]string
	removedLines         map[int]struct{}
	hasChanges           bool
}

func splitAtIndentation(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f' && c != '\v' {
			return s[:i], s[i:], true
		}
	}
	return "", "", false
}

// ParsePbxprojBytes parses project.pbxproj contents mirroring pbxproj::parse.
func ParsePbxprojBytes(path string, contents []byte) *Pbxproj {
	proj := &Pbxproj{
		Path:                 path,
		rawLines:             strings.Split(string(contents), "\n"),
		XCBuildConfiguration: make(map[string]*XCBuildConfiguration),
		XCConfigurationList:  make(map[string]*XCConfigurationList),
		additions:            make(map[int][]string),
		removedLines:         make(map[int]struct{}),
	}

	const (
		stateIdle = iota
		stateBC
		stateBCObject
		stateBCSettings
		stateCL
		stateCLObject
		stateCLConfigs
	)
	state := stateIdle
	curID := ""

	for i := 0; i < len(proj.rawLines); i++ {
		line := proj.rawLines[i]
		switch state {
		case stateIdle:
			if line == "/* Begin XCBuildConfiguration section */" {
				state = stateBC
			} else if line == "/* Begin XCConfigurationList section */" {
				state = stateCL
			}
		case stateBC:
			if line == "/* End XCBuildConfiguration section */" {
				state = stateIdle
			} else if _, token, ok := splitAtIndentation(line); ok {
				id := token
				if sp := strings.IndexAny(token, " \t"); sp >= 0 {
					id = token[:sp]
				}
				proj.XCBuildConfiguration[id] = &XCBuildConfiguration{}
				curID = id
				state = stateBCObject
			}
		case stateBCObject:
			if strings.Contains(line, "buildSettings") {
				state = stateBCSettings
			} else if _, token, ok := splitAtIndentation(line); ok && token == "};" {
				state = stateBC
			}
		case stateBCSettings:
			if indent, token, ok := splitAtIndentation(line); ok {
				if token == "};" {
					bc := proj.XCBuildConfiguration[curID]
					bc.buildSettingsEnd = i
					bc.buildSettingsEndSet = true
					state = stateBCObject
				} else {
					assignment := strings.TrimRight(token, ";")
					if k, v, found := strings.Cut(assignment, " = "); found {
						startLine := i
						endLine := i
						val := v
						if val == "(" {
							var sb strings.Builder
							sb.WriteString(val)
							for i+1 < len(proj.rawLines) {
								i++
								nl := proj.rawLines[i]
								endLine = i
								sb.WriteString(nl)
								sb.WriteByte('\n')
								if _, nt, nok := splitAtIndentation(nl); nok && nt == ");" {
									break
								}
							}
							val = sb.String()
						} else {
							val = strings.TrimSpace(val)
						}
						bc := proj.XCBuildConfiguration[curID]
						bc.buildSettings = append(bc.buildSettings, BuildSetting{
							indentation: indent,
							loc:         buildSettingLocation{line: startLine, endLine: endLine},
							Key:         strings.TrimSpace(k),
							Value:       val,
						})
					}
				}
			}
		case stateCL:
			if line == "/* End XCConfigurationList section */" {
				state = stateIdle
			} else if _, token, ok := splitAtIndentation(line); ok {
				id, comment, found := strings.Cut(token, " ")
				if !found {
					continue
				}
				proj.XCConfigurationList[id] = &XCConfigurationList{
					Comment: strings.TrimSuffix(comment, " = {"),
				}
				curID = id
				state = stateCLObject
			}
		case stateCLObject:
			if strings.Contains(line, "buildConfigurations") {
				state = stateCLConfigs
			} else if _, token, ok := splitAtIndentation(line); ok && token == "};" {
				state = stateCL
			}
		case stateCLConfigs:
			if _, token, ok := splitAtIndentation(line); ok {
				if token == ");" {
					state = stateCLObject
				} else {
					bcID, comments, found := strings.Cut(token, " ")
					if !found {
						continue
					}
					cl := proj.XCConfigurationList[curID]
					cl.BuildConfigurations = append(cl.BuildConfigurations, BuildConfigurationRef{
						ID:       bcID,
						Comments: strings.TrimSuffix(comments, ","),
					})
				}
			}
		}
	}
	return proj
}

// LoadPbxproj mirrors crate::mobile::ios::load_pbxproj.
func LoadPbxproj(cfg *cmapplecfg.Config) (*Pbxproj, error) {
	p := filepath.Join(cfg.ProjectDir(), cfg.App().Name()+".xcodeproj", "project.pbxproj")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("failed to read pbxproj file %s: %w", p, err)
	}
	return ParsePbxprojBytes(p, data), nil
}

// SetBuildSetting mirrors Pbxproj::set_build_settings.
func (p *Pbxproj) SetBuildSetting(buildConfigID, key, value string) {
	bc, ok := p.XCBuildConfiguration[buildConfigID]
	if !ok {
		return
	}
	for i := range bc.buildSettings {
		bs := &bc.buildSettings[i]
		if bs.Key != key {
			continue
		}
		if bs.Value == value {
			return
		}
		newLine := fmt.Sprintf("%s%s = %s;", bs.indentation, key, value)
		if bs.loc.added {
			if list, ok := p.additions[bs.loc.anchor]; ok && bs.loc.addIndex < len(list) {
				list[bs.loc.addIndex] = newLine
			}
		} else {
			if bs.loc.line >= len(p.rawLines) {
				return
			}
			p.rawLines[bs.loc.line] = newLine
			for ln := bs.loc.line + 1; ln <= bs.loc.endLine; ln++ {
				p.removedLines[ln] = struct{}{}
			}
		}
		bs.Value = value
		p.hasChanges = true
		return
	}

	if !bc.buildSettingsEndSet {
		return
	}
	anchor := bc.buildSettingsEnd
	indent := ""
	if len(bc.buildSettings) > 0 {
		indent = bc.buildSettings[len(bc.buildSettings)-1].indentation
	} else if anchor < len(p.rawLines) {
		if ci, _, ok := splitAtIndentation(p.rawLines[anchor]); ok {
			indent = ci
		}
		indent += "\t"
	}
	p.additions[anchor] = append(p.additions[anchor], fmt.Sprintf("%s%s = %s;", indent, key, value))
	bc.buildSettings = append(bc.buildSettings, BuildSetting{
		indentation: indent,
		loc:         buildSettingLocation{added: true, anchor: anchor, addIndex: len(p.additions[anchor]) - 1},
		Key:         key,
		Value:       value,
	})
}

// HasChanges mirrors Pbxproj::has_changes.
func (p *Pbxproj) HasChanges() bool {
	return len(p.additions) > 0 || p.hasChanges
}

// Serialize mirrors Pbxproj::serialize.
func (p *Pbxproj) Serialize() string {
	var sb strings.Builder
	last := len(p.rawLines) - 1
	for i, line := range p.rawLines {
		if adds, ok := p.additions[i]; ok {
			for _, add := range adds {
				sb.WriteString(add)
				sb.WriteByte('\n')
			}
		}
		if _, removed := p.removedLines[i]; removed {
			continue
		}
		sb.WriteString(line)
		if i != last {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// Save mirrors Pbxproj::save.
func (p *Pbxproj) Save() error {
	return os.WriteFile(p.Path, []byte(p.Serialize()), 0o644)
}

func sortedConfigListKeys(m map[string]*XCConfigurationList) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SynchronizeProjectConfig mirrors crate::mobile::ios::synchronize_project_config.
func SynchronizeProjectConfig(
	cfg *cmapplecfg.Config,
	meta ConfigMetadata,
	pbxproj *Pbxproj,
	exportOptionsPlist map[string]any,
	projCfg ProjectConfig,
	debug bool,
) {
	identifier := cfg.App().Identifier()
	projectManualSigning := projCfg.CodeSignIdentity != nil || projCfg.ProvisioningProfileUUID != nil

	var iosList *XCConfigurationList
	for _, k := range sortedConfigListKeys(pbxproj.XCConfigurationList) {
		cl := pbxproj.XCConfigurationList[k]
		if strings.Contains(cl.Comment, "_iOS") {
			iosList = cl
			break
		}
	}

	if iosList != nil {
		for _, ref := range iosList.BuildConfigurations {
			if projectManualSigning {
				pbxproj.SetBuildSetting(ref.ID, "CODE_SIGN_STYLE", "Manual")
			}
			if team := cfg.DevelopmentTeam(); team != nil {
				pbxproj.SetBuildSetting(ref.ID, "DEVELOPMENT_TEAM", PbxprojQuote(*team))
			}
			pbxproj.SetBuildSetting(ref.ID, "PRODUCT_BUNDLE_IDENTIFIER", identifier)
			if meta.ProductName != nil {
				pbxproj.SetBuildSetting(ref.ID, "PRODUCT_NAME", PbxprojQuote(*meta.ProductName))
			}
			if projCfg.CodeSignIdentity != nil {
				q := PbxprojQuote(*projCfg.CodeSignIdentity)
				pbxproj.SetBuildSetting(ref.ID, "CODE_SIGN_IDENTITY", q)
				pbxproj.SetBuildSetting(ref.ID, `"CODE_SIGN_IDENTITY[sdk=iphoneos*]"`, q)
			}
			if projCfg.TeamID != nil {
				q := PbxprojQuote(*projCfg.TeamID)
				pbxproj.SetBuildSetting(ref.ID, "DEVELOPMENT_TEAM", q)
				pbxproj.SetBuildSetting(ref.ID, `"DEVELOPMENT_TEAM[sdk=iphoneos*]"`, q)
			}
			if projCfg.ProvisioningProfileUUID != nil {
				q := PbxprojQuote(*projCfg.ProvisioningProfileUUID)
				pbxproj.SetBuildSetting(ref.ID, "PROVISIONING_PROFILE_SPECIFIER", q)
				pbxproj.SetBuildSetting(ref.ID, `"PROVISIONING_PROFILE_SPECIFIER[sdk=iphoneos*]"`, q)
			}
		}

		target := "release"
		if debug {
			target = "debug"
		}
		var buildCfg *XCBuildConfiguration
		for _, ref := range iosList.BuildConfigurations {
			if strings.Contains(ref.Comments, target) {
				buildCfg = pbxproj.XCBuildConfiguration[ref.ID]
				break
			}
		}
		if buildCfg != nil {
			SynchronizeExportOptions(identifier, buildCfg, exportOptionsPlist, projCfg)
		}
	}
}

// SynchronizeExportOptions mirrors synchronize_export_options in src/mobile/ios/mod.rs.
func SynchronizeExportOptions(
	identifier string,
	buildCfg *XCBuildConfiguration,
	exportOptionsPlist map[string]any,
	projCfg ProjectConfig,
) {
	signingStyle := ""
	hasStyle := false
	if style, ok := buildCfg.GetBuildSetting("CODE_SIGN_STYLE"); ok {
		signingStyle = strings.ToLower(PbxprojUnquote(style.Value))
		hasStyle = true
	}
	manualSigning := projCfg.CodeSignIdentity != nil ||
		projCfg.ProvisioningProfileUUID != nil ||
		(hasStyle && signingStyle == "manual")

	if !hasStyle {
		signingStyle = "automatic"
	}
	exportOptionsPlist["signingStyle"] = signingStyle

	if manualSigning {
		if identity, ok := buildCfg.GetBuildSetting(`"CODE_SIGN_IDENTITY[sdk=iphoneos*]"`); ok {
			if _, exists := exportOptionsPlist["signingCertificate"]; projCfg.CodeSignIdentity != nil || !exists {
				exportOptionsPlist["signingCertificate"] = PbxprojUnquote(identity.Value)
			}
		} else if identity, ok := buildCfg.GetBuildSetting("CODE_SIGN_IDENTITY"); ok {
			if _, exists := exportOptionsPlist["signingCertificate"]; projCfg.CodeSignIdentity != nil || !exists {
				exportOptionsPlist["signingCertificate"] = PbxprojUnquote(identity.Value)
			}
		}

		var profileUUID *string
		if projCfg.ProvisioningProfileUUID != nil {
			cp := *projCfg.ProvisioningProfileUUID
			profileUUID = &cp
		} else if s, ok := buildCfg.GetBuildSetting(`"PROVISIONING_PROFILE_SPECIFIER[sdk=iphoneos*]"`); ok {
			v := PbxprojUnquote(s.Value)
			profileUUID = &v
		} else if s, ok := buildCfg.GetBuildSetting("PROVISIONING_PROFILE_SPECIFIER"); ok {
			v := PbxprojUnquote(s.Value)
			profileUUID = &v
		}
		if profileUUID != nil {
			profiles := make(map[string]any)
			if existing, ok := exportOptionsPlist["provisioningProfiles"].(map[string]any); ok {
				for k, v := range existing {
					profiles[k] = v
				}
			}
			if _, exists := profiles[identifier]; projCfg.ProvisioningProfileUUID != nil || !exists {
				profiles[identifier] = *profileUUID
			}
			exportOptionsPlist["provisioningProfiles"] = profiles
		}
	}

	if id, ok := buildCfg.GetBuildSetting(`"DEVELOPMENT_TEAM[sdk=iphoneos*]"`); ok {
		exportOptionsPlist["teamID"] = PbxprojUnquote(id.Value)
	} else if id, ok := buildCfg.GetBuildSetting("DEVELOPMENT_TEAM"); ok {
		exportOptionsPlist["teamID"] = PbxprojUnquote(id.Value)
	}
}

// rustPathSplitParentFileName mirrors Rust std::path::Path::file_name() by
// splitting POSIX components while skipping trailing "/" and "/." segments.
// Returns (parent, fileName, true) where parent is the slice preceding fileName
// (with trailing slashes preserved for RootDir only), or ("", "", false) when
// Path::file_name() returns None.
func rustPathSplitParentFileName(p string) (parent, fileName string, ok bool) {
	if p == "" {
		return "", "", false
	}
	end := len(p)
	for {
		for end > 1 && p[end-1] == '/' {
			end--
		}
		if end == 1 && p[0] == '/' {
			return "", "", false
		}
		if end == 0 {
			return "", "", false
		}
		start := strings.LastIndexByte(p[:end], '/') + 1
		comp := p[start:end]
		if comp == "." {
			if start == 0 {
				return "", "", false
			}
			end = start - 1
			if end == 0 && p[0] == '/' {
				return "", "", false
			}
			continue
		}
		if comp == ".." {
			return "", "", false
		}
		return p[:start], comp, true
	}
}

// rustPathFileName mirrors Rust std::path::Path::file_name().
func rustPathFileName(p string) (string, bool) {
	_, fn, ok := rustPathSplitParentFileName(p)
	return fn, ok
}

// rustPathSplitStemExt mirrors Rust std::path::Path::file_stem() and extension().
func rustPathSplitStemExt(p string) (stem string, hasStem bool, ext string, hasExt bool) {
	_, fn, ok := rustPathSplitParentFileName(p)
	if !ok {
		return "", false, "", false
	}
	dot := strings.LastIndexByte(fn, '.')
	if dot <= 0 {
		return fn, true, "", false
	}
	return fn[:dot], true, fn[dot+1:], true
}

// rustPathWithExtension mirrors Rust std::path::Path::with_extension().
func rustPathWithExtension(p, newExt string) string {
	parent, fn, ok := rustPathSplitParentFileName(p)
	if !ok {
		return p
	}
	stem, _, _, _ := rustPathSplitStemExt(p)
	if stem == "." && len(parent)+len(fn) == len(p) {
		return parent + ".."
	}
	base := stem
	if newExt != "" {
		base = stem + "." + newExt
	}
	return parent + base
}

// serde derives accept a one-field struct as either a map or a tuple.
// Unknown fields are skipped without decoding their values.
func runtimeField(data []byte, field string) (json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil || (start != json.Delim('{') && start != json.Delim('[')) {
		return nil, false
	}
	var value json.RawMessage
	for dec.More() {
		if start == json.Delim('{') {
			key, err := dec.Token()
			if err != nil {
				return nil, false
			}
			if key != field {
				var skip json.RawMessage
				if dec.Decode(&skip) != nil {
					return nil, false
				}
				continue
			}
		}
		if value != nil || dec.Decode(&value) != nil {
			return nil, false
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	_, err = dec.Token()
	return value, value != nil && err == io.EOF
}

// A malformed record invalidates the whole list, including earlier successes.
// Validate the entire document first so unpaired surrogates in unknown keys
// are rejected exactly as serde_json does.
func decodeInstalledRuntimesStrict(data []byte) ([]string, bool) {
	if handlebars.ValidateSerdeJSONIgnoreOverflow(data) != nil {
		return nil, false
	}
	raw, ok := runtimeField(data, "runtimes")
	var records []json.RawMessage
	if !ok || json.Unmarshal(raw, &records) != nil || records == nil {
		return nil, false
	}
	names := make([]string, 0, len(records))
	for _, record := range records {
		raw, ok := runtimeField(record, "name")
		var name *string
		if !ok || json.Unmarshal(raw, &name) != nil || name == nil {
			return nil, false
		}
		names = append(names, *name)
	}
	return names, true
}

// EnsureIOSRuntimeInstalled mirrors ensure_ios_runtime_installed using runner.
// Decodes `xcrun simctl list runtimes --json` strictly; any malformed or partial
// JSON empties the entire list (matching src/mobile/ios/mod.rs:334-342,416-448).
func EnsureIOSRuntimeInstalled(runner cmutil.Runner, confirm mobile.ConfirmFunc) error {
	out, err := cmutil.RunCommand(runner, cmutil.Command{
		Program: "xcrun",
		Args:    []string{"simctl", "list", "runtimes", "--json"},
	})
	if err != nil {
		return fmt.Errorf("failed to run xcrun simctl list runtimes --json: %w", err)
	}
	names, ok := decodeInstalledRuntimesStrict(out.Stdout)
	if !ok {
		names = nil
	}
	for _, name := range names {
		if strings.HasPrefix(name, "iOS") {
			return nil
		}
	}
	slog.Warn("iOS platform not installed")
	if confirm != nil && confirm("Would you like to install the latest iOS runtime?", false) {
		if _, err := cmutil.RunCommand(runner, cmutil.Command{
			Program:      "xcodebuild",
			Args:         []string{"-downloadPlatform", "iOS"},
			InheritStdio: true,
		}); err != nil {
			return fmt.Errorf("failed to run xcodebuild -downloadPlatform iOS: %w", err)
		}
		return nil
	}
	return errors.New("iOS platform not installed")
}

// DeviceHooks defines the plug-in points used by slices C5 (dev/run/xcode-script) and C7 (build).
type DeviceHooks struct {
	ConnectedDevicePrompt func(env *cm.Env, target *string) (device.Device, error)
	SimulatorPrompt       func(env *cm.Env, target *string) (device.Simulator, error)
	DevicePrompt          func(env *cm.Env, target *string) (device.Device, error)
}

// MinDeviceMatchScore mirrors MIN_DEVICE_MATCH_SCORE in src/mobile/mod.rs.
const MinDeviceMatchScore = 0

// LookupTargetFunc resolves an Apple target triple/arch to device.TargetInfo.
type LookupTargetFunc func(arch string) (device.TargetInfo, bool)

// DefaultDeviceHooks wires DeviceHooks to ConnectedDevicePrompt, SimulatorPrompt, and DevicePrompt.
func DefaultDeviceHooks(
	runner cmutil.Runner,
	goos string,
	goarch string,
	prompter *cmutil.Prompter,
	confirm mobile.ConfirmFunc,
	lookupTarget LookupTargetFunc,
	stdout io.Writer,
) DeviceHooks {
	return DeviceHooks{
		ConnectedDevicePrompt: func(env *cm.Env, target *string) (device.Device, error) {
			return ConnectedDevicePrompt(runner, goos, env, prompter, lookupTarget, target, stdout)
		},
		SimulatorPrompt: func(env *cm.Env, target *string) (device.Simulator, error) {
			return SimulatorPrompt(runner, env, prompter, confirm, target)
		},
		DevicePrompt: func(env *cm.Env, target *string) (device.Device, error) {
			return DevicePrompt(runner, goos, env, goarch, prompter, confirm, lookupTarget, target, stdout)
		},
	}
}

type fuzzyQueryChar struct {
	original rune
	lower    rune
}

type fuzzyOccurrence struct {
	targetIdx int
	isStart   bool
	ch        rune
}

type fuzzyMatch struct {
	score       int
	consecutive int
	firstIdx    int
	lastIdx     int
}

type fuzzyCacheKey struct {
	queryIdx    int
	targetIdx   int
	consecutive int
}

// BestMatchScore translates sublime_fuzzy 0.7.0 best_match(query, target)
// (src/scoring.rs, src/parsing.rs, src/matching.rs, src/search.rs) with
// DEFAULT_SCORING: bonus_consecutive=8, bonus_word_start=72, bonus_match_case=8,
// penalty_distance=4, case-insensitive.
func BestMatchScore(query, target string) (int, bool) {
	// process_query(query)
	origQ := []rune(query)
	lowQ := []rune(strings.ToLower(query))
	nQ := len(origQ)
	if len(lowQ) < nQ {
		nQ = len(lowQ)
	}
	qChars := make([]fuzzyQueryChar, 0, nQ)
	querySet := make(map[rune]bool, nQ)
	for i := 0; i < nQ; i++ {
		if unicode.IsSpace(origQ[i]) {
			continue
		}
		qChars = append(qChars, fuzzyQueryChar{original: origQ[i], lower: lowQ[i]})
		querySet[lowQ[i]] = true
	}
	if len(qChars) == 0 || target == "" {
		return 0, false
	}

	// build_occurrences(&qChars, target, true)
	origT := []rune(target)
	lowT := []rune(strings.ToLower(target))
	nT := len(origT)
	if len(lowT) < nT {
		nT = len(lowT)
	}
	occs := make(map[rune][]fuzzyOccurrence)
	prevIsUpper := false
	prevIsSep := true
	prevIsStart := false
	for i := 0; i < nT; i++ {
		oc := origT[i]
		lc := lowT[i]
		isStart := false
		isSep := !unicode.IsLetter(oc) && !unicode.IsDigit(oc)
		isUpper := unicode.IsUpper(oc)
		if isSep {
			prevIsUpper = false
			prevIsSep = true
			prevIsStart = false
			if querySet[lc] {
				occs[lc] = append(occs[lc], fuzzyOccurrence{targetIdx: i, isStart: isStart, ch: oc})
			}
			continue
		}
		if prevIsSep {
			isStart = true
		} else if !prevIsStart && prevIsUpper != isUpper {
			isStart = true
		}
		if querySet[lc] {
			occs[lc] = append(occs[lc], fuzzyOccurrence{targetIdx: i, isStart: isStart, ch: oc})
		}
		prevIsStart = isStart
		prevIsSep = isSep
		prevIsUpper = isUpper
	}

	const (
		bonusConsecutive = 8
		bonusWordStart   = 72
		bonusMatchCase   = 8
		penaltyDistance  = 4
	)
	cache := make(map[fuzzyCacheKey]*fuzzyMatch, len(qChars)*len(qChars))
	var matchFn func(queryIdx int, occ fuzzyOccurrence, consecutive int) *fuzzyMatch
	matchFn = func(queryIdx int, occ fuzzyOccurrence, consecutive int) *fuzzyMatch {
		key := fuzzyCacheKey{queryIdx: queryIdx, targetIdx: occ.targetIdx, consecutive: consecutive}
		if cached, ok := cache[key]; ok {
			return cached
		}
		caseBonus := 0
		if qChars[queryIdx-1].original == occ.ch {
			caseBonus = bonusMatchCase
		}
		score := consecutive*bonusConsecutive + caseBonus
		if occ.isStart {
			score += bonusWordStart
		}
		thisMatch := &fuzzyMatch{
			score:       score,
			consecutive: consecutive,
			firstIdx:    occ.targetIdx,
			lastIdx:     occ.targetIdx,
		}
		if queryIdx >= len(qChars) {
			cache[key] = thisMatch
			return thisMatch
		}
		nextOccs, ok := occs[qChars[queryIdx].lower]
		if !ok {
			cache[key] = nil
			return nil
		}
		var best *fuzzyMatch
		for _, no := range nextOccs {
			if no.targetIdx <= occ.targetIdx {
				continue
			}
			dist := no.targetIdx - occ.targetIdx
			newConsec := 0
			if dist == 1 {
				newConsec = consecutive + 1
			}
			sub := matchFn(queryIdx+1, no, newConsec)
			if sub == nil {
				continue
			}
			// Rust Iterator::max returns the last element with the maximum key.
			if best == nil || sub.score >= best.score {
				best = sub
			}
		}
		if best == nil {
			cache[key] = nil
			return nil
		}
		// Match::extend_with
		thisMatch.score += best.score
		thisMatch.consecutive += best.consecutive
		dist := best.firstIdx - thisMatch.lastIdx
		if dist == 1 {
			thisMatch.consecutive++
			thisMatch.score += thisMatch.consecutive * bonusConsecutive
		} else if dist > 1 {
			thisMatch.consecutive = 0
			thisMatch.score -= (dist - 1) * penaltyDistance
		}
		thisMatch.lastIdx = best.lastIdx
		cache[key] = thisMatch
		return thisMatch
	}

	firstOccs, ok := occs[qChars[0].lower]
	if !ok {
		return 0, false
	}
	var best *fuzzyMatch
	for _, occ := range firstOccs {
		m := matchFn(1, occ, 0)
		if m == nil {
			continue
		}
		if best == nil || m.score >= best.score {
			best = m
		}
	}
	if best == nil {
		return 0, false
	}
	return best.score, true
}

func selectDeviceByTarget[T any](items []T, name func(T) string, target string) (T, bool) {
	var zero T
	if len(items) == 0 {
		return zero, false
	}
	// Matches Rust: items.into_iter().rev().map(...).max_by_key(|(_, score)| *score).
	// On ties, max_by_key returns the last element seen in reversed order (earliest in original).
	bestScore := 0
	bestIdx := -1
	for i := len(items) - 1; i >= 0; i-- {
		score := 0
		if s, ok := BestMatchScore(target, name(items[i])); ok {
			score = s
		}
		if bestIdx < 0 || score >= bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestScore > MinDeviceMatchScore {
		return items[bestIdx], true
	}
	return zero, false
}

// ConnectedDevicePrompt mirrors connected_device_prompt in src/mobile/ios/mod.rs:286-331.
func ConnectedDevicePrompt(
	runner cmutil.Runner,
	goos string,
	env *cm.Env,
	prompter *cmutil.Prompter,
	lookupTarget LookupTargetFunc,
	target *string,
	stdout io.Writer,
) (device.Device, error) {
	deviceList, err := device.ListDevices(runner, goos, env, lookupTarget)
	if err != nil {
		return device.Device{}, fmt.Errorf("Failed to detect connected iOS devices: %s", err)
	}
	if len(deviceList) == 0 {
		return device.Device{}, errors.New("No connected iOS devices detected")
	}
	var selected device.Device
	if target != nil {
		d, ok := selectDeviceByTarget(deviceList, func(d device.Device) string { return d.Name() }, *target)
		if !ok {
			return device.Device{}, fmt.Errorf("Could not find an iOS device matching %s", *target)
		}
		selected = d
	} else {
		index := 0
		if len(deviceList) > 1 {
			if prompter == nil {
				return device.Device{}, errors.New("failed to prompt for device: no prompter configured")
			}
			choices := make([]string, len(deviceList))
			for i, d := range deviceList {
				choices[i] = d.String()
			}
			index, err = prompter.List("Detected iOS devices", choices, "device", nil, "Device")
			if err != nil {
				return device.Device{}, fmt.Errorf("failed to prompt for device: %w", err)
			}
		}
		selected = deviceList[index]
	}
	if stdout != nil {
		_, _ = fmt.Fprintf(stdout, "Detected connected device: %s with target %q\n", selected.String(), selected.Target().Triple)
	}
	return selected, nil
}

// SimulatorPrompt mirrors simulator_prompt in src/mobile/ios/mod.rs:344-401.
func SimulatorPrompt(
	runner cmutil.Runner,
	env *cm.Env,
	prompter *cmutil.Prompter,
	confirm mobile.ConfirmFunc,
	target *string,
) (device.Simulator, error) {
	simList, err := device.ListSimulators(runner, env)
	if err != nil {
		return device.Simulator{}, fmt.Errorf("Failed to detect connected iOS Simulator devices: %s", err)
	}
	if len(simList) == 0 {
		slog.Warn("No available iOS Simulator detected")
		if confirm != nil && confirm("Would you like to install the latest iOS runtime?", false) {
			if _, err := cmutil.RunCommand(runner, cmutil.Command{
				Program:      "xcodebuild",
				Args:         []string{"-downloadPlatform", "iOS"},
				InheritStdio: true,
			}); err != nil {
				return device.Simulator{}, fmt.Errorf("failed to run xcodebuild -downloadPlatform iOS: %w", err)
			}
			return SimulatorPrompt(runner, env, prompter, confirm, target)
		}
		return device.Simulator{}, errors.New("No available iOS Simulator detected")
	}
	if target != nil {
		sim, ok := selectDeviceByTarget(simList, func(s device.Simulator) string { return s.Name }, *target)
		if !ok {
			return device.Simulator{}, fmt.Errorf("Could not find an iOS Simulator matching %s", *target)
		}
		return sim, nil
	}
	if len(simList) > 1 {
		if prompter == nil {
			return device.Simulator{}, errors.New("failed to prompt for simulator: no prompter configured")
		}
		choices := make([]string, len(simList))
		for i, s := range simList {
			choices[i] = s.String()
		}
		index, err := prompter.List("Detected iOS simulators", choices, "simulator", nil, "Simulator")
		if err != nil {
			return device.Simulator{}, fmt.Errorf("failed to prompt for simulator: %w", err)
		}
		return simList[index], nil
	}
	return simList[0], nil
}

// DevicePrompt mirrors device_prompt in src/mobile/ios/mod.rs:403-414.
func DevicePrompt(
	runner cmutil.Runner,
	goos string,
	env *cm.Env,
	goarch string,
	prompter *cmutil.Prompter,
	confirm mobile.ConfirmFunc,
	lookupTarget LookupTargetFunc,
	target *string,
	stdout io.Writer,
) (device.Device, error) {
	if dev, err := ConnectedDevicePrompt(runner, goos, env, prompter, lookupTarget, target, stdout); err == nil {
		return dev, nil
	}
	sim, err := SimulatorPrompt(runner, env, prompter, confirm, target)
	if err != nil {
		return device.Device{}, err
	}
	slog.Info("Starting simulator " + sim.Name)
	if err := sim.StartDetached(runner, env); err != nil {
		return device.Device{}, fmt.Errorf("failed to start simulator: %w", err)
	}
	return device.DeviceFromSimulator(sim, goarch, lookupTarget)
}

// DetectTargetOK mirrors detect_target_ok in src/mobile/ios/mod.rs.
// Device prompt implementation itself lives in the ios-dev slice.
func DetectTargetOK(env *cm.Env, hooks DeviceHooks) (cmapple.Target, bool) {
	if hooks.DevicePrompt == nil {
		return cmapple.Target{}, false
	}
	dev, err := hooks.DevicePrompt(env, nil)
	if err != nil {
		return cmapple.Target{}, false
	}
	return cmapple.TargetFromInfo(dev.Target()), true
}

// OpenAndWait mirrors open_and_wait in src/mobile/ios/mod.rs.
// Departure: invokes the injectable opener and returns instead of sleeping forever (24h loop).
func OpenAndWait(cfg *cmapplecfg.Config, env *cm.Env, openFn func(projectDir string, env *cm.Env) error) error {
	slog.Info("Opening Xcode")
	if openFn == nil || cfg == nil {
		return nil
	}
	if err := openFn(cfg.ProjectDir(), env); err != nil {
		slog.Error(err.Error())
		return err
	}
	return nil
}

// ResourceEntry describes a single resolved bundle resource to copy.
type ResourceEntry struct {
	SourcePath string
	TargetRel  string
}

// InjectResources mirrors inject_resources in src/mobile/ios/mod.rs.
// Copies resolved bundle resources into <projectDir>/assets (DEFAULT_ASSET_DIR).
func InjectResources(cfg *cmapplecfg.Config, resources []ResourceEntry) error {
	return injectResources(cfg, resources, nil)
}
func injectResources(cfg *cmapplecfg.Config, resources []ResourceEntry, checked [][]byte) error {
	assetDir := filepath.Join(cfg.ProjectDir(), app.DefaultAssetDir)
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return fmt.Errorf("failed to create asset directory %s: %w", assetDir, err)
	}
	for i, res := range resources {
		dest := filepath.Join(assetDir, res.TargetRel)
		if checked != nil {
			info, e := os.Stat(res.SourcePath)
			if e != nil {
				return e
			}
			if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
				return e
			}
			if e = os.WriteFile(dest, checked[i], info.Mode().Perm()); e != nil {
				return e
			}
			if e = os.Chmod(dest, info.Mode().Perm()); e != nil {
				return e
			}
			continue
		}
		if err := helpers.CopyFile(res.SourcePath, dest); err != nil {
			return err
		}
	}
	return nil
}

// SigningDeps injects OS and subprocess hooks for Keychain, ProvisioningProfile,
// and SigningFromEnvWithDeps so tests never touch the login keychain or real filesystem.
type SigningDeps struct {
	policy    *signingPolicy
	session   *signingSession
	cleanup   cmutil.Runner
	Runner    cmutil.Runner
	EnvLookup func(string) (string, bool)
	HomeDir   func() (string, error)
	RandomID  func(int) (string, error)
	MkdirTemp func(dir, pattern string) (string, error)
	LogDebug  func(string)
	LogInfo   func(string)
	LogWarn   func(string)
	LogError  func(string)
}

func (d SigningDeps) withDefaults() SigningDeps {
	if d.EnvLookup == nil {
		d.EnvLookup = func(string) (string, bool) { return "", false }
	}
	if d.HomeDir == nil {
		d.HomeDir = os.UserHomeDir
	}
	if d.RandomID == nil {
		d.RandomID = randomAlnum16
	}
	if d.MkdirTemp == nil {
		d.MkdirTemp = os.MkdirTemp
	}
	if d.LogDebug == nil {
		d.LogDebug = func(msg string) { slog.Debug(msg) }
	}
	if d.LogInfo == nil {
		d.LogInfo = func(msg string) { slog.Info(msg) }
	}
	if d.LogWarn == nil {
		d.LogWarn = func(msg string) { slog.Warn(msg) }
	}
	if d.LogError == nil {
		d.LogError = func(msg string) { slog.Error(msg) }
	}
	if d.policy == nil && d.Runner != nil {
		p := newSigningPolicy(BuildDeps{SigningDeps: d})
		d.EnvLookup = snapshotLookup(d.EnvLookup, p)
		d = d.protected(context.Background(), p)
	}
	return d
}

const alnumChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func randomAlnum16(n int) (string, error) {
	if n <= 0 {
		n = 16
	}
	b := make([]byte, n)
	max := big.NewInt(int64(len(alnumChars)))
	for i := range b {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = alnumChars[v.Int64()]
	}
	return string(b), nil
}

// RedactSecurityArgs returns a copy of args with values following -p, -P, or -k
// replaced by "<redacted>" so passwords never appear in logs or error messages.
// Departure from tauri-macos-sign 2.4.3 lib.rs:90, which logs raw arguments at debug level.
func RedactSecurityArgs(args []string) []string {
	out := make([]string, len(args))
	redactNext := false
	for i, a := range args {
		if redactNext {
			out[i] = "<redacted>"
			redactNext = false
			continue
		}
		out[i] = a
		if a == "-p" || a == "-P" || a == "-k" {
			// Distinguish `security import ... -k <keychain>` (path) from
			// `security set-key-partition-list ... -k <password>` (secret):
			// redact both conservatively since paths are non-essential in logs.
			redactNext = true
		}
	}
	return out
}

// CertificateFormat mirrors CertificateFormat in tauri-macos-sign 2.4.3 src/keychain.rs.
type CertificateFormat int

const (
	CertificateFormatPKCS12 CertificateFormat = iota
	CertificateFormatPEMSequence
)

// DetectCertificateFormat mirrors CertificateFormat::detect.
func DetectCertificateFormat(contents []byte) CertificateFormat {
	trimmed := bytes.TrimLeft(contents, " \t\n\r\v\f")
	if bytes.HasPrefix(trimmed, []byte("-----BEGIN ")) {
		return CertificateFormatPEMSequence
	}
	return CertificateFormatPKCS12
}

// SecurityFormat mirrors CertificateFormat::security_format.
func (f CertificateFormat) SecurityFormat() string {
	if f == CertificateFormatPEMSequence {
		return "pemseq"
	}
	return "pkcs12"
}

// Description mirrors CertificateFormat::description.
func (f CertificateFormat) Description() string {
	if f == CertificateFormatPEMSequence {
		return "a PEM bundle"
	}
	return "a PKCS#12 (.p12) file"
}

// SigningTeam mirrors tauri_macos_sign::Team.
type SigningTeam struct {
	Name            string
	CertificateName string
	ID              string
	CertPrefix      string
}

var appleDevNameRegex = regexp.MustCompile(`(?:Apple|iPhone) Develop\w+: (.*) \(.+\)`)

var signingCertPrefixes = []string{
	"iOS Distribution:",
	"iPhone Distribution:",
	"Apple Distribution:",
	"Developer ID Application:",
	"Mac App Distribution:",
	"Apple Development:",
	"iOS App Development:",
	"iPhone Developer:",
	"Mac Development:",
}

func teamFromX509(certPrefix string, cert *x509.Certificate) (SigningTeam, error) {
	cn := cert.Subject.CommonName
	if cn == "" {
		return SigningTeam{}, errors.New("certificate missing common name")
	}
	var name string
	if len(cert.Subject.Organization) > 0 && cert.Subject.Organization[0] != "" {
		name = cert.Subject.Organization[0]
	} else if m := appleDevNameRegex.FindStringSubmatch(cn); len(m) >= 2 {
		name = m[1]
	} else {
		name = cn
	}
	if len(cert.Subject.OrganizationalUnit) == 0 || cert.Subject.OrganizationalUnit[0] == "" {
		return SigningTeam{}, fmt.Errorf("certificate missing organization unit for common name %s", cn)
	}
	return SigningTeam{
		Name:            name,
		CertificateName: cn,
		ID:              cert.Subject.OrganizationalUnit[0],
		CertPrefix:      certPrefix,
	}, nil
}

func parsePEMTeams(certPrefix string, pemData []byte) ([]SigningTeam, error) {
	var teamsOut []SigningTeam
	rest := pemData
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse X509 certificate: %w", err)
		}
		t, err := teamFromX509(certPrefix, cert)
		if err != nil {
			slog.Error("skipping certificate with incomplete signing identity")
			continue
		}
		teamsOut = append(teamsOut, t)
	}
	return teamsOut, nil
}

func listSigningIdentities(keychainPath string, deps SigningDeps) ([]SigningTeam, error) {
	seen := make(map[SigningTeam]struct{})
	var all []SigningTeam
	for _, prefix := range signingCertPrefixes {
		out, err := runSecurityCommand(deps, []string{"find-certificate", "-p", "-a", "-c", prefix, keychainPath}, "security find-certificate")
		if err != nil {
			return nil, err
		}
		found, err := parsePEMTeams(prefix, out.Stdout)
		if err != nil {
			return nil, err
		}
		for _, t := range found {
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				all = append(all, t)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Name != all[j].Name {
			return all[i].Name < all[j].Name
		}
		if all[i].CertificateName != all[j].CertificateName {
			return all[i].CertificateName < all[j].CertificateName
		}
		if all[i].ID != all[j].ID {
			return all[i].ID < all[j].ID
		}
		return all[i].CertPrefix < all[j].CertPrefix
	})
	return all, nil
}

func runSecurityCommand(deps SigningDeps, args []string, label string) (cmutil.CommandOutput, error) {
	deps.LogDebug(fmt.Sprintf("Running Command `security %s`", strings.Join(RedactSecurityArgs(args), " ")))
	if deps.Runner == nil {
		return cmutil.CommandOutput{}, fmt.Errorf("failed to run command %s: no command runner configured", label)
	}
	cmd := cmutil.Command{Program: "security", Args: args, Stdout: cmutil.Capture, Stderr: cmutil.Capture}
	switch args[0] {
	case "create-keychain", "unlock-keychain", "import", "set-key-partition-list":
		input, err := securityInput(args)
		if err != nil {
			return cmutil.CommandOutput{}, err
		}
		cmd.Args = []string{"-i"}
		cmd.Input = input
		cmd.Stdin = cmutil.Capture
	}
	out, err := cmutil.RunCommand(deps.Runner, cmd)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return cmutil.CommandOutput{}, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return cmutil.CommandOutput{}, context.DeadlineExceeded
		}
		return cmutil.CommandOutput{}, fmt.Errorf("failed to run %s (status %d)", label, out.ExitCode)
	}
	return out, nil
}

// decodeBase64ToFile mirrors tauri_macos_sign::decode_base64.
// Departure: writes files with mode 0600 (upstream uses std::fs::write default umask)
// and returns an error instead of panicking on invalid input.
func decodeBase64ToFile(encoded, outPath string) error {
	_, err := decodePrivateFile(encoded, outPath)
	return err
}
func decodePrivateFile(encoded, outPath string) (os.FileInfo, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, encoded)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 certificate: %w", err)
	}
	info, err := writePrivateFile(outPath, decoded)
	if err != nil {
		return nil, fmt.Errorf("failed to write decoded certificate %s: %w", outPath, err)
	}
	return info, nil
}

// Keychain mirrors tauri_macos_sign::Keychain (2.4.3).
// Always call Close() to delete any temporary keychain created on disk.
type Keychain struct {
	previous         keychainState
	stateFile        string
	created, deleted bool
	path             string
	hasPath          bool
	team             *SigningTeam
	signingIdentity  string
	deps             SigningDeps
	closed           bool
}

// Path returns the temporary keychain path, if any.
func (k *Keychain) Path() (string, bool) {
	if k == nil || !k.hasPath {
		return "", false
	}
	return k.path, true
}

// SigningIdentity mirrors Keychain::signing_identity.
func (k *Keychain) SigningIdentity() string {
	if k == nil {
		return ""
	}
	if k.team != nil {
		return k.team.CertificateName
	}
	return k.signingIdentity
}

// TeamID mirrors Keychain::team_id.
func (k *Keychain) TeamID() *string {
	if k == nil || k.team == nil {
		return nil
	}
	id := k.team.ID
	return &id
}

// Close mirrors Drop for tauri_macos_sign::Keychain.
func (k *Keychain) Close() error {
	if k == nil || k.closed || !k.hasPath {
		return nil
	}
	if err := k.restore(); err != nil {
		return err
	}
	k.closed = true
	return nil
}

// Sign mirrors Keychain::sign.
func (k *Keychain) Sign(path string, entitlementsPath string, hardenedRuntime bool) error {
	identity := k.SigningIdentity()
	k.deps.LogInfo(fmt.Sprintf("Signing with identity %q", identity))
	k.deps.LogInfo(fmt.Sprintf("Signing %s", path))
	args := []string{"--force", "-s", identity}
	if hardenedRuntime {
		args = append(args, "--options", "runtime")
	}
	if k.hasPath {
		args = append(args, "--keychain", k.path)
	}
	if entitlementsPath != "" {
		args = append(args, "--entitlements", entitlementsPath)
	}
	args = append(args, path)
	if k.deps.Runner == nil {
		return errors.New("failed to run command codesign: no command runner configured")
	}
	if _, err := cmutil.RunCommand(k.deps.Runner, cmutil.Command{
		Program:      "codesign",
		Args:         args,
		InheritStdio: true,
	}); err != nil {
		return fmt.Errorf("failed to run command codesign: failed to sign app: %w", err)
	}
	return nil
}

// NewKeychainWithCertificate mirrors Keychain::with_certificate.
// Writes the decoded PKCS#12/PEM certificate into a temporary directory with mode 0600,
// imports it into a temporary keychain, and removes the temporary cert directory immediately.
func NewKeychainWithCertificate(certBase64, certPassword string, deps SigningDeps) (*Keychain, error) {
	d := deps.withDefaults()
	tmpDir, err := d.MkdirTemp("", "tauri-ios-cert-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	certPath := filepath.Join(tmpDir, "cert.p12")
	if err := decodeBase64ToFile(certBase64, certPath); err != nil {
		return nil, err
	}
	return NewKeychainWithCertificateFile(certPath, certPassword, d)
}

// NewKeychainWithCertificateFile mirrors Keychain::with_certificate_file.
// Passwords travel through stdin. Restore the original search list and
// default even if setup fails before the keychain can be returned.
func NewKeychainWithCertificateFile(certPath, certPassword string, deps SigningDeps) (_ *Keychain, result error) {
	d := deps.withDefaults()
	homeDir, err := d.HomeDir()
	if err != nil || homeDir == "" {
		return nil, errors.New("failed to resolve home dir")
	}
	randName, err := d.RandomID(16)
	if err != nil {
		return nil, err
	}
	keychainPassword, err := d.RandomID(16)
	if err != nil {
		return nil, err
	}
	if d.policy != nil {
		d.policy.add("generated keychain password", keychainPassword)
		d.policy.add("IOS_CERTIFICATE_PASSWORD", certPassword)
	}
	if filepath.Base(randName) != randName || randName == "" {
		return nil, errors.New("invalid temporary keychain name")
	}
	parent := filepath.Join(homeDir, "Library", "Keychains")
	if d.session != nil {
		parent = d.session.dir
	}
	keychainPath := filepath.Join(parent, randName+".keychain-db")
	if _, e := os.Lstat(keychainPath); !errors.Is(e, os.ErrNotExist) {
		return nil, errors.New("keychain path unavailable")
	}
	state, err := snapshotKeychains(d)
	if err != nil {
		return nil, err
	}
	if d.policy != nil {
		if err = d.policy.check("keychain recovery journal", append(state.List, state.Default, keychainPath)...); err != nil {
			return nil, err
		}
	}
	kc := &Keychain{path: keychainPath, hasPath: true, deps: d, previous: state}
	if d.session != nil {
		kc.stateFile = keychainPath + ".state"
		// Nested dummy identities restore the enclosing identity in memory.
		// Crash recovery must always restore the user's original state.
		if d.session.original == nil {
			d.session.original = &state
		}
		raw, err := json.Marshal(d.session.original)
		if err != nil {
			return nil, err
		}
		if err = privateFile(kc.stateFile+".tmp", raw); err != nil {
			return nil, err
		}
		if err = os.Rename(kc.stateFile+".tmp", kc.stateFile); err != nil {
			return nil, err
		}
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			result = errors.Join(result, kc.Close())
		}
	}()
	if _, err := runSecurityCommand(d, []string{"create-keychain", "-p", keychainPassword, keychainPath}, "security create-keychain"); err != nil {
		return nil, err
	}
	kc.created = true
	if err := os.Chmod(keychainPath, 0600); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err := runSecurityCommand(d, []string{"unlock-keychain", "-p", keychainPassword, keychainPath}, "security unlock-keychain"); err != nil {
		return nil, fmt.Errorf("failed to set unlock keychain: %w", err)
	}

	contents, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read certificate file %s: %w", certPath, err)
	}
	format := DetectCertificateFormat(contents)
	importArgs := []string{
		"import", certPath,
		"-f", format.SecurityFormat(),
		"-t", "agg",
		"-P", certPassword,
		"-T", "/usr/bin/codesign",
		"-T", "/usr/bin/pkgbuild",
		"-T", "/usr/bin/productbuild",
		"-k", keychainPath,
	}
	if _, err := runSecurityCommand(d, importArgs, "security import -f "+format.SecurityFormat()); err != nil {
		return nil, fmt.Errorf(
			"failed to import the signing certificate as %s; the certificate must be a PKCS#12 (.p12) file or a PEM bundle containing both the certificate and its private key, and the password must match the one used to export it: %w",
			format.Description(),
			err,
		)
	}

	if _, err := runSecurityCommand(d, []string{"set-keychain-settings", "-t", "3600", "-u", keychainPath}, "security set-keychain-settings"); err != nil {
		return nil, fmt.Errorf("failed to set keychain settings: %w", err)
	}

	if _, err := runSecurityCommand(d, []string{
		"set-key-partition-list",
		"-S", "apple-tool:,apple:,codesign:",
		"-s",
		"-k", keychainPassword,
		keychainPath,
	}, "security set-key-partition-list"); err != nil {
		return nil, fmt.Errorf("failed to set keychain settings: %w", err)
	}

	listArgs := []string{"list-keychain", "-d", "user", "-s"}
	listArgs = append(listArgs, state.List...)
	listArgs = append(listArgs, keychainPath)
	if _, err := runSecurityCommand(d, listArgs, "security list-keychain"); err != nil {
		return nil, fmt.Errorf("failed to list keychain: %w", err)
	}

	teamsList, err := listSigningIdentities(keychainPath, d)
	if err != nil {
		return nil, err
	}
	if len(teamsList) == 0 {
		return nil, errors.New("failed to resolve signing identity")
	}
	t := teamsList[0]
	kc.team = &t
	cleanupOnErr = false
	return kc, nil
}

// ProvisioningProfile mirrors tauri_macos_sign::ProvisioningProfile (2.4.3).
type ProvisioningProfile struct {
	original os.FileInfo
	path     string
	deps     SigningDeps
	closed   bool
}

// Path returns the decoded .mobileprovision file path.
func (p *ProvisioningProfile) Path() string {
	if p == nil {
		return ""
	}
	return p.path
}

// Close removes the temporary .mobileprovision file written by NewProvisioningProfileFromBase64.
// Departure/safety fix: upstream tauri-macos-sign 2.4.3 has no Drop impl for ProvisioningProfile.
func (p *ProvisioningProfile) Close() error {
	if p == nil || p.closed || p.path == "" {
		return nil
	}
	info, err := os.Lstat(p.path)
	if errors.Is(err, os.ErrNotExist) {
		p.closed = true
		return nil
	}
	if err != nil {
		return err
	}
	if p.original == nil || !os.SameFile(info, p.original) {
		p.closed = true
		return nil
	}
	if err := os.Remove(p.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	p.closed = true
	return nil
}

// NewProvisioningProfileFromBase64 mirrors ProvisioningProfile::from_base64.
// Writes <HOME>/Library/MobileDevice/Provisioning Profiles/<16-alnum>.mobileprovision with mode 0600.
func NewProvisioningProfileFromBase64(encoded string, deps SigningDeps) (*ProvisioningProfile, error) {
	d := deps.withDefaults()
	homeDir, err := d.HomeDir()
	if err != nil || homeDir == "" {
		return nil, errors.New("failed to resolve home dir")
	}
	folder := filepath.Join(homeDir, "Library", "MobileDevice", "Provisioning Profiles")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create provisioning profiles folder %s: %w", folder, err)
	}
	randName, err := d.RandomID(16)
	if err != nil {
		return nil, err
	}
	if filepath.Base(randName) != randName || randName == "" {
		return nil, errors.New("invalid temporary profile name")
	}
	outPath := filepath.Join(folder, randName+".mobileprovision")
	src := outPath
	if d.session != nil {
		src = filepath.Join(d.session.dir, filepath.Base(outPath))
	}
	info, err := decodePrivateFile(encoded, src)
	if err != nil {
		return nil, err
	}
	if src != outPath {
		if err := os.Link(src, outPath); err != nil {
			return nil, err
		}
	}
	return &ProvisioningProfile{path: outPath, deps: d, original: info}, nil
}

// UUID mirrors ProvisioningProfile::uuid.
func (p *ProvisioningProfile) UUID() (string, error) {
	if p == nil {
		return "", errors.New("could not find provisioning profile UUID")
	}
	out, err := runSecurityCommand(p.deps, []string{"cms", "-D", "-i", p.path}, "security cms -D -i")
	if err != nil {
		return "", errors.New("failed to decode provisioning profile")
	}
	dict, err := helpers.ParsePlistXML(out.Stdout)
	if err != nil {
		return "", fmt.Errorf("failed to parse provisioning profile as plist %s: %w", p.path, err)
	}
	uuid, ok := dict["UUID"].(string)
	if !ok || uuid == "" {
		return "", errors.New("could not find provisioning profile UUID")
	}
	return uuid, nil
}

// SigningFromEnvWithDeps mirrors signing_from_env in src/mobile/ios/mod.rs.
// Returns temporary Keychain and ProvisioningProfile handles whose Close() methods
// must be called (typically via BuiltApplication.Close() or defer) to delete them.
func SigningFromEnvWithDeps(deps SigningDeps) (*Keychain, *ProvisioningProfile, error) {
	d := deps.withDefaults()
	cert, hasCert := d.EnvLookup("IOS_CERTIFICATE")
	pass, hasPass := d.EnvLookup("IOS_CERTIFICATE_PASSWORD")
	prov, hasProv := d.EnvLookup("IOS_MOBILE_PROVISION")

	var kc *Keychain
	var err error
	switch {
	case hasCert && hasPass:
		// Upstream literally logs "Reading iOS certificates from " (missing trailing word).
		d.LogInfo("Reading iOS certificates from ")
		kc, err = NewKeychainWithCertificate(cert, pass, d)
		if err != nil {
			return nil, nil, err
		}
	case hasCert && !hasPass:
		d.LogWarn("The IOS_CERTIFICATE environment variable is set but not IOS_CERTIFICATE_PASSWORD. Ignoring the certificate...")
	}

	var pp *ProvisioningProfile
	if hasProv {
		pp, err = NewProvisioningProfileFromBase64(prov, d)
		if err != nil {
			if kc != nil {
				err = errors.Join(err, kc.Close())
			}
			return nil, nil, err
		}
	} else if kc != nil {
		d.LogWarn("You have provided an iOS certificate via environment variables but the IOS_MOBILE_PROVISION environment variable is not set. This will fail when signing unless the profile is set in your Xcode project.")
	}
	return kc, pp, nil
}

// ProjectConfigFromSigning mirrors project_config in src/mobile/ios/mod.rs.
func ProjectConfigFromSigning(kc *Keychain, pp *ProvisioningProfile) ProjectConfig {
	var pc ProjectConfig
	if kc != nil {
		id := kc.SigningIdentity()
		pc.CodeSignIdentity = &id
		pc.TeamID = kc.TeamID()
	}
	if pp != nil {
		if uuid, err := pp.UUID(); err == nil {
			pc.ProvisioningProfileUUID = &uuid
		}
	}
	return pc
}

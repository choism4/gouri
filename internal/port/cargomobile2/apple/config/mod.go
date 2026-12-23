// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/config/mod.rs.

package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

const (
	Name                 = "apple"
	DefaultProjectDir    = "gen/apple"
	DefaultBundleVersion = "1.0.0"
	DefaultIOSVersion    = "13.0"
	DefaultMacOSVersion  = "11.0"
)

// BuildScript mirrors cargo_mobile2::apple::config::BuildScript.
// Note: JSON keys are kebab-case matching `#[serde(rename_all = "kebab-case")]`.
// The upstream ios/project.yml template references `this.show_env_vars` (snake_case),
// which therefore evaluates empty when serialized with this struct.
type BuildScript struct {
	Path                      *string  `json:"path,omitempty"`
	Script                    *string  `json:"script,omitempty"`
	Name                      *string  `json:"name,omitempty"`
	InputFiles                []string `json:"input-files,omitempty"`
	OutputFiles               []string `json:"output-files,omitempty"`
	InputFileLists            []string `json:"input-file-lists,omitempty"`
	OutputFileLists           []string `json:"output-file-lists,omitempty"`
	Shell                     *string  `json:"shell,omitempty"`
	ShowEnvVars               *bool    `json:"show-env-vars,omitempty"`
	RunOnlyWhenInstalling     *bool    `json:"run-only-when-installing,omitempty"`
	BasedOnDependencyAnalysis *bool    `json:"based-on-dependency-analysis,omitempty"`
	DiscoveredDependencyFile  *string  `json:"discovered-dependency-file,omitempty"`
}

// Platform mirrors cargo_mobile2::apple::config::Platform.
type Platform struct {
	NoDefaultFeatures    bool          `json:"no-default-features"`
	CargoArgs            []string      `json:"cargo-args"`
	Features             []string      `json:"features"`
	Libraries            []string      `json:"libraries"`
	Frameworks           []string      `json:"frameworks"`
	ValidArchs           []string      `json:"valid-archs"`
	VendorFrameworks     []string      `json:"vendor-frameworks"`
	VendorSDKs           []string      `json:"vendor-sdks"`
	AssetCatalogs        []string      `json:"asset-catalogs"`
	Pods                 []util.Pod    `json:"pods"`
	PodOptions           []string      `json:"pod-options"`
	AdditionalTargets    []string      `json:"additional-targets"`
	PreBuildScripts      []BuildScript `json:"pre-build-scripts"`
	PostCompileScripts   []BuildScript `json:"post-compile-scripts"`
	PostBuildScripts     []BuildScript `json:"post-build-scripts"`
	CommandLineArguments []string      `json:"command-line-arguments"`
}

// Metadata mirrors cargo_mobile2::apple::config::Metadata.
type Metadata struct {
	Supported bool     `json:"supported"`
	IOS       Platform `json:"ios"`
	MacOS     Platform `json:"macos"`
}

// DefaultMetadata mirrors Metadata::default.
func DefaultMetadata() Metadata {
	return Metadata{Supported: true}
}

// ProjectDirInvalidKind identifies an Apple ProjectDirInvalid error variant.
type ProjectDirInvalidKind int

const (
	ProjectDirNormalizationFailed ProjectDirInvalidKind = iota
	ProjectDirOutsideOfAppRoot
)

// ProjectDirInvalid mirrors cargo_mobile2::apple::config::ProjectDirInvalid.
type ProjectDirInvalid struct {
	Kind       ProjectDirInvalidKind
	ProjectDir string
	RootDir    string
	Cause      error
}

func (e *ProjectDirInvalid) Error() string {
	switch e.Kind {
	case ProjectDirNormalizationFailed:
		return fmt.Sprintf("Xcode project dir %q couldn't be normalized: %v", e.ProjectDir, e.Cause)
	case ProjectDirOutsideOfAppRoot:
		return fmt.Sprintf("Xcode project dir %q is outside of the app root dir %q", e.ProjectDir, e.RootDir)
	default:
		return "invalid project dir"
	}
}

// ErrorKind identifies an Apple Config error variant.
type ErrorKind int

const (
	ErrDevelopmentTeamMissing ErrorKind = iota
	ErrDevelopmentTeamEmpty
	ErrProjectDirInvalid
	ErrBundleVersionInvalid
	ErrBundleVersionShortInvalid
	ErrIOSVersionInvalid
	ErrMacOSVersionInvalid
	ErrIdentifierCannotContainUnderscores
)

// Error mirrors cargo_mobile2::apple::config::Error.
type Error struct {
	Kind  ErrorKind
	Cause error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrDevelopmentTeamMissing:
		return "`apple.development-team` must be specified"
	case ErrDevelopmentTeamEmpty:
		return "`apple.development-team` is empty"
	case ErrProjectDirInvalid:
		return fmt.Sprintf("`apple.project-dir` invalid: %v", e.Cause)
	case ErrBundleVersionInvalid:
		return "`apple.bundle-version` can only contain numbers, separated by `.`"
	case ErrBundleVersionShortInvalid:
		return fmt.Sprintf("`apple.bundle-version-short` invalid: %v", e.Cause)
	case ErrIOSVersionInvalid:
		return fmt.Sprintf("`apple.ios-version` invalid: %v", e.Cause)
	case ErrMacOSVersionInvalid:
		return fmt.Sprintf("`apple.macos-version` invalid: %v", e.Cause)
	case ErrIdentifierCannotContainUnderscores:
		return "Identifier cannot contain underscores on iOS"
	default:
		return "invalid apple config"
	}
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// Config mirrors cargo_mobile2::apple::config::Config.
type Config struct {
	app                    *app.App
	developmentTeam        *string
	projectDir             string
	bundleVersion          string
	bundleVersionShort     string
	iosVersion             string
	macosVersion           string
	useLegacyBuildSystem   bool
	plistPairs             []PListPair
	enableBitcode          bool
	exportOptionsPlistPath string
}

type configJSON struct {
	DevelopmentTeam        *string     `json:"development-team"`
	ProjectDir             string      `json:"project-dir"`
	BundleVersion          string      `json:"bundle-version"`
	BundleVersionShort     string      `json:"bundle-version-short"`
	IOSVersion             string      `json:"ios-version"`
	MacOSVersion           string      `json:"macos-version"`
	UseLegacyBuildSystem   bool        `json:"use-legacy-build-system"`
	PlistPairs             []PListPair `json:"plist-pairs"`
	EnableBitcode          bool        `json:"enable-bitcode"`
	ExportOptionsPlistPath string      `json:"export-options-plist-path"`
}

func (c *Config) MarshalJSON() ([]byte, error) {
	pairs := c.plistPairs
	if pairs == nil {
		pairs = []PListPair{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(configJSON{
		DevelopmentTeam:        c.developmentTeam,
		ProjectDir:             c.projectDir,
		BundleVersion:          c.bundleVersion,
		BundleVersionShort:     c.bundleVersionShort,
		IOSVersion:             c.iosVersion,
		MacOSVersion:           c.macosVersion,
		UseLegacyBuildSystem:   c.useLegacyBuildSystem,
		PlistPairs:             pairs,
		EnableBitcode:          c.enableBitcode,
		ExportOptionsPlistPath: c.exportOptionsPlistPath,
	}); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// parseUsize mirrors Rust's usize::from_str (accepts optional leading '+').
func parseUsize(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '+' {
		s = s[1:]
		if s == "" {
			return false
		}
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// FromRaw mirrors Config::from_raw.
func FromRaw(a *app.App, raw *Raw) (*Config, error) {
	if strings.ContainsRune(a.Identifier(), '_') {
		return nil, &Error{Kind: ErrIdentifierCannotContainUnderscores}
	}
	if raw == nil {
		return nil, &Error{Kind: ErrDevelopmentTeamMissing}
	}
	if raw.DevelopmentTeam != nil && *raw.DevelopmentTeam == "" {
		return nil, &Error{Kind: ErrDevelopmentTeamEmpty}
	}

	projectDir := DefaultProjectDir
	if raw.ProjectDir != nil {
		pd := *raw.ProjectDir
		if pd == DefaultProjectDir {
			slog.Warn("cargo-mobile2: `apple.project-dir` is set to the default value; you can remove it from your config")
		}
		under, err := util.UnderRoot(pd, a.RootDir())
		if err != nil {
			return nil, &Error{
				Kind: ErrProjectDirInvalid,
				Cause: &ProjectDirInvalid{
					Kind:       ProjectDirNormalizationFailed,
					ProjectDir: pd,
					Cause:      err,
				},
			}
		}
		if !under {
			return nil, &Error{
				Kind: ErrProjectDirInvalid,
				Cause: &ProjectDirInvalid{
					Kind:       ProjectDirOutsideOfAppRoot,
					ProjectDir: pd,
					RootDir:    a.RootDir(),
				},
			}
		}
		projectDir = pd
	}

	bundleVersion := DefaultBundleVersion
	if raw.BundleVersion != nil {
		bundleVersion = *raw.BundleVersion
	}
	for _, part := range strings.Split(bundleVersion, ".") {
		if !parseUsize(part) {
			return nil, &Error{Kind: ErrBundleVersionInvalid}
		}
	}

	bundleVersionShort := ""
	if raw.BundleVersionShort != nil {
		bundleVersionShort = *raw.BundleVersionShort
	} else {
		parts := strings.Split(bundleVersion, ".")
		if len(parts) > 3 {
			parts = parts[:3]
		}
		bundleVersionShort = strings.Join(parts, ".")
	}
	if _, err := util.ParseVersionTriple(bundleVersionShort); err != nil {
		return nil, &Error{Kind: ErrBundleVersionShortInvalid, Cause: err}
	}

	iosVersion := DefaultIOSVersion
	if raw.IOSVersion != nil {
		v, err := util.ParseVersionDouble(*raw.IOSVersion)
		if err != nil {
			return nil, &Error{Kind: ErrIOSVersionInvalid, Cause: err}
		}
		iosVersion = v.String()
	}

	macosVersion := DefaultMacOSVersion
	if raw.MacOSVersion != nil {
		v, err := util.ParseVersionDouble(*raw.MacOSVersion)
		if err != nil {
			return nil, &Error{Kind: ErrMacOSVersionInvalid, Cause: err}
		}
		macosVersion = v.String()
	}

	useLegacy := true
	if raw.UseLegacyBuildSystem != nil {
		useLegacy = *raw.UseLegacyBuildSystem
	}

	enableBitcode := false
	if raw.EnableBitcode != nil {
		enableBitcode = *raw.EnableBitcode
	}

	exportPlist := "ExportOptions.plist"
	if raw.ExportOptionsPlistPath != nil {
		exportPlist = *raw.ExportOptionsPlistPath
	}

	return &Config{
		app:                    a,
		developmentTeam:        raw.DevelopmentTeam,
		projectDir:             projectDir,
		bundleVersion:          bundleVersion,
		bundleVersionShort:     bundleVersionShort,
		iosVersion:             iosVersion,
		macosVersion:           macosVersion,
		useLegacyBuildSystem:   useLegacy,
		plistPairs:             raw.PlistPairs,
		enableBitcode:          enableBitcode,
		exportOptionsPlistPath: exportPlist,
	}, nil
}

func (c *Config) SetExportOptionsPlistPath(path string) { c.exportOptionsPlistPath = path }
func (c *Config) App() *app.App                         { return c.app }
func (c *Config) ProjectDir() string                    { return c.app.PrefixPath(c.projectDir) }
func (c *Config) ProjectDirExists() bool {
	info, err := os.Stat(c.ProjectDir())
	return err == nil && info.IsDir()
}
func (c *Config) WorkspacePath() string {
	rootWS := filepath.Join(c.ProjectDir(), c.app.Name()+".xcworkspace")
	if _, err := os.Stat(rootWS); err == nil {
		return rootWS + string(filepath.Separator)
	}
	return filepath.Join(c.ProjectDir(), c.app.Name()+".xcodeproj", "project.xcworkspace") + string(filepath.Separator)
}
func (c *Config) ArchiveDir() string { return util.PrefixPath(c.ProjectDir(), "build") }
func (c *Config) ExportDir() string  { return util.PrefixPath(c.ProjectDir(), "build") }
func (c *Config) ExportPlistPath() string {
	return util.PrefixPath(c.ProjectDir(), c.exportOptionsPlistPath)
}

// IpaMissingError reports the two candidate paths checked by IpaPath.
type IpaMissingError struct {
	Old string
	New string
}

func (e *IpaMissingError) Error() string {
	return fmt.Sprintf("IPA appears to be missing. Not found at either %s or %s", e.Old, e.New)
}

// IpaPath mirrors Config::ipa_path.
// Requires a regular file (following symlinks, matching Rust's Path::is_file()).
func (c *Config) IpaPath() (string, error) {
	oldPath := filepath.Join(c.ExportDir(), c.Scheme()+".ipa")
	// Upstream comment: "It seems like the format changed recently?"
	newPath := filepath.Join(c.ExportDir(), c.app.StylizedName()+".ipa")
	for _, p := range []string{oldPath, newPath} {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", &IpaMissingError{Old: oldPath, New: newPath}
}

// AppPath mirrors Config::app_path.
func (c *Config) AppPath() string {
	return filepath.Join(c.ExportDir(), "Payload", c.app.StylizedName()+".app")
}

func (c *Config) Scheme() string             { return c.app.Name() + "_iOS" }
func (c *Config) BundleVersion() string      { return c.bundleVersion }
func (c *Config) BundleVersionShort() string { return c.bundleVersionShort }
func (c *Config) DevelopmentTeam() *string   { return c.developmentTeam }
func (c *Config) IOSVersion() string         { return c.iosVersion }
func (c *Config) MacOSVersion() string       { return c.macosVersion }
func (c *Config) UseLegacyBuildSystem() bool { return c.useLegacyBuildSystem }
func (c *Config) PlistPairs() []PListPair    { return c.plistPairs }
func (c *Config) EnableBitcode() bool        { return c.enableBitcode }

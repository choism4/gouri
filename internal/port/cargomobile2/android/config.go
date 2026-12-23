// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/config.rs.

package android

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

const (
	DefaultMinSDKVersion    = uint32(24)
	DefaultVulkanValidation = true
	DefaultProjectDir       = "gen/android"
)

// AssetPackInfo mirrors cargo_mobile2::android::config::AssetPackInfo.
type AssetPackInfo struct {
	Name         string `json:"name"`
	DeliveryType string `json:"delivery_type"`
}

// UnmarshalJSON requires both `name` and `delivery_type` (matching serde).
func (a *AssetPackInfo) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	nv, ok := fields["name"]
	if !ok {
		return fmt.Errorf("missing field `name`")
	}
	if err := json.Unmarshal(nv, &a.Name); err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(nv), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `name`")
	}
	dv, ok := fields["delivery_type"]
	if !ok {
		return fmt.Errorf("missing field `delivery_type`")
	}
	if err := json.Unmarshal(dv, &a.DeliveryType); err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(dv), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `delivery_type`")
	}
	return nil
}

// Metadata mirrors cargo_mobile2::android::config::Metadata.
type Metadata struct {
	Supported               bool              `json:"supported"`
	NoDefaultFeatures       bool              `json:"no-default-features"`
	CargoArgs               []string          `json:"cargo-args"`
	Features                []string          `json:"features"`
	AppSources              []string          `json:"app-sources"`
	AppPlugins              []string          `json:"app-plugins"`
	ProjectDependencies     []string          `json:"project-dependencies"`
	AppDependencies         []string          `json:"app-dependencies"`
	AppDependenciesPlatform []string          `json:"app-dependencies-platform"`
	AssetPacks              []AssetPackInfo   `json:"asset-packs"`
	AppActivityName         *string           `json:"app-activity-name"`
	AppPermissions          []string          `json:"app-permissions"`
	AppThemeParent          *string           `json:"app-theme-parent"`
	EnvVars                 map[string]string `json:"env-vars"`
	VulkanValidation        *bool             `json:"vulkan-validation"`
}

// UnmarshalJSON defaults `supported` to true when omitted and rejects null,
// matching serde `#[serde(default = "default_true")] pub supported: bool`.
func (m *Metadata) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected Metadata object")
	}
	type metadataAlias Metadata
	tmp := metadataAlias(DefaultMetadata())
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if sv, ok := fields["supported"]; ok && bytes.Equal(bytes.TrimSpace(sv), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a boolean for field `supported`")
	}
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	*m = Metadata(tmp)
	return nil
}

// DefaultMetadata mirrors Metadata::default.
func DefaultMetadata() Metadata {
	return Metadata{Supported: true}
}

func (m *Metadata) IsSupported() bool                    { return m.Supported }
func (m *Metadata) IsNoDefaultFeatures() bool            { return m.NoDefaultFeatures }
func (m *Metadata) GetCargoArgs() []string               { return m.CargoArgs }
func (m *Metadata) GetFeatures() []string                { return m.Features }
func (m *Metadata) GetAppSources() []string              { return m.AppSources }
func (m *Metadata) GetAppPlugins() []string              { return m.AppPlugins }
func (m *Metadata) GetProjectDependencies() []string     { return m.ProjectDependencies }
func (m *Metadata) GetAppDependencies() []string         { return m.AppDependencies }
func (m *Metadata) GetAppDependenciesPlatform() []string { return m.AppDependenciesPlatform }
func (m *Metadata) GetAssetPacks() []AssetPackInfo       { return m.AssetPacks }
func (m *Metadata) GetAppActivityName() *string          { return m.AppActivityName }
func (m *Metadata) GetAppPermissions() []string          { return m.AppPermissions }
func (m *Metadata) GetAppThemeParent() *string           { return m.AppThemeParent }
func (m *Metadata) GetVulkanValidation() *bool           { return m.VulkanValidation }

// ProjectDirInvalidKind identifies a ProjectDirInvalid error variant.
type ProjectDirInvalidKind int

const (
	ProjectDirNormalizationFailed ProjectDirInvalidKind = iota
	ProjectDirOutsideOfAppRoot
	ProjectDirContainsSpaces
)

// ProjectDirInvalid mirrors cargo_mobile2::android::config::ProjectDirInvalid.
type ProjectDirInvalid struct {
	Kind       ProjectDirInvalidKind
	ProjectDir string
	RootDir    string
	Cause      error
}

func (e *ProjectDirInvalid) Error() string {
	switch e.Kind {
	case ProjectDirNormalizationFailed:
		return fmt.Sprintf("%q couldn't be normalized: %v", e.ProjectDir, e.Cause)
	case ProjectDirOutsideOfAppRoot:
		return fmt.Sprintf("%q is outside of the app root %q", e.ProjectDir, e.RootDir)
	case ProjectDirContainsSpaces:
		return fmt.Sprintf("%q contains spaces, which the NDK is remarkably intolerant of", e.ProjectDir)
	default:
		return "invalid project dir"
	}
}

// ErrorKind identifies an Android Config error variant.
type ErrorKind int

const (
	ErrProjectDirInvalid ErrorKind = iota
	ErrIdentifierCannotContainHyphens
)

// Error mirrors cargo_mobile2::android::config::Error.
type Error struct {
	Kind  ErrorKind
	Cause error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrProjectDirInvalid:
		return fmt.Sprintf("android.project-dir invalid: %v", e.Cause)
	case ErrIdentifierCannotContainHyphens:
		return "Identifier cannot contain hyphens on Android"
	default:
		return "invalid android config"
	}
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// Raw mirrors cargo_mobile2::android::config::Raw.
type Raw struct {
	MinSDKVersion     *uint32  `json:"min-sdk-version"`
	ProjectDir        *string  `json:"project-dir"`
	NoDefaultFeatures *bool    `json:"no-default-features"`
	Features          []string `json:"features"`
	LogcatFilterSpecs []string `json:"logcat-filter-specs"`
}

// UnmarshalJSON enforces serde's kebab-case field rules, including rejecting
// JSON null for `logcat-filter-specs` (upstream uses `#[serde(default)] Vec<String>`).
func (r *Raw) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("expected android object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if v, ok := fields["min-sdk-version"]; ok {
		if err := json.Unmarshal(v, &r.MinSDKVersion); err != nil {
			return err
		}
	}
	if v, ok := fields["project-dir"]; ok {
		if err := json.Unmarshal(v, &r.ProjectDir); err != nil {
			return err
		}
	}
	if v, ok := fields["no-default-features"]; ok {
		if err := json.Unmarshal(v, &r.NoDefaultFeatures); err != nil {
			return err
		}
	}
	if v, ok := fields["features"]; ok {
		if err := json.Unmarshal(v, &r.Features); err != nil {
			return err
		}
	}
	if v, ok := fields["logcat-filter-specs"]; ok {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return fmt.Errorf("invalid type: null, expected a sequence for field `logcat-filter-specs`")
		}
		if err := json.Unmarshal(v, &r.LogcatFilterSpecs); err != nil {
			return err
		}
	}
	return nil
}

// Config mirrors cargo_mobile2::android::config::Config.
type Config struct {
	app               *app.App
	minSDKVersion     uint32
	projectDir        string
	logcatFilterSpecs []string
}

type configJSON struct {
	MinSDKVersion     uint32   `json:"min-sdk-version"`
	ProjectDir        string   `json:"project-dir"`
	LogcatFilterSpecs []string `json:"logcat-filter-specs"`
}

func (c *Config) MarshalJSON() ([]byte, error) {
	specs := c.logcatFilterSpecs
	if specs == nil {
		specs = []string{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(configJSON{
		MinSDKVersion:     c.minSDKVersion,
		ProjectDir:        c.projectDir,
		LogcatFilterSpecs: specs,
	}); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// FromRaw mirrors Config::from_raw.
func FromRaw(a *app.App, raw *Raw) (*Config, error) {
	var r Raw
	if raw != nil {
		r = *raw
	}

	if strings.ContainsRune(a.Identifier(), '-') {
		return nil, &Error{Kind: ErrIdentifierCannotContainHyphens}
	}

	minSDK := DefaultMinSDKVersion
	if r.MinSDKVersion != nil {
		minSDK = *r.MinSDKVersion
	}

	projectDir := DefaultProjectDir
	if r.ProjectDir != nil {
		pd := *r.ProjectDir
		if pd == DefaultProjectDir {
			slog.Warn("cargo-mobile2: `android.project-dir` is set to the default value; you can remove it from your config")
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
		if strings.ContainsRune(pd, ' ') {
			return nil, &Error{
				Kind: ErrProjectDirInvalid,
				Cause: &ProjectDirInvalid{
					Kind:       ProjectDirContainsSpaces,
					ProjectDir: pd,
				},
			}
		}
		projectDir = pd
	}

	return &Config{
		app:               a,
		minSDKVersion:     minSDK,
		projectDir:        projectDir,
		logcatFilterSpecs: r.LogcatFilterSpecs,
	}, nil
}

func (c *Config) App() *app.App               { return c.app }
func (c *Config) LogcatFilterSpecs() []string { return c.logcatFilterSpecs }
func (c *Config) SoName() string              { return "lib" + c.app.LibName() + ".so" }
func (c *Config) MinSDKVersion() uint32       { return c.minSDKVersion }
func (c *Config) ProjectDir() string          { return c.app.PrefixPath(c.projectDir) }
func (c *Config) ProjectDirExists() bool {
	info, err := os.Stat(c.ProjectDir())
	return err == nil && info.IsDir()
}

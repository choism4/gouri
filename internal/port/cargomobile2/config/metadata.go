// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/metadata.rs.
//
// NOTE: Awaits the dedicated internal/port/toml package being translated in
// parallel. Every Cargo.toml metadata key read by upstream cargo-android and
// cargo-apple (including ios and macos sections) is mapped here.

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
)

// MetadataErrorKind tags MetadataError.
type MetadataErrorKind int

const (
	MetadataErrReadFailed MetadataErrorKind = iota
	MetadataErrParseFailed
)

// MetadataError mirrors cargo_mobile2::config::metadata::Error.
type MetadataError struct {
	Kind MetadataErrorKind
	Path string
	Err  error
}

func (e *MetadataError) Error() string {
	if e.Kind == MetadataErrReadFailed {
		return fmt.Sprintf("Failed to read %s: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("Failed to parse %s: %v", e.Path, e.Err)
}

func (e *MetadataError) Unwrap() error { return e.Err }

// Metadata mirrors cargo_mobile2::config::metadata::Metadata.
type Metadata struct {
	Apple   applecfg.Metadata
	Android android.Metadata
}

// LoadMetadata mirrors Metadata::load (reads Cargo.toml package.metadata).
func LoadMetadata(projectRoot string) (Metadata, error) {
	path := filepath.Join(projectRoot, "Cargo.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrReadFailed, Path: path, Err: err}
	}
	sections, err := parseTOMLSections(string(data))
	if err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
	}
	if _, ok := sections["package"]; !ok {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: fmt.Errorf("missing field `package`")}
	}
	m := Metadata{
		Apple:   applecfg.DefaultMetadata(),
		Android: android.DefaultMetadata(),
	}
	wrap := func(err error) (Metadata, error) {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
	}
	if sec, ok := sections["package.metadata.cargo-apple"]; ok {
		if v, ok := sec["supported"]; ok {
			b, err := parseTOMLBoolStrict(v)
			if err != nil {
				return wrap(err)
			}
			m.Apple.Supported = b
		}
	}
	if sec, ok := sections["package.metadata.cargo-apple.ios"]; ok {
		if err := readApplePlatformSection(sec, &m.Apple.IOS); err != nil {
			return wrap(err)
		}
	}
	if sec, ok := sections["package.metadata.cargo-apple.macos"]; ok {
		if err := readApplePlatformSection(sec, &m.Apple.MacOS); err != nil {
			return wrap(err)
		}
	}
	if sec, ok := sections["package.metadata.cargo-android"]; ok {
		if err := readAndroidMetadataSection(sec, &m.Android); err != nil {
			return wrap(err)
		}
	}
	return m, nil
}

func readApplePlatformSection(sec map[string]string, dst *applecfg.Platform) error {
	if v, ok := sec["no-default-features"]; ok {
		b, err := parseTOMLBoolStrict(v)
		if err != nil {
			return err
		}
		dst.NoDefaultFeatures = b
	}
	for _, pair := range []struct {
		key string
		dst *[]string
	}{
		{"cargo-args", &dst.CargoArgs},
		{"features", &dst.Features},
		{"libraries", &dst.Libraries},
		{"frameworks", &dst.Frameworks},
		{"valid-archs", &dst.ValidArchs},
		{"vendor-frameworks", &dst.VendorFrameworks},
		{"vendor-sdks", &dst.VendorSDKs},
		{"asset-catalogs", &dst.AssetCatalogs},
		{"pod-options", &dst.PodOptions},
		{"additional-targets", &dst.AdditionalTargets},
		{"command-line-arguments", &dst.CommandLineArguments},
	} {
		if err := readOptStrArray(sec, pair.key, pair.dst); err != nil {
			return err
		}
	}
	return nil
}

func readAndroidMetadataSection(sec map[string]string, dst *android.Metadata) error {
	if v, ok := sec["supported"]; ok {
		b, err := parseTOMLBoolStrict(v)
		if err != nil {
			return err
		}
		dst.Supported = b
	}
	if v, ok := sec["no-default-features"]; ok {
		b, err := parseTOMLBoolStrict(v)
		if err != nil {
			return err
		}
		dst.NoDefaultFeatures = b
	}
	if err := readOptBool(sec, "vulkan-validation", &dst.VulkanValidation); err != nil {
		return err
	}
	if err := readOptStr(sec, "app-activity-name", &dst.AppActivityName); err != nil {
		return err
	}
	if err := readOptStr(sec, "app-theme-parent", &dst.AppThemeParent); err != nil {
		return err
	}
	for _, pair := range []struct {
		key string
		dst *[]string
	}{
		{"cargo-args", &dst.CargoArgs},
		{"features", &dst.Features},
		{"app-sources", &dst.AppSources},
		{"app-plugins", &dst.AppPlugins},
		{"project-dependencies", &dst.ProjectDependencies},
		{"app-dependencies", &dst.AppDependencies},
		{"app-dependencies-platform", &dst.AppDependenciesPlatform},
		{"app-permissions", &dst.AppPermissions},
	} {
		if err := readOptStrArray(sec, pair.key, pair.dst); err != nil {
			return err
		}
	}
	return nil
}

func parseTOMLStringArray(val string) ([]string, error) {
	val = strings.TrimSpace(val)
	if len(val) < 2 || val[0] != '[' || val[len(val)-1] != ']' {
		return nil, fmt.Errorf("expected array, got %q", val)
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return []string{}, nil
	}
	var out []string
	for _, part := range strings.Split(inner, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		s, err := parseTOMLString(p)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

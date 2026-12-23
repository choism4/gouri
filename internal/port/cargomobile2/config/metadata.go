// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/metadata.rs.

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	if sec, ok := sections["package.metadata.cargo-apple"]; ok {
		if v, ok := sec["supported"]; ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Apple.Supported = b
		}
	}
	if sec, ok := sections["package.metadata.cargo-apple.ios"]; ok {
		if v, ok := sec["frameworks"]; ok {
			arr, err := parseTOMLStringArray(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Apple.IOS.Frameworks = arr
		}
		if v, ok := sec["features"]; ok {
			arr, err := parseTOMLStringArray(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Apple.IOS.Features = arr
		}
	}
	if sec, ok := sections["package.metadata.cargo-android"]; ok {
		if v, ok := sec["supported"]; ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Android.Supported = b
		}
		if v, ok := sec["vulkan-validation"]; ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Android.VulkanValidation = &b
		}
		if v, ok := sec["app-sources"]; ok {
			arr, err := parseTOMLStringArray(v)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Android.AppSources = arr
		}
	}
	return m, nil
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

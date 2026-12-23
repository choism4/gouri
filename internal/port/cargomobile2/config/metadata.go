// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/metadata.rs.
// Uses internal/port/toml (toml 1.0.6+spec-1.1.0).

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/toml"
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

type rawAndroidMetaTOML struct {
	Supported               *bool             `toml:"supported"`
	NoDefaultFeatures       bool              `toml:"no-default-features,default"`
	CargoArgs               []string          `toml:"cargo-args,default"`
	Features                []string          `toml:"features,default"`
	AppSources              []string          `toml:"app-sources,default"`
	AppPlugins              []string          `toml:"app-plugins,default"`
	ProjectDependencies     []string          `toml:"project-dependencies,default"`
	AppDependencies         []string          `toml:"app-dependencies,default"`
	AppDependenciesPlatform []string          `toml:"app-dependencies-platform,default"`
	AssetPacks              any               `toml:"asset-packs,default"`
	AppActivityName         *string           `toml:"app-activity-name"`
	AppPermissions          []string          `toml:"app-permissions,default"`
	AppThemeParent          *string           `toml:"app-theme-parent"`
	EnvVars                 map[string]string `toml:"env-vars,default"`
	VulkanValidation        *bool             `toml:"vulkan-validation"`
}

type rawBuildScriptTOML struct {
	Path                      *string  `toml:"path"`
	Script                    *string  `toml:"script"`
	Name                      *string  `toml:"name"`
	InputFiles                []string `toml:"input-files,default"`
	OutputFiles               []string `toml:"output-files,default"`
	InputFileLists            []string `toml:"input-file-lists,default"`
	OutputFileLists           []string `toml:"output-file-lists,default"`
	Shell                     *string  `toml:"shell"`
	ShowEnvVars               *bool    `toml:"show-env-vars"`
	RunOnlyWhenInstalling     *bool    `toml:"run-only-when-installing"`
	BasedOnDependencyAnalysis *bool    `toml:"based-on-dependency-analysis"`
	DiscoveredDependencyFile  *string  `toml:"discovered-dependency-file"`
}

type rawApplePlatformTOML struct {
	NoDefaultFeatures    bool                 `toml:"no-default-features,default"`
	CargoArgs            []string             `toml:"cargo-args,default"`
	Features             []string             `toml:"features,default"`
	Libraries            []string             `toml:"libraries,default"`
	Frameworks           []string             `toml:"frameworks,default"`
	ValidArchs           []string             `toml:"valid-archs,default"`
	VendorFrameworks     []string             `toml:"vendor-frameworks,default"`
	VendorSDKs           []string             `toml:"vendor-sdks,default"`
	AssetCatalogs        []string             `toml:"asset-catalogs,default"`
	Pods                 any                  `toml:"pods,default"`
	PodOptions           []string             `toml:"pod-options,default"`
	AdditionalTargets    []string             `toml:"additional-targets,default"`
	PreBuildScripts      []rawBuildScriptTOML `toml:"pre-build-scripts,default"`
	PostCompileScripts   []rawBuildScriptTOML `toml:"post-compile-scripts,default"`
	PostBuildScripts     []rawBuildScriptTOML `toml:"post-build-scripts,default"`
	CommandLineArguments []string             `toml:"command-line-arguments,default"`
}

type rawAppleMetaTOML struct {
	Supported *bool                 `toml:"supported"`
	IOS       *rawApplePlatformTOML `toml:"ios"`
	MacOS     *rawApplePlatformTOML `toml:"macos"`
}

type rawMetadataTOML struct {
	Apple   *rawAppleMetaTOML   `toml:"cargo-apple"`
	Android *rawAndroidMetaTOML `toml:"cargo-android"`
}

type rawPackageTOML struct {
	Metadata *rawMetadataTOML `toml:"metadata"`
}

type rawCargoTOML struct {
	Package rawPackageTOML `toml:"package"`
}

// LoadMetadata mirrors Metadata::load (reads Cargo.toml package.metadata via internal/port/toml).
func LoadMetadata(projectRoot string) (Metadata, error) {
	return LoadMetadataForOS(projectRoot, runtime.GOOS)
}

// LoadMetadataForOS mirrors Metadata::load for an explicit GOOS. On non-macOS
// hosts upstream compiles out `cargo-apple` (`#[cfg(target_os = "macos")]`), so
// `[package.metadata.cargo-apple]` is dropped before typed decoding.
func LoadMetadataForOS(projectRoot, goos string) (Metadata, error) {
	path := filepath.Join(projectRoot, "Cargo.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrReadFailed, Path: path, Err: err}
	}
	tbl, err := toml.Parse(string(data))
	if err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
	}
	if goos != "darwin" {
		if pkgVal, ok := tbl.Get("package"); ok {
			if pkgTbl, ok := pkgVal.(*toml.Table); ok {
				if metaVal, ok := pkgTbl.Get("metadata"); ok {
					if metaTbl, ok := metaVal.(*toml.Table); ok {
						filteredMeta := toml.NewTable()
						for _, k := range metaTbl.Keys() {
							if k == "cargo-apple" {
								continue
							}
							if v, ok := metaTbl.Get(k); ok {
								filteredMeta.Set(k, v)
							}
						}
						pkgTbl.Set("metadata", filteredMeta)
					}
				}
			}
		}
	}
	var cargo rawCargoTOML
	if err := toml.Decode(tbl, &cargo, toml.DecodeOptions{}); err != nil {
		return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
	}
	m := Metadata{
		Apple:   applecfg.DefaultMetadata(),
		Android: android.DefaultMetadata(),
	}
	if cargo.Package.Metadata == nil {
		return m, nil
	}
	if goos == "darwin" {
		if ap := cargo.Package.Metadata.Apple; ap != nil {
			if ap.Supported != nil {
				m.Apple.Supported = *ap.Supported
			}
			if ap.IOS != nil {
				ios, err := convertApplePlatform(ap.IOS)
				if err != nil {
					return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
				}
				m.Apple.IOS = ios
			}
			if ap.MacOS != nil {
				macos, err := convertApplePlatform(ap.MacOS)
				if err != nil {
					return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
				}
				m.Apple.MacOS = macos
			}
		}
	}
	if ad := cargo.Package.Metadata.Android; ad != nil {
		if ad.Supported != nil {
			m.Android.Supported = *ad.Supported
		}
		m.Android.NoDefaultFeatures = ad.NoDefaultFeatures
		m.Android.CargoArgs = ad.CargoArgs
		m.Android.Features = ad.Features
		m.Android.AppSources = ad.AppSources
		m.Android.AppPlugins = ad.AppPlugins
		m.Android.ProjectDependencies = ad.ProjectDependencies
		m.Android.AppDependencies = ad.AppDependencies
		m.Android.AppDependenciesPlatform = ad.AppDependenciesPlatform
		if ad.AssetPacks != nil {
			packs, err := decodeAssetPacksTOML(ad.AssetPacks)
			if err != nil {
				return Metadata{}, &MetadataError{Kind: MetadataErrParseFailed, Path: path, Err: err}
			}
			m.Android.AssetPacks = packs
		}
		m.Android.AppActivityName = ad.AppActivityName
		m.Android.AppPermissions = ad.AppPermissions
		m.Android.AppThemeParent = ad.AppThemeParent
		m.Android.EnvVars = ad.EnvVars
		m.Android.VulkanValidation = ad.VulkanValidation
	}
	return m, nil
}

func decodeAssetPacksTOML(raw any) ([]android.AssetPackInfo, error) {
	arr, ok := raw.(*toml.ArrayValue)
	if !ok {
		if v, isVal := raw.(toml.Value); isVal {
			return nil, fmt.Errorf("invalid type: %s, expected a sequence\nin `package.metadata.cargo-android.asset-packs`", v.TypeName())
		}
		return nil, fmt.Errorf("invalid type for `package.metadata.cargo-android.asset-packs`, expected a sequence")
	}
	out := make([]android.AssetPackInfo, len(arr.Items))
	for i, it := range arr.Items {
		switch node := it.(type) {
		case *toml.Table:
			nv, ok := node.Get("name")
			if !ok {
				return nil, fmt.Errorf("missing field `name`")
			}
			ns, ok := nv.(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", nv.TypeName())
			}
			dv, ok := node.Get("delivery_type")
			if !ok {
				return nil, fmt.Errorf("missing field `delivery_type`")
			}
			ds, ok := dv.(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", dv.TypeName())
			}
			out[i] = android.AssetPackInfo{Name: string(ns), DeliveryType: string(ds)}
		case *toml.ArrayValue:
			if len(node.Items) < 2 {
				return nil, fmt.Errorf("invalid length %d, expected struct AssetPackInfo with 2 elements", len(node.Items))
			}
			ns, ok := node.Items[0].(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", node.Items[0].TypeName())
			}
			ds, ok := node.Items[1].(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", node.Items[1].TypeName())
			}
			out[i] = android.AssetPackInfo{Name: string(ns), DeliveryType: string(ds)}
		default:
			return nil, fmt.Errorf("invalid type: %s, expected struct AssetPackInfo", it.TypeName())
		}
	}
	return out, nil
}

func decodePodsTOML(raw any) ([]util.Pod, error) {
	arr, ok := raw.(*toml.ArrayValue)
	if !ok {
		if v, isVal := raw.(toml.Value); isVal {
			return nil, fmt.Errorf("invalid type: %s, expected a sequence\nin `pods`", v.TypeName())
		}
		return nil, fmt.Errorf("invalid type for `pods`, expected a sequence")
	}
	out := make([]util.Pod, len(arr.Items))
	for i, it := range arr.Items {
		switch node := it.(type) {
		case *toml.Table:
			nv, ok := node.Get("name")
			if !ok {
				return nil, fmt.Errorf("missing field `name`")
			}
			ns, ok := nv.(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", nv.TypeName())
			}
			var ver *string
			if vv, ok := node.Get("version"); ok {
				vs, ok := vv.(toml.StringValue)
				if !ok {
					return nil, fmt.Errorf("invalid type: %s, expected a string", vv.TypeName())
				}
				s := string(vs)
				ver = &s
			}
			out[i] = util.Pod{Name: string(ns), Version: ver}
		case *toml.ArrayValue:
			if len(node.Items) < 1 {
				return nil, fmt.Errorf("invalid length 0, expected struct Pod with at least 1 element")
			}
			ns, ok := node.Items[0].(toml.StringValue)
			if !ok {
				return nil, fmt.Errorf("invalid type: %s, expected a string", node.Items[0].TypeName())
			}
			var ver *string
			if len(node.Items) >= 2 {
				vs, ok := node.Items[1].(toml.StringValue)
				if !ok {
					return nil, fmt.Errorf("invalid type: %s, expected a string", node.Items[1].TypeName())
				}
				s := string(vs)
				ver = &s
			}
			out[i] = util.Pod{Name: string(ns), Version: ver}
		default:
			return nil, fmt.Errorf("invalid type: %s, expected struct Pod", it.TypeName())
		}
	}
	return out, nil
}

func convertApplePlatform(src *rawApplePlatformTOML) (applecfg.Platform, error) {
	dst := applecfg.Platform{
		NoDefaultFeatures:    src.NoDefaultFeatures,
		CargoArgs:            src.CargoArgs,
		Features:             src.Features,
		Libraries:            src.Libraries,
		Frameworks:           src.Frameworks,
		ValidArchs:           src.ValidArchs,
		VendorFrameworks:     src.VendorFrameworks,
		VendorSDKs:           src.VendorSDKs,
		AssetCatalogs:        src.AssetCatalogs,
		PodOptions:           src.PodOptions,
		AdditionalTargets:    src.AdditionalTargets,
		CommandLineArguments: src.CommandLineArguments,
	}
	if src.Pods != nil {
		pods, err := decodePodsTOML(src.Pods)
		if err != nil {
			return applecfg.Platform{}, err
		}
		dst.Pods = pods
	}
	dst.PreBuildScripts = convertBuildScripts(src.PreBuildScripts)
	dst.PostCompileScripts = convertBuildScripts(src.PostCompileScripts)
	dst.PostBuildScripts = convertBuildScripts(src.PostBuildScripts)
	return dst, nil
}

func convertBuildScripts(src []rawBuildScriptTOML) []applecfg.BuildScript {
	if src == nil {
		return nil
	}
	out := make([]applecfg.BuildScript, len(src))
	for i, s := range src {
		out[i] = applecfg.BuildScript{
			Path:                      s.Path,
			Script:                    s.Script,
			Name:                      s.Name,
			InputFiles:                s.InputFiles,
			OutputFiles:               s.OutputFiles,
			InputFileLists:            s.InputFileLists,
			OutputFileLists:           s.OutputFileLists,
			Shell:                     s.Shell,
			ShowEnvVars:               s.ShowEnvVars,
			RunOnlyWhenInstalling:     s.RunOnlyWhenInstalling,
			BasedOnDependencyAnalysis: s.BasedOnDependencyAnalysis,
			DiscoveredDependencyFile:  s.DiscoveredDependencyFile,
		}
	}
	return out
}
